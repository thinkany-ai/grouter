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
		body = withOpenRouterUsage(provider, mergeExtraParams(body, req.ExtraParams))
		// Say so explicitly: some gateways stream unless told otherwise
		body = mergeExtraParams(body, map[string]any{"stream": false})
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

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if looksLikeSSE(respBody) {
		// The upstream streamed anyway; fold the chunks into one response
		return chatResponseFromSSE(respBody)
	}
	var chatResp ChatResponse
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return nil, fmt.Errorf("upstream returned a non-JSON response: %s", truncateMessage(string(respBody)))
	}
	if chatResp.Usage != nil && provider.Type == model.ProviderTypeOpenRouter {
		chatResp.Usage.UpstreamCostUSD = openRouterResponseCost(respBody)
	}
	return &chatResp, nil
}

func (p *OpenAIProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	req.Stream = true
	req.StreamOptions = &StreamOptions{IncludeUsage: true}
	applyOpenRouterRouting(provider, req)
	body, err := json.Marshal(req)
	if err == nil {
		body = withOpenRouterUsage(provider, mergeExtraParams(body, req.ExtraParams))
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
	var upstreamCost *float64
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			if provider.Type == model.ProviderTypeOpenRouter {
				var cost *float64
				if line, cost = stripOpenRouterStreamCost(line); cost != nil {
					upstreamCost = cost
				}
			}
			fmt.Fprintf(writer, "%s\n\n", line)
			flusher()
			if line == "data: [DONE]" {
				break
			}
			if u := extractStreamUsage(line); u != nil {
				usage = u
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return usage, err
	}
	if usage != nil {
		usage.UpstreamCostUSD = upstreamCost
	}
	return usage, nil
}

// GenerateAudio calls the provider's OpenAI-compatible speech endpoint. The
// public gRouter audio API stores the returned bytes as a generation result.
func (p *OpenAIProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	if req.Voice == "" {
		return nil, fmt.Errorf("voice is required by the upstream speech API")
	}
	body := map[string]any{
		"model": req.Model,
		"input": req.Prompt,
		"voice": req.Voice,
	}
	if req.ResponseFormat != "" {
		body["response_format"] = req.ResponseFormat
	}
	if req.Speed != nil {
		body["speed"] = *req.Speed
	}
	if req.Instructions != "" {
		body["instructions"] = req.Instructions
	}
	applyParamDefaults(body, req.ExtraParams)

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/audio/speech")
	httpReq, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+provider.Key)

	resp, err := storageHTTPClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRehostAudioBytes+1))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, newUpstreamError(resp.StatusCode, raw)
	}
	if len(raw) > maxRehostAudioBytes {
		return nil, fmt.Errorf("upstream audio exceeds %d bytes", maxRehostAudioBytes)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("upstream returned no audio")
	}
	contentType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = audioContentType(req.ResponseFormat)
	}
	return &MediaResult{
		Inline: []InlineMedia{{Data: raw, ContentType: contentType}},
		Count:  1,
	}, nil
}

func audioContentType(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "opus":
		return "audio/opus"
	case "aac":
		return "audio/aac"
	case "flac":
		return "audio/flac"
	case "pcm":
		return "application/octet-stream"
	default:
		return "audio/mpeg"
	}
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
