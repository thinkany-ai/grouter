package relay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/grouter/grouter/model"
)

type OpenAIProvider struct{}

func (p *OpenAIProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	applyOpenRouterRouting(provider, req)
	body, err := json.Marshal(req)
	if err == nil {
		body = mergeExtraParams(body, req.ExtraParams)
	}
	if err != nil {
		return nil, err
	}

	url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/chat/completions")
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.Key)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var chatResp ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return nil, err
	}
	return &chatResp, nil
}

func (p *OpenAIProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	req.Stream = true
	req.StreamOptions = &StreamOptions{IncludeUsage: true}
	applyOpenRouterRouting(provider, req)
	body, err := json.Marshal(req)
	if err == nil {
		body = mergeExtraParams(body, req.ExtraParams)
	}
	if err != nil {
		return nil, err
	}

	url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/chat/completions")
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.Key)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var usage *Usage
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			fmt.Fprintf(writer, "%s\n\n", line)
			flusher()
			if line == "data: [DONE]" {
				return usage, nil
			}
			if u := extractStreamUsage(line); u != nil {
				usage = u
			}
		}
	}
	return usage, scanner.Err()
}

// extractStreamUsage parses the "usage" field out of an OpenAI-compatible
// SSE "data: {...}" line, if present (only the final chunk carries it,
// when stream_options.include_usage was requested).
func extractStreamUsage(line string) *Usage {
	data := strings.TrimPrefix(line, "data: ")
	if data == "[DONE]" {
		return nil
	}
	var chunk struct {
		Usage *Usage `json:"usage"`
	}
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return nil
	}
	return chunk.Usage
}

func applyOpenRouterRouting(provider *model.Provider, req *ChatRequest) {
	if provider.Type != model.ProviderTypeOpenRouter {
		return
	}
	if len(provider.OpenRouterOrder) == 0 && len(provider.OpenRouterOnly) == 0 && len(provider.OpenRouterIgnore) == 0 && provider.OpenRouterAllowFallbacks == nil {
		return
	}
	req.Provider = &OpenRouterProviderRouting{
		Order: provider.OpenRouterOrder, Only: provider.OpenRouterOnly,
		Ignore: provider.OpenRouterIgnore, AllowFallbacks: provider.OpenRouterAllowFallbacks,
	}
}
