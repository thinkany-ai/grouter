package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func createBrowserSessionFromRuntime(c *gin.Context, req *BrowserCreateRequest, route *model.RuntimeRoute, start time.Time) {
	requestID := ensureRequestID(c)
	attempts := make([]string, 0)
	for _, member := range orderedRuntimeMembers(route.Members) {
		profile := member.RuntimeProfile
		providerConfig := profile.Provider
		provider, ok := GetProvider(&providerConfig).(CloudBrowserProvider)
		if !ok {
			attempts = append(attempts, providerConfig.Name+": provider does not support cloud browsers")
			continue
		}
		params := mergeRequestParams(parseExtraParams(profile.DefaultParams), req.Params)
		if profile.RuntimeRef != "" {
			if _, exists := params["project_id"]; !exists {
				params["project_id"] = profile.RuntimeRef
			}
		}
		providerReq := &CloudBrowserCreateRequest{
			TimeoutSeconds: *req.TimeoutSeconds, ViewportWidth: req.Viewport.Width, ViewportHeight: req.Viewport.Height,
			Region: req.Region, Proxies: req.Proxies, Params: params,
		}
		upstream, err := provider.CreateBrowserSession(c.Request.Context(), &providerConfig, providerReq)
		if err != nil {
			attempts = append(attempts, providerConfig.Name+": "+err.Error())
			continue
		}
		runtime, err := connectCloudBrowser(upstream.ConnectURL)
		if err != nil {
			releaseCloudBrowserInBackground(provider, &providerConfig, upstream.ID, upstream.ProjectID)
			attempts = append(attempts, providerConfig.Name+": "+err.Error())
			continue
		}
		id, err := model.NewGenerationTaskID("brs")
		if err != nil {
			runtime.cancel()
			releaseCloudBrowserInBackground(provider, &providerConfig, upstream.ID, upstream.ProjectID)
			browserError(c, 500, err, "server_error")
			return
		}
		expiresAt := upstream.ExpiresAt
		if expiresAt.IsZero() {
			expiresAt = time.Now().Add(time.Duration(*req.TimeoutSeconds) * time.Second)
		}
		apiKeyID, _ := c.Get("token_id")
		apiKeyName, _ := c.Get("token_name")
		session := &model.BrowserSession{
			ID: id, UserID: c.GetInt("user_id"), ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
			Model: req.Model, RouteName: route.Name, RuntimeProfileID: profile.ID,
			ProviderID: providerConfig.ID, ProviderName: providerConfig.Name,
			UpstreamSessionID: upstream.ID, Status: model.BrowserSessionActive, ExpiresAt: expiresAt,
			CostPerRequest: profile.CostMicroUSDPerRequest, CostPerSecond: profile.CostMicroUSDPerSecond,
			PricePerRequest: route.PriceMicroUSDPerRequest, PricePerSecond: route.PriceMicroUSDPerSecond,
			MarkupBPS: route.MarkupBPS, UseMarkup: route.UseMarkup || route.InheritPrices,
		}
		if err := model.CreateBrowserSession(session); err != nil {
			runtime.cancel()
			releaseCloudBrowserInBackground(provider, &providerConfig, upstream.ID, upstream.ProjectID)
			browserError(c, 500, fmt.Errorf("save browser session: %w", err), "server_error")
			return
		}
		rememberCloudBrowserRuntime(id, runtime, expiresAt)
		log.Printf("relay: browser runtime=%s provider=%d(%s) priority=%d", req.Model, providerConfig.ID, providerConfig.Name, member.Priority)
		c.JSON(201, gin.H{
			"id": id, "object": "browser.session", "model": req.Model, "status": session.Status,
			"provider": session.ProviderName, "page_version": 0, "expires_at": expiresAt, "request_id": requestID,
		})
		return
	}
	message := "all cloud browser providers failed"
	if len(attempts) > 0 {
		message += ": " + joinMessages(attempts)
	}
	logBrowserFailure(req.Model, message, c, start)
	browserError(c, 502, fmt.Errorf("%s", message), "upstream_error")
}

