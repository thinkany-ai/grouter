package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"github.com/grouter/grouter/relay"
)

type TestProviderRequest struct {
	Type                     int      `json:"type"`
	APIType                  string   `json:"api_type" binding:"required"`
	Key                      string   `json:"key"`
	ProviderID               int      `json:"provider_id"` // use stored key when Key is empty
	BaseURL                  string   `json:"base_url"`
	Models                   []string `json:"models"`
	ModelType                string   `json:"model_type"` // chat, image, video, audio, or music
	OpenRouterOrder          []string `json:"openrouter_order"`
	OpenRouterOnly           []string `json:"openrouter_only"`
	OpenRouterIgnore         []string `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool    `json:"openrouter_allow_fallbacks"`
}

type ModelTestResult struct {
	Model   string `json:"model"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
	// Warning is something worth an operator's attention that does not mean
	// the provider is unusable, e.g. an upstream answering under a different
	// model name than the one requested.
	Warning string `json:"warning,omitempty"`
}

func TestProvider(c *gin.Context) {
	var req TestProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// When editing an existing provider the key field stays blank; fall back
	// to the stored key so a test doesn't require re-entering it.
	if req.Key == "" && req.ProviderID > 0 {
		if stored, err := model.GetProviderByID(req.ProviderID); err == nil {
			req.Key = stored.Key
		}
	}
	if !model.IsModelProviderType(req.Type) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported model provider type"})
		return
	}
	if req.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}
	if len(req.Models) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one model is required"})
		return
	}
	if req.ModelType == "" {
		// The API type implies the test request format
		if req.APIType == model.APITypeOther || req.APIType == model.APITypeOpenAIImage {
			req.ModelType = model.ModelTypeImage
		} else {
			req.ModelType = model.ModelTypeChat
		}
	}
	if !model.IsValidModelType(req.ModelType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_type: " + req.ModelType})
		return
	}

	p := &model.Provider{
		Type:                     req.Type,
		APIType:                  req.APIType,
		Key:                      req.Key,
		BaseURL:                  req.BaseURL,
		OpenRouterOrder:          req.OpenRouterOrder,
		OpenRouterOnly:           req.OpenRouterOnly,
		OpenRouterIgnore:         req.OpenRouterIgnore,
		OpenRouterAllowFallbacks: req.OpenRouterAllowFallbacks,
	}

	provider := relay.GetProvider(p)

	start := time.Now()
	var wg sync.WaitGroup
	results := make([]ModelTestResult, len(req.Models))

	for i, m := range req.Models {
		wg.Add(1)
		go func(idx int, modelEntry string) {
			defer wg.Done()

			modelID := model.ExtractModelID(modelEntry)
			warning, err := runModelTest(provider, p, modelID, req.ModelType)
			if err != nil {
				results[idx] = ModelTestResult{
					Model:   modelEntry,
					Success: false,
					Error:   err.Error(),
				}
				return
			}

			results[idx] = ModelTestResult{
				Model:   modelEntry,
				Success: true,
				Warning: warning,
			}
		}(i, m)
	}

	wg.Wait()

	var failed []ModelTestResult
	passed := 0
	for _, r := range results {
		if r.Success {
			passed++
		} else {
			failed = append(failed, r)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"results": results,
		"total":   len(results),
		"passed":  passed,
		"failed":  len(failed),
		// wall time of the whole run; with one model it is that model's latency
		"latency_ms": time.Since(start).Milliseconds(),
	})
}

// SavedProviderTestRequest optionally supplies the console's preset test
// model for providers saved before they had one of their own.
type SavedProviderTestRequest struct {
	FallbackTestModel     string `json:"fallback_test_model"`
	FallbackTestModelType string `json:"fallback_test_model_type"`
}

