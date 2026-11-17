package relay

import (
	"bytes"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/capability"
	"github.com/grouter/grouter/model"
)

func ChatCompletions(c *gin.Context) {
	start := time.Now()

	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	requestID := ensureRequestID(c)

	var req ChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": map[string]string{
				"message": "invalid request: " + err.Error(),
				"type":    "invalid_request_error",
			},
		})
		return
	}

	if req.Model == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": map[string]string{
				"message": "model is required",
				"type":    "invalid_request_error",
			},
		})
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}

	// Resolve the public model to its route; members carry priority/weight,
	// the route carries selling prices, atomic models carry cost prices.
	route, err := resolveRoute(c, req.Model)
	if err != nil || routeType(route) != model.ModelTypeChat || len(route.Members) == 0 {
		c.JSON(http.StatusNotFound, gin.H{
			"error": map[string]string{
				"message": "no available provider for model: " + req.Model,
				"type":    "invalid_request_error",
			},
		})
		return
	}
	if err := preflightChatRequest(&req, route); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": map[string]string{
			"message": err.Error(),
			"type":    "invalid_request_error",
		}})
		return
	}

	groups, memberByProvider := buildRouting(route.Members)

	// Conversation affinity: the same conversation deterministically prefers
	// the same provider so upstream prefix caches keep hitting
	fingerprint := sessionFingerprint(c.GetHeader("X-Session-Id"), toInt(apiKeyID), &req)

	var lastErr error
	plan := newRoutePlan(route)

	// Try each priority group, fallback to next on failure. Members priced
	// above the selling price are deferred to a final pass.
	for _, tier := range plan.tiers() {
		for _, group := range groups {
			// Deterministic weighted order per conversation within a priority
			ordered := stickyOrder(group, fingerprint)

			for _, p := range ordered {
				if !plan.admit(tier, p.ID, memberByProvider[p.ID].ProviderModel.ID) {
					continue
				}
				provider := GetProvider(&p)
				member := memberByProvider[p.ID]
				atomic := member.ProviderModel

				baseConfig := parseExtraParams(atomic.ExtraParams)
				probeReq := req
				probeReq.ExtraParams = mergeRequestParams(baseConfig, req.Params)
				probeReq.Params = nil
				variant, variantErr := resolveModelRule(&atomic, chatPricingContext(&probeReq), atomic.UpstreamModel, baseConfig)
				if variantErr != nil {
					lastErr = variantErr
					continue
				}
				upstreamModel := variant.UpstreamModel
				relayReq := req
				relayReq.Model = upstreamModel
				relayReq.ExtraParams = mergeRequestParams(variant.ConfiguredParams, req.Params)
				relayReq.Params = nil
				pricing := variant.Pricing
				sellingPricing, sellingErr := resolveRoutePricing(route, chatPricingContext(&relayReq))
				if sellingErr != nil {
					lastErr = sellingErr
					continue
				}
				loses := chatLoses(&relayReq, &atomic, route, pricing, sellingPricing)
				if skip, blocked := plan.deferLoss(tier, p.ID, loses); skip {
					if blocked {
						lastErr = &blockedLossError{provider: p.Name}
					}
					continue
				}

				log.Printf("relay: model=%s -> %s provider=%d(%s) api_type=%s priority=%d loss=%v",
					req.Model, upstreamModel, p.ID, p.Name, p.APIType, p.Priority, loses)

				if relayReq.Stream {
					// True streaming: chunks pass through as they arrive. Headers
					// are only committed on the first byte, so a provider that
					// fails before producing output still falls back.
					cw := &commitWriter{c: c}
					var usage *Usage
					err := withRetry(func() (err error) {
						usage, err = provider.Stream(&p, &relayReq, cw, cw.Flush)
						return err
					}, func() bool { return !cw.committed })
					recordMemberOutcome(atomic.ID, err)

					if err != nil {
						lastErr = err
						log.Printf("relay: provider=%d(%s) failed: %v (committed=%v)", p.ID, p.Name, err, cw.committed)
						if !cw.committed {
							continue
						}
						// Output already started; the stream is broken mid-flight
						go model.CreateCallLog(&model.CallLog{
							Model: req.Model, UpstreamModel: upstreamModel, CallType: model.ModelTypeChat,
							ProviderID: p.ID, ProviderModelID: atomic.ID, ProviderName: p.Name, AppName: appName, AppURL: appURL, Stream: true,
							RequestID: requestID, FirstTokenMs: cw.firstTokenMs(start),
							DurationMs: time.Since(start).Milliseconds(),
							Status:     "error", ErrorMessage: "stream interrupted: " + err.Error(),
							ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
						})
						return
					}

					cw.Flush()
					logCall(callLogParams{
						req: req, upstreamModel: upstreamModel, provider: &p,
						apiKeyID: apiKeyID, apiKeyName: apiKeyName, appName: appName, appURL: appURL,
						requestID: requestID, firstTokenMs: cw.firstTokenMs(start),
						stream: true, usage: usage, finishReason: cw.finishReason,
						start: start, atomic: &atomic, route: route, pricing: pricing, sellingPricing: sellingPricing,
						lossRouted: loses,
					})
					return
				}

				var resp *ChatResponse
				err := withRetry(func() (err error) {
					resp, err = provider.Send(&p, &relayReq)
					return err
				}, nil)
				recordMemberOutcome(atomic.ID, err)
				if err != nil {
					lastErr = err
					log.Printf("relay: provider=%d(%s) failed: %v, trying next", p.ID, p.Name, err)
					continue
				}

				c.JSON(http.StatusOK, resp)

				finishReason := ""
				if len(resp.Choices) > 0 && resp.Choices[0].FinishReason != nil {
					finishReason = *resp.Choices[0].FinishReason
				}
				logCall(callLogParams{
					req: req, upstreamModel: upstreamModel, provider: &p,
					apiKeyID: apiKeyID, apiKeyName: apiKeyName, appName: appName, appURL: appURL,
					requestID: requestID,
					stream:    false, usage: resp.Usage, finishReason: finishReason,
					start: start, atomic: &atomic, route: route, pricing: pricing, sellingPricing: sellingPricing,
					lossRouted: loses,
				})
				return
			}
		}
	}

	// All providers failed
	errMsg := "all providers failed"
	if lastErr != nil {
		errMsg = "all providers failed, last error: " + lastErr.Error()
	}
	c.JSON(http.StatusBadGateway, gin.H{
		"error": map[string]string{
			"message": errMsg,
			"type":    "upstream_error",
		},
	})

	go model.CreateCallLog(&model.CallLog{
		Model:        req.Model,
		AppName:      appName,
		AppURL:       appURL,
		RequestID:    requestID,
		Stream:       req.Stream,
		DurationMs:   time.Since(start).Milliseconds(),
		Status:       "error",
		ErrorMessage: errMsg,
		ApiKeyID:     toInt(apiKeyID),
		ApiKeyName:   toString(apiKeyName),
	})
}

