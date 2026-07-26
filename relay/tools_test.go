package relay

import (
	"encoding/json"
	"strings"
	"testing"
)

// A dropped `tools` array is invisible: the upstream answers in prose, or
// invents a call in the message text, and nothing in the response says the
// gateway ate the field. So the round trip is asserted directly.
func TestChatRequestForwardsTools(t *testing.T) {
	body := `{
		"model": "some-model",
		"messages": [{"role": "user", "content": "weather in Paris?"}],
		"tools": [{"type": "function", "function": {"name": "get_weather", "parameters": {"type": "object", "properties": {"city": {"type": "string"}}}}}],
		"tool_choice": "auto",
		"parallel_tool_calls": false
	}`

	var req ChatRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode: %v", err)
	}

	out, err := json.Marshal(&req)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	sent := string(out)

	for _, want := range []string{`"get_weather"`, `"tool_choice":"auto"`, `"parallel_tool_calls":false`} {
		if !strings.Contains(sent, want) {
			t.Fatalf("upstream body lost %s: %s", want, sent)
		}
	}
}

// Omitted rather than sent as null — an upstream that doesn't do function
// calling rejects the parameter outright.
func TestChatRequestWithoutToolsSendsNoToolFields(t *testing.T) {
	var req ChatRequest
	if err := json.Unmarshal([]byte(`{"model":"m","messages":[]}`), &req); err != nil {
		t.Fatalf("decode: %v", err)
	}
	out, _ := json.Marshal(&req)
	for _, unwanted := range []string{"tools", "tool_choice", "parallel_tool_calls"} {
		if strings.Contains(string(out), unwanted) {
			t.Fatalf("unexpected %q in %s", unwanted, out)
		}
	}
}

// The second turn of a tool conversation replays the assistant's calls plus
// a `role: "tool"` result. Lose any of it and the upstream 400s on a
// dangling tool_call_id, or silently forgets the tool ever ran.
func TestChatMessageRoundTripsToolCallsAndResults(t *testing.T) {
	body := `{
		"model": "some-model",
		"messages": [
			{"role": "user", "content": "weather in Paris?"},
			{"role": "assistant", "content": null, "tool_calls": [{"id": "call_1", "type": "function", "function": {"name": "get_weather", "arguments": "{\"city\":\"Paris\"}"}}]},
			{"role": "tool", "tool_call_id": "call_1", "content": "{\"temp_c\":19}"}
		]
	}`

	var req ChatRequest
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(req.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(req.Messages))
	}
	assistant := req.Messages[1]
	if len(assistant.ToolCalls) != 1 {
		t.Fatalf("assistant lost its tool calls: %#v", assistant)
	}
	if got := assistant.ToolCalls[0].Function.Name; got != "get_weather" {
		t.Fatalf("unexpected tool name: %q", got)
	}
	if got := assistant.ToolCalls[0].Function.Arguments; got != `{"city":"Paris"}` {
		t.Fatalf("arguments mangled: %q", got)
	}
	if got := req.Messages[2].ToolCallID; got != "call_1" {
		t.Fatalf("tool result lost its call id: %q", got)
	}

	out, _ := json.Marshal(&req)
	for _, want := range []string{`"tool_calls"`, `"tool_call_id":"call_1"`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("upstream body lost %s: %s", want, out)
		}
	}
}

// The assistant's calls come back on the response too — a non-streaming
// reply is decoded into ChatResponse and re-encoded for the client.
func TestChatResponseRoundTripsToolCalls(t *testing.T) {
	body := `{
		"id": "x", "object": "chat.completion", "created": 1, "model": "m",
		"choices": [{"index": 0, "finish_reason": "tool_calls", "message": {"role": "assistant", "content": null,
			"tool_calls": [{"id": "call_1", "type": "function", "function": {"name": "get_weather", "arguments": "{}"}}]}}]
	}`

	var resp ChatResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Choices) != 1 || resp.Choices[0].Message == nil {
		t.Fatalf("unexpected choices: %#v", resp.Choices)
	}
	if len(resp.Choices[0].Message.ToolCalls) != 1 {
		t.Fatalf("response lost its tool calls: %#v", resp.Choices[0].Message)
	}

	out, _ := json.Marshal(&resp)
	if !strings.Contains(string(out), `"tool_calls"`) {
		t.Fatalf("client body lost tool_calls: %s", out)
	}
}
