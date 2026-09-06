package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

var errBrowserProviderChatUnsupported = errors.New("browser provider only supports cloud browser sessions")

type browserOnlyProvider struct{}

func (browserOnlyProvider) Send(*model.Provider, *ChatRequest) (*ChatResponse, error) {
	return nil, errBrowserProviderChatUnsupported
}

func (browserOnlyProvider) Stream(*model.Provider, *ChatRequest, io.Writer, func()) (*Usage, error) {
	return nil, errBrowserProviderChatUnsupported
}

// BrowserbaseProvider creates remote Chromium sessions and returns their CDP
// connection URLs. It never launches or connects to a browser on localhost.
type BrowserbaseProvider struct{ browserOnlyProvider }

type CloudBrowserCreateRequest struct {
	TimeoutSeconds int
	ViewportWidth  int
	ViewportHeight int
	Region         string
	Proxies        *bool
	Params         map[string]any
}

type CloudBrowserSession struct {
	ID         string
	ConnectURL string
	Status     string
	ProjectID  string
	Region     string
	ExpiresAt  time.Time
}

type CloudBrowserProvider interface {
	CreateBrowserSession(context.Context, *model.Provider, *CloudBrowserCreateRequest) (*CloudBrowserSession, error)
	GetBrowserSession(context.Context, *model.Provider, string) (*CloudBrowserSession, error)
	ReleaseBrowserSession(context.Context, *model.Provider, string, string) error
}

func (BrowserbaseProvider) CreateBrowserSession(ctx context.Context, provider *model.Provider, req *CloudBrowserCreateRequest) (*CloudBrowserSession, error) {
	body := browserbaseCreateBody(req)
	var response browserbaseSessionResponse
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sessions")
	if err := doWebJSON(ctx, endpoint, body, browserbaseAuth(provider), &response); err != nil {
		return nil, err
	}
	return response.cloudSession()
}

func (BrowserbaseProvider) GetBrowserSession(ctx context.Context, provider *model.Provider, sessionID string) (*CloudBrowserSession, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, fmt.Errorf("upstream browser session id is required")
	}
	var response browserbaseSessionResponse
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sessions/") + url.PathEscape(sessionID)
	if err := doWebGET(ctx, endpoint, browserbaseAuth(provider), &response); err != nil {
		return nil, err
	}
	return response.cloudSession()
}

func (BrowserbaseProvider) ReleaseBrowserSession(ctx context.Context, provider *model.Provider, sessionID, projectID string) error {
	body := map[string]any{"status": "REQUEST_RELEASE"}
	if strings.TrimSpace(projectID) != "" {
		body["projectId"] = strings.TrimSpace(projectID)
	}
	var response browserbaseSessionResponse
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sessions/") + url.PathEscape(sessionID)
	return doWebJSON(ctx, endpoint, body, browserbaseAuth(provider), &response)
}

type browserbaseSessionResponse struct {
	ID         string `json:"id"`
	ConnectURL string `json:"connectUrl"`
	Status     string `json:"status"`
	ProjectID  string `json:"projectId"`
	Region     string `json:"region"`
	ExpiresAt  string `json:"expiresAt"`
}

func (r browserbaseSessionResponse) cloudSession() (*CloudBrowserSession, error) {
	if strings.TrimSpace(r.ID) == "" {
		return nil, fmt.Errorf("Browserbase returned an empty session id")
	}
	expiresAt, _ := time.Parse(time.RFC3339, r.ExpiresAt)
	return &CloudBrowserSession{
		ID: r.ID, ConnectURL: r.ConnectURL, Status: r.Status, ProjectID: r.ProjectID,
		Region: r.Region, ExpiresAt: expiresAt,
	}, nil
}

func browserbaseAuth(provider *model.Provider) func(*http.Request) {
	return func(request *http.Request) {
		request.Header.Set("X-BB-API-Key", provider.Key)
	}
}

func browserbaseCreateBody(req *CloudBrowserCreateRequest) map[string]any {
	body := copyRequestParams(req.Params)
	if body == nil {
		body = map[string]any{}
	}

	// Accept gRouter's snake_case configuration while preserving an explicit
	// Browserbase-native camelCase value when one was supplied.
	moveParam(body, "project_id", "projectId")
	moveParam(body, "extension_id", "extensionId")
	moveParam(body, "context_id", "contextId")
	moveParam(body, "user_metadata", "userMetadata")
	moveParam(body, "browser_settings", "browserSettings")
	moveParam(body, "keep_alive", "keepAlive")

	body["keepAlive"] = true
	if req.TimeoutSeconds > 0 {
		body["timeout"] = req.TimeoutSeconds
	}
	if req.Region != "" {
		body["region"] = req.Region
	}
	if req.Proxies != nil {
		body["proxies"] = *req.Proxies
	}
	if req.ViewportWidth > 0 && req.ViewportHeight > 0 {
		settings, _ := body["browserSettings"].(map[string]any)
		if settings == nil {
			settings = map[string]any{}
		}
		settings["viewport"] = map[string]any{"width": req.ViewportWidth, "height": req.ViewportHeight}
		body["browserSettings"] = settings
	}
	return body
}

func moveParam(values map[string]any, from, to string) {
	value, ok := values[from]
	if !ok {
		return
	}
	if _, exists := values[to]; !exists {
		values[to] = value
	}
	delete(values, from)
}
