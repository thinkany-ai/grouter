package relay

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

const (
	DefaultSearchModel = "web-search"
	DefaultFetchModel  = "web-fetch"
)

// WebSearchRequest is the provider-neutral request used by the REST endpoint,
// MCP tool, routing rules and provider adapters. Params is the escape hatch for
// provider-native options; ordinary fields remain portable across providers.
type WebSearchRequest struct {
	Model          string         `json:"model,omitempty"`
	Query          string         `json:"query"`
	MaxResults     *int           `json:"max_results,omitempty"`
	Mode           string         `json:"mode,omitempty"`
	Topic          string         `json:"topic,omitempty"`
	TimeRange      string         `json:"time_range,omitempty"`
	StartDate      string         `json:"start_date,omitempty"`
	EndDate        string         `json:"end_date,omitempty"`
	IncludeDomains []string       `json:"include_domains,omitempty"`
	ExcludeDomains []string       `json:"exclude_domains,omitempty"`
	Language       string         `json:"language,omitempty"`
	Country        string         `json:"country,omitempty"`
	SafeSearch     *bool          `json:"safe_search,omitempty"`
	IncludeContent *bool          `json:"include_content,omitempty"`
	Params         map[string]any `json:"params,omitempty"`

	ExtraParams map[string]any `json:"-"`
}

// WebFetchRequest retrieves clean page contents from already-known URLs.
type WebFetchRequest struct {
	Model         string         `json:"model,omitempty"`
	URLs          []string       `json:"urls"`
	Format        string         `json:"format,omitempty"`
	Mode          string         `json:"mode,omitempty"`
	MaxCharacters *int           `json:"max_characters,omitempty"`
	Params        map[string]any `json:"params,omitempty"`

	ExtraParams map[string]any `json:"-"`
}

type WebSearchItem struct {
	Title       string   `json:"title,omitempty"`
	URL         string   `json:"url"`
	Snippet     string   `json:"snippet,omitempty"`
	Content     string   `json:"content,omitempty"`
	Score       *float64 `json:"score,omitempty"`
	PublishedAt string   `json:"published_at,omitempty"`
	Author      string   `json:"author,omitempty"`
	Image       string   `json:"image,omitempty"`
	Favicon     string   `json:"favicon,omitempty"`
}

type WebFetchItem struct {
	Title       string   `json:"title,omitempty"`
	URL         string   `json:"url"`
	Content     string   `json:"content"`
	PublishedAt string   `json:"published_at,omitempty"`
	Author      string   `json:"author,omitempty"`
	Images      []string `json:"images,omitempty"`
	Favicon     string   `json:"favicon,omitempty"`
}

type WebFetchFailure struct {
	URL   string `json:"url"`
	Error string `json:"error"`
}

type WebToolUsage struct {
	Results int `json:"results"`
	Credits int `json:"credits,omitempty"`
}

// WebSearchResult and WebFetchResult carry normalized provider data plus the
// immutable pricing snapshots selected for the successful route attempt.
type WebSearchResult struct {
	Answer               string          `json:"answer,omitempty"`
	Results              []WebSearchItem `json:"results"`
	Usage                WebToolUsage    `json:"usage"`
	ProviderCostMicroUSD *int64          `json:"-"`
	Pricing              *resolvedPricing
	SellingPricing       *resolvedPricing
	UpstreamModel        string
}

type WebFetchResult struct {
	Results              []WebFetchItem    `json:"results"`
	FailedResults        []WebFetchFailure `json:"failed_results,omitempty"`
	Usage                WebToolUsage      `json:"usage"`
	ProviderCostMicroUSD *int64            `json:"-"`
	Pricing              *resolvedPricing
	SellingPricing       *resolvedPricing
	UpstreamModel        string
}

type WebSearchProvider interface {
	Search(context.Context, *model.Provider, *WebSearchRequest) (*WebSearchResult, error)
}

type WebFetchProvider interface {
	Fetch(context.Context, *model.Provider, *WebFetchRequest) (*WebFetchResult, error)
}

