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

type TestChannelRequest struct {
	Type    int      `json:"type"`
	APIType string   `json:"api_type" binding:"required"`
	Key     string   `json:"key" binding:"required"`
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models" binding:"required"`
}

type ModelTestResult struct {
	Model   string `json:"model"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

func TestChannel(c *gin.Context) {
	var req TestChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ch := &model.Channel{
		Type:    req.Type,
		APIType: req.APIType,
		Key:     req.Key,
		BaseURL: req.BaseURL,
	}

	provider := relay.GetProvider(ch)

	var wg sync.WaitGroup
	results := make([]ModelTestResult, len(req.Models))

	for i, m := range req.Models {
		wg.Add(1)
		go func(idx int, modelEntry string) {
			defer wg.Done()

			modelID := model.ExtractModelID(modelEntry)
			maxTokens := 1
			testReq := &relay.ChatRequest{
				Model: modelID,
				Messages: []relay.ChatMessage{
					{Role: "user", Content: "hi"},
				},
				MaxTokens: &maxTokens,
			}

			resp, err := provider.Send(ch, testReq)
			if err != nil {
				results[idx] = ModelTestResult{
					Model:   modelEntry,
					Success: false,
					Error:   err.Error(),
				}
				return
			}

			// Validate the response actually used the requested model
			if err := validateTestResponse(modelID, resp); err != nil {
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
