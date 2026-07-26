package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

// End-to-end against a stand-in Anthropic upstream: the unit tests above check
// each conversion in isolation, but only a full round trip proves the wire
// bytes carry the tools out and the calls back.

func toolRequest() *ChatRequest {
	return &ChatRequest{
		Model:    "some-model",
		Messages: []ChatMessage{{Role: "user", Content: "weather in Paris?"}},
		Tools: json.RawMessage(`[{"type":"function","function":{
			"name":"get_weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]`),
		ToolChoice: json.RawMessage(`"auto"`),
	}
}

func TestAnthropicSendRoundTripsTools(t *testing.T) {
	var received map[string]any

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &received)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{
			"id":"msg_1","type":"message","role":"assistant","model":"some-model",
			"stop_reason":"tool_use",
			"content":[{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"city":"Paris"}}],
			"usage":{"input_tokens":10,"output_tokens":5}
		}`)
	}))
	defer upstream.Close()

	provider := &model.Provider{Type: model.ProviderTypeAnthropic, BaseURL: upstream.URL, Key: "k"}
	resp, err := (&AnthropicProvider{}).Send(provider, toolRequest())
	if err != nil {
		t.Fatalf("send: %v", err)
	}

	// Outbound: the upstream actually saw the tool.
	tools, ok := received["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("upstream received no tools: %#v", received["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["name"] != "get_weather" {
		t.Fatalf("unexpected tool: %#v", tool)
	}
	if _, hasSchema := tool["input_schema"]; !hasSchema {
		t.Fatalf("tool lost its input_schema: %#v", tool)
	}

	// Inbound: the call came back in OpenAI shape.
	msg := resp.Choices[0].Message
	if len(msg.ToolCalls) != 1 {
		t.Fatalf("response carried no tool calls: %#v", msg)
	}
	if msg.ToolCalls[0].Function.Name != "get_weather" {
		t.Fatalf("unexpected call: %#v", msg.ToolCalls[0])
	}
	if !strings.Contains(msg.ToolCalls[0].Function.Arguments, `"Paris"`) {
		t.Fatalf("arguments lost: %q", msg.ToolCalls[0].Function.Arguments)
	}
	if msg.Content != nil {
		t.Fatalf("a call with no prose should report null content, got %#v", msg.Content)
	}
	if got := *resp.Choices[0].FinishReason; got != "tool_calls" {
		t.Fatalf("finish_reason = %q, want tool_calls", got)
	}
}

func TestAnthropicStreamRoundTripsTools(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":10}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"checking"}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Paris\"}"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
			`{"type":"message_stop"}`,
		} {
			io.WriteString(w, "data: "+event+"\n\n")
		}
	}))
	defer upstream.Close()

	provider := &model.Provider{Type: model.ProviderTypeAnthropic, BaseURL: upstream.URL, Key: "k"}
	var out strings.Builder
	usage, err := (&AnthropicProvider{}).Stream(provider, toolRequest(), &out, func() {})
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if usage == nil || usage.CompletionTokens != 7 {
		t.Fatalf("usage not reported: %#v", usage)
	}

	// Reassemble the client-visible stream the way an OpenAI client would.
	var text, args, name, finish string
	for _, line := range strings.Split(out.String(), "\n") {
		payload, ok := strings.CutPrefix(line, "data: ")
		if !ok || payload == "[DONE]" {
			continue
		}
		var chunk ChatStreamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			t.Fatalf("chunk is not valid JSON: %s", payload)
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		if choice.FinishReason != nil {
			finish = *choice.FinishReason
		}
		if choice.Delta == nil {
			continue
		}
		if s, ok := choice.Delta.Content.(string); ok {
			text += s
		}
		for _, call := range choice.Delta.ToolCalls {
			if call.Index == nil || *call.Index != 0 {
				t.Fatalf("tool call reported on the wrong index: %#v", call)
			}
			if call.Function.Name != "" {
				name = call.Function.Name
			}
			args += call.Function.Arguments
		}
	}

	if text != "checking" {
		t.Fatalf("text delta lost: %q", text)
	}
	if name != "get_weather" {
		t.Fatalf("tool name never streamed: %q", name)
	}
	if args != `{"city":"Paris"}` {
		t.Fatalf("streamed arguments did not reassemble: %q", args)
	}
	if finish != "tool_calls" {
		t.Fatalf("finish_reason = %q, want tool_calls", finish)
	}
}

// A text-only stream must still end with a plain stop.
func TestAnthropicStreamWithoutToolsFinishesNormally(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, event := range []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":3}}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
			`{"type":"message_stop"}`,
		} {
			io.WriteString(w, "data: "+event+"\n\n")
		}
	}))
	defer upstream.Close()

	provider := &model.Provider{Type: model.ProviderTypeAnthropic, BaseURL: upstream.URL, Key: "k"}
	var out strings.Builder
	if _, err := (&AnthropicProvider{}).Stream(provider, &ChatRequest{
		Model:    "m",
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
	}, &out, func() {}); err != nil {
		t.Fatalf("stream: %v", err)
	}

	if !strings.Contains(out.String(), `"finish_reason":"stop"`) {
		t.Fatalf("expected a normal stop: %s", out.String())
	}
	if strings.Contains(out.String(), "tool_calls") {
		t.Fatalf("no tools were involved: %s", out.String())
	}
}
