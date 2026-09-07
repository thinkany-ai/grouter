package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/grouter/grouter/model"
)

// browserSessionProvider deliberately resolves only the provider snapshot.
// Editing or deleting the model/route after creation must not break a live,
// already-pinned cloud session.
func browserSessionProvider(session *model.BrowserSession) (*model.Provider, CloudBrowserProvider, error) {
	var providerConfig *model.Provider
	if session.ServiceID > 0 {
		service, err := model.GetServiceByID(session.ServiceID)
		if err != nil {
			return nil, nil, fmt.Errorf("load browser session service: %w", err)
		}
		value := serviceProvider(service)
		providerConfig = &value
	} else {
		var err error
		providerConfig, err = model.GetProviderByID(session.ProviderID)
		if err != nil {
			return nil, nil, fmt.Errorf("load browser session provider: %w", err)
		}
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
	if err := finalizeBrowserSessionBilling(session, model.BrowserSessionExpired); err != nil {
		log.Printf("browser session %s billing: %v", session.ID, err)
	}
}

func finalizeBrowserSessionBilling(session *model.BrowserSession, status string) error {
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
	upstreamModel := session.UpstreamModel
	if upstreamModel == "" {
		upstreamModel = "session"
	}
	entry := &model.CallLog{
		Model: session.Model, RouteName: session.RouteName, UpstreamModel: upstreamModel,
		ProviderID: session.ProviderID, ProviderName: session.ProviderName,
		ApiKeyID: session.ApiKeyID, ApiKeyName: session.ApiKeyName, CallType: model.ModelTypeBrowser,
		PricingRates: string(rates), PricingUsage: string(usage), SellingPricingRates: string(sellingRates), SellingPricingUsage: string(usage),
		MarkupBPS: session.MarkupBPS, CostMicroUSD: cost, ChargedMicroUSD: charged,
		DurationMs: seconds * 1000, Status: "success", FinishReason: status,
	}
	_, err := model.FinalizeBrowserSessionWithLog(session.ID, status, entry)
	return err
}

func StartBrowserSessionSweeper() {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			sessions, err := model.ListExpiredBrowserSessions(100)
			if err != nil {
				log.Printf("browser session sweeper: %v", err)
				continue
			}
			for index := range sessions {
				expireBrowserSession(&sessions[index])
			}
		}
	}()
}
