package relay

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConvertRequestSendsTools(t *testing.T) {
	req := &ChatRequest{
		Model:    "some-model",
		Messages: []ChatMessage{{Role: "user", Content: "weather in Paris?"}},
		Tools: json.RawMessage(`[{"type":"function","function":{
			"name":"get_weather","description":"Get weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]`),
		ToolChoice: json.RawMessage(`"auto"`),
	}

	ar := (&AnthropicProvider{}).convertRequest(req)

	if len(ar.Tools) != 1 {
		t.Fatalf("tools lost in conversion: %#v", ar.Tools)
	}
	if ar.Tools[0].Name != "get_weather" {
		t.Fatalf("unexpected tool name: %q", ar.Tools[0].Name)
	}
	if !strings.Contains(string(ar.Tools[0].InputSchema), `"city"`) {
		t.Fatalf("input_schema lost the parameters: %s", ar.Tools[0].InputSchema)
	}
	choice, _ := json.Marshal(ar.ToolChoice)
	if string(choice) != `{"type":"auto"}` {
		t.Fatalf("unexpected tool_choice: %s", choice)
	}
}

func TestToolChoiceMapping(t *testing.T) {
	cases := map[string]string{
		`"auto"`:     `{"type":"auto"}`,
		`"required"`: `{"type":"any"}`,
		`"none"`:     `{"type":"none"}`,
		`{"type":"function","function":{"name":"get_weather"}}`: `{"name":"get_weather","type":"tool"}`,
	}
	for input, want := range cases {
		got, _ := json.Marshal(toolChoiceToAnthropic(json.RawMessage(input)))
		if string(got) != want {
			t.Fatalf("%s -> %s, want %s", input, got, want)
		}
	}
	if toolChoiceToAnthropic(nil) != nil {
		t.Fatal("absent tool_choice should stay absent")
	}
}

// A tool turn round trip: the assistant's call becomes a tool_use block and
// the result becomes a tool_result block on the following user message.
func TestConvertRequestMapsToolCallsAndResults(t *testing.T) {
	req := &ChatRequest{
		Model: "some-model",
		Messages: []ChatMessage{
			{Role: "system", Content: "be brief"},
			{Role: "user", Content: "weather in Paris?"},
			{Role: "assistant", Content: "checking", ToolCalls: []ToolCall{{
				ID: "call_1", Type: "function",
				Function: ToolCallFunction{Name: "get_weather", Arguments: `{"city":"Paris"}`},
			}}},
			{Role: "tool", ToolCallID: "call_1", Content: `{"temp_c":19}`},
		},
	}

	ar := (&AnthropicProvider{}).convertRequest(req)

	if ar.System != "be brief" {
		t.Fatalf("system prompt lost: %q", ar.System)
	}
	if len(ar.Messages) != 3 {
		t.Fatalf("expected user/assistant/user, got %d: %#v", len(ar.Messages), ar.Messages)
	}

	assistant := ar.Messages[1]
	blocks, ok := assistant.Content.([]anthropicBlock)
	if !ok || len(blocks) != 2 {
		t.Fatalf("assistant should carry text + tool_use: %#v", assistant.Content)
	}
	if blocks[0].Type != "text" || blocks[1].Type != "tool_use" {
		t.Fatalf("unexpected block types: %#v", blocks)
	}
	if blocks[1].ID != "call_1" || blocks[1].Name != "get_weather" {
		t.Fatalf("tool_use lost its identity: %#v", blocks[1])
	}
	if string(blocks[1].Input) != `{"city":"Paris"}` {
		t.Fatalf("tool_use input mangled: %s", blocks[1].Input)
	}

	result, ok := ar.Messages[2].Content.([]anthropicBlock)
	if !ok || len(result) != 1 || result[0].Type != "tool_result" {
		t.Fatalf("tool result not converted: %#v", ar.Messages[2].Content)
	}
	if result[0].ToolUseID != "call_1" {
		t.Fatalf("tool_result lost its call id: %#v", result[0])
	}
	if ar.Messages[2].Role != "user" {
		t.Fatalf("tool results belong to the user turn, got %q", ar.Messages[2].Role)
	}
}

// Anthropic rejects consecutive same-role messages, and one assistant turn
// answering three calls arrives as three separate OpenAI tool messages.
func TestConvertRequestMergesConsecutiveToolResults(t *testing.T) {
	req := &ChatRequest{
		Messages: []ChatMessage{
			{Role: "user", Content: "do three things"},
			{Role: "assistant", ToolCalls: []ToolCall{
				{ID: "a", Function: ToolCallFunction{Name: "f", Arguments: "{}"}},
				{ID: "b", Function: ToolCallFunction{Name: "f", Arguments: "{}"}},
				{ID: "c", Function: ToolCallFunction{Name: "f", Arguments: "{}"}},
			}},
			{Role: "tool", ToolCallID: "a", Content: "1"},
			{Role: "tool", ToolCallID: "b", Content: "2"},
			{Role: "tool", ToolCallID: "c", Content: "3"},
		},
	}

	ar := (&AnthropicProvider{}).convertRequest(req)

	if len(ar.Messages) != 3 {
		t.Fatalf("expected roles to alternate user/assistant/user, got %d", len(ar.Messages))
	}
	results, _ := ar.Messages[2].Content.([]anthropicBlock)
	if len(results) != 3 {
		t.Fatalf("expected the three results merged into one turn, got %d", len(results))
	}
}

// Text-only traffic must keep the exact shape it had before tools existed.
func TestConvertRequestLeavesTextConversationsAlone(t *testing.T) {
	req := &ChatRequest{
		Messages: []ChatMessage{{Role: "user", Content: "hello"}},
	}
	ar := (&AnthropicProvider{}).convertRequest(req)
	if len(ar.Messages) != 1 {
		t.Fatalf("unexpected messages: %#v", ar.Messages)
	}
	if content, ok := ar.Messages[0].Content.(string); !ok || content != "hello" {
		t.Fatalf("plain content should pass through as a string: %#v", ar.Messages[0].Content)
	}
	if ar.Tools != nil || ar.ToolChoice != nil {
		t.Fatal("no tools were asked for; none should be sent")
	}
}

func TestToolCallsFromResponseBlocks(t *testing.T) {
	var resp anthropicResponse
	body := `{"id":"msg_1","model":"m","stop_reason":"tool_use","content":[
		{"type":"text","text":"let me check"},
		{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"city":"Paris"}}]}`
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	calls := toolCallsFromBlocks(resp.Content)
	if len(calls) != 1 {
		t.Fatalf("expected one call, got %#v", calls)
	}
	if calls[0].ID != "toolu_1" || calls[0].Function.Name != "get_weather" {
		t.Fatalf("unexpected call: %#v", calls[0])
	}
	if !strings.Contains(calls[0].Function.Arguments, `"Paris"`) {
		t.Fatalf("arguments lost: %q", calls[0].Function.Arguments)
	}
	if got := finishReasonFromStopReason(resp.StopReason); got != "tool_calls" {
		t.Fatalf("stop_reason tool_use should map to tool_calls, got %q", got)
	}
}

// JSON numbers decode as float64; using an int-only helper would put every
// streamed call on index 0 and merge their arguments into one.
func TestBlockIndexReadsJSONNumbers(t *testing.T) {
	var event map[string]any
	if err := json.Unmarshal([]byte(`{"index":2}`), &event); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := blockIndex(event["index"]); got != 2 {
		t.Fatalf("expected index 2, got %d", got)
	}
}
