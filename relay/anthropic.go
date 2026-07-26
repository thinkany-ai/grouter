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

type AnthropicProvider struct{}

// Anthropic API types
type anthropicRequest struct {
	Model       string             `json:"model"`
	Messages    []anthropicMessage `json:"messages"`
	System      string             `json:"system,omitempty"`
	MaxTokens   int                `json:"max_tokens"`
	Stream      bool               `json:"stream,omitempty"`
	Temperature *float64           `json:"temperature,omitempty"`
	TopP        *float64           `json:"top_p,omitempty"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	ToolChoice  any                `json:"tool_choice,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicResponse struct {
	ID         string           `json:"id"`
	Type       string           `json:"type"`
	Role       string           `json:"role"`
	Content    []anthropicBlock `json:"content"`
	Model      string           `json:"model"`
	StopReason string           `json:"stop_reason"`
	Usage      struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

// anthropicUsageToOpenAI converts Anthropic usage (where input_tokens
// excludes cached/creation tokens) into OpenAI semantics (prompt_tokens is
// the full input, cached reads reported in prompt_tokens_details).
func anthropicUsageToOpenAI(input, output, cacheRead, cacheCreation int) *Usage {
	prompt := input + cacheRead + cacheCreation
	u := &Usage{
		PromptTokens:     prompt,
		CompletionTokens: output,
		TotalTokens:      prompt + output,
	}
	if cacheRead > 0 {
		u.PromptTokensDetails = &PromptTokensDetails{CachedTokens: cacheRead}
	}
	return u
}

func (p *AnthropicProvider) convertRequest(req *ChatRequest) *anthropicRequest {
	ar := &anthropicRequest{
		Model:       req.Model,
		MaxTokens:   4096,
		Temperature: req.Temperature,
		TopP:        req.TopP,
	}
	if req.MaxTokens != nil {
		ar.MaxTokens = *req.MaxTokens
	}

	ar.Tools = toolsToAnthropic(req.Tools)
	ar.ToolChoice = toolChoiceToAnthropic(req.ToolChoice)

	var rest []ChatMessage
	for _, msg := range req.Messages {
		if msg.Role == "system" {
			if text, ok := msg.Content.(string); ok {
				ar.System = text
			}
			continue
		}
		rest = append(rest, msg)
	}

	// Tool conversations need the block form; plain text keeps the simpler
	// mapping it has always used.
	if conversationUsesTools(req) {
		ar.Messages = messagesToAnthropic(rest)
		return ar
	}
	for _, msg := range rest {
		ar.Messages = append(ar.Messages, anthropicMessage{
			Role:    msg.Role,
			Content: msg.Content,
		})
	}
	return ar
}

func (p *AnthropicProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	ar := p.convertRequest(req)

	body, err := json.Marshal(ar)
	if err == nil {
		body = mergeExtraParams(body, req.ExtraParams)
	}
	if err != nil {
		return nil, err
	}

	url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/messages")
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", provider.Key)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var ar2 anthropicResponse
	if err := json.NewDecoder(resp.Body).Decode(&ar2); err != nil {
		return nil, err
	}

	// Convert to OpenAI format
	content := ""
	for _, c := range ar2.Content {
		if c.Type == "text" {
			content += c.Text
		}
	}
	finishReason := finishReasonFromStopReason(ar2.StopReason)

	message := &ChatMessage{Role: "assistant", Content: content}
	if calls := toolCallsFromBlocks(ar2.Content); len(calls) > 0 {
		message.ToolCalls = calls
		if content == "" {
			// OpenAI sends a null content alongside tool calls; an empty
			// string trips clients that treat it as a real (blank) reply.
			message.Content = nil
		}
	}

	return &ChatResponse{
		ID:      ar2.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   ar2.Model,
		Choices: []Choice{{
			Index:        0,
			Message:      message,
			FinishReason: &finishReason,
		}},
		Usage: anthropicUsageToOpenAI(ar2.Usage.InputTokens, ar2.Usage.OutputTokens,
			ar2.Usage.CacheReadInputTokens, ar2.Usage.CacheCreationInputTokens),
	}, nil
}

func (p *AnthropicProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	ar := p.convertRequest(req)
	ar.Stream = true

	body, err := json.Marshal(ar)
	if err == nil {
		body = mergeExtraParams(body, req.ExtraParams)
	}
	if err != nil {
		return nil, err
	}

	url := apiEndpointURL(provider.DefaultBaseURL(), "/v1/messages")
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", provider.Key)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	// Convert Anthropic SSE to OpenAI SSE format
	scanner := bufio.NewScanner(resp.Body)
	id := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())

	var inputTokens, outputTokens, cacheReadTokens, cacheCreationTokens int

	// Anthropic indexes every content block; OpenAI indexes tool calls only,
	// so the two numbering schemes are kept apart here.
	toolIndexByBlock := map[int]int{}
	nextToolIndex := 0
	stopReason := ""

	emit := func(delta *ChatMessage, finishReason *string) {
		chunk := ChatStreamChunk{
			ID:      id,
			Object:  "chat.completion.chunk",
			Created: time.Now().Unix(),
			Model:   req.Model,
			Choices: []Choice{{Index: 0, Delta: delta, FinishReason: finishReason}},
		}
		chunkJSON, _ := json.Marshal(chunk)
		fmt.Fprintf(writer, "data: %s\n\n", chunkJSON)
		flusher()
	}

	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")

		var event map[string]any
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			continue
		}

		eventType, _ := event["type"].(string)

		switch eventType {
		case "message_start":
			message, _ := event["message"].(map[string]any)
			if usage, ok := message["usage"].(map[string]any); ok {
				if v, ok := usage["input_tokens"].(float64); ok {
					inputTokens = int(v)
				}
				if v, ok := usage["cache_read_input_tokens"].(float64); ok {
					cacheReadTokens = int(v)
				}
				if v, ok := usage["cache_creation_input_tokens"].(float64); ok {
					cacheCreationTokens = int(v)
				}
			}

		case "message_delta":
			if usage, ok := event["usage"].(map[string]any); ok {
				if v, ok := usage["output_tokens"].(float64); ok {
					outputTokens = int(v)
				}
			}
			if delta, ok := event["delta"].(map[string]any); ok {
				if v, ok := delta["stop_reason"].(string); ok && v != "" {
					stopReason = v
				}
			}

		case "content_block_start":
			block, _ := event["content_block"].(map[string]any)
			if t, _ := block["type"].(string); t != "tool_use" {
				break
			}
			blockIndex := blockIndex(event["index"])
			toolIndex := nextToolIndex
			toolIndexByBlock[blockIndex] = toolIndex
			nextToolIndex++
			id, _ := block["id"].(string)
			name, _ := block["name"].(string)
			// The opening chunk names the call; its arguments stream in after.
			emit(&ChatMessage{ToolCalls: []ToolCall{{
				Index:    &toolIndex,
				ID:       id,
				Type:     "function",
				Function: ToolCallFunction{Name: name, Arguments: ""},
			}}}, nil)

		case "content_block_delta":
			delta, _ := event["delta"].(map[string]any)
			if partial, ok := delta["partial_json"].(string); ok {
				toolIndex, known := toolIndexByBlock[blockIndex(event["index"])]
				if !known {
					break
				}
				emit(&ChatMessage{ToolCalls: []ToolCall{{
					Index:    &toolIndex,
					Function: ToolCallFunction{Arguments: partial},
				}}}, nil)
				break
			}
			text, _ := delta["text"].(string)
			emit(&ChatMessage{Role: "", Content: text}, nil)

		case "message_stop":
			finishReason := finishReasonFromStopReason(stopReason)
			if nextToolIndex > 0 && stopReason == "" {
				finishReason = "tool_calls"
			}
			emit(&ChatMessage{}, &finishReason)
			fmt.Fprintf(writer, "data: [DONE]\n\n")
			flusher()

			return anthropicUsageToOpenAI(inputTokens, outputTokens, cacheReadTokens, cacheCreationTokens), nil
		}
	}
	return nil, scanner.Err()
}
