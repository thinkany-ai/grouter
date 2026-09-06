package relay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

type GeminiProvider struct{}

// Gemini API types
type geminiRequest struct {
	Contents          []geminiContent         `json:"contents"`
	SystemInstruction *geminiContent          `json:"systemInstruction,omitempty"`
	GenerationConfig  *geminiGenerationConfig `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text,omitempty"`
}

type geminiGenerationConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	TopP            *float64 `json:"topP,omitempty"`
	MaxOutputTokens *int     `json:"maxOutputTokens,omitempty"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount        int `json:"promptTokenCount"`
		CandidatesTokenCount    int `json:"candidatesTokenCount"`
		TotalTokenCount         int `json:"totalTokenCount"`
		CachedContentTokenCount int `json:"cachedContentTokenCount"`
	} `json:"usageMetadata"`
}

func (p *GeminiProvider) convertRequest(req *ChatRequest) *geminiRequest {
	gr := &geminiRequest{
		GenerationConfig: &geminiGenerationConfig{
			Temperature:     req.Temperature,
			TopP:            req.TopP,
			MaxOutputTokens: req.MaxTokens,
		},
	}

	for _, msg := range req.Messages {
		text := ""
		switch v := msg.Content.(type) {
		case string:
			text = v
		default:
			b, _ := json.Marshal(v)
			text = string(b)
		}

		if msg.Role == "system" {
			gr.SystemInstruction = &geminiContent{
				Parts: []geminiPart{{Text: text}},
			}
			continue
		}

		role := msg.Role
		if role == "assistant" {
			role = "model"
		}
		gr.Contents = append(gr.Contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: text}},
		})
	}
	return gr
}

func (p *GeminiProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	gr := p.convertRequest(req)
	body, err := json.Marshal(gr)
	if err == nil {
		body = mergeExtraParams(body, req.ExtraParams)
	}
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("%s/v1beta/models/%s:generateContent?key=%s",
		provider.DefaultBaseURL(), req.Model, provider.Key)

	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var gr2 geminiResponse
	if err := json.NewDecoder(resp.Body).Decode(&gr2); err != nil {
		return nil, err
	}

	content := ""
	finishReason := "stop"
	if len(gr2.Candidates) > 0 {
		for _, part := range gr2.Candidates[0].Content.Parts {
			content += part.Text
		}
		if gr2.Candidates[0].FinishReason == "MAX_TOKENS" {
			finishReason = "length"
		}
	}

	return &ChatResponse{
		ID:      fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   req.Model,
		Choices: []Choice{{
			Index:        0,
			Message:      &ChatMessage{Role: "assistant", Content: content},
			FinishReason: &finishReason,
		}},
		Usage: geminiUsageToOpenAI(gr2.UsageMetadata.PromptTokenCount, gr2.UsageMetadata.CandidatesTokenCount, gr2.UsageMetadata.TotalTokenCount, gr2.UsageMetadata.CachedContentTokenCount),
	}, nil
}

func (p *GeminiProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	gr := p.convertRequest(req)
	body, err := json.Marshal(gr)
	if err == nil {
		body = mergeExtraParams(body, req.ExtraParams)
	}
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse&key=%s",
		provider.DefaultBaseURL(), req.Model, provider.Key)

	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	id := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	scanner := bufio.NewScanner(resp.Body)

	var usage *Usage

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")

		var gr2 geminiResponse
		if err := json.Unmarshal([]byte(data), &gr2); err != nil {
			continue
		}

		if gr2.UsageMetadata.TotalTokenCount > 0 {
			usage = geminiUsageToOpenAI(gr2.UsageMetadata.PromptTokenCount, gr2.UsageMetadata.CandidatesTokenCount, gr2.UsageMetadata.TotalTokenCount, gr2.UsageMetadata.CachedContentTokenCount)
		}

		text := ""
		if len(gr2.Candidates) > 0 {
			for _, part := range gr2.Candidates[0].Content.Parts {
				text += part.Text
			}
		}

		chunk := ChatStreamChunk{
			ID:      id,
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   req.Model,
			Choices: []Choice{{
				Index: 0,
				Delta: &ChatMessage{Role: "", Content: text},
			}},
		}
		chunkJSON, _ := json.Marshal(chunk)
		fmt.Fprintf(writer, "data: %s\n\n", chunkJSON)
		flusher()
	}

	fmt.Fprintf(writer, "data: [DONE]\n\n")
	flusher()
	return usage, scanner.Err()
}

// geminiUsageToOpenAI maps Gemini usage metadata (prompt count includes
// cached tokens) into OpenAI-format usage.
func geminiUsageToOpenAI(prompt, completion, total, cached int) *Usage {
	u := &Usage{PromptTokens: prompt, CompletionTokens: completion, TotalTokens: total}
	if cached > 0 {
		u.PromptTokensDetails = &PromptTokensDetails{CachedTokens: cached}
	}
	return u
}
