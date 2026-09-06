package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestTavilySearchMapsPortableRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tvly-secret" {
			t.Fatalf("authorization = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["query"] != "current grouter release" || body["search_depth"] != "advanced" || body["include_raw_content"] != true {
			t.Fatalf("body = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"answer":  "gRouter is a gateway",
			"results": []any{map[string]any{"title": "gRouter", "url": "https://example.com/grouter", "content": "snippet", "raw_content": "full page", "score": 0.9}},
			"usage":   map[string]any{"credits": 2},
		})
	}))
	defer server.Close()

	maxResults, includeContent := 3, true
	result, err := (TavilyProvider{}).Search(context.Background(), &model.Provider{Type: model.ProviderTypeTavily, Key: "tvly-secret", BaseURL: server.URL}, &WebSearchRequest{
		Query: "current grouter release", MaxResults: &maxResults, Mode: "deep", IncludeContent: &includeContent,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Answer == "" || len(result.Results) != 1 || result.Results[0].Content != "full page" || result.Usage.Credits != 2 {
		t.Fatalf("result = %#v", result)
	}
}

func TestExaFetchUsesContentsAndReportedCost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/contents" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("x-api-key"); got != "exa-secret" {
			t.Fatalf("x-api-key = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		text, ok := body["text"].(map[string]any)
		if !ok || text["maxCharacters"] != float64(1234) {
			t.Fatalf("body = %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results":     []any{map[string]any{"title": "Example", "url": "https://example.com", "text": "page text"}},
			"costDollars": map[string]any{"total": 0.0025},
		})
	}))
	defer server.Close()

	limit := 1234
	result, err := (ExaProvider{}).Fetch(context.Background(), &model.Provider{Type: model.ProviderTypeExa, Key: "exa-secret", BaseURL: server.URL}, &WebFetchRequest{
		URLs: []string{"https://example.com"}, MaxCharacters: &limit,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 1 || result.Results[0].Content != "page text" || result.ProviderCostMicroUSD == nil || *result.ProviderCostMicroUSD != 2500 {
		t.Fatalf("result = %#v", result)
	}
}

func TestSearXNGSearchSupportsKeylessSelfHostedInstance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("q") != "gateway" || r.URL.Query().Get("format") != "json" || r.URL.Query().Get("language") != "zh-CN" {
			t.Fatalf("query = %q", r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"title": "Result", "url": "https://example.com", "content": "snippet"}}})
	}))
	defer server.Close()

	result, err := (SearXNGProvider{}).Search(context.Background(), &model.Provider{Type: model.ProviderTypeSearXNG, BaseURL: server.URL}, &WebSearchRequest{Query: "gateway", Language: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 1 || result.Results[0].Snippet != "snippet" {
		t.Fatalf("result = %#v", result)
	}
}

func TestSearchRouteFallsBackByPriority(t *testing.T) {
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"temporarily unavailable"}`, http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	succeeding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{map[string]any{"title": "Fallback", "url": "https://example.com", "content": "ok"}}})
	}))
	defer succeeding.Close()

	route := &model.ModelRoute{PublicModel: "web-search", ModelType: model.ModelTypeSearch, Members: []model.ModelRouteMember{
		{Priority: 10, Weight: 1, ProviderModel: model.ProviderModel{ID: 1, Name: "primary", UpstreamModel: "search", ModelType: model.ModelTypeSearch, Provider: model.Provider{ID: 1, Name: "primary", Type: model.ProviderTypeSearXNG, APIType: model.APITypeOther, BaseURL: failing.URL}}},
		{Priority: 0, Weight: 1, ProviderModel: model.ProviderModel{ID: 2, Name: "fallback", UpstreamModel: "search", ModelType: model.ModelTypeSearch, Provider: model.Provider{ID: 2, Name: "fallback", Type: model.ProviderTypeSearXNG, APIType: model.APITypeOther, BaseURL: succeeding.URL}}},
	}}
	maxResults := 5
	result, provider, _, err := searchThroughRoute(context.Background(), &WebSearchRequest{Model: "web-search", Query: "gateway", MaxResults: &maxResults}, route)
	if err != nil {
		t.Fatal(err)
	}
	if provider.Name != "fallback" || len(result.Results) != 1 {
		t.Fatalf("provider=%#v result=%#v", provider, result)
	}
}

func TestWebProviderSelectionIgnoresChatDialect(t *testing.T) {
	if _, ok := GetProvider(&model.Provider{Type: model.ProviderTypeTavily, APIType: model.APITypeOpenAI}).(*TavilyProvider); !ok {
		t.Fatal("Tavily should select its web adapter even with a stale OpenAI api_type")
	}
	if _, ok := GetProvider(&model.Provider{Type: model.ProviderTypeExa, APIType: model.APITypeAnthropic}).(*ExaProvider); !ok {
		t.Fatal("Exa should select its web adapter even with a stale Anthropic api_type")
	}
}