// appInfo reads the calling application's name and URL from the request
// headers. X-App-Name / X-App-URL are the native headers; the aliases cover
// the OpenRouter convention (X-Title / HTTP-Referer) and bare app_name /
// app_url, plus the standard Referer as the last URL fallback.
func appInfo(c *gin.Context) (name, url string) {
	for _, header := range []string{"X-App-Name", "X-Title", "app_name"} {
		if name = strings.TrimSpace(c.GetHeader(header)); name != "" {
			break
		}
	}
	if name == "" {
		name = "Unknown"
	}
	for _, header := range []string{"X-App-URL", "HTTP-Referer", "app_url", "Referer"} {
		if url = strings.TrimSpace(c.GetHeader(header)); url != "" {
			break
		}
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		url = ""
	}
	if len(url) > 512 {
		url = url[:512]
	}
	return name, url
}

// ensureRequestID returns the client's X-Request-Id or generates one, and
// echoes it on the response for tracing.
func ensureRequestID(c *gin.Context) string {
	id := strings.TrimSpace(c.GetHeader("X-Request-Id"))
	if id == "" {
		b := make([]byte, 12)
		cryptorand.Read(b)
		id = "req_" + hex.EncodeToString(b)
	} else if len(id) > 64 {
		id = id[:64]
	}
	c.Header("X-Request-Id", id)
	return id
}

