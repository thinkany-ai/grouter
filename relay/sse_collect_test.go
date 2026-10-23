package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grouter/grouter/model"
)

const streamedCompletion = `data: {"id":"c1","model":"claude-haiku-5-5","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}

data: {"id":"c1","choices":[{"index":0,"delta":{"content":"lo","tool_calls":[{"index":0,"id":"t1","type":"function","function":{"name":"lookup","arguments":"{\"q\":"}}]}}]}

data: {"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}

data: [DONE]
`

func TestSendHandlesUpstreamsThatStreamByDefault(t *testing.T) {
	for _, alwaysStream := range []bool{false, true} {
		var sentStream any = "missing"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			json.Unmarshal(raw, &body)
			if value, ok := body["stream"]; ok {
				sentStream = value
			}
			if alwaysStream || body["stream"] != false {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte(streamedCompletion))
				return
			}
			w.Write([]byte(`{"id":"c1","choices":[{"index":0,"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}]}`))
		}))
		p := &model.Provider{Type: model.ProviderTypeCustom, APIType: model.APITypeOpenAI, Key: "k", BaseURL: server.URL + "/v1"}
		resp, err := (&OpenAIProvider{}).Send(p, &ChatRequest{Model: "claude-haiku-5-5", Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
		server.Close()
		if err != nil {
			t.Fatalf("alwaysStream=%v: %v", alwaysStream, err)
		}
		if sentStream != false {
			t.Fatalf("non-streaming request must send stream:false, sent %v", sentStream)
		}
		if got := resp.Choices[0].Message.Content; got != "Hello" {
			t.Fatalf("alwaysStream=%v: content %q", alwaysStream, got)
		}
		if alwaysStream {
			calls := resp.Choices[0].Message.ToolCalls
			if len(calls) != 1 || calls[0].Function.Arguments != `{"q":"x"}` || calls[0].ID != "t1" {
				t.Fatalf("tool calls not folded: %+v", calls)
			}
			if resp.Usage == nil || resp.Usage.TotalTokens != 7 || *resp.Choices[0].FinishReason != "stop" {
				t.Fatalf("usage/finish not kept: %+v", resp)
			}
		}
	}
}
