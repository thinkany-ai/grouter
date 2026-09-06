package relay

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"gorm.io/gorm"
)

const DefaultBrowserModel = "browser-default"

type BrowserViewport struct {
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

type BrowserCreateRequest struct {
	Model          string          `json:"model,omitempty"`
	TimeoutSeconds *int            `json:"timeout_seconds,omitempty"`
	Viewport       BrowserViewport `json:"viewport,omitempty"`
	Region         string          `json:"region,omitempty"`
	Proxies        *bool           `json:"proxies,omitempty"`
	Params         map[string]any  `json:"params,omitempty"`
}

type BrowserNavigateRequest struct {
	URL       string `json:"url"`
	WaitUntil string `json:"wait_until,omitempty"`
	TimeoutMS *int   `json:"timeout_ms,omitempty"`
}

type BrowserObserveRequest struct {
	MaxElements       *int `json:"max_elements,omitempty"`
	MaxTextCharacters *int `json:"max_text_characters,omitempty"`
	TimeoutMS         *int `json:"timeout_ms,omitempty"`
}

type BrowserActRequest struct {
	PageVersion *int    `json:"page_version,omitempty"`
	Action      string  `json:"action"`
	Ref         string  `json:"ref,omitempty"`
	Text        string  `json:"text,omitempty"`
	Key         string  `json:"key,omitempty"`
	Value       string  `json:"value,omitempty"`
	Clear       *bool   `json:"clear,omitempty"`
	DeltaX      float64 `json:"delta_x,omitempty"`
	DeltaY      float64 `json:"delta_y,omitempty"`
	TimeoutMS   *int    `json:"timeout_ms,omitempty"`
}

type BrowserScreenshotRequest struct {
	FullPage  *bool  `json:"full_page,omitempty"`
	Format    string `json:"format,omitempty"`
	Quality   *int   `json:"quality,omitempty"`
	TimeoutMS *int   `json:"timeout_ms,omitempty"`
}

// CreateBrowserSession routes once across the configured cloud browser
// providers, creates a Browserbase session, and pins the public session id to
// the successful route member.
func CreateBrowserSession(c *gin.Context) {
	start := time.Now()
	var req BrowserCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		browserError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	applyBrowserCreateDefaults(&req)
	if err := validateBrowserCreateRequest(&req); err != nil {
		browserError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}
	runtimeRoute, runtimeErr := model.ResolveRuntimeRoute(model.RuntimeTypeBrowser, req.Model)
	if runtimeErr == nil {
		if len(runtimeRoute.Members) == 0 {
			browserError(c, http.StatusNotFound, fmt.Errorf("no available cloud browser provider for route: %s", req.Model), "invalid_request_error")
			return
		}
		createBrowserSessionFromRuntime(c, &req, runtimeRoute, start)
		return
	}
	if !errors.Is(runtimeErr, gorm.ErrRecordNotFound) {
		browserError(c, http.StatusInternalServerError, runtimeErr, "server_error")
		return
	}
	route, err := resolveRoute(req.Model)
	if err != nil || routeType(route) != model.ModelTypeBrowser || len(route.Members) == 0 {
		browserError(c, http.StatusNotFound, fmt.Errorf("no available cloud browser provider for model: %s", req.Model), "invalid_request_error")
		return
	}

	requestID := ensureRequestID(c)
	routeErr := &RouteError{}
	groups, memberByProvider := buildRouting(route.Members)
	for _, group := range groups {
		for _, providerConfig := range weightedShuffle(group) {
			member := memberByProvider[providerConfig.ID]
			atomic := member.ProviderModel
			provider, ok := GetProvider(&providerConfig).(CloudBrowserProvider)
			if !ok {
				routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: providerConfig.Name, Type: "unsupported_provider", Message: "provider does not support cloud browser sessions"})
				continue
			}

			providerReq, pricing, selling, variant, prepareErr := prepareBrowserCreate(&req, &atomic, route)
			if prepareErr != nil {
				routeErr.Attempts = append(routeErr.Attempts, browserAttemptError(providerConfig.Name, "request_variant_error", prepareErr))
				continue
			}
			log.Printf("relay: browser model=%s provider=%d(%s) priority=%d", req.Model, providerConfig.ID, providerConfig.Name, providerConfig.Priority)
			upstream, createErr := provider.CreateBrowserSession(c.Request.Context(), &providerConfig, providerReq)
			if createErr != nil {
				routeErr.Attempts = append(routeErr.Attempts, browserAttemptError(providerConfig.Name, "upstream_error", createErr))
				continue
			}
			runtime, connectErr := connectCloudBrowser(upstream.ConnectURL)
			if connectErr != nil {
				releaseCloudBrowserInBackground(provider, &providerConfig, upstream.ID, upstream.ProjectID)
				routeErr.Attempts = append(routeErr.Attempts, browserAttemptError(providerConfig.Name, "connection_error", connectErr))
				continue
			}

			id, idErr := model.NewGenerationTaskID("brs")
			if idErr != nil {
				runtime.cancel()
				releaseCloudBrowserInBackground(provider, &providerConfig, upstream.ID, upstream.ProjectID)
				browserError(c, http.StatusInternalServerError, idErr, "server_error")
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
				Model: req.Model, RouteName: realRouteName(route), ProviderModelID: atomic.ID,
				ProviderID: providerConfig.ID, ProviderName: providerConfig.Name,
				UpstreamSessionID: upstream.ID, Status: model.BrowserSessionActive, ExpiresAt: expiresAt,
			}
			if err := model.CreateBrowserSession(session); err != nil {
				runtime.cancel()
				releaseCloudBrowserInBackground(provider, &providerConfig, upstream.ID, upstream.ProjectID)
				browserError(c, http.StatusInternalServerError, fmt.Errorf("save browser session: %w", err), "server_error")
				return
			}
			rememberCloudBrowserRuntime(id, runtime, expiresAt)
			logBrowserCall(model.ModelTypeBrowser, req.Model, variant.UpstreamModel, &providerConfig, &atomic, route,
				pricing, selling, model.PricingUsage{Requests: 1}, c, requestID, start)
			c.JSON(http.StatusCreated, gin.H{
				"id": id, "object": "browser.session", "model": req.Model, "status": session.Status,
				"provider": session.ProviderName, "page_version": 0, "expires_at": expiresAt,
			})
			return
		}
	}

	logBrowserFailure(req.Model, routeErr.Error(), c, start)
	browserError(c, http.StatusBadGateway, routeErr, "upstream_error")
}