// callLogParams bundles everything needed to persist a successful call's CallLog
type callLogParams struct {
	req            ChatRequest
	upstreamModel  string
	provider       *model.Provider
	apiKeyID       any
	apiKeyName     any
	appName        string
	appURL         string
	requestID      string
	stream         bool
	usage          *Usage
	finishReason   string
	start          time.Time
	firstTokenMs   int64                // time to first streamed byte; 0 for non-streaming
	atomic         *model.ProviderModel // cost prices
	route          *model.ModelRoute    // selling prices
	pricing        *resolvedPricing     // matched unified cost rule, nil for legacy flat prices
	sellingPricing *resolvedPricing     // matched route selling rule, nil for legacy route prices
	lossRouted     bool                 // served by a member priced above the selling price
}

// logCall persists a CallLog entry in the background so DB latency never
// delays the response already written to the client.
func logCall(p callLogParams) {
	elapsed := time.Since(p.start)

	entry := &model.CallLog{
		Model:         p.req.Model,
		UpstreamModel: p.upstreamModel,
		RouteName:     realRouteName(p.route),
		ProviderID:    p.provider.ID,
		ProviderName:  p.provider.Name,
		ApiKeyID:      toInt(p.apiKeyID),
		ApiKeyName:    toString(p.apiKeyName),
		AppName:       p.appName,
		AppURL:        p.appURL,
		RequestID:     p.requestID,
		Stream:        p.stream,
		FirstTokenMs:  p.firstTokenMs,
		FinishReason:  p.finishReason,
		DurationMs:    elapsed.Milliseconds(),
		Status:        "success",
		MarkupBPS:     int(routeMarkupBPS(p.route)),
		CallType:      model.ModelTypeChat,
		LossRouted:    p.lossRouted,
	}
	if p.atomic != nil {
		entry.ProviderModelID = p.atomic.ID
	}
	usage := model.PricingUsage{Requests: 1, Outputs: 1, InputCharacters: pricingCharacters(p.req.Messages)}
	if p.usage != nil {
		entry.PromptTokens = p.usage.PromptTokens
		entry.CachedTokens = p.usage.CachedPromptTokens()
		entry.CompletionTokens = p.usage.CompletionTokens
		entry.TotalTokens = p.usage.TotalTokens
		usage.InputTokens = entry.PromptTokens
		usage.CachedTokens = entry.CachedTokens
		usage.OutputTokens = entry.CompletionTokens
		// Cost comes from the atomic model's prices, charged from the route's
		// selling prices — margin is charged minus cost.
		if p.atomic != nil && p.pricing == nil {
			entry.InputPriceMicroUSDPerM = p.atomic.InputPriceMicroUSDPerM
			entry.CachedInputPriceMicroUSDPerM = p.atomic.CachedInputPriceMicroUSDPerM
			entry.OutputPriceMicroUSDPerM = p.atomic.OutputPriceMicroUSDPerM
			entry.CostMicroUSD = tokenAmountMicroUSD(entry.PromptTokens, entry.CachedTokens, entry.CompletionTokens,
				p.atomic.InputPriceMicroUSDPerM, p.atomic.CachedInputPriceMicroUSDPerM, p.atomic.OutputPriceMicroUSDPerM)
		}
	}
	if p.pricing != nil {
		p.pricing.apply(entry, usage, model.ModelTypeChat)
	}
	// A provider-reported cost (OpenRouter) is what was actually billed, so
	// it replaces the estimate from configured prices
	if p.usage != nil && p.usage.UpstreamCostUSD != nil {
		entry.CostMicroUSD = int64(math.Round(*p.usage.UpstreamCostUSD * 1_000_000))
	}
	if p.route != nil {
		if p.sellingPricing != nil {
			p.sellingPricing.applySelling(entry, usage)
		} else if chatRouteUsesModelPrices(p.route) {
			entry.ChargedMicroUSD = markupAmountMicroUSD(entry.CostMicroUSD, p.route)
		} else if p.usage != nil {
			in, cached, out := chatSellingPrices(p.route, p.atomic)
			entry.ChargedMicroUSD = tokenAmountMicroUSD(entry.PromptTokens, entry.CachedTokens, entry.CompletionTokens, in, cached, out)
		}
	}
	if seconds := elapsed.Seconds(); seconds > 0 {
		entry.TokensPerSecond = float64(entry.CompletionTokens) / seconds
	}

	go model.CreateCallLog(entry)
}

