package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestImageRequestOmitsUnsetParams(t *testing.T) {
	req := ImageRequest{Model: "gpt-image-1", Prompt: "a cat"}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"model":"gpt-image-1","prompt":"a cat"}`
	if string(body) != want {
		t.Errorf("unexpected body: got %s, want %s", body, want)
	}
}

func TestImageRequestPassesThroughParams(t *testing.T) {
	in := `{"model":"gpt-image-1","prompt":"a cat","n":2,"size":"1024x1024","quality":"high","output_format":"webp","output_compression":80,"background":"transparent","moderation":"low","user":"u1"}`
	var req ImageRequest
	if err := json.Unmarshal([]byte(in), &req); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	var got, want map[string]any
	json.Unmarshal(out, &got)
	json.Unmarshal([]byte(in), &want)
	if len(got) != len(want) {
		t.Errorf("field count mismatch: got %v, want %v", got, want)
	}
	for k, v := range want {
		gv, ok := got[k]
		if !ok || gv != v {
			t.Errorf("param %s: got %v, want %v", k, gv, v)
		}
	}
}

func TestOpenAIGenerateImage(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		var req ImageRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "gpt-image-1" {
			t.Errorf("unexpected upstream model: %s", req.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"created":1700000000,"data":[{"b64_json":"aaa"},{"b64_json":"bbb"}],"usage":{"input_tokens":10,"output_tokens":4160,"total_tokens":4170}}`))
	}))
	defer upstream.Close()

	p := &model.Provider{Type: model.ProviderTypeOpenAI, Key: "sk-test", BaseURL: upstream.URL}
	result, err := (&OpenAIProvider{}).GenerateImage(p, &ImageRequest{Model: "gpt-image-1", Prompt: "a cat"})
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 2 {
		t.Errorf("image count: got %d, want 2", result.ImageCount)
	}
	if result.Usage == nil || result.Usage.OutputTokens != 4160 {
		t.Errorf("usage: got %+v", result.Usage)
	}
	var resp map[string]any
	if err := json.Unmarshal(result.Raw, &resp); err != nil || resp["created"] == nil {
		t.Errorf("raw response not preserved: %s", result.Raw)
	}
}

func TestRouteType(t *testing.T) {
	if routeType(nil) != "" {
		t.Error("nil route should yield empty type")
	}
	if routeType(&model.ModelRoute{ModelType: ""}) != model.ModelTypeChat {
		t.Error("legacy empty type should normalize to chat")
	}
	if routeType(&model.ModelRoute{ModelType: model.ModelTypeImage}) != model.ModelTypeImage {
		t.Error("image type should pass through")
	}
}

func TestBuildRoutingFromMembers(t *testing.T) {
	members := []model.ModelRouteMember{
		{Priority: 10, Weight: 7, ProviderModel: model.ProviderModel{ID: 1, UpstreamModel: "a", Provider: model.Provider{ID: 101}}},
		{Priority: 10, Weight: 3, ProviderModel: model.ProviderModel{ID: 2, UpstreamModel: "b", Provider: model.Provider{ID: 102}}},
		{Priority: 0, Weight: 1, ProviderModel: model.ProviderModel{ID: 3, UpstreamModel: "c", Provider: model.Provider{ID: 103}}},
	}
	groups, byProvider := buildRouting(members)
	if len(groups) != 2 || len(groups[0]) != 2 || len(groups[1]) != 1 {
		t.Fatalf("unexpected priority groups: %v", groups)
	}
	if groups[1][0].ID != 103 {
		t.Errorf("fallback group should hold provider 103, got %d", groups[1][0].ID)
	}
	if byProvider[101].ProviderModel.UpstreamModel != "a" || byProvider[102].Weight != 3 {
		t.Errorf("member lookup broken: %+v", byProvider)
	}
}

func TestMergeExtraParams(t *testing.T) {
	body := []byte(`{"model":"m","prompt":"p"}`)
	merged := mergeExtraParams(body, map[string]any{"image_size": "square_hd", "prompt": "override"})
	var m map[string]any
	if err := json.Unmarshal(merged, &m); err != nil {
		t.Fatal(err)
	}
	if m["image_size"] != "square_hd" || m["prompt"] != "override" || m["model"] != "m" {
		t.Errorf("merge wrong: %v", m)
	}
	if out := mergeExtraParams(body, nil); string(out) != string(body) {
		t.Errorf("nil extras should be no-op")
	}
}

func TestCachedPromptTokens(t *testing.T) {
	var u *Usage
	if u.CachedPromptTokens() != 0 {
		t.Error("nil usage should be 0")
	}
	// OpenAI-style details
	openai := &Usage{PromptTokens: 100, PromptTokensDetails: &PromptTokensDetails{CachedTokens: 60}}
	if openai.CachedPromptTokens() != 60 {
		t.Errorf("openai style: got %d", openai.CachedPromptTokens())
	}
	// DeepSeek-style top-level field
	var ds Usage
	json.Unmarshal([]byte(`{"prompt_tokens":100,"completion_tokens":5,"total_tokens":105,"prompt_cache_hit_tokens":80}`), &ds)
	if ds.CachedPromptTokens() != 80 {
		t.Errorf("deepseek style: got %d", ds.CachedPromptTokens())
	}
	// capped at prompt tokens
	capped := &Usage{PromptTokens: 10, PromptCacheHitTokens: 50}
	if capped.CachedPromptTokens() != 10 {
		t.Errorf("cap: got %d", capped.CachedPromptTokens())
	}
}

func TestTokenAmountMicroUSDWithCache(t *testing.T) {
	// 100 prompt (60 cached), 50 completion; input $1/M, cached $0.1/M, output $2/M
	// = 40×1 + 60×0.1 + 50×2 = 40+6+100 = 146 µ$
	got := tokenAmountMicroUSD(100_000_000, 60_000_000, 50_000_000, 1_000_000, 100_000, 2_000_000)
	if got != 146_000_000 {
		t.Errorf("cached pricing: got %d, want 146000000", got)
	}
	// cached price not configured (0) -> cached tokens billed at full input price
	got = tokenAmountMicroUSD(100_000_000, 60_000_000, 0, 1_000_000, 0, 0)
	if got != 100_000_000 {
		t.Errorf("fallback pricing: got %d, want 100000000", got)
	}
}