func GetBrowserSession(c *gin.Context) {
	session, ok := loadBrowserSession(c, false)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, session)
}

func NavigateBrowser(c *gin.Context) {
	start := time.Now()
	session, ok := loadBrowserSession(c, true)
	if !ok {
		return
	}
	var req BrowserNavigateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		browserError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if req.WaitUntil == "" {
		req.WaitUntil = "load"
	}
	if err := validateBrowserNavigation(&req); err != nil {
		browserError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	runtime, err := acquireCloudBrowserRuntime(c.Request.Context(), session)
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	result, err := runtime.navigate(c.Request.Context(), req.URL, req.WaitUntil, browserTimeout(req.TimeoutMS))
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	if !safeReturnedBrowserURL(result.URL) {
		browserOperationFailure(c, session, start, fmt.Errorf("navigation was redirected to a blocked URL"))
		return
	}
	version := session.PageVersion + 1
	if err := model.UpdateBrowserSessionPage(session.ID, session.UserID, version, result.URL, result.Title); err != nil {
		browserError(c, http.StatusInternalServerError, err, "server_error")
		return
	}
	logBrowserOperation(session, "navigate", c, start)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "url": result.URL, "title": result.Title, "page_version": version})
}

func ObserveBrowser(c *gin.Context) {
	start := time.Now()
	session, ok := loadBrowserSession(c, true)
	if !ok {
		return
	}
	var req BrowserObserveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		browserError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	maxElements, maxText := 100, 20000
	if req.MaxElements != nil {
		maxElements = *req.MaxElements
	}
	if req.MaxTextCharacters != nil {
		maxText = *req.MaxTextCharacters
	}
	if maxElements < 1 || maxElements > 500 || maxText < 0 || maxText > 100000 {
		browserError(c, http.StatusBadRequest, fmt.Errorf("max_elements must be 1..500 and max_text_characters must be 0..100000"), "invalid_request_error")
		return
	}
	if err := validateBrowserTimeout(req.TimeoutMS); err != nil {
		browserError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	runtime, err := acquireCloudBrowserRuntime(c.Request.Context(), session)
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	result, err := runtime.observe(c.Request.Context(), maxElements, maxText, browserTimeout(req.TimeoutMS))
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	version := session.PageVersion + 1
	if err := model.UpdateBrowserSessionPage(session.ID, session.UserID, version, result.URL, result.Title); err != nil {
		browserError(c, http.StatusInternalServerError, err, "server_error")
		return
	}
	logBrowserOperation(session, "observe", c, start)
	c.JSON(http.StatusOK, gin.H{
		"session_id": session.ID, "page_version": version, "url": result.URL, "title": result.Title,
		"text": result.Text, "elements": result.Elements,
	})
}

func ActBrowser(c *gin.Context) {
	start := time.Now()
	session, ok := loadBrowserSession(c, true)
	if !ok {
		return
	}
	var req BrowserActRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		browserError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	req.Action = strings.ToLower(strings.TrimSpace(req.Action))
	req.Ref = strings.TrimSpace(req.Ref)
	if err := validateBrowserAction(&req, session.PageVersion); err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "stale page_version") {
			status = http.StatusConflict
		}
		browserError(c, status, err, "invalid_request_error")
		return
	}
	runtime, err := acquireCloudBrowserRuntime(c.Request.Context(), session)
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	clear := req.Clear == nil || *req.Clear
	deltaY := req.DeltaY
	if req.Action == "scroll" && req.DeltaX == 0 && deltaY == 0 {
		deltaY = 600
	}
	waitMS := 1000
	if req.TimeoutMS != nil {
		waitMS = *req.TimeoutMS
	}
	result, err := runtime.act(c.Request.Context(), BrowserAction{
		Action: req.Action, Ref: req.Ref, Text: req.Text, Key: req.Key, Value: req.Value,
		Clear: clear, DeltaX: req.DeltaX, DeltaY: deltaY, TimeoutMS: waitMS,
	}, browserActionTimeout(&req))
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	version := session.PageVersion + 1
	if err := model.UpdateBrowserSessionPage(session.ID, session.UserID, version, result.URL, result.Title); err != nil {
		browserError(c, http.StatusInternalServerError, err, "server_error")
		return
	}
	logBrowserOperation(session, req.Action, c, start)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "page_version": version, "url": result.URL, "title": result.Title})
}