// TestSavedProvider runs the one-click connectivity test from the provider
// list: the stored configuration against its saved test model. The outcome,
// including configuration problems, is persisted so the list can show each
// provider's last known health.
func TestSavedProvider(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	p, err := model.GetProviderByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "provider not found"})
		return
	}
	var req SavedProviderTestRequest
	_ = c.ShouldBindJSON(&req) // the body is optional

	testModel, modelType := strings.TrimSpace(p.TestModel), p.TestModelType
	if testModel == "" && len(p.Models) > 0 {
		testModel = model.ExtractModelID(p.Models[0])
	}
	if testModel == "" {
		testModel = strings.TrimSpace(req.FallbackTestModel)
		if modelType == "" {
			modelType = req.FallbackTestModelType
		}
	}
	if modelType == "" {
		modelType = model.ModelTypeChat
		if p.APIType == model.APITypeOther || p.APIType == model.APITypeOpenAIImage {
			modelType = model.ModelTypeImage
		}
	}

	start := time.Now()
	var warning string
	var testErr error
	switch {
	case testModel == "":
		testErr = fmt.Errorf("no test model configured; edit the provider to set one")
	case !model.IsValidModelType(modelType):
		testErr = fmt.Errorf("invalid test model type: %s", modelType)
	default:
		warning, testErr = runModelTest(relay.GetProvider(p), p, testModel, modelType)
	}
	latency := time.Since(start).Milliseconds()
	result := ModelTestResult{Model: testModel, Success: testErr == nil, Warning: warning}
	if testErr != nil {
		result.Error = testErr.Error()
	}
	if err := model.RecordProviderTest(p, start, result.Success, latency, result.Error); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": result, "latency_ms": latency, "data": p.Safe()})
}

// TestSavedProviderModel runs the one-click connectivity test from the model
// list: the model's default request variant through its provider. The
// outcome, including configuration problems, is persisted on the model.
func TestSavedProviderModel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	m, err := model.GetProviderModelByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "model not found"})
		return
	}
	modelType := m.ModelType
	if modelType == "" {
		modelType = model.ModelTypeChat
	}
	upstream := m.TestUpstreamModel()

	start := time.Now()
	var warning string
	var testErr error
	switch {
	case m.Provider.ID == 0:
		testErr = fmt.Errorf("provider not found")
	case upstream == "":
		testErr = fmt.Errorf("no upstream model configured")
	default:
		warning, testErr = runModelTest(relay.GetProvider(&m.Provider), &m.Provider, upstream, modelType)
	}
	latency := time.Since(start).Milliseconds()
	result := ModelTestResult{Model: upstream, Success: testErr == nil, Warning: warning}
	if testErr != nil {
		result.Error = testErr.Error()
	}
	if result.Success {
		// A passing test is proof enough to put a tripped member back in rotation
		relay.RecordMemberSuccess(m.ID)
	}
	if err := model.RecordProviderModelTest(m, start, result.Success, latency, result.Error); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": result, "latency_ms": latency, "data": m})
}

// runModelTest sends the smallest possible request that proves the provider
// serves the model, and returns a warning for anything odd but non-fatal.
// Image tests trigger a real 1-image generation, which may incur upstream cost.
func runModelTest(provider relay.Provider, p *model.Provider, modelID, modelType string) (string, error) {
	if modelType == model.ModelTypeAudio || modelType == model.ModelTypeMusic {
		return runMediaModelTest(provider, p, modelID, modelType)
	}

	if modelType == model.ModelTypeVideo {
		// Video tests never render: a clip costs real money and takes minutes,
		// so a provider that cannot merely queue the job is reported as
		// untestable rather than being run to completion.
		submitter, ok := provider.(relay.VideoTaskSubmitter)
		if !ok {
			return "", fmt.Errorf("provider type %s does not support video generation", model.ProviderTypeName(p.Type))
		}
		return "", submitter.SubmitVideoTask(p, &relay.VideoRequest{
			Model:  modelID,
			Prompt: "A slow pan across a calm blue lake",
		})
	}

	if modelType == model.ModelTypeImage {
		imageProvider, ok := provider.(relay.ImageProvider)
		if !ok {
			return "", fmt.Errorf("provider type %s does not support image generation", model.ProviderTypeName(p.Type))
		}
		n := 1
		testReq := &relay.ImageRequest{
			Model:  modelID,
			Prompt: "A simple blue circle on a white background",
			N:      &n,
		}
		// Task-based providers pass as soon as the upstream accepts the job;
		// waiting minutes for the actual image proves nothing extra.
		if submitter, ok := provider.(relay.ImageTaskSubmitter); ok {
			return "", submitter.SubmitImageTask(p, testReq)
		}
		result, err := imageProvider.GenerateImage(p, testReq)
		if err != nil {
			return "", err
		}
		if result.ImageCount == 0 {
			return "", fmt.Errorf("upstream returned no images")
		}
		return "", nil
	}

	maxTokens := 1
	resp, err := provider.Send(p, &relay.ChatRequest{
		Model:     modelID,
		Messages:  []relay.ChatMessage{{Role: "user", Content: "hi"}},
		MaxTokens: &maxTokens,
	})
	if err != nil {
		return "", err
	}
	return validateTestResponse(modelID, resp)
}

