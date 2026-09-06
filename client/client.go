// Package client provides a small JSON client for gRouter's public API.
// It is shared by the CLI and MCP adapters so every integration uses the
// gateway's existing authentication, routing, billing, and task behavior.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultTimeout = 10 * time.Minute

// Client calls one gRouter API base, normally https://host/api/v1.
type Client struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	AppName    string
}

// APIError is returned for non-2xx responses.
type APIError struct {
	StatusCode int
	Type       string
	Message    string
	Body       string
}

func (e *APIError) Error() string {
	if e.Type != "" {
		return fmt.Sprintf("grouter API error (%d, %s): %s", e.StatusCode, e.Type, e.Message)
	}
	return fmt.Sprintf("grouter API error (%d): %s", e.StatusCode, e.Message)
}

// New creates a client. An origin-only base URL automatically receives the
// canonical /api/v1 suffix; URLs with a path are used as written.
func New(baseURL, apiKey string) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("grouter base URL is required")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid grouter base URL %q", baseURL)
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/api/v1"
		baseURL = strings.TrimRight(parsed.String(), "/")
	}
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("grouter API key is required")
	}
	return &Client{
		BaseURL:    baseURL,
		APIKey:     strings.TrimSpace(apiKey),
		HTTPClient: &http.Client{Timeout: defaultTimeout},
		AppName:    "grouter-integration",
	}, nil
}

// DoJSON sends a JSON request and decodes any JSON response into ordinary Go
// values, preserving provider-specific fields.
func (c *Client) DoJSON(ctx context.Context, method, path string, input any) (any, error) {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	resp, err := c.do(ctx, method, path, body, "application/json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, decodeAPIError(resp.StatusCode, data)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, nil
	}
	var result any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode JSON response: %w", err)
	}
	return result, nil
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	endpoint := c.BaseURL + "/" + strings.TrimLeft(path, "/")
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.AppName != "" {
		req.Header.Set("X-App-Name", c.AppName)
	}
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultTimeout}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("call grouter: %w", err)
	}
	return resp, nil
}

func decodeAPIError(status int, body []byte) error {
	message := strings.TrimSpace(string(body))
	errorType := ""
	var envelope struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		switch value := envelope.Error.(type) {
		case string:
			message = value
		case map[string]any:
			if text, ok := value["message"].(string); ok && text != "" {
				message = text
			}
			if text, ok := value["type"].(string); ok {
				errorType = text
			}
		}
	}
	return &APIError{StatusCode: status, Type: errorType, Message: message, Body: string(body)}
}
