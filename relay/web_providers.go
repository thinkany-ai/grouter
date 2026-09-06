package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

const maxWebProviderResponseBytes = 24 << 20

var webProviderHTTPClient = &http.Client{
	Timeout: 2 * time.Minute,
	// Provider credentials must never follow a redirect to another origin.
	// Treat redirects as upstream failures and let route failover continue.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var errWebProviderChatUnsupported = errors.New("web provider only supports search or fetch tools")

type webOnlyProvider struct{}

func (webOnlyProvider) Send(*model.Provider, *ChatRequest) (*ChatResponse, error) {
	return nil, errWebProviderChatUnsupported
}

func (webOnlyProvider) Stream(*model.Provider, *ChatRequest, io.Writer, func()) (*Usage, error) {
	return nil, errWebProviderChatUnsupported
}

type TavilyProvider struct{ webOnlyProvider }
type ExaProvider struct{ webOnlyProvider }
type SearXNGProvider struct{ webOnlyProvider }

func (TavilyProvider) Search(ctx context.Context, provider *model.Provider, req *WebSearchRequest) (*WebSearchResult, error) {
	body := map[string]any{"query": req.Query}
	if req.MaxResults != nil {
		// Tavily currently caps one search request at 20 results. Returning up
		// to the requested maximum preserves the portable contract.
		body["max_results"] = min(*req.MaxResults, 20)
	}
	if req.Mode != "" {
		body["search_depth"] = tavilySearchDepth(req.Mode)
	}
	if req.Topic != "" {
		body["topic"] = req.Topic
	}
	if req.TimeRange != "" {
		body["time_range"] = req.TimeRange
	}
	if req.StartDate != "" {
		body["start_date"] = req.StartDate
	}
	if req.EndDate != "" {
		body["end_date"] = req.EndDate
	}
	if len(req.IncludeDomains) > 0 {
		body["include_domains"] = req.IncludeDomains
	}
	if len(req.ExcludeDomains) > 0 {
		body["exclude_domains"] = req.ExcludeDomains
	}
	if req.Country != "" {
		body["country"] = req.Country
	}
	if req.SafeSearch != nil {
		body["safe_search"] = *req.SafeSearch
	}
	if req.IncludeContent != nil && *req.IncludeContent {
		body["include_raw_content"] = true
	}
	applyParamDefaults(body, req.ExtraParams)

	var response struct {
		Answer  string `json:"answer"`
		Results []struct {
			Title         string   `json:"title"`
			URL           string   `json:"url"`
			Content       string   `json:"content"`
			RawContent    string   `json:"raw_content"`
			Score         *float64 `json:"score"`
			PublishedDate string   `json:"published_date"`
			Favicon       string   `json:"favicon"`
		} `json:"results"`
		Usage struct {
			Credits int `json:"credits"`
		} `json:"usage"`
	}
	err := doWebJSON(ctx, apiEndpointURL(provider.DefaultBaseURL(), "/search"), body, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+provider.Key)
	}, &response)
	if err != nil {
		return nil, err
	}

	items := make([]WebSearchItem, 0, len(response.Results))
	for _, item := range response.Results {
		items = append(items, WebSearchItem{
			Title: item.Title, URL: item.URL, Snippet: item.Content, Content: item.RawContent,
			Score: item.Score, PublishedAt: item.PublishedDate, Favicon: item.Favicon,
		})
	}
	return &WebSearchResult{Answer: response.Answer, Results: items, Usage: WebToolUsage{Credits: response.Usage.Credits}}, nil
}

func (TavilyProvider) Fetch(ctx context.Context, provider *model.Provider, req *WebFetchRequest) (*WebFetchResult, error) {
	body := map[string]any{"urls": req.URLs}
	if req.Format != "" {
		body["format"] = req.Format
	}
	if req.Mode != "" {
		body["extract_depth"] = tavilyExtractDepth(req.Mode)
	}
	applyParamDefaults(body, req.ExtraParams)

	var response struct {
		Results []struct {
			URL        string   `json:"url"`
			RawContent string   `json:"raw_content"`
			Images     []string `json:"images"`
			Favicon    string   `json:"favicon"`
		} `json:"results"`
		FailedResults []json.RawMessage `json:"failed_results"`
		Usage         struct {
			Credits int `json:"credits"`
		} `json:"usage"`
	}
	err := doWebJSON(ctx, apiEndpointURL(provider.DefaultBaseURL(), "/extract"), body, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+provider.Key)
	}, &response)
	if err != nil {
		return nil, err
	}

	items := make([]WebFetchItem, 0, len(response.Results))
	for _, item := range response.Results {
		items = append(items, WebFetchItem{URL: item.URL, Content: item.RawContent, Images: item.Images, Favicon: item.Favicon})
	}
	return &WebFetchResult{
		Results: items, FailedResults: decodeFetchFailures(response.FailedResults),
		Usage: WebToolUsage{Credits: response.Usage.Credits},
	}, nil
}