func ScreenshotBrowser(c *gin.Context) {
	start := time.Now()
	session, ok := loadBrowserSession(c, true)
	if !ok {
		return
	}
	var req BrowserScreenshotRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		browserError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "png"
	}
	if format != "png" && format != "jpeg" {
		browserError(c, http.StatusBadRequest, fmt.Errorf("format must be png or jpeg"), "invalid_request_error")
		return
	}
	if req.Quality != nil && (format != "jpeg" || *req.Quality < 0 || *req.Quality > 100) {
		browserError(c, http.StatusBadRequest, fmt.Errorf("quality is only valid for jpeg and must be 0..100"), "invalid_request_error")
		return
	}
	if err := validateBrowserTimeout(req.TimeoutMS); err != nil {
		browserError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	runtime, err := acquireCloudBrowserRuntime(c.Request.Context(), session)
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	fullPage := req.FullPage != nil && *req.FullPage
	data, mimeType, metadata, err := runtime.screenshot(c.Request.Context(), fullPage, format, req.Quality, browserTimeout(req.TimeoutMS))
	if err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	logBrowserOperation(session, "screenshot", c, start)
	c.JSON(http.StatusOK, gin.H{
		"session_id": session.ID, "page_version": session.PageVersion, "url": metadata.URL, "title": metadata.Title,
		"mime_type": mimeType, "size_bytes": len(data), "image_base64": base64.StdEncoding.EncodeToString(data),
	})
}

