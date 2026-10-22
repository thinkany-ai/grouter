package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// ImageProvider is implemented by adapters that support image generation.
// Adapters without it (e.g. Anthropic) are skipped during routing.
type ImageProvider interface {
	GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error)
}

// ImageTaskSubmitter is implemented by task-based image adapters (fal, kie,
// apimart) that can prove a key/model works by submitting a job without
// waiting for the result. Connectivity tests prefer it: they pass as soon as
// the upstream accepts the task.
type ImageTaskSubmitter interface {
	SubmitImageTask(provider *model.Provider, req *ImageRequest) error
}

func (p *OpenAIProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+provider.Key) }
	if len(req.ImageList) > 0 {
		// Same model serves edits on OpenAI's dedicated endpoint unless an
		// explicit edit model id is configured.
		url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/images/edits")
		return doImageEditRequest(req, url, auth)
	}
	url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/images/generations")
	return doImageRequest(req, url, auth)
}

func (p *AzureProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	auth := func(r *http.Request) { r.Header.Set("api-key", provider.Key) }
	if len(req.ImageList) > 0 {
		url := fmt.Sprintf("%s/openai/deployments/%s/images/edits?api-version=%s",
			provider.DefaultBaseURL(), editModelOrDefault(req), azureAPIVersion)
		return doImageEditRequest(req, url, auth)
	}
	url := fmt.Sprintf("%s/openai/deployments/%s/images/generations?api-version=%s",
		provider.DefaultBaseURL(), req.Model, azureAPIVersion)
	return doImageRequest(req, url, auth)
}

// Gemini exposes Imagen through its OpenAI compatibility endpoint
func (p *GeminiProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	if len(req.ImageList) > 0 {
		return nil, fmt.Errorf("provider does not support image editing")
	}
	url := fmt.Sprintf("%s/v1beta/openai/images/generations", provider.DefaultBaseURL())
	return doImageRequest(req, url, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+provider.Key)
	})
}

// editModelOrDefault picks the model id used for an edit request: the
// configured edit model when present, otherwise the regular upstream model.
func editModelOrDefault(req *ImageRequest) string {
	if req.EditModel != "" {
		return req.EditModel
	}
	return req.Model
}