func (ExaProvider) Search(ctx context.Context, provider *model.Provider, req *WebSearchRequest) (*WebSearchResult, error) {
	body := map[string]any{"query": req.Query}
	if req.MaxResults != nil {
		body["numResults"] = *req.MaxResults
	}
	if req.Mode != "" {
		body["type"] = exaSearchType(req.Mode)
	}
	if req.StartDate != "" {
		body["startPublishedDate"] = req.StartDate
	}
	if req.EndDate != "" {
		body["endPublishedDate"] = req.EndDate
	}
	if len(req.IncludeDomains) > 0 {
		body["includeDomains"] = req.IncludeDomains
	}
	if len(req.ExcludeDomains) > 0 {
		body["excludeDomains"] = req.ExcludeDomains
	}
	contents := map[string]any{"highlights": true}
	if req.IncludeContent != nil && *req.IncludeContent {
		contents["text"] = true
	}
	body["contents"] = contents
	applyParamDefaults(body, req.ExtraParams)

	var response struct {
		Results []struct {
			Title         string   `json:"title"`
			URL           string   `json:"url"`
			Score         *float64 `json:"score"`
			PublishedDate string   `json:"publishedDate"`
			Author        string   `json:"author"`
			Text          string   `json:"text"`
			Highlights    []string `json:"highlights"`
			Image         string   `json:"image"`
			Favicon       string   `json:"favicon"`
		} `json:"results"`
		CostDollars struct {
			Total float64 `json:"total"`
		} `json:"costDollars"`
	}
	err := doWebJSON(ctx, apiEndpointURL(provider.DefaultBaseURL(), "/search"), body, func(r *http.Request) {
		r.Header.Set("x-api-key", provider.Key)
	}, &response)
	if err != nil {
		return nil, err
	}

	items := make([]WebSearchItem, 0, len(response.Results))
	for _, item := range response.Results {
		snippet := strings.Join(item.Highlights, "\n\n")
		if snippet == "" {
			snippet = excerpt(item.Text, 800)
		}
		items = append(items, WebSearchItem{
			Title: item.Title, URL: item.URL, Snippet: snippet,
			Content: item.Text, Score: item.Score, PublishedAt: item.PublishedDate, Author: item.Author,
			Image: item.Image, Favicon: item.Favicon,
		})
	}
	cost := dollarsToMicroUSD(response.CostDollars.Total)
	return &WebSearchResult{Results: items, ProviderCostMicroUSD: optionalReportedCost(response.CostDollars.Total, cost)}, nil
}