func CloseBrowser(c *gin.Context) {
	start := time.Now()
	session, ok := loadBrowserSession(c, false)
	if !ok {
		return
	}
	if session.Status != model.BrowserSessionActive {
		forgetCloudBrowserRuntime(session.ID)
		c.JSON(http.StatusOK, gin.H{"id": session.ID, "object": "browser.session", "status": session.Status})
		return
	}
	providerConfig, provider, err := browserSessionProvider(session)
	if err != nil {
		browserError(c, http.StatusInternalServerError, err, "server_error")
		return
	}
	if err := provider.ReleaseBrowserSession(c.Request.Context(), providerConfig, session.UpstreamSessionID, ""); err != nil {
		browserOperationFailure(c, session, start, err)
		return
	}
	forgetCloudBrowserRuntime(session.ID)
	if session.RuntimeProfileID > 0 {
		if err := finalizeBrowserRuntimeBilling(session, model.BrowserSessionClosed); err != nil {
			browserError(c, http.StatusInternalServerError, err, "server_error")
			return
		}
	} else {
		if err := model.CloseBrowserSession(session.ID, session.UserID, model.BrowserSessionClosed); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			browserError(c, http.StatusInternalServerError, err, "server_error")
			return
		}
	}
	logBrowserOperation(session, "close", c, start)
	c.JSON(http.StatusOK, gin.H{"id": session.ID, "object": "browser.session", "status": model.BrowserSessionClosed})
}

func applyBrowserCreateDefaults(req *BrowserCreateRequest) {
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		req.Model = DefaultBrowserModel
	}
	if req.TimeoutSeconds == nil {
		value := 600
		req.TimeoutSeconds = &value
	}
	if req.Viewport.Width == 0 {
		req.Viewport.Width = 1440
	}
	if req.Viewport.Height == 0 {
		req.Viewport.Height = 900
	}
	req.Region = strings.TrimSpace(req.Region)
}

func validateBrowserCreateRequest(req *BrowserCreateRequest) error {
	if *req.TimeoutSeconds < 60 || *req.TimeoutSeconds > 21600 {
		return fmt.Errorf("timeout_seconds must be between 60 and 21600")
	}
	if req.Viewport.Width < 320 || req.Viewport.Width > 3840 || req.Viewport.Height < 240 || req.Viewport.Height > 2160 {
		return fmt.Errorf("viewport width must be 320..3840 and height must be 240..2160")
	}
	if req.Region != "" {
		switch req.Region {
		case "us-west-2", "us-east-1", "eu-central-1", "ap-southeast-1":
		default:
			return fmt.Errorf("unsupported Browserbase region %q", req.Region)
		}
	}
	return nil
}

func prepareBrowserCreate(req *BrowserCreateRequest, atomic *model.ProviderModel, route *model.ModelRoute) (*CloudBrowserCreateRequest, *resolvedPricing, *resolvedPricing, *resolvedModelRule, error) {
	base := parseExtraParams(atomic.ExtraParams)
	params := mergeRequestParams(base, req.Params)
	context := browserCreatePricingContext(req, params)
	variant, err := resolveModelRule(atomic, context, atomic.UpstreamModel, base)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	params = mergeRequestParams(variant.ConfiguredParams, req.Params)
	context = browserCreatePricingContext(req, params)
	selling, err := resolveRoutePricing(route, context)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return &CloudBrowserCreateRequest{
		TimeoutSeconds: *req.TimeoutSeconds, ViewportWidth: req.Viewport.Width,
		ViewportHeight: req.Viewport.Height, Region: req.Region, Proxies: req.Proxies, Params: params,
	}, variant.Pricing, selling, variant, nil
}