// doImageRequest posts an OpenAI-format image request and returns the raw
// response body plus the usage/count fields parsed out for billing.
func doImageRequest(req *ImageRequest, url string, setAuth func(*http.Request)) (*ImageResult, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	body = mergeExtraParams(body, req.ExtraParams)

	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	setAuth(httpReq)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newUpstreamError(resp.StatusCode, raw)
	}

	var meta struct {
		Data  []json.RawMessage `json:"data"`
		Usage *ImageUsage       `json:"usage"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("invalid upstream response: %w", err)
	}

	return &ImageResult{Raw: raw, ImageCount: len(meta.Data), Usage: meta.Usage}, nil
}

// ImagesGenerations handles POST /v1/images/generations (OpenAI-compatible)
func ImagesGenerations(c *gin.Context) {
	start := time.Now()

	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	requestID := ensureRequestID(c)

	var req ImageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		mediaError(c, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Model == "" || req.Prompt == "" {
		mediaError(c, http.StatusBadRequest, "model and prompt are required")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}
	if req.Stream != nil && *req.Stream {
		mediaError(c, http.StatusBadRequest, "stream is not supported yet for image generation")
		return
	}
	images, err := normalizeImageInputs(req.Image)
	if err != nil {
		mediaError(c, http.StatusBadRequest, err.Error())
		return
	}
	req.ImageList = images

	route, err := resolveRoute(c, req.Model)
	if err != nil || routeType(route) != model.ModelTypeImage || len(route.Members) == 0 {
		mediaError(c, http.StatusNotFound, "no available image provider for model: "+req.Model)
		return
	}
	if err := preflightImageRequest(&req, route); err != nil {
		mediaErrorFrom(c, http.StatusBadRequest, err)
		return
	}

	if req.Async {
		taskID, err := model.NewGenerationTaskID("imggen")
		if err != nil {
			mediaError(c, http.StatusInternalServerError, "failed to create task id")
			return
		}
		reqJSON, _ := json.Marshal(req)
		task := &model.GenerationTask{
			ID:          taskID,
			CallType:    model.ModelTypeImage,
			Model:       req.Model,
			Status:      model.TaskStatusQueued,
			RequestJSON: string(reqJSON),
			ApiKeyID:    toInt(apiKeyID),
			UserID:      c.GetInt("user_id"),
			ApiKeyName:  toString(apiKeyName),
			AppName:     appName,
			RequestID:   requestID,
		}
		if err := model.CreateGenerationTask(task); err != nil {
			mediaError(c, http.StatusInternalServerError, "failed to create task: "+err.Error())
			return
		}
		go runImageTask(task, req, route, apiKeyID, apiKeyName, appName, appURL, requestID)
		c.JSON(http.StatusAccepted, taskEnvelope(task))
		return
	}

	result, p, atomic, err := generateThroughRoute(&req, route)
	if err != nil {
		mediaErrorFrom(c, http.StatusBadGateway, err)
		logImageFailure(req, err.Error(), apiKeyID, apiKeyName, appName, appURL, start)
		return
	}

	c.Data(http.StatusOK, "application/json", maybeRehostImages(result.Raw, requestID))
	logImageCall(req, p, atomic, route, result, apiKeyID, apiKeyName, appName, appURL, requestID, start)
}

// generateThroughRoute runs the priority/weight failover loop shared by the
// sync and async paths and returns the first successful result together with
// the provider and atomic model that served it.
func generateThroughRoute(req *ImageRequest, route *model.ModelRoute) (*ImageResult, *model.Provider, *model.ProviderModel, error) {
	groups, memberByProvider := buildRouting(route.Members)

	routeErr := &RouteError{}
	plan := newRoutePlan(route)
	for _, tier := range plan.tiers() {
		for _, group := range groups {
			for _, p := range weightedShuffle(group) {
				if !plan.admit(tier, p.ID, memberByProvider[p.ID].ProviderModel.ID) {
					continue
				}
				adapter, ok := GetProvider(&p).(ImageProvider)
				if !ok {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{
						Provider: p.Name,
						Type:     "unsupported_provider",
						Message:  fmt.Sprintf("provider %s does not support image generation", p.Name),
					})
					continue
				}
				atomic := memberByProvider[p.ID].ProviderModel
				relayReq, variant, prepareErr := prepareImageRequest(req, &atomic)
				if prepareErr != nil {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "request_variant_error", Message: prepareErr.Error()})
					continue
				}
				sellingPricing, pricingErr := resolveRoutePricing(route, imagePricingContext(relayReq))
				if pricingErr != nil {
					routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "selling_price_error", Message: pricingErr.Error()})
					continue
				}
				loses := imageLoses(relayReq, &atomic, route, variant.Pricing, sellingPricing)
				if skip, blocked := plan.deferLoss(tier, p.ID, loses); skip {
					if blocked {
						routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: p.Name, Type: "loss_blocked", Message: (&blockedLossError{provider: p.Name}).Error()})
					}
					continue
				}

				log.Printf("relay: image model=%s -> %s provider=%d(%s) priority=%d",
					req.Model, variant.UpstreamModel, p.ID, p.Name, p.Priority)

				// Media calls are never retried on the same member: an upstream that
				// already accepted the job would generate (and bill) it twice.
				result, err := adapter.GenerateImage(&p, relayReq)
				recordMemberOutcome(atomic.ID, err)
				if err != nil {
					attempt, ok := err.(*UpstreamError)
					if !ok {
						attempt = &UpstreamError{Type: "upstream_error", Message: err.Error()}
					}
					attempt.Provider = p.Name
					routeErr.Attempts = append(routeErr.Attempts, attempt)
					log.Printf("relay: image provider=%d(%s) failed: %v, trying next", p.ID, p.Name, err)
					continue
				}
				result.Pricing = variant.Pricing
				result.SellingPricing = sellingPricing
				result.UpstreamModel = variant.UpstreamModel
				result.LossRouted = loses
				return result, &p, &atomic, nil
			}
		}
	}

	return nil, nil, nil, routeErr
}

func preflightImageRequest(req *ImageRequest, route *model.ModelRoute) error {
	routeErr := &RouteError{}
	for i := range route.Members {
		atomic := &route.Members[i].ProviderModel
		relayReq, variant, err := prepareImageRequest(req, atomic)
		if err == nil {
			var selling *resolvedPricing
			selling, err = resolveRoutePricing(route, imagePricingContext(relayReq))
			if err == nil && route.BlockLossRouting && imageLoses(relayReq, atomic, route, variant.Pricing, selling) {
				err = &blockedLossError{provider: atomic.Provider.Name}
			}
		}
		if err == nil {
			return nil
		} else {
			routeErr.Attempts = append(routeErr.Attempts, &UpstreamError{Provider: atomic.Provider.Name, Type: "pricing_error", Message: err.Error()})
		}
	}
	return routeErr
}

func prepareImageRequest(req *ImageRequest, atomic *model.ProviderModel) (*ImageRequest, *resolvedModelRule, error) {
	baseConfig := parseExtraParams(atomic.ExtraParams)
	probeReq := *req
	probeReq.AdapterParams, probeReq.ExtraParams = splitAdapterParams(baseConfig)
	probeReq.ExtraParams = mergeRequestParams(probeReq.ExtraParams, req.Params)
	probeReq.Params = nil
	variant, err := resolveModelRule(atomic, imagePricingContext(&probeReq), atomic.UpstreamModel, baseConfig)
	if err != nil {
		return nil, nil, err
	}

	relayReq := *req
	relayReq.Model = variant.UpstreamModel
	relayReq.EditModel = atomic.EditUpstreamModel
	if variant.ExplicitEndpoint {
		relayReq.EditModel = variant.UpstreamModel
	}
	relayReq.AdapterParams, relayReq.ExtraParams = splitAdapterParams(variant.ConfiguredParams)
	relayReq.ExtraParams = mergeRequestParams(relayReq.ExtraParams, req.Params)
	relayReq.Params = nil
	relayReq.Async = false
	relayReq.Image = nil // normalized into ImageList; never forwarded as-is
	return &relayReq, variant, nil
}

// runImageTask executes an async image generation in the background: it
// drives the same failover loop as the sync path, then rehosts, bills and
// stores the final response on the task.
func runImageTask(task *model.GenerationTask, req ImageRequest, route *model.ModelRoute, apiKeyID, apiKeyName any, appName, appURL, requestID string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("relay: image task %s panicked: %v", task.ID, r)
			_ = model.FailGenerationTask(task.ID, "internal error while running task")
		}
	}()

	start := time.Now()
	if err := model.MarkGenerationTaskInProgress(task.ID); err != nil {
		log.Printf("relay: image task %s: failed to mark in progress: %v", task.ID, err)
	}

	result, p, atomic, err := generateThroughRoute(&req, route)
	if err != nil {
		if failErr := model.FailGenerationTask(task.ID, encodeTaskError(err)); failErr != nil {
			log.Printf("relay: image task %s: failed to store failure: %v", task.ID, failErr)
		}
		logImageFailure(req, err.Error(), apiKeyID, apiKeyName, appName, appURL, start)
		return
	}

	finalBody := maybeRehostImages(result.Raw, requestID)
	if err := model.CompleteGenerationTask(task.ID, string(finalBody)); err != nil {
		log.Printf("relay: image task %s: failed to store result: %v", task.ID, err)
	}
	logImageCall(req, p, atomic, route, result, apiKeyID, apiKeyName, appName, appURL, requestID, start)
}

// GetImageGeneration handles GET /v1/images/generations/:id, the polling
// endpoint for async image tasks. Tasks are only visible to the user that
// owns the API key which created them.
func GetImageGeneration(c *gin.Context) {
	task, err := model.GetGenerationTask(c.Param("id"))
	if err != nil || task.UserID != c.GetInt("user_id") {
		mediaError(c, http.StatusNotFound, "no task found with id: "+c.Param("id"))
		return
	}
	c.JSON(http.StatusOK, taskEnvelope(task))
}

// taskEnvelope renders a task in an OpenAI-style async object shape
// (mirroring the videos API): id/object/status plus, when finished, either
// the standard Images API response under "result" or an "error" object.
func taskEnvelope(task *model.GenerationTask) gin.H {
	envelope := gin.H{
		"id":         task.ID,
		"object":     "image.generation",
		"model":      task.Model,
		"status":     task.Status,
		"created_at": task.CreatedAt.Unix(),
	}
	if task.CompletedAt != nil {
		envelope["completed_at"] = task.CompletedAt.Unix()
	}
	if task.Status == model.TaskStatusCompleted && task.ResultJSON != "" {
		envelope["result"] = json.RawMessage(task.ResultJSON)
	}
	if task.Status == model.TaskStatusFailed {
		envelope["error"] = decodeTaskError(task.ErrorMessage)
	}
	return envelope
}

func logImageFailure(req ImageRequest, errMsg string, apiKeyID, apiKeyName any, appName, appURL string, start time.Time) {
	go model.CreateCallLog(&model.CallLog{
		Model:        req.Model,
		CallType:     model.ModelTypeImage,
		AppName:      appName,
		AppURL:       appURL,
		Async:        req.Async,
		DurationMs:   time.Since(start).Milliseconds(),
		Status:       "error",
		ErrorMessage: errMsg,
		ApiKeyID:     toInt(apiKeyID),
		ApiKeyName:   toString(apiKeyName),
	})
}

// mediaErrorFrom relays a failure with the upstream's own status code, error
// type and provider when they're known. Shared with the videos endpoint.
func mediaErrorFrom(c *gin.Context, status int, err error) {
	c.JSON(status, gin.H{"error": errorPayload(err, "upstream_error")})
}

// Task failures are stored as the JSON error object so polling returns the
// same shape the synchronous endpoint would have. Older rows hold a bare
// message, which decodeTaskError still renders.
func encodeTaskError(err error) string {
	payload, marshalErr := json.Marshal(errorPayload(err, "upstream_error"))
	if marshalErr != nil {
		return err.Error()
	}
	return string(payload)
}

func decodeTaskError(stored string) map[string]any {
	var payload map[string]any
	if json.Unmarshal([]byte(stored), &payload) == nil && payload["message"] != nil {
		return payload
	}
	return map[string]any{"message": stored, "type": "upstream_error"}
}

// mediaError renders a gateway-side (non-upstream) failure. Shared by the
// images and videos endpoints.
func mediaError(c *gin.Context, status int, msg string) {
	errType := "invalid_request_error"
	if status >= http.StatusInternalServerError {
		errType = "upstream_error"
	}
	c.JSON(status, gin.H{
		"error": map[string]string{"message": msg, "type": errType},
	})
}

// logImageCall persists a CallLog for a successful image generation.
// Cost = images × the atomic model's per-image price (plus token cost when
// the upstream reports usage); charged uses the route's selling prices.
func logImageCall(req ImageRequest, p *model.Provider, atomic *model.ProviderModel, route *model.ModelRoute, result *ImageResult, apiKeyID, apiKeyName any, appName, appURL, requestID string, start time.Time) {
	entry := &model.CallLog{
		Model:              req.Model,
		UpstreamModel:      result.UpstreamModel,
		RouteName:          realRouteName(route),
		CallType:           model.ModelTypeImage,
		RequestID:          requestID,
		ProviderID:         p.ID,
		ProviderModelID:    atomic.ID,
		ProviderName:       p.Name,
		ApiKeyID:           toInt(apiKeyID),
		ApiKeyName:         toString(apiKeyName),
		AppName:            appName,
		AppURL:             appURL,
		Async:              req.Async,
		ImageCount:         result.ImageCount,
		ImagePriceMicroUSD: atomic.ImagePriceMicroUSD,
		DurationMs:         time.Since(start).Milliseconds(),
		Status:             "success",
		MarkupBPS:          int(routeMarkupBPS(route)),
		LossRouted:         result.LossRouted,
	}
	if entry.UpstreamModel == "" {
		entry.UpstreamModel = atomic.UpstreamModel
	}

	usage := model.PricingUsage{Requests: 1, Outputs: result.ImageCount, InputCharacters: pricingCharacters(req.Prompt)}
	if result.Pricing == nil {
		entry.CostMicroUSD = int64(result.ImageCount) * atomic.ImagePriceMicroUSD
	}
	if result.Usage != nil {
		entry.PromptTokens = result.Usage.InputTokens
		entry.CompletionTokens = result.Usage.OutputTokens
		entry.TotalTokens = result.Usage.TotalTokens
		usage.InputTokens, usage.OutputTokens = entry.PromptTokens, entry.CompletionTokens
		if result.Pricing == nil {
			entry.InputPriceMicroUSDPerM = atomic.InputPriceMicroUSDPerM
			entry.OutputPriceMicroUSDPerM = atomic.OutputPriceMicroUSDPerM
			entry.CostMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, atomic.InputPriceMicroUSDPerM, 0, atomic.OutputPriceMicroUSDPerM)
		}
	}
	if result.Pricing != nil {
		result.Pricing.apply(entry, usage, model.ModelTypeImage)
	}

	if result.SellingPricing != nil {
		result.SellingPricing.applySelling(entry, usage)
	} else if imageRouteUsesModelPrices(route) {
		entry.ChargedMicroUSD = markupAmountMicroUSD(entry.CostMicroUSD, route)
	} else {
		imagePrice, inPrice, outPrice := imageSellingPrices(route, atomic)
		entry.ChargedMicroUSD = int64(result.ImageCount) * imagePrice
		if result.Usage != nil {
			entry.ChargedMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, inPrice, 0, outPrice)
		}
	}

	go model.CreateCallLog(entry)
}