// preflightChatRequest proves that at least one route member can resolve both
// its provider-cost variant and the route's caller-facing selling price before
// any provider request is sent.
func preflightChatRequest(req *ChatRequest, route *model.ModelRoute) error {
	var lastErr error
	for i := range route.Members {
		atomic := &route.Members[i].ProviderModel
		baseConfig := parseExtraParams(atomic.ExtraParams)
		probeReq := *req
		probeReq.ExtraParams = mergeRequestParams(baseConfig, req.Params)
		probeReq.Params = nil
		variant, err := resolveModelRule(atomic, chatPricingContext(&probeReq), atomic.UpstreamModel, baseConfig)
		if err != nil {
			lastErr = err
			continue
		}
		relayReq := *req
		relayReq.Model = variant.UpstreamModel
		relayReq.ExtraParams = mergeRequestParams(variant.ConfiguredParams, req.Params)
		relayReq.Params = nil
		selling, err := resolveRoutePricing(route, chatPricingContext(&relayReq))
		if err == nil && route.BlockLossRouting && chatLoses(&relayReq, atomic, route, variant.Pricing, selling) {
			err = &blockedLossError{provider: atomic.Provider.Name}
		}
		if err == nil {
			return nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no route member can price this request")
	}
	return lastErr
}

func toInt(v any) int {
	if n, ok := v.(int); ok {
		return n
	}
	return 0
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// extractStreamFinishReason scans a buffered SSE payload for the last
// non-empty "finish_reason" across all "data: {...}" chunks.
func extractStreamFinishReason(data []byte) string {
	finishReason := ""
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("data: ")) {
			continue
		}
		payload := bytes.TrimPrefix(line, []byte("data: "))
		if string(payload) == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(payload, &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].FinishReason != nil {
			finishReason = *chunk.Choices[0].FinishReason
		}
	}
	return finishReason
}

// resolveRoute maps the caller-visible model name to an enabled route. Only
// callers with direct model access (administrators) may also name an atomic
// model, which is then served alone at its configured prices.
func resolveRoute(c *gin.Context, name string) (*model.ModelRoute, error) {
	return model.ResolveEnabledRoute(name, c.GetBool("direct_model_access"))
}

// chatSellingPrices returns the per-1M prices the caller is charged. A route
// with every chat selling price at zero is treated as unconfigured and bills
// at the served atomic model's prices instead; any non-zero field makes the
// route's prices authoritative as a group (zero then means intentionally free).
func chatSellingPrices(route *model.ModelRoute, atomic *model.ProviderModel) (in, cached, out int64) {
	in, cached, out = route.InputPriceMicroUSDPerM, route.CachedInputPriceMicroUSDPerM, route.OutputPriceMicroUSDPerM
	if in == 0 && cached == 0 && out == 0 && atomic != nil {
		return atomic.InputPriceMicroUSDPerM, atomic.CachedInputPriceMicroUSDPerM, atomic.OutputPriceMicroUSDPerM
	}
	return
}