// WebSearch serves the native endpoint used by grouter_web_search. The model
// defaults to the conventional web-search route so MCP callers normally only
// need to provide a query.
func WebSearch(c *gin.Context) {
	start := time.Now()
	var req WebSearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		webToolError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		req.Model = DefaultSearchModel
	}
	req.Query = strings.TrimSpace(req.Query)
	if req.MaxResults == nil {
		value := 5
		req.MaxResults = &value
	}
	if err := validateWebSearchRequest(&req); err != nil {
		webToolError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}

	route, err := resolveServiceModelRoute(req.Model, model.ServiceTypeWeb, model.ModelTypeSearch)
	if err != nil || routeType(route) != model.ModelTypeSearch || len(route.Members) == 0 {
		webToolError(c, http.StatusNotFound, fmt.Errorf("no available search provider for model: %s", req.Model), "invalid_request_error")
		return
	}
	if err := preflightWebSearch(&req, route); err != nil {
		webToolError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}

	requestID := ensureRequestID(c)
	result, provider, atomic, err := searchThroughRoute(c.Request.Context(), &req, route)
	if err != nil {
		logWebToolFailure(model.ModelTypeSearch, req.Model, err.Error(), c, start)
		webToolError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	logWebToolCall(model.ModelTypeSearch, req.Model, req.Query, nil, result.Usage, result.ProviderCostMicroUSD,
		result.Pricing, result.SellingPricing, result.UpstreamModel, provider, atomic, route,
		apiKeyID, apiKeyName, appName, appURL, requestID, start)

	c.JSON(http.StatusOK, gin.H{
		"id": "search_" + strings.TrimPrefix(requestID, "req_"), "object": "web_search",
		"model": req.Model, "query": req.Query, "answer": result.Answer,
		"results": result.Results, "usage": result.Usage,
	})
}

// WebFetch serves the native endpoint used by grouter_web_fetch.
func WebFetch(c *gin.Context) {
	start := time.Now()
	var req WebFetchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		webToolError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		req.Model = DefaultFetchModel
	}
	if req.Format == "" {
		req.Format = "markdown"
	}
	if req.MaxCharacters == nil {
		value := 20_000
		req.MaxCharacters = &value
	}
	if err := validateWebFetchRequest(&req); err != nil {
		webToolError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}

	route, err := resolveServiceModelRoute(req.Model, model.ServiceTypeWeb, model.ModelTypeFetch)
	if err != nil || routeType(route) != model.ModelTypeFetch || len(route.Members) == 0 {
		webToolError(c, http.StatusNotFound, fmt.Errorf("no available fetch provider for model: %s", req.Model), "invalid_request_error")
		return
	}
	if err := preflightWebFetch(&req, route); err != nil {
		webToolError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}

	requestID := ensureRequestID(c)
	result, provider, atomic, err := fetchThroughRoute(c.Request.Context(), &req, route)
	if err != nil {
		logWebToolFailure(model.ModelTypeFetch, req.Model, err.Error(), c, start)
		webToolError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	truncateFetchedContent(result.Results, req.MaxCharacters)
	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	logWebToolCall(model.ModelTypeFetch, req.Model, "", req.URLs, result.Usage, result.ProviderCostMicroUSD,
		result.Pricing, result.SellingPricing, result.UpstreamModel, provider, atomic, route,
		apiKeyID, apiKeyName, appName, appURL, requestID, start)

	c.JSON(http.StatusOK, gin.H{
		"id": "fetch_" + strings.TrimPrefix(requestID, "req_"), "object": "web_fetch",
		"model": req.Model, "results": result.Results,
		"failed_results": result.FailedResults, "usage": result.Usage,
	})
}

