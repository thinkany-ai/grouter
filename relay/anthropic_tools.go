package relay

import "encoding/json"

// Function calling across the OpenAI ⇄ Anthropic boundary.
//
// The two APIs describe the same feature differently: OpenAI wraps each tool
// in a `function` object and reports calls as `tool_calls` on the assistant
// message, while Anthropic takes a flat tool list and expresses calls as
// `tool_use` content blocks answered by `tool_result` blocks on the next user
// turn. Without this translation the converter silently drops every tool —
// the model then answers in prose, or invents a call in its text, and nothing
// in the response says why.

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

// anthropicBlock is one element of a message's content array. Only the fields
// the two protocols actually exchange are modelled; the rest of a block
// (cache_control and friends) never survives a converted request anyway.
type anthropicBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`

	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   any    `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

// emptyObject stands in for a tool call whose arguments didn't parse. Anthropic
// rejects a tool_use without an object input, so a malformed call is better
// sent empty than not at all — the model sees its own mistake in the result.
var emptyObject = json.RawMessage(`{}`)

func toolsToAnthropic(raw json.RawMessage) []anthropicTool {
	if len(raw) == 0 {
		return nil
	}
	var in []openAITool
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil
	}
	out := make([]anthropicTool, 0, len(in))
	for _, t := range in {
		if t.Function.Name == "" {
			continue
		}
		out = append(out, anthropicTool{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			InputSchema: t.Function.Parameters,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// toolChoiceToAnthropic maps OpenAI's tool_choice onto Anthropic's. Anything
// unrecognized returns nil, which leaves the decision to the model — the same
// thing OpenAI's default does.
func toolChoiceToAnthropic(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}

	var named string
	if err := json.Unmarshal(raw, &named); err == nil {
		switch named {
		case "auto":
			return map[string]any{"type": "auto"}
		case "required":
			return map[string]any{"type": "any"}
		case "none":
			return map[string]any{"type": "none"}
		}
		return nil
	}

	var specific struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &specific); err != nil {
		return nil
	}
	if specific.Type == "function" && specific.Function.Name != "" {
		return map[string]any{"type": "tool", "name": specific.Function.Name}
	}
	return nil
}

// conversationUsesTools reports whether anything in this request needs the
// block-based conversion below. Plain text conversations keep the simpler
// passthrough, so the common path stays exactly as it was.
func conversationUsesTools(req *ChatRequest) bool {
	if len(req.Tools) > 0 {
		return true
	}
	for _, msg := range req.Messages {
		if len(msg.ToolCalls) > 0 || msg.ToolCallID != "" || msg.Role == "tool" {
			return true
		}
	}
	return false
}

// messagesToAnthropic converts an OpenAI message list into Anthropic messages,
// turning tool_calls into tool_use blocks and `role: "tool"` results into
// tool_result blocks on a user turn.
//
// Consecutive same-role messages are merged: a turn that answers three tool
// calls arrives as three OpenAI messages, and Anthropic requires roles to
// alternate.
func messagesToAnthropic(messages []ChatMessage) []anthropicMessage {
	var out []anthropicMessage

	appendBlocks := func(role string, blocks []anthropicBlock) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			if prev, ok := out[n-1].Content.([]anthropicBlock); ok {
				out[n-1].Content = append(prev, blocks...)
				return
			}
		}
		out = append(out, anthropicMessage{Role: role, Content: blocks})
	}

	for _, msg := range messages {
		if msg.Role == "tool" {
			appendBlocks("user", []anthropicBlock{{
				Type:      "tool_result",
				ToolUseID: msg.ToolCallID,
				Content:   msg.Content,
			}})
			continue
		}

		var blocks []anthropicBlock
		if text, ok := msg.Content.(string); ok && text != "" {
			blocks = append(blocks, anthropicBlock{Type: "text", Text: text})
		}
		for _, call := range msg.ToolCalls {
			input := json.RawMessage(call.Function.Arguments)
			if !json.Valid(input) {
				input = emptyObject
			}
			blocks = append(blocks, anthropicBlock{
				Type:  "tool_use",
				ID:    call.ID,
				Name:  call.Function.Name,
				Input: input,
			})
		}

		if len(blocks) > 0 {
			appendBlocks(msg.Role, blocks)
			continue
		}
		// Content that isn't a plain string (an image part list, say) has no
		// tool involvement — hand it over untouched.
		if msg.Content != nil {
			out = append(out, anthropicMessage{Role: msg.Role, Content: msg.Content})
		}
	}

	return out
}

// blockIndex reads a content block's index out of a decoded SSE event.
// handler.go's toInt only accepts a real int, and JSON numbers decode as
// float64 — using it here would collapse every tool call onto index 0.
func blockIndex(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	default:
		return 0
	}
}

// toolCallsFromBlocks pulls the assistant's calls out of a response's content
// array, in the OpenAI shape.
func toolCallsFromBlocks(blocks []anthropicBlock) []ToolCall {
	var calls []ToolCall
	for _, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		args := "{}"
		if len(b.Input) > 0 {
			args = string(b.Input)
		}
		calls = append(calls, ToolCall{
			ID:       b.ID,
			Type:     "function",
			Function: ToolCallFunction{Name: b.Name, Arguments: args},
		})
	}
	return calls
}

// finishReasonFromStopReason maps Anthropic's stop_reason onto OpenAI's
// finish_reason. Unknown reasons read as a normal stop, which is what every
// client already assumes when the field is absent.
func finishReasonFromStopReason(stopReason string) string {
	switch stopReason {
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	default:
		return "stop"
	}
}