func chatRouteUsesModelPrices(route *model.ModelRoute) bool {
	return route != nil && (route.InheritPrices ||
		(route.InputPriceMicroUSDPerM == 0 && route.CachedInputPriceMicroUSDPerM == 0 && route.OutputPriceMicroUSDPerM == 0))
}

// routeMarkupBPS normalizes old rows and synthetic routes that predate the
// markup column. 10000 basis points is a 1.00x selling multiplier.
func routeMarkupBPS(route *model.ModelRoute) int64 {
	if route == nil || route.MarkupBPS <= 0 {
		return 10000
	}
	return int64(route.MarkupBPS)
}

// markupAmountMicroUSD applies a route's multiplier to an already calculated
// provider cost. Rounding happens once on the final request amount so dynamic
// credit usage stays as close as possible to the upstream bill.
func markupAmountMicroUSD(amount int64, route *model.ModelRoute) int64 {
	if amount <= 0 {
		return 0
	}
	return (amount*routeMarkupBPS(route) + 5000) / 10000
}

// imageSellingPrices is the image-route counterpart of chatSellingPrices.
func imageSellingPrices(route *model.ModelRoute, atomic *model.ProviderModel) (image, in, out int64) {
	image, in, out = route.ImagePriceMicroUSD, route.InputPriceMicroUSDPerM, route.OutputPriceMicroUSDPerM
	if image == 0 && in == 0 && out == 0 && atomic != nil {
		return atomic.ImagePriceMicroUSD, atomic.InputPriceMicroUSDPerM, atomic.OutputPriceMicroUSDPerM
	}
	return
}

func imageRouteUsesModelPrices(route *model.ModelRoute) bool {
	return route != nil && (route.InheritPrices ||
		(route.ImagePriceMicroUSD == 0 && route.InputPriceMicroUSDPerM == 0 && route.OutputPriceMicroUSDPerM == 0))
}

// videoSellingPrices is the video-route counterpart of chatSellingPrices.
func videoSellingPrices(route *model.ModelRoute, atomic *model.ProviderModel) (video, perSecond, in, out int64) {
	video, perSecond = route.VideoPriceMicroUSD, route.VideoPriceMicroUSDPerSecond
	in, out = route.InputPriceMicroUSDPerM, route.OutputPriceMicroUSDPerM
	if video == 0 && perSecond == 0 && in == 0 && out == 0 && atomic != nil {
		return atomic.VideoPriceMicroUSD, atomic.VideoPriceMicroUSDPerSecond, atomic.InputPriceMicroUSDPerM, atomic.OutputPriceMicroUSDPerM
	}
	return
}

func videoRouteUsesModelPrices(route *model.ModelRoute) bool {
	return route != nil && (route.InheritPrices ||
		(route.VideoPriceMicroUSD == 0 && route.VideoPriceMicroUSDPerSecond == 0 &&
			route.InputPriceMicroUSDPerM == 0 && route.OutputPriceMicroUSDPerM == 0))
}

// routeType normalizes a route's model type; legacy empty means chat
func routeType(r *model.ModelRoute) string {
	if r == nil {
		return ""
	}
	if r.ModelType == "" {
		return model.ModelTypeChat
	}
	return r.ModelType
}

// buildRouting turns route members into priority-ordered provider groups plus
// a provider-id lookup back to the member (for the atomic model & pricing)
func buildRouting(members []model.ModelRouteMember) ([][]model.Provider, map[int]model.ModelRouteMember) {
	providers := make([]model.Provider, 0, len(members))
	memberByProvider := make(map[int]model.ModelRouteMember, len(members))
	for _, member := range members {
		p := member.ProviderModel.Provider
		p.Priority, p.Weight = member.Priority, member.Weight
		providers = append(providers, p)
		memberByProvider[p.ID] = member
	}
	return groupByPriority(providers), memberByProvider
}