func validateWebSearchRequest(req *WebSearchRequest) error {
	if req.Query == "" {
		return fmt.Errorf("query is required")
	}
	if len(req.Query) > 4000 {
		return fmt.Errorf("query must not exceed 4000 characters")
	}
	if req.MaxResults != nil && (*req.MaxResults < 1 || *req.MaxResults > 100) {
		return fmt.Errorf("max_results must be between 1 and 100")
	}
	if len(req.IncludeDomains) > 100 || len(req.ExcludeDomains) > 100 {
		return fmt.Errorf("include_domains and exclude_domains accept at most 100 entries")
	}
	return nil
}

func validateWebFetchRequest(req *WebFetchRequest) error {
	if len(req.URLs) == 0 {
		return fmt.Errorf("urls is required")
	}
	if len(req.URLs) > 20 {
		return fmt.Errorf("urls accepts at most 20 entries")
	}
	for i, raw := range req.URLs {
		parsed, err := url.ParseRequestURI(strings.TrimSpace(raw))
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("urls[%d] must be an http or https URL", i)
		}
		req.URLs[i] = parsed.String()
	}
	if req.Format != "" && req.Format != "markdown" && req.Format != "text" {
		return fmt.Errorf("format must be markdown or text")
	}
	if req.MaxCharacters != nil && (*req.MaxCharacters < 1 || *req.MaxCharacters > 1_000_000) {
		return fmt.Errorf("max_characters must be between 1 and 1000000")
	}
	return nil
}

func searchThroughRoute(ctx context.Context, req *WebSearchRequest, route *model.ModelRoute) (*WebSearchResult, *model.Provider, *model.ProviderModel, error) {
	groups, memberByProvider := buildRouting(route.Members)
	routeErr := &RouteError{}
	for _, group := range groups {
		for _, p := range weightedShuffle(group) {
			atomic := memberByProvider[p.ID].ProviderModel
			relayReq, variant, err := prepareWebSearch(req, &atomic)
			if err != nil {
				routeErr.Attempts = append(routeErr.Attempts, webAttemptError(p.Name, "request_variant_error", err))
				continue
			}
			selling, err := resolveRoutePricing(route, webSearchPricingContext(relayReq))
			if err != nil {
				routeErr.Attempts = append(routeErr.Attempts, webAttemptError(p.Name, "selling_price_error", err))
				continue
			}
			adapter, ok := GetProvider(&p).(WebSearchProvider)
			if !ok {
				routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "unsupported_provider", Message: "provider does not support web search"})
				continue
			}
			log.Printf("relay: search model=%s -> %s provider=%d(%s) priority=%d", req.Model, variant.UpstreamModel, p.ID, p.Name, p.Priority)
			result, err := adapter.Search(ctx, &p, relayReq)
			if err != nil {
				routeErr.Attempts = append(routeErr.Attempts, webAttemptError(p.Name, "upstream_error", err))
				log.Printf("relay: search provider=%d(%s) failed: %v, trying next", p.ID, p.Name, err)
				continue
			}
			result.Pricing, result.SellingPricing, result.UpstreamModel = variant.Pricing, selling, variant.UpstreamModel
			result.Usage.Results = len(result.Results)
			return result, &p, &atomic, nil
		}
	}
	return nil, nil, nil, routeErr
}

