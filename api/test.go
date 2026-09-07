package api

import (
	"context"
	"fmt"
	"net/http"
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
	ModelType                string   `json:"model_type"`   // includes search, fetch, sandbox, and browser services
	RuntimeType              string   `json:"runtime_type"` // deprecated sandbox-provider test alias
	RuntimeRef               string   `json:"runtime_ref"`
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
	if req.Key == "" && req.Type != model.ProviderTypeSearXNG {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}
	if req.Type == model.ProviderTypeSearXNG && strings.TrimSpace(req.BaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_url is required for SearXNG"})
		return
	}
	if (req.Type == model.ProviderTypeCFSandbox || req.Type == model.ProviderTypeBoxLite) && strings.TrimSpace(req.BaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_url is required for this remote runtime provider"})
		return
	}
	if req.RuntimeType != "" && req.ModelType == "" {
		req.ModelType = req.RuntimeType
	}
	if req.ModelType == model.ModelTypeSandbox {
		if req.RuntimeType != "" && req.RuntimeType != model.ModelTypeSandbox {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid runtime_type: " + req.RuntimeType})
			return
		}
		runtimeRef := strings.TrimSpace(req.RuntimeRef)
		if runtimeRef == "" && len(req.Models) > 0 {
			runtimeRef = model.ExtractModelID(req.Models[0])
		}
		p := &model.Provider{Type: req.Type, APIType: req.APIType, Key: req.Key, BaseURL: req.BaseURL}
		adapter, ok := relay.GetSandboxProvider(p)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "provider does not support cloud sandboxes"})
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 90*time.Second)
		defer cancel()
		sandbox, err := adapter.Create(ctx, p, &relay.SandboxCreateSpec{RuntimeRef: runtimeRef, TimeoutSeconds: 60})
		result := ModelTestResult{Model: runtimeRef, Success: err == nil}
		if err != nil {
			result.Error = err.Error()
		} else if closeErr := adapter.Close(ctx, p, sandbox.ID, sandbox.Secret); closeErr != nil {
			result.Success = false
			result.Error = "sandbox created but could not be released: " + closeErr.Error()
		}
		passed := 0
		if result.Success {
			passed = 1
		}
		c.JSON(http.StatusOK, gin.H{"results": []ModelTestResult{result}, "total": 1, "passed": passed, "failed": 1 - passed})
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
	})
}

// runModelTest sends the smallest possible request that proves the provider
// serves the model, and returns a warning for anything odd but non-fatal.
// Image tests trigger a real 1-image generation, which may incur upstream cost.
func runModelTest(provider relay.Provider, p *model.Provider, modelID, modelType string) (string, error) {
	if modelType == model.ModelTypeSandbox {
		adapter, ok := relay.GetSandboxProvider(p)
		if !ok {
			return "", fmt.Errorf("provider type %s does not support cloud sandboxes", model.ProviderTypeName(p.Type))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		sandbox, err := adapter.Create(ctx, p, &relay.SandboxCreateSpec{RuntimeRef: modelID, TimeoutSeconds: 60})
		if err != nil {
			return "", err
		}
		if err := adapter.Close(ctx, p, sandbox.ID, sandbox.Secret); err != nil {
			return "", fmt.Errorf("sandbox created but could not be released: %w", err)
		}
		return "", nil
	}

	if modelType == model.ModelTypeBrowser {
		browser, ok := provider.(relay.CloudBrowserProvider)
		if !ok {
			return "", fmt.Errorf("provider type %s does not support cloud browser sessions", model.ProviderTypeName(p.Type))
		}
		session, err := browser.CreateBrowserSession(context.Background(), p, &relay.CloudBrowserCreateRequest{
			TimeoutSeconds: 60, ViewportWidth: 800, ViewportHeight: 600,
		})
		if err != nil {
			return "", err
		}
		if err := browser.ReleaseBrowserSession(context.Background(), p, session.ID, session.ProjectID); err != nil {
			return "", fmt.Errorf("session created but could not be released: %w", err)
		}
		if session.ConnectURL == "" {
			return "", fmt.Errorf("upstream returned no cloud browser connection URL")
		}
		return "", nil
	}

	if modelType == model.ModelTypeSearch {
		search, ok := provider.(relay.WebSearchProvider)
		if !ok {
			return "", fmt.Errorf("provider type %s does not support web search", model.ProviderTypeName(p.Type))
		}
		maxResults := 1
		result, err := search.Search(context.Background(), p, &relay.WebSearchRequest{Model: modelID, Query: "gRouter", MaxResults: &maxResults})
		if err != nil {
			return "", err
		}
		if result == nil || len(result.Results) == 0 {
			return "", fmt.Errorf("upstream returned no search results")
		}
		return "", nil
	}

	if modelType == model.ModelTypeFetch {
		fetch, ok := provider.(relay.WebFetchProvider)
		if !ok {
			return "", fmt.Errorf("provider type %s does not support web fetch", model.ProviderTypeName(p.Type))
		}
		maxCharacters := 512
		result, err := fetch.Fetch(context.Background(), p, &relay.WebFetchRequest{Model: modelID, URLs: []string{"https://example.com"}, MaxCharacters: &maxCharacters})
		if err != nil {
			return "", err
		}
		if result == nil || len(result.Results) == 0 {
			return "", fmt.Errorf("upstream returned no fetched pages")
		}
		return "", nil
	}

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
