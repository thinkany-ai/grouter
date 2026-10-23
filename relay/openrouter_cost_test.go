package relay

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestOpenRouterSendRecordsActualCost(t *testing.T) {
	var sent map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &sent)
		w.Write([]byte(`{"id":"x","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"cost":0.00042}}`))
	}))
	defer server.Close()
	provider := &model.Provider{Type: model.ProviderTypeOpenRouter, BaseURL: server.URL, Key: "k"}

	resp, err := (&OpenAIProvider{}).Send(provider, &ChatRequest{Model: "z-ai/glm-5.2"})
	if err != nil {
		t.Fatal(err)
	}
	if usage, _ := sent["usage"].(map[string]any); usage["include"] != true {
		t.Fatalf("usage accounting not requested: %v", sent["usage"])
	}
	if resp.Usage.UpstreamCostUSD == nil || *resp.Usage.UpstreamCostUSD != 0.00042 {
		t.Fatalf("cost = %v, want 0.00042", resp.Usage.UpstreamCostUSD)
	}
	out, _ := json.Marshal(resp)
	if strings.Contains(string(out), "cost") {
		t.Fatalf("cost leaked to the caller: %s", out)
	}
}

func TestOpenRouterStreamStripsCost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n" +
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15,\"cost\":0.001,\"is_byok\":true,\"cost_details\":{\"upstream_inference_cost\":0.02}}}\n\n" +
			"data: [DONE]\n\n"))
	}))
	defer server.Close()
	provider := &model.Provider{Type: model.ProviderTypeOpenRouter, BaseURL: server.URL, Key: "k"}

	var out bytes.Buffer
	usage, err := (&OpenAIProvider{}).Stream(provider, &ChatRequest{Model: "m"}, &out, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "cost") || strings.Contains(out.String(), "is_byok") {
		t.Fatalf("cost leaked to the caller: %s", out.String())
	}
	if !strings.Contains(out.String(), `"completion_tokens":5`) || !strings.Contains(out.String(), "data: [DONE]") {
		t.Fatalf("stream lost content: %s", out.String())
	}
	if usage == nil || usage.CompletionTokens != 5 {
		t.Fatalf("usage = %+v", usage)
	}
	// BYOK: OpenRouter's fee plus the provider's own bill
	if usage.UpstreamCostUSD == nil || *usage.UpstreamCostUSD != 0.021 {
		t.Fatalf("cost = %v, want 0.021", usage.UpstreamCostUSD)
	}
}

func TestOtherProvidersIgnoreCostField(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"usage"`) {
			t.Errorf("usage accounting sent to a non-OpenRouter provider: %s", body)
		}
		w.Write([]byte(`{"id":"x","choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2,"cost":9}}`))
	}))
	defer server.Close()
	resp, err := (&OpenAIProvider{}).Send(&model.Provider{Type: model.ProviderTypeCustom, BaseURL: server.URL}, &ChatRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Usage.UpstreamCostUSD != nil {
		t.Fatal("only OpenRouter's cost is trusted")
	}
}