func fetchThroughRoute(ctx context.Context, req *WebFetchRequest, route *model.ModelRoute) (*WebFetchResult, *model.Provider, *model.ProviderModel, error) {
	groups, memberByProvider := buildRouting(route.Members)
	routeErr := &RouteError{}
	for _, group := range groups {
		for _, p := range weightedShuffle(group) {
			atomic := memberByProvider[p.ID].ProviderModel
			relayReq, variant, err := prepareWebFetch(req, &atomic)
			if err != nil {
				routeErr.Attempts = append(routeErr.Attempts, webAttemptError(p.Name, "request_variant_error", err))
				continue
			}
			selling, err := resolveRoutePricing(route, webFetchPricingContext(relayReq))
			if err != nil {
				routeErr.Attempts = append(routeErr.Attempts, webAttemptError(p.Name, "selling_price_error", err))
				continue
			}
			adapter, ok := GetProvider(&p).(WebFetchProvider)
			if !ok {
				routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "unsupported_provider", Message: "provider does not support web fetch"})
				continue
			}
			log.Printf("relay: fetch model=%s -> %s provider=%d(%s) priority=%d", req.Model, variant.UpstreamModel, p.ID, p.Name, p.Priority)
			result, err := adapter.Fetch(ctx, &p, relayReq)
			if err != nil {
				routeErr.Attempts = append(routeErr.Attempts, webAttemptError(p.Name, "upstream_error", err))
				log.Printf("relay: fetch provider=%d(%s) failed: %v, trying next", p.ID, p.Name, err)
				continue
			}
			result.Pricing, result.SellingPricing, result.UpstreamModel = variant.Pricing, selling, variant.UpstreamModel
			result.Usage.Results = len(result.Results)
			return result, &p, &atomic, nil
		}
	}
	return nil, nil, nil, routeErr
}

func prepareWebSearch(req *WebSearchRequest, atomic *model.ProviderModel) (*WebSearchRequest, *resolvedModelRule, error) {
	base := parseExtraParams(atomic.ExtraParams)
	probe := *req
	probe.ExtraParams = mergeRequestParams(base, req.Params)
	probe.Params = nil
	variant, err := resolveModelRule(atomic, webSearchPricingContext(&probe), atomic.UpstreamModel, base)
	if err != nil {
		return nil, nil, err
	}
	relayReq := *req
	relayReq.Model = variant.UpstreamModel
	relayReq.ExtraParams = mergeRequestParams(variant.ConfiguredParams, req.Params)
	relayReq.Params = nil
	return &relayReq, variant, nil
}

func prepareWebFetch(req *WebFetchRequest, atomic *model.ProviderModel) (*WebFetchRequest, *resolvedModelRule, error) {
	base := parseExtraParams(atomic.ExtraParams)
	probe := *req
	probe.ExtraParams = mergeRequestParams(base, req.Params)
	probe.Params = nil
	variant, err := resolveModelRule(atomic, webFetchPricingContext(&probe), atomic.UpstreamModel, base)
	if err != nil {
		return nil, nil, err
	}
	relayReq := *req
	relayReq.Model = variant.UpstreamModel
	relayReq.ExtraParams = mergeRequestParams(variant.ConfiguredParams, req.Params)
	relayReq.Params = nil
	return &relayReq, variant, nil
}

