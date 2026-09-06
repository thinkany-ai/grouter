package relay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/grouter/grouter/model"
)

func TestBrowserbaseSessionLifecycle(t *testing.T) {
	t.Helper()
	var createBody map[string]any
	var released bool
	expires := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-BB-API-Key") != "bb-secret" {
			t.Errorf("missing Browserbase API key")
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			if err := json.NewDecoder(r.Body).Decode(&createBody); err != nil {
				t.Fatal(err)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "bb-session", "connectUrl": "wss://connect.browserbase.test/devtools",
				"status": "RUNNING", "projectId": "project-1", "region": "us-east-1", "expiresAt": expires.Format(time.RFC3339),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sessions/bb-session":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "bb-session", "connectUrl": "wss://connect.browserbase.test/devtools", "status": "RUNNING",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions/bb-session":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["status"] != "REQUEST_RELEASE" || body["projectId"] != "project-1" {
				t.Errorf("release body = %#v", body)
			}
			released = true
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "bb-session", "status": "COMPLETED"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	providerConfig := &model.Provider{Key: "bb-secret", BaseURL: server.URL}
	provider := BrowserbaseProvider{}
	proxies := true
	created, err := provider.CreateBrowserSession(context.Background(), providerConfig, &CloudBrowserCreateRequest{
		TimeoutSeconds: 600, ViewportWidth: 1440, ViewportHeight: 900, Region: "us-east-1", Proxies: &proxies,
		Params: map[string]any{"project_id": "project-1", "browser_settings": map[string]any{"blockAds": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "bb-session" || created.ConnectURL == "" || !created.ExpiresAt.Equal(expires) {
		t.Fatalf("created session = %#v", created)
	}
	if createBody["keepAlive"] != true || createBody["timeout"] != float64(600) || createBody["projectId"] != "project-1" || createBody["region"] != "us-east-1" || createBody["proxies"] != true {
		t.Fatalf("create body = %#v", createBody)
	}
	settings, ok := createBody["browserSettings"].(map[string]any)
	if !ok || settings["blockAds"] != true {
		t.Fatalf("browser settings = %#v", createBody["browserSettings"])
	}
	viewport, ok := settings["viewport"].(map[string]any)
	if !ok || viewport["width"] != float64(1440) || viewport["height"] != float64(900) {
		t.Fatalf("viewport = %#v", settings["viewport"])
	}

	recovered, err := provider.GetBrowserSession(context.Background(), providerConfig, created.ID)
	if err != nil || recovered.ConnectURL == "" {
		t.Fatalf("recovered session = %#v, err = %v", recovered, err)
	}
	if err := provider.ReleaseBrowserSession(context.Background(), providerConfig, created.ID, created.ProjectID); err != nil {
		t.Fatal(err)
	}
	if !released {
		t.Fatal("session was not released")
	}
}

func TestValidatePublicBrowserURL(t *testing.T) {
	for _, valid := range []string{"https://example.com", "http://example.com/path?q=1"} {
		if err := validatePublicBrowserURL(valid); err != nil {
			t.Errorf("%s: %v", valid, err)
		}
	}
	for _, blocked := range []string{"file:///etc/passwd", "http://localhost:8080", "http://127.0.0.1", "http://10.0.0.1", "http://169.254.169.254/latest", "https://user:pass@example.com"} {
		if err := validatePublicBrowserURL(blocked); err == nil {
			t.Errorf("expected %s to be blocked", blocked)
		}
	}
}

func TestValidateBrowserActionRejectsStaleRefs(t *testing.T) {
	version := 2
	if err := validateBrowserAction(&BrowserActRequest{Action: "click", Ref: "e1", PageVersion: &version}, 3); err == nil {
		t.Fatal("expected stale page version error")
	}
	version = 3
	if err := validateBrowserAction(&BrowserActRequest{Action: "click", Ref: "e1", PageVersion: &version}, 3); err != nil {
		t.Fatal(err)
	}
}