func (ExaProvider) Fetch(ctx context.Context, provider *model.Provider, req *WebFetchRequest) (*WebFetchResult, error) {
	textOption := any(true)
	if req.MaxCharacters != nil {
		textOption = map[string]any{"maxCharacters": *req.MaxCharacters}
	}
	body := map[string]any{"urls": req.URLs, "text": textOption}
	applyParamDefaults(body, req.ExtraParams)

	var response struct {
		Results []struct {
			Title         string `json:"title"`
			URL           string `json:"url"`
			PublishedDate string `json:"publishedDate"`
			Author        string `json:"author"`
			Text          string `json:"text"`
			Image         string `json:"image"`
			Favicon       string `json:"favicon"`
		} `json:"results"`
		Statuses []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"statuses"`
		CostDollars struct {
			Total float64 `json:"total"`
		} `json:"costDollars"`
	}
	err := doWebJSON(ctx, apiEndpointURL(provider.DefaultBaseURL(), "/contents"), body, func(r *http.Request) {
		r.Header.Set("x-api-key", provider.Key)
	}, &response)
	if err != nil {
		return nil, err
	}

	items := make([]WebFetchItem, 0, len(response.Results))
	for _, item := range response.Results {
		images := []string(nil)
		if item.Image != "" {
			images = []string{item.Image}
		}
		items = append(items, WebFetchItem{
			Title: item.Title, URL: item.URL, Content: item.Text, PublishedAt: item.PublishedDate,
			Author: item.Author, Images: images, Favicon: item.Favicon,
		})
	}
	failed := make([]WebFetchFailure, 0)
	for _, status := range response.Statuses {
		if strings.EqualFold(status.Status, "success") || strings.EqualFold(status.Status, "completed") {
			continue
		}
		message := status.Error
		if message == "" {
			message = status.Status
		}
		failed = append(failed, WebFetchFailure{URL: status.ID, Error: message})
	}
	cost := dollarsToMicroUSD(response.CostDollars.Total)
	return &WebFetchResult{Results: items, FailedResults: failed, ProviderCostMicroUSD: optionalReportedCost(response.CostDollars.Total, cost)}, nil
}

func (SearXNGProvider) Search(ctx context.Context, provider *model.Provider, req *WebSearchRequest) (*WebSearchResult, error) {
	base := strings.TrimSpace(provider.DefaultBaseURL())
	if base == "" {
		return nil, fmt.Errorf("SearXNG base URL is required")
	}
	endpoint := apiEndpointURL(base, "/search")
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	query := parsed.Query()
	for key, value := range req.ExtraParams {
		setQueryValue(query, key, value)
	}
	query.Set("q", req.Query)
	query.Set("format", "json")
	if req.Language != "" {
		query.Set("language", req.Language)
	}
	if req.Topic != "" {
		query.Set("categories", req.Topic)
	}
	if req.TimeRange != "" {
		query.Set("time_range", req.TimeRange)
	}
	if req.SafeSearch != nil {
		if *req.SafeSearch {
			query.Set("safesearch", "1")
		} else {
			query.Set("safesearch", "0")
		}
	}
	parsed.RawQuery = query.Encode()

	var response struct {
		Results []struct {
			Title         string   `json:"title"`
			URL           string   `json:"url"`
			Content       string   `json:"content"`
			Score         *float64 `json:"score"`
			PublishedDate string   `json:"publishedDate"`
			Thumbnail     string   `json:"thumbnail"`
		} `json:"results"`
	}
	err = doWebGET(ctx, parsed.String(), func(r *http.Request) {
		if provider.Key != "" {
			r.Header.Set("Authorization", "Bearer "+provider.Key)
		}
	}, &response)
	if err != nil {
		return nil, err
	}

	limit := len(response.Results)
	if req.MaxResults != nil && *req.MaxResults < limit {
		limit = *req.MaxResults
	}
	items := make([]WebSearchItem, 0, limit)
	for _, item := range response.Results[:limit] {
		items = append(items, WebSearchItem{
			Title: item.Title, URL: item.URL, Snippet: item.Content, Score: item.Score,
			PublishedAt: item.PublishedDate, Image: item.Thumbnail,
		})
	}
	return &WebSearchResult{Results: items}, nil
}

func doWebJSON(ctx context.Context, endpoint string, payload map[string]any, authenticate func(*http.Request), output any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	authenticate(req)
	return doWebRequest(req, output)
}

func doWebGET(ctx context.Context, endpoint string, authenticate func(*http.Request), output any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	authenticate(req)
	return doWebRequest(req, output)
}

func doWebRequest(req *http.Request, output any) error {
	resp, err := webProviderHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxWebProviderResponseBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxWebProviderResponseBytes {
		return fmt.Errorf("upstream response exceeds %d bytes", maxWebProviderResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return newUpstreamError(resp.StatusCode, raw)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("invalid upstream response: %w", err)
	}
	return nil
}

func tavilySearchDepth(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "balanced":
		return "basic"
	case "deep":
		return "advanced"
	default:
		return mode
	}
}

func tavilyExtractDepth(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "fast", "balanced":
		return "basic"
	case "deep":
		return "advanced"
	default:
		return mode
	}
}

func exaSearchType(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "balanced":
		return "auto"
	case "deep":
		return "deep"
	default:
		return mode
	}
}

func setQueryValue(values url.Values, key string, value any) {
	switch typed := value.(type) {
	case string:
		values.Set(key, typed)
	case []string:
		values.Set(key, strings.Join(typed, ","))
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, fmt.Sprint(item))
		}
		values.Set(key, strings.Join(parts, ","))
	case bool:
		values.Set(key, strconv.FormatBool(typed))
	case float64:
		values.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
	case nil:
	default:
		values.Set(key, fmt.Sprint(typed))
	}
}

func decodeFetchFailures(raw []json.RawMessage) []WebFetchFailure {
	result := make([]WebFetchFailure, 0, len(raw))
	for _, item := range raw {
		var text string
		if json.Unmarshal(item, &text) == nil {
			result = append(result, WebFetchFailure{URL: text, Error: "extraction failed"})
			continue
		}
		var object struct {
			URL   string `json:"url"`
			Error string `json:"error"`
		}
		if json.Unmarshal(item, &object) == nil {
			if object.Error == "" {
				object.Error = "extraction failed"
			}
			result = append(result, WebFetchFailure{URL: object.URL, Error: object.Error})
		}
	}
	return result
}

func dollarsToMicroUSD(value float64) int64 { return int64(value*1_000_000 + 0.5) }

func optionalReportedCost(reported float64, microUSD int64) *int64 {
	if reported == 0 {
		return nil
	}
	return &microUSD
}

func excerpt(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