func preflightWebSearch(req *WebSearchRequest, route *model.ModelRoute) error {
	var last error
	for i := range route.Members {
		relayReq, _, err := prepareWebSearch(req, &route.Members[i].ProviderModel)
		if err == nil {
			_, err = resolveRoutePricing(route, webSearchPricingContext(relayReq))
		}
		if err == nil {
			return nil
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("no route member can price this search request")
	}
	return last
}

func preflightWebFetch(req *WebFetchRequest, route *model.ModelRoute) error {
	var last error
	for i := range route.Members {
		relayReq, _, err := prepareWebFetch(req, &route.Members[i].ProviderModel)
		if err == nil {
			_, err = resolveRoutePricing(route, webFetchPricingContext(relayReq))
		}
		if err == nil {
			return nil
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("no route member can price this fetch request")
	}
	return last
}

func webSearchPricingContext(req *WebSearchRequest) map[string]any {
	params := make(map[string]any, len(req.ExtraParams)+14)
	if req.MaxResults != nil {
		params["max_results"] = float64(*req.MaxResults)
	}
	if req.Mode != "" {
		params["mode"] = req.Mode
	}
	if req.Topic != "" {
		params["topic"] = req.Topic
	}
	if req.TimeRange != "" {
		params["time_range"] = req.TimeRange
	}
	if req.StartDate != "" {
		params["start_date"] = req.StartDate
	}
	if req.EndDate != "" {
		params["end_date"] = req.EndDate
	}
	if len(req.IncludeDomains) > 0 {
		params["include_domains"] = append([]string(nil), req.IncludeDomains...)
	}
	if len(req.ExcludeDomains) > 0 {
		params["exclude_domains"] = append([]string(nil), req.ExcludeDomains...)
	}
	if req.Language != "" {
		params["language"] = req.Language
	}
	if req.Country != "" {
		params["country"] = req.Country
	}
	if req.SafeSearch != nil {
		params["safe_search"] = *req.SafeSearch
	}
	if req.IncludeContent != nil {
		params["include_content"] = *req.IncludeContent
	}
	applyParamDefaults(params, req.ExtraParams)
	params["params"] = copyRequestParams(req.ExtraParams)
	params["query"] = req.Query
	return params
}

func webFetchPricingContext(req *WebFetchRequest) map[string]any {
	params := make(map[string]any, len(req.ExtraParams)+6)
	if req.Format != "" {
		params["format"] = req.Format
	}
	if req.Mode != "" {
		params["mode"] = req.Mode
	}
	if req.MaxCharacters != nil {
		params["max_characters"] = float64(*req.MaxCharacters)
	}
	applyParamDefaults(params, req.ExtraParams)
	params["params"] = copyRequestParams(req.ExtraParams)
	params["urls"] = append([]string(nil), req.URLs...)
	params["url_count"] = float64(len(req.URLs))
	return params
}

func webAttemptError(provider, fallbackType string, err error) *UpstreamError {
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

func truncateFetchedContent(items []WebFetchItem, limit *int) {
	if limit == nil || *limit <= 0 {
		return
	}
	for i := range items {
		runes := []rune(items[i].Content)
		if len(runes) > *limit {
			items[i].Content = string(runes[:*limit])
		}
	}
}

func logWebToolCall(callType, publicModel, query string, urls []string, upstreamUsage WebToolUsage, providerCost *int64,
	pricing, selling *resolvedPricing, upstreamModel string, p *model.Provider, atomic *model.ProviderModel, route *model.ModelRoute,
	apiKeyID, apiKeyName any, appName, appURL, requestID string, start time.Time) {
	usage := model.PricingUsage{Requests: 1, Outputs: upstreamUsage.Results, ProviderCredits: upstreamUsage.Credits}
	if query != "" {
		usage.InputCharacters += pricingCharacters(query)
	}
	for _, item := range urls {
		usage.InputCharacters += pricingCharacters(item)
	}
	entry := &model.CallLog{
		Model: publicModel, RouteName: realRouteName(route), UpstreamModel: upstreamModel,
		ProviderID: p.ID, ProviderName: p.Name, ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
		AppName: appName, AppURL: appURL, RequestID: requestID, CallType: callType,
		DurationMs: time.Since(start).Milliseconds(), Status: "success", MarkupBPS: int(routeMarkupBPS(route)),
	}
	if entry.UpstreamModel == "" && atomic != nil {
		entry.UpstreamModel = atomic.UpstreamModel
	}
	if pricing != nil {
		pricing.apply(entry, usage, callType)
	}
	// Exa reports the request's exact dollar cost. Prefer that authoritative
	// amount to a configured estimate while retaining the matched rule audit.
	if providerCost != nil {
		entry.CostMicroUSD = *providerCost
	}
	if selling != nil {
		selling.applySelling(entry, usage)
	} else {
		entry.ChargedMicroUSD = markupAmountMicroUSD(entry.CostMicroUSD, route)
	}
	go model.CreateCallLog(entry)
}

func logWebToolFailure(callType, publicModel, message string, c *gin.Context, start time.Time) {
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	appName, appURL := appInfo(c)
	go model.CreateCallLog(&model.CallLog{
		Model: publicModel, CallType: callType, AppName: appName, AppURL: appURL,
		DurationMs: time.Since(start).Milliseconds(), Status: "error", ErrorMessage: message,
		ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
	})
}

func webToolError(c *gin.Context, status int, err error, fallbackType string) {
	c.JSON(status, gin.H{"error": errorPayload(err, fallbackType)})
}