// parseExtraParams decodes an atomic model's persisted default-params JSON;
// invalid or empty input yields nil.
func parseExtraParams(raw string) map[string]any {
	if raw == "" {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || len(m) == 0 {
		return nil
	}
	return m
}

// tokenAmountMicroUSD prices a token usage against per-1M-token rates.
// Cached prompt tokens are billed at the cache-hit rate when one is
// configured (>0), otherwise at the full input rate.
func tokenAmountMicroUSD(promptTokens, cachedTokens, completionTokens int, inputPerM, cachedPerM, outputPerM int64) int64 {
	if cachedPerM <= 0 {
		cachedPerM = inputPerM
	}
	if cachedTokens > promptTokens {
		cachedTokens = promptTokens
	}
	fresh := promptTokens - cachedTokens
	return (int64(fresh)*inputPerM + int64(cachedTokens)*cachedPerM + int64(completionTokens)*outputPerM) / 1_000_000
}

// priorityGroup holds providers at the same priority level
type priorityGroup struct {
	priority  int
	providers []model.Provider
}

// groupByPriority groups providers by priority descending
func groupByPriority(providers []model.Provider) [][]model.Provider {
	m := make(map[int][]model.Provider)
	for _, p := range providers {
		m[p.Priority] = append(m[p.Priority], p)
	}

	priorities := make([]int, 0, len(m))
	for pr := range m {
		priorities = append(priorities, pr)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(priorities)))

	groups := make([][]model.Provider, len(priorities))
	for i, pr := range priorities {
		groups[i] = m[pr]
	}
	return groups
}

// weightedShuffle returns providers ordered by weighted random selection
// Higher weight = more likely to be tried first
func weightedShuffle(providers []model.Provider) []model.Provider {
	if len(providers) <= 1 {
		return providers
	}

	remaining := make([]model.Provider, len(providers))
	copy(remaining, providers)

	result := make([]model.Provider, 0, len(providers))
	for len(remaining) > 0 {
		totalWeight := 0
		for _, p := range remaining {
			w := p.Weight
			if w <= 0 {
				w = 1
			}
			totalWeight += w
		}

		r := rand.Intn(totalWeight)
		for i := range remaining {
			w := remaining[i].Weight
			if w <= 0 {
				w = 1
			}
			r -= w
			if r < 0 {
				result = append(result, remaining[i])
				remaining = append(remaining[:i], remaining[i+1:]...)
				break
			}
		}
	}
	return result
}

// commitWriter streams SSE bytes to the client as they arrive. Response
// headers are written lazily on the first byte so routing can still fall
// back to another provider while nothing has been sent. It also tracks the
// finish_reason passing through, for the call log.
type commitWriter struct {
	c            *gin.Context
	committed    bool
	firstByteAt  time.Time
	finishReason string
}

// firstTokenMs returns the time from start to the first streamed byte.
func (w *commitWriter) firstTokenMs(start time.Time) int64 {
	if w.firstByteAt.IsZero() {
		return 0
	}
	return w.firstByteAt.Sub(start).Milliseconds()
}

func (w *commitWriter) Write(p []byte) (int, error) {
	if !w.committed {
		w.committed = true
		w.firstByteAt = time.Now()
		w.c.Header("Content-Type", "text/event-stream")
		w.c.Header("Cache-Control", "no-cache")
		w.c.Header("Connection", "keep-alive")
		w.c.Writer.WriteHeader(http.StatusOK)
	}
	if fr := extractStreamFinishReason(p); fr != "" {
		w.finishReason = fr
	}
	return w.c.Writer.Write(p)
}

func (w *commitWriter) Flush() {
	if w.committed {
		w.c.Writer.Flush()
	}
}