func browserCreatePricingContext(req *BrowserCreateRequest, params map[string]any) map[string]any {
	context := copyRequestParams(params)
	if context == nil {
		context = map[string]any{}
	}
	context["operation"] = "create"
	context["timeout_seconds"] = float64(*req.TimeoutSeconds)
	context["region"] = req.Region
	context["viewport_width"] = float64(req.Viewport.Width)
	context["viewport_height"] = float64(req.Viewport.Height)
	if req.Proxies != nil {
		context["proxies"] = *req.Proxies
	}
	context["params"] = copyRequestParams(params)
	return context
}

func loadBrowserSession(c *gin.Context, requireActive bool) (*model.BrowserSession, bool) {
	session, err := model.GetBrowserSessionForUser(strings.TrimSpace(c.Param("id")), c.GetInt("user_id"))
	if err != nil {
		browserError(c, http.StatusNotFound, fmt.Errorf("browser session not found"), "invalid_request_error")
		return nil, false
	}
	if session.Status == model.BrowserSessionActive && time.Now().After(session.ExpiresAt) {
		expireBrowserSession(session)
		session.Status = model.BrowserSessionExpired
	}
	if session.Status != model.BrowserSessionActive {
		forgetCloudBrowserRuntime(session.ID)
	}
	if requireActive && session.Status != model.BrowserSessionActive {
		browserError(c, http.StatusConflict, fmt.Errorf("browser session is %s", session.Status), "invalid_request_error")
		return nil, false
	}
	return session, true
}

func validateBrowserNavigation(req *BrowserNavigateRequest) error {
	if req.WaitUntil != "load" && req.WaitUntil != "networkidle" {
		return fmt.Errorf("wait_until must be load or networkidle")
	}
	if req.TimeoutMS != nil && (*req.TimeoutMS < 1000 || *req.TimeoutMS > 120000) {
		return fmt.Errorf("timeout_ms must be between 1000 and 120000")
	}
	return validatePublicBrowserURL(req.URL)
}