func joinMessages(values []string) string {
	result := ""
	for index, value := range values {
		if index > 0 {
			result += "; "
		}
		result += value
	}
	return result
}

func browserSessionProvider(session *model.BrowserSession) (*model.Provider, CloudBrowserProvider, error) {
	var providerConfig *model.Provider
	if session.RuntimeProfileID > 0 {
		stored, err := model.GetProviderByID(session.ProviderID)
		if err != nil {
			return nil, nil, fmt.Errorf("load browser runtime provider: %w", err)
		}
		providerConfig = stored
	} else {
		atomic, err := model.GetProviderModelByID(session.ProviderModelID)
		if err != nil {
			return nil, nil, fmt.Errorf("load browser provider model: %w", err)
		}
		providerConfig = &atomic.Provider
	}
	if providerConfig.ID != session.ProviderID {
		return nil, nil, fmt.Errorf("browser session provider configuration changed")
	}
	provider, ok := GetProvider(providerConfig).(CloudBrowserProvider)
	if !ok {
		return nil, nil, fmt.Errorf("provider %s does not support cloud browser sessions", providerConfig.Name)
	}
	return providerConfig, provider, nil
}

func expireBrowserSession(session *model.BrowserSession) {
	forgetCloudBrowserRuntime(session.ID)
	providerConfig, provider, err := browserSessionProvider(session)
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = provider.ReleaseBrowserSession(ctx, providerConfig, session.UpstreamSessionID, "")
		cancel()
	}
	if session.RuntimeProfileID > 0 {
		_ = finalizeBrowserRuntimeBilling(session, model.BrowserSessionExpired)
	} else {
		_ = model.CloseBrowserSession(session.ID, session.UserID, model.BrowserSessionExpired)
	}
}

func finalizeBrowserRuntimeBilling(session *model.BrowserSession, status string) error {
	seconds := int64(time.Since(session.CreatedAt).Seconds())
	if seconds < 1 {
		seconds = 1
	}
	cost := session.CostPerRequest + seconds*session.CostPerSecond
	charged := session.PricePerRequest + seconds*session.PricePerSecond
	if session.UseMarkup {
		markup := int64(session.MarkupBPS)
		if markup <= 0 {
			markup = model.DefaultMarkupBPS
		}
		charged = (cost*markup + 5000) / 10000
	}
	usage, _ := json.Marshal(map[string]any{"requests": 1, "runtime_seconds": seconds})
	rates, _ := json.Marshal(map[string]any{"per_request": session.CostPerRequest, "per_second": session.CostPerSecond})
	sellingRates, _ := json.Marshal(map[string]any{"per_request": session.PricePerRequest, "per_second": session.PricePerSecond})
	entry := &model.CallLog{
		Model: session.Model, RouteName: session.RouteName, UpstreamModel: "session",
		ProviderID: session.ProviderID, ProviderName: session.ProviderName,
		ApiKeyID: session.ApiKeyID, ApiKeyName: session.ApiKeyName, CallType: model.RuntimeTypeBrowser,
		PricingRates: string(rates), PricingUsage: string(usage), SellingPricingRates: string(sellingRates), SellingPricingUsage: string(usage),
		MarkupBPS: session.MarkupBPS, CostMicroUSD: cost, ChargedMicroUSD: charged,
		DurationMs: seconds * 1000, Status: "success", FinishReason: status,
	}
	_, err := model.FinalizeBrowserRuntimeSessionWithLog(session.ID, status, entry)
	return err
}

func StartBrowserRuntimeSweeper() {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			sessions, err := model.ListExpiredBrowserRuntimeSessions(100)
			if err != nil {
				log.Printf("browser runtime sweeper: %v", err)
				continue
			}
			for index := range sessions {
				expireBrowserSession(&sessions[index])
			}
		}
	}()
}
