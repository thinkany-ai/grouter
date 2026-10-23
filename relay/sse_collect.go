package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// looksLikeSSE reports a body sent as server-sent events ("data: {...}")
// even though a plain JSON completion was requested. Some OpenAI-compatible
// gateways stream by default.
func looksLikeSSE(body []byte) bool {
	trimmed := bytes.TrimSpace(body)
	return bytes.HasPrefix(trimmed, []byte("data:")) || bytes.HasPrefix(trimmed, []byte("event:"))
}

// chatResponseFromSSE folds a streamed chat completion back into the single
// response a non-streaming caller expects: content, reasoning and tool-call
// fragments are concatenated per choice, and the last finish reason and
// usage reported win.
func chatResponseFromSSE(body []byte) (*ChatResponse, error) {
	out := &ChatResponse{Object: "chat.completion"}
	type acc struct {
		content, reasoning strings.Builder
		role               string
		toolCalls          []ToolCall
		finish             *string
	}
	choices := map[int]*acc{}
	order := []int{}
	seen := false
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(payload) == 0 || string(payload) == "[DONE]" {
			continue
		}
		var chunk ChatResponse
		if err := json.Unmarshal(payload, &chunk); err != nil {
			continue
		}
		seen = true
		if chunk.ID != "" {
			out.ID = chunk.ID
		}
		if chunk.Model != "" {
			out.Model = chunk.Model
		}
		if chunk.Created != 0 {
			out.Created = chunk.Created
		}
		if chunk.Usage != nil {
			out.Usage = chunk.Usage
		}
		for _, choice := range chunk.Choices {
			a := choices[choice.Index]
			if a == nil {
				a = &acc{role: "assistant"}
				choices[choice.Index] = a
				order = append(order, choice.Index)
			}
			delta := choice.Delta
			if delta == nil {
				delta = choice.Message
			}
			if delta != nil {
				if delta.Role != "" {
					a.role = delta.Role
				}
				if text, ok := delta.Content.(string); ok {
					a.content.WriteString(text)
				}
				a.reasoning.WriteString(delta.ReasoningContent)
				for _, call := range delta.ToolCalls {
					index := len(a.toolCalls)
					if call.Index != nil {
						index = *call.Index
					}
					for len(a.toolCalls) <= index {
						a.toolCalls = append(a.toolCalls, ToolCall{Type: "function"})
					}
					target := &a.toolCalls[index]
					if call.ID != "" {
						target.ID = call.ID
					}
					if call.Type != "" {
						target.Type = call.Type
					}
					if call.Function.Name != "" {
						target.Function.Name = call.Function.Name
					}
					target.Function.Arguments += call.Function.Arguments
				}
			}
			if choice.FinishReason != nil {
				a.finish = choice.FinishReason
			}
		}
	}
	if !seen {
		return nil, errors.New("upstream returned an event stream without any completion chunks")
	}
	for _, index := range order {
		a := choices[index]
		msg := &ChatMessage{Role: a.role, Content: a.content.String(), ReasoningContent: a.reasoning.String()}
		for i := range a.toolCalls {
			a.toolCalls[i].Index = nil
		}
		msg.ToolCalls = a.toolCalls
		out.Choices = append(out.Choices, Choice{Index: index, Message: msg, FinishReason: a.finish})
	}
	return out, nil
}