// runMediaModelTest proves an audio or music model works. Task-based
// providers (fal, kie, replicate) pass as soon as the upstream accepts the
// job; providers whose media APIs are synchronous have no job to queue, so
// they perform a real — short and inexpensive — generation, the same trade-off
// the image test makes.
func runMediaModelTest(provider relay.Provider, p *model.Provider, modelID, modelType string) (string, error) {
	req := &relay.MediaRequest{Model: modelID, Prompt: "A short calm piano phrase"}

	if err := submitOrGenerateMedia(provider, p, req, modelType); err != nil {
		return "", err
	}
	return missingStorageWarning(provider), nil
}

// submitOrGenerateMedia proves the key and model work, preferring a queued job
// over a finished file.
func submitOrGenerateMedia(provider relay.Provider, p *model.Provider, req *relay.MediaRequest, modelType string) error {
	if modelType == model.ModelTypeMusic {
		music, ok := provider.(relay.MusicProvider)
		if !ok {
			return fmt.Errorf("provider type %s does not support music generation", model.ProviderTypeName(p.Type))
		}
		if submitter, ok := provider.(relay.MusicTaskSubmitter); ok {
			return submitter.SubmitMusicTask(p, req)
		}
		result, err := music.GenerateMusic(p, req)
		if err != nil {
			return err
		}
		if result.Count == 0 {
			return fmt.Errorf("upstream returned no music")
		}
		return nil
	}

	audio, ok := provider.(relay.AudioProvider)
	if !ok {
		return fmt.Errorf("provider type %s does not support audio generation", model.ProviderTypeName(p.Type))
	}
	if submitter, ok := provider.(relay.AudioTaskSubmitter); ok {
		return submitter.SubmitAudioTask(p, req)
	}
	result, err := audio.GenerateAudio(p, req)
	if err != nil {
		return err
	}
	if result.Count == 0 {
		return fmt.Errorf("upstream returned no audio")
	}
	return nil
}

// missingStorageWarning flags a provider that answers with audio bytes while
// no object storage is configured. The key and model are fine — the test
// proved that — but real requests have nowhere to put the result, and finding
// that out on the first live call is worse than hearing it here.
func missingStorageWarning(provider relay.Provider) string {
	backed, ok := provider.(relay.StorageBackedProvider)
	if !ok || !backed.RequiresObjectStorage() {
		return ""
	}
	cfg, err := model.GetStorageConfig()
	if err == nil && cfg.Enabled() {
		return ""
	}
	return "this provider returns the audio inline rather than as a URL, so generations will fail until object storage is configured under Settings → Storage"
}

// validateTestResponse checks that the upstream actually answered, and reports
// a name mismatch as a warning rather than a failure. A different model name
// is a signal worth showing — a wrong base URL, or a reseller quietly
// substituting a cheaper model — but plenty of legitimate upstreams never
// echo the requested id: aggregators and proxies answer under their own
// internal id, and subscription-plan endpoints map every request onto one
// backend. Failing the test would block a provider that works.
func validateTestResponse(requestedModel string, resp *relay.ChatResponse) (string, error) {
	if resp == nil {
		return "", fmt.Errorf("empty response")
	}

	// Check response has choices with content
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}

	// Some providers return a slightly different model name (e.g. with a date
	// suffix), so a prefix/substring match counts as the same model
	if resp.Model != "" && !modelMatches(requestedModel, resp.Model) {
		return fmt.Sprintf("upstream answered as %q, not the requested %q — fine for aggregators and plan endpoints, but check the base URL if you did not expect it", resp.Model, requestedModel), nil
	}

	return "", nil
}

// modelMatches checks if the returned model is compatible with the requested one
// e.g. "gpt-4o" matches "gpt-4o-2024-08-06", "claude-sonnet-4-20250514" matches "claude-sonnet-4-20250514"
func modelMatches(requested, returned string) bool {
	requested = strings.ToLower(requested)
	returned = strings.ToLower(returned)

	if requested == returned {
		return true
	}

	// The returned model often has a date suffix or version detail
	// Check if the returned model starts with or contains the requested model
	if strings.HasPrefix(returned, requested) {
		return true
	}

	// Also check if the requested model starts with the returned model
	// e.g. requested "gpt-4o-mini" returned "gpt-4o-mini"
	if strings.HasPrefix(requested, returned) {
		return true
	}

	// For providers like OpenRouter that prefix with provider name
	// e.g. requested "anthropic/claude-3.5-sonnet" returned "anthropic/claude-3.5-sonnet"
	// or requested "claude-3.5-sonnet" returned "anthropic/claude-3.5-sonnet"
	if strings.Contains(returned, requested) {
		return true
	}

	return false
}
