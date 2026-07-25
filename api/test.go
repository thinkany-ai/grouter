package api

import (
	"fmt"
	"net/http"
	"strings"
	"sync"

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
	Models                   []string `json:"models" binding:"required"`
	ModelType                string   `json:"model_type"` // "chat" (default) or "image"
	OpenRouterOrder          []string `json:"openrouter_order"`
	OpenRouterOnly           []string `json:"openrouter_only"`
	OpenRouterIgnore         []string `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool    `json:"openrouter_allow_fallbacks"`
}

type ModelTestResult struct {
	Model   string `json:"model"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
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
	if req.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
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
			if err := runModelTest(provider, p, modelID, req.ModelType); err != nil {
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
// serves the model. Image tests trigger a real 1-image generation, which may
// incur upstream cost.
func runModelTest(provider relay.Provider, p *model.Provider, modelID, modelType string) error {
	if modelType == model.ModelTypeImage {
		imageProvider, ok := provider.(relay.ImageProvider)
		if !ok {
			return fmt.Errorf("provider type %s does not support image generation", model.ProviderTypeName(p.Type))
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
			return submitter.SubmitImageTask(p, testReq)
		}
		result, err := imageProvider.GenerateImage(p, testReq)
		if err != nil {
			return err
		}
		if result.ImageCount == 0 {
			return fmt.Errorf("upstream returned no images")
		}
		return nil
	}

	maxTokens := 1
	resp, err := provider.Send(p, &relay.ChatRequest{
		Model:     modelID,
		Messages:  []relay.ChatMessage{{Role: "user", Content: "hi"}},
		MaxTokens: &maxTokens,
	})
	if err != nil {
		return err
	}
	return validateTestResponse(modelID, resp)
}

// validateTestResponse checks that the upstream actually served the requested model
func validateTestResponse(requestedModel string, resp *relay.ChatResponse) error {
	if resp == nil {
		return fmt.Errorf("empty response")
	}

	// Check response has choices with content
	if len(resp.Choices) == 0 {
		return fmt.Errorf("no choices in response")
	}

	// Check the response model matches what we requested
	// Some providers return a slightly different model name (e.g. with a date suffix),
	// so we check if the requested model is a prefix/substring of the returned model
	if resp.Model != "" && !modelMatches(requestedModel, resp.Model) {
		return fmt.Errorf("model mismatch: requested %q but got %q", requestedModel, resp.Model)
	}

	return nil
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
