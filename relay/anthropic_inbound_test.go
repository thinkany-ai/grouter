package relay

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestConvertAnthropicInbound(t *testing.T) {
	raw := []byte(`{
		"model": "glm-5.2",
		"max_tokens": 128,
		"system": "You are helpful.",
		"stream": true,
		"stop_sequences": ["END"],
		"messages": [
			{"role": "user", "content": "hi"},
			{"role": "assistant", "content": [{"type": "text", "text": "hello"}]},
			{"role": "user", "content": [{"type": "tool_result", "content": [{"type": "text", "text": "42"}]}]}
		]
	}`)
	var inbound anthropicInbound
	if err := json.Unmarshal(raw, &inbound); err != nil {
		t.Fatal(err)
	}
	req := convertAnthropicInbound(&inbound)
	if req.Model != "glm-5.2" || !req.Stream || req.MaxTokens == nil || *req.MaxTokens != 128 {
		t.Fatalf("basic fields wrong: %+v", req)
	}
	if len(req.Messages) != 4 || req.Messages[0].Role != "system" || req.Messages[0].Content != "You are helpful." {
		t.Fatalf("system message wrong: %+v", req.Messages)
	}
	if req.Messages[2].Content != "hello" || req.Messages[3].Content != "42" {
		t.Fatalf("content extraction wrong: %+v", req.Messages)
	}
}

func TestOpenAIResponseToAnthropic(t *testing.T) {
	finish := "stop"
	resp := &ChatResponse{
		ID:      "chatcmpl-1",
		Choices: []Choice{{Message: &ChatMessage{Role: "assistant", Content: "hi there"}, FinishReason: &finish}},
		Usage: &Usage{PromptTokens: 100, CompletionTokens: 5, TotalTokens: 105,
			PromptTokensDetails: &PromptTokensDetails{CachedTokens: 40}},
	}
	body, stopReason := openAIResponseToAnthropic(resp, "glm-5.2")
	if stopReason != "end_turn" {
		t.Fatalf("stop reason = %q", stopReason)
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["type"] != "message" || parsed["model"] != "glm-5.2" {
		t.Fatalf("envelope wrong: %v", parsed)
	}
	content := parsed["content"].([]any)[0].(map[string]any)
	if content["text"] != "hi there" {
		t.Fatalf("content wrong: %v", content)
	}
	usage := parsed["usage"].(map[string]any)
	if usage["input_tokens"].(float64) != 60 || usage["cache_read_input_tokens"].(float64) != 40 {
		t.Fatalf("anthropic usage must exclude cache reads from input_tokens: %v", usage)
	}
}

func TestAnthropicSSEAdapter(t *testing.T) {
	var out bytes.Buffer
	a := &anthropicSSEAdapter{w: &out, flush: func() {}, model: "glm-5.2"}

	finish := "stop"
	writeChunk := func(c ChatStreamChunk) {
		data, _ := json.Marshal(c)
		a.Write([]byte("data: " + string(data) + "\n\n"))
	}
	writeChunk(ChatStreamChunk{Choices: []Choice{{Delta: &ChatMessage{Content: "Hel"}}}})
	writeChunk(ChatStreamChunk{Choices: []Choice{{Delta: &ChatMessage{Content: "lo"}}}})
	writeChunk(ChatStreamChunk{Choices: []Choice{{Delta: &ChatMessage{}, FinishReason: &finish}}})
	a.Write([]byte("data: [DONE]\n\n"))
	a.finish(&Usage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12})

	s := out.String()
	for _, want := range []string{
		"event: message_start", "event: content_block_start",
		"event: content_block_delta", `"text":"Hel"`, `"text":"lo"`, `"type":"text_delta"`,
		"event: content_block_stop", `"stop_reason":"end_turn"`,
		`"output_tokens":2`, "event: message_stop",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("stream missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "[DONE]") {
		t.Fatal("[DONE] must not leak into the anthropic stream")
	}
}

func TestAnthropicTextFromContent(t *testing.T) {
	if got := anthropicTextFromContent(json.RawMessage(`"plain"`)); got != "plain" {
		t.Fatalf("string content: %q", got)
	}
	if got := anthropicTextFromContent(json.RawMessage(`[{"type":"text","text":"a"},{"type":"image","source":{}},{"type":"text","text":"b"}]`)); got != "ab" {
		t.Fatalf("block content: %q", got)
	}
	if got := anthropicTextFromContent(nil); got != "" {
		t.Fatalf("nil content: %q", got)
	}
}