func validatePublicBrowserURL(raw string) error {
	if raw == "" || len(raw) > 4096 {
		return fmt.Errorf("a valid URL up to 4096 characters is required")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return fmt.Errorf("URL must use http or https")
	}
	if parsed.User != nil {
		return fmt.Errorf("credentials in browser URLs are not allowed")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "host.docker.internal" || host == "metadata.google.internal" {
		return fmt.Errorf("local and metadata URLs are not allowed")
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified()) {
		return fmt.Errorf("private and local IP addresses are not allowed")
	}
	return nil
}

func safeReturnedBrowserURL(raw string) bool {
	return validatePublicBrowserURL(raw) == nil
}

func validateBrowserAction(req *BrowserActRequest, currentVersion int) error {
	if req.PageVersion != nil && *req.PageVersion != currentVersion {
		return fmt.Errorf("stale page_version %d; current page_version is %d, call browser_observe again", *req.PageVersion, currentVersion)
	}
	switch req.Action {
	case "click", "type", "select":
		if req.Ref == "" {
			return fmt.Errorf("ref is required for %s", req.Action)
		}
		if req.PageVersion == nil {
			return fmt.Errorf("page_version from browser_observe is required for %s", req.Action)
		}
	case "press":
		if strings.TrimSpace(req.Key) == "" {
			return fmt.Errorf("key is required for press")
		}
		if req.Ref != "" {
			if req.PageVersion == nil {
				return fmt.Errorf("page_version from browser_observe is required when pressing a key on an element ref")
			}
		}
	case "scroll":
	case "wait":
		if req.TimeoutMS != nil && (*req.TimeoutMS < 0 || *req.TimeoutMS > 30000) {
			return fmt.Errorf("timeout_ms for wait must be between 0 and 30000")
		}
	default:
		return fmt.Errorf("action must be click, type, press, select, scroll, or wait")
	}
	if req.Action != "wait" && req.TimeoutMS != nil && (*req.TimeoutMS < 1000 || *req.TimeoutMS > 120000) {
		return fmt.Errorf("timeout_ms must be between 1000 and 120000")
	}
	return nil
}

func browserTimeout(timeoutMS *int) time.Duration {
	if timeoutMS == nil {
		return 30 * time.Second
	}
	return time.Duration(*timeoutMS) * time.Millisecond
}

func validateBrowserTimeout(timeoutMS *int) error {
	if timeoutMS != nil && (*timeoutMS < 1000 || *timeoutMS > 120000) {
		return fmt.Errorf("timeout_ms must be between 1000 and 120000")
	}
	return nil
}

func browserActionTimeout(req *BrowserActRequest) time.Duration {
	if req.Action == "wait" {
		wait := 1000
		if req.TimeoutMS != nil {
			wait = *req.TimeoutMS
		}
		return time.Duration(wait+5000) * time.Millisecond
	}
	return browserTimeout(req.TimeoutMS)
}

func browserAttemptError(provider, fallbackType string, err error) *UpstreamError {
	if upstream, ok := err.(*UpstreamError); ok {
		copy := *upstream
		copy.Provider = provider
		if copy.Type == "" {
			copy.Type = fallbackType
		}
		return &copy
	}
	return &UpstreamError{Provider: provider, Type: fallbackType, Message: err.Error()}
}

func releaseCloudBrowserInBackground(provider CloudBrowserProvider, config *model.Provider, sessionID, projectID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := provider.ReleaseBrowserSession(ctx, config, sessionID, projectID); err != nil {
		log.Printf("relay: failed to release cloud browser session %s after setup failure: %v", sessionID, err)
	}
}

func browserOperationFailure(c *gin.Context, session *model.BrowserSession, start time.Time, err error) {
	logBrowserFailure(session.Model, err.Error(), c, start)
	browserError(c, http.StatusBadGateway, err, "browser_operation_error")
}

func browserError(c *gin.Context, status int, err error, fallbackType string) {
	c.JSON(status, gin.H{"error": errorPayload(err, fallbackType)})
}

func logBrowserCall(callType, publicModel, upstreamModel string, provider *model.Provider, atomic *model.ProviderModel,
	route *model.ModelRoute, pricing, selling *resolvedPricing, usage model.PricingUsage,
	c *gin.Context, requestID string, start time.Time) {
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	appName, appURL := appInfo(c)
	entry := &model.CallLog{
		Model: publicModel, RouteName: realRouteName(route), UpstreamModel: upstreamModel,
		ProviderID: provider.ID, ProviderName: provider.Name, ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
		AppName: appName, AppURL: appURL, RequestID: requestID, CallType: callType,
		DurationMs: time.Since(start).Milliseconds(), Status: "success", MarkupBPS: int(routeMarkupBPS(route)),
	}
	if entry.UpstreamModel == "" && atomic != nil {
		entry.UpstreamModel = atomic.UpstreamModel
	}
	if pricing != nil {
		pricing.apply(entry, usage, callType)
	}
	if selling != nil {
		selling.applySelling(entry, usage)
	} else {
		entry.ChargedMicroUSD = markupAmountMicroUSD(entry.CostMicroUSD, route)
	}
	go model.CreateCallLog(entry)
}

func logBrowserOperation(session *model.BrowserSession, operation string, c *gin.Context, start time.Time) {
	requestID := ensureRequestID(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	appName, appURL := appInfo(c)
	go model.CreateCallLog(&model.CallLog{
		Model: session.Model, RouteName: session.RouteName, UpstreamModel: operation,
		ProviderID: session.ProviderID, ProviderName: session.ProviderName,
		ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName), AppName: appName, AppURL: appURL,
		RequestID: requestID, CallType: model.ModelTypeBrowser, DurationMs: time.Since(start).Milliseconds(), Status: "success",
	})
}

func logBrowserFailure(publicModel, message string, c *gin.Context, start time.Time) {
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	appName, appURL := appInfo(c)
	go model.CreateCallLog(&model.CallLog{
		Model: publicModel, CallType: model.ModelTypeBrowser, AppName: appName, AppURL: appURL,
		DurationMs: time.Since(start).Milliseconds(), Status: "error", ErrorMessage: truncateMessage(message),
		ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
	})
}
