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

func (p *OpenAIProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/images/generations")
	return doImageRequest(req, url, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+provider.Key)
	})
}

func (p *AzureProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	url := fmt.Sprintf("%s/openai/deployments/%s/images/generations?api-version=%s",
		provider.DefaultBaseURL(), req.Model, azureAPIVersion)
	return doImageRequest(req, url, func(r *http.Request) {
		r.Header.Set("api-key", provider.Key)
	})
}

// Gemini exposes Imagen through its OpenAI compatibility endpoint
func (p *GeminiProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	url := fmt.Sprintf("%s/v1beta/openai/images/generations", provider.DefaultBaseURL())
	return doImageRequest(req, url, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+provider.Key)
	})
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
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(raw))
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

	appName := c.GetHeader("X-App-Name")
	if appName == "" {
		appName = "Unknown"
	}
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	requestID := ensureRequestID(c)

	var req ImageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		imageError(c, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if req.Model == "" || req.Prompt == "" {
		imageError(c, http.StatusBadRequest, "model and prompt are required")
		return
	}
	if req.Stream != nil && *req.Stream {
		imageError(c, http.StatusBadRequest, "stream is not supported yet for image generation")
		return
	}

	route, err := resolveRoute(req.Model)
	if err != nil || routeType(route) != model.ModelTypeImage || len(route.Members) == 0 {
		imageError(c, http.StatusNotFound, "no available image provider for model: "+req.Model)
		return
	}

	groups, memberByProvider := buildRouting(route.Members)

	var lastErr error
	for _, group := range groups {
		for _, p := range weightedShuffle(group) {
			adapter, ok := GetProvider(&p).(ImageProvider)
			if !ok {
				lastErr = fmt.Errorf("provider %s does not support image generation", p.Name)
				continue
			}
			atomic := memberByProvider[p.ID].ProviderModel

			relayReq := req
			relayReq.Model = atomic.UpstreamModel
			relayReq.ExtraParams = parseExtraParams(atomic.ExtraParams)

			log.Printf("relay: image model=%s -> %s provider=%d(%s) priority=%d",
				req.Model, atomic.UpstreamModel, p.ID, p.Name, p.Priority)

			result, err := adapter.GenerateImage(&p, &relayReq)
			if err != nil {
				lastErr = err
				log.Printf("relay: image provider=%d(%s) failed: %v, trying next", p.ID, p.Name, err)
				continue
			}

			c.Data(http.StatusOK, "application/json", result.Raw)
			logImageCall(req, &p, &atomic, route, result, apiKeyID, apiKeyName, appName, requestID, start)
			return
		}
	}

	errMsg := "all providers failed"
	if lastErr != nil {
		errMsg = "all providers failed, last error: " + lastErr.Error()
	}
	imageError(c, http.StatusBadGateway, errMsg)

	go model.CreateCallLog(&model.CallLog{
		Model:        req.Model,
		CallType:     model.ModelTypeImage,
		AppName:      appName,
		DurationMs:   time.Since(start).Milliseconds(),
		Status:       "error",
		ErrorMessage: errMsg,
		ApiKeyID:     toInt(apiKeyID),
		ApiKeyName:   toString(apiKeyName),
	})
}

func imageError(c *gin.Context, status int, msg string) {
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
func logImageCall(req ImageRequest, p *model.Provider, atomic *model.ProviderModel, route *model.ModelRoute, result *ImageResult, apiKeyID, apiKeyName any, appName, requestID string, start time.Time) {
	entry := &model.CallLog{
		Model:              req.Model,
		UpstreamModel:      atomic.UpstreamModel,
		RouteName:          realRouteName(route),
		CallType:           model.ModelTypeImage,
		RequestID:          requestID,
		ProviderID:         p.ID,
		ProviderName:       p.Name,
		ApiKeyID:           toInt(apiKeyID),
		ApiKeyName:         toString(apiKeyName),
		AppName:            appName,
		ImageCount:         result.ImageCount,
		ImagePriceMicroUSD: atomic.ImagePriceMicroUSD,
		DurationMs:         time.Since(start).Milliseconds(),
		Status:             "success",
	}

	entry.CostMicroUSD = int64(result.ImageCount) * atomic.ImagePriceMicroUSD
	if result.Usage != nil {
		entry.PromptTokens = result.Usage.InputTokens
		entry.CompletionTokens = result.Usage.OutputTokens
		entry.TotalTokens = result.Usage.TotalTokens
		entry.InputPriceMicroUSDPerM = atomic.InputPriceMicroUSDPerM
		entry.OutputPriceMicroUSDPerM = atomic.OutputPriceMicroUSDPerM
		entry.CostMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, atomic.InputPriceMicroUSDPerM, 0, atomic.OutputPriceMicroUSDPerM)
	}

	imagePrice, inPrice, outPrice := imageSellingPrices(route, atomic)
	entry.ChargedMicroUSD = int64(result.ImageCount) * imagePrice
	if result.Usage != nil {
		entry.ChargedMicroUSD += tokenAmountMicroUSD(entry.PromptTokens, 0, entry.CompletionTokens, inPrice, 0, outPrice)
	}

	go model.CreateCallLog(entry)
}