// ListModels returns available models in OpenAI format
func ListModels(c *gin.Context) {
	routes, err := model.GetAllModelRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	models := []gin.H{}
	seen := map[string]bool{}
	add := func(name, displayName, modelType string, specs modelSpecs) {
		if modelType != "" && !model.IsGenerationModelType(modelType) {
			return
		}
		if name == "" || seen[name] || !modelAllowed(c, name) {
			return
		}
		if modelType == "" {
			modelType = model.ModelTypeChat
		}
		seen[name] = true
		entry := gin.H{
			"id":           name,
			"object":       "model",
			"owned_by":     "grouter",
			"model_type":   modelType,
			"capabilities": capability.IDsForModelType(modelType),
		}
		if displayName != "" {
			entry["display_name"] = displayName
		}
		if specs.ContextLength > 0 {
			entry["context_length"] = specs.ContextLength
		}
		if specs.MaxOutputTokens > 0 {
			entry["max_output_tokens"] = specs.MaxOutputTokens
		}
		if len(specs.InputModalities) > 0 {
			entry["input_modalities"] = specs.InputModalities
		}
		models = append(models, entry)
	}

	for _, r := range routes {
		if r.Status != 1 || !model.IsGenerationModelType(r.ModelType) {
			continue
		}
		if routeHasUsableMember(&r) {
			add(r.PublicModel, r.DisplayName, r.ModelType, routeSpecs(&r))
		} else {
			// An enabled route shadows same-named models even when it has no
			// usable member, so don't list the name at all
			seen[r.PublicModel] = true
		}
	}

	// Atomic models are listed only for callers who may call them directly
	if !c.GetBool("direct_model_access") {
		c.JSON(http.StatusOK, gin.H{"object": "list", "data": models})
		return
	}
	providerModels, err := model.GetAllProviderModels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, m := range providerModels {
		if m.Status == 1 && m.Provider.Status == 1 {
			add(m.QualifiedName(), m.DisplayName, m.ModelType, providerModelSpecs(&m))
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   models,
	})
}

// modelSpecs are the caller-visible limits listed with a model; zero and
// empty mean unknown.
type modelSpecs struct {
	ContextLength   int64
	MaxOutputTokens int64
	InputModalities []string
}

func providerModelSpecs(m *model.ProviderModel) modelSpecs {
	return modelSpecs{ContextLength: m.ContextLength, MaxOutputTokens: m.MaxOutputTokens, InputModalities: m.InputModalityList()}
}

// routeSpecs advertises what every usable member can serve, since any of
// them may take a request: the smallest declared limits and the modalities
// common to all members that declare them.
func routeSpecs(r *model.ModelRoute) modelSpecs {
	var specs modelSpecs
	declared := false
	for _, member := range r.Members {
		pm := &member.ProviderModel
		if member.Status != 1 || pm.Status != 1 || pm.Provider.Status != 1 {
			continue
		}
		if pm.ContextLength > 0 && (specs.ContextLength == 0 || pm.ContextLength < specs.ContextLength) {
			specs.ContextLength = pm.ContextLength
		}
		if pm.MaxOutputTokens > 0 && (specs.MaxOutputTokens == 0 || pm.MaxOutputTokens < specs.MaxOutputTokens) {
			specs.MaxOutputTokens = pm.MaxOutputTokens
		}
		modalities := pm.InputModalityList()
		if modalities == nil {
			continue
		}
		if !declared {
			specs.InputModalities, declared = modalities, true
			continue
		}
		specs.InputModalities = slices.DeleteFunc(specs.InputModalities, func(item string) bool { return !slices.Contains(modalities, item) })
	}
	return specs
}

func routeHasUsableMember(r *model.ModelRoute) bool {
	for _, member := range r.Members {
		if member.Status == 1 && member.ProviderModel.Status == 1 && member.ProviderModel.Provider.Status == 1 {
			return true
		}
	}
	return false
}

// realRouteName returns the public route name used for the call.
func realRouteName(r *model.ModelRoute) string {
	if r == nil {
		return ""
	}
	return r.PublicModel
}
