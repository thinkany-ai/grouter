package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct{ base http.RoundTripper }

func (t bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set("Authorization", "Bearer secret")
	return t.base.RoundTrip(copy)
}

func connectTestServer(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = server.Run(ctx, serverTransport) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestServerPublishesCompactToolSet(t *testing.T) {
	backend := httptest.NewServer(http.NotFoundHandler())
	defer backend.Close()
	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)

	want := map[string]bool{
		"grouter_list_models":         true,
		"grouter_list_services":       true,
		"grouter_service_call":        true,
		"grouter_chat":                true,
		"grouter_generate_image":      true,
		"grouter_generate_video":      true,
		"grouter_generate_audio":      true,
		"grouter_generate_music":      true,
		"grouter_get_generation":      true,
		"grouter_web_search":          true,
		"grouter_web_fetch":           true,
		"grouter_browser_create":      true,
		"grouter_browser_navigate":    true,
		"grouter_browser_observe":     true,
		"grouter_browser_act":         true,
		"grouter_browser_screenshot":  true,
		"grouter_browser_close":       true,
		"grouter_sandbox_create":      true,
		"grouter_sandbox_exec":        true,
		"grouter_sandbox_read_file":   true,
		"grouter_sandbox_write_file":  true,
		"grouter_sandbox_list_files":  true,
		"grouter_sandbox_process":     true,
		"grouter_sandbox_expose_port": true,
		"grouter_sandbox_close":       true,
	}
	count := 0
	for tool, err := range session.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		count++
		if !want[tool.Name] {
			t.Errorf("unexpected tool %q", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %q has no input schema", tool.Name)
		}
	}
	if count != len(want) {
		t.Fatalf("tool count = %d, want %d", count, len(want))
	}
}

func TestGenerateImageDefaultsToAsyncAndForwardsKey(t *testing.T) {
	var request map[string]any
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/images/generations" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("authorization = %q", got)
		}
		if got := r.Header.Get("X-App-Name"); got != "grouter-mcp" {
			t.Fatalf("app name = %q", got)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "imggen_123", "status": "queued"})
	}))
	defer backend.Close()

	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "grouter_generate_image",
		Arguments: map[string]any{
			"model":  "image-model",
			"prompt": "a lighthouse",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool error: %#v", result.Content)
	}
	if request["async"] != true {
		t.Fatalf("async = %#v", request["async"])
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok || structured["id"] != "imggen_123" {
		t.Fatalf("structured content = %#v", result.StructuredContent)
	}
}

func TestGenerateAudioUsesUnifiedEndpoint(t *testing.T) {
	var request map[string]any
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/audios/generations" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "audiogen_123", "status": "queued"})
	}))
	defer backend.Close()

	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "grouter_generate_audio",
		Arguments: map[string]any{
			"model":        "tts-model",
			"prompt":       "Hello from gRouter.",
			"voice":        "alloy",
			"speed":        1.25,
			"instructions": "Speak warmly.",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool error: %#v", result.Content)
	}
	if request["prompt"] != "Hello from gRouter." || request["voice"] != "alloy" || request["speed"] != 1.25 || request["instructions"] != "Speak warmly." {
		t.Fatalf("request = %#v", request)
	}
}

func TestGenerateMusicUsesCanonicalEndpoint(t *testing.T) {
	var request map[string]any
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/music/generations" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "musicgen_123", "status": "queued"})
	}))
	defer backend.Close()

	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "grouter_generate_music",
		Arguments: map[string]any{
			"model":  "music-model",
			"prompt": "Warm ambient music.",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool error: %#v", result.Content)
	}
	if request["prompt"] != "Warm ambient music." {
		t.Fatalf("request = %#v", request)
	}
}

func TestWebToolsDelegateToNativeEndpoints(t *testing.T) {
	requests := map[string]map[string]any{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		requests[r.URL.Path] = request
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "ok"})
	}))
	defer backend.Close()

	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	for name, arguments := range map[string]map[string]any{
		"grouter_web_search": {"query": "gRouter MCP", "max_results": 3.0, "mode": "deep"},
		"grouter_web_fetch":  {"urls": []any{"https://example.com"}, "max_characters": 1000.0},
	} {
		result, callErr := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
		if callErr != nil {
			t.Fatal(callErr)
		}
		if result.IsError {
			t.Fatalf("%s returned %#v", name, result.Content)
		}
	}
	if requests["/api/v1/web/search"]["query"] != "gRouter MCP" || requests["/api/v1/web/search"]["mode"] != "deep" {
		t.Fatalf("search request = %#v", requests["/api/v1/web/search"])
	}
	if urls, ok := requests["/api/v1/web/fetch"]["urls"].([]any); !ok || len(urls) != 1 {
		t.Fatalf("fetch request = %#v", requests["/api/v1/web/fetch"])
	}
}

func TestServiceCallPreservesUpstreamMCPContent(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/services/research/tools/call" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request["tool"] != "lookup" {
			t.Fatalf("request = %#v", request)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content":           []map[string]any{{"type": "text", "text": "upstream result"}},
			"structuredContent": map[string]any{"ok": true},
		})
	}))
	defer backend.Close()

	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "grouter_service_call", Arguments: map[string]any{
			"service": "research", "tool": "lookup", "arguments": map[string]any{"q": "gRouter"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || len(result.Content) != 1 {
		t.Fatalf("service result = %#v", result)
	}
	content, ok := result.Content[0].(*mcp.TextContent)
	if !ok || content.Text != "upstream result" {
		t.Fatalf("service content = %#v", result.Content)
	}
}

func TestBrowserToolsDelegateAndScreenshotReturnsImageContent(t *testing.T) {
	requests := map[string]map[string]any{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			var request map[string]any
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			requests[r.URL.Path] = request
		}
		if r.URL.Path == "/api/v1/browser/sessions/brs_123/screenshots" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session_id": "brs_123", "mime_type": "image/png", "size_bytes": 3,
				"image_base64": base64.StdEncoding.EncodeToString([]byte{1, 2, 3}),
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "brs_123", "status": "active"})
	}))
	defer backend.Close()

	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	for name, arguments := range map[string]map[string]any{
		"grouter_browser_create":   {"timeout_seconds": 600.0, "viewport": map[string]any{"width": 1280.0, "height": 720.0}},
		"grouter_browser_navigate": {"session_id": "brs_123", "url": "https://example.com"},
		"grouter_browser_observe":  {"session_id": "brs_123", "max_elements": 50.0},
		"grouter_browser_act":      {"session_id": "brs_123", "action": "scroll", "delta_y": 500.0},
	} {
		result, callErr := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: arguments})
		if callErr != nil || result.IsError {
			t.Fatalf("%s failed: result=%#v err=%v", name, result, callErr)
		}
	}
	if requests["/api/v1/browser/sessions"]["timeout_seconds"] != float64(600) {
		t.Fatalf("create request = %#v", requests["/api/v1/browser/sessions"])
	}
	if requests["/api/v1/browser/sessions/brs_123/navigate"]["url"] != "https://example.com" {
		t.Fatalf("navigate request = %#v", requests["/api/v1/browser/sessions/brs_123/navigate"])
	}

	screenshot, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "grouter_browser_screenshot", Arguments: map[string]any{"session_id": "brs_123"},
	})
	if err != nil || screenshot.IsError {
		t.Fatalf("screenshot failed: result=%#v err=%v", screenshot, err)
	}
	if len(screenshot.Content) != 1 {
		t.Fatalf("screenshot content = %#v", screenshot.Content)
	}
	image, ok := screenshot.Content[0].(*mcp.ImageContent)
	if !ok || image.MIMEType != "image/png" || !bytes.Equal(image.Data, []byte{1, 2, 3}) {
		t.Fatalf("screenshot image = %#v", screenshot.Content[0])
	}
	structured, ok := screenshot.StructuredContent.(map[string]any)
	if !ok || structured["image_base64"] != nil || structured["session_id"] != "brs_123" {
		t.Fatalf("screenshot structured content = %#v", screenshot.StructuredContent)
	}
}

func TestSandboxToolsDelegateToCloudRuntimeAPI(t *testing.T) {
	seen := map[string]bool{}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen[r.Method+" "+r.URL.Path] = true
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Method != http.MethodGet && r.Method != http.MethodDelete {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "sbx_123", "status": "active"})
	}))
	defer backend.Close()
	server, err := NewServer(backend.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)
	calls := []struct {
		name string
		args map[string]any
	}{
		{"grouter_sandbox_create", map[string]any{"model": "sandbox-default", "timeout_seconds": 900.0}},
		{"grouter_sandbox_exec", map[string]any{"session_id": "sbx_123", "command": "echo ok"}},
		{"grouter_sandbox_read_file", map[string]any{"session_id": "sbx_123", "path": "app.js"}},
		{"grouter_sandbox_write_file", map[string]any{"session_id": "sbx_123", "path": "app.js", "content": "ok"}},
		{"grouter_sandbox_list_files", map[string]any{"session_id": "sbx_123", "path": "."}},
		{"grouter_sandbox_process", map[string]any{"session_id": "sbx_123", "action": "status", "process_id": "42"}},
		{"grouter_sandbox_expose_port", map[string]any{"session_id": "sbx_123", "port": 3000.0}},
		{"grouter_sandbox_close", map[string]any{"session_id": "sbx_123"}},
	}
	for _, call := range calls {
		result, callErr := session.CallTool(context.Background(), &mcp.CallToolParams{Name: call.name, Arguments: call.args})
		if callErr != nil || result.IsError {
			t.Fatalf("%s failed: result=%#v err=%v", call.name, result, callErr)
		}
	}
	for _, expected := range []string{
		"POST /api/v1/sandbox/sessions", "POST /api/v1/sandbox/sessions/sbx_123/exec",
		"GET /api/v1/sandbox/sessions/sbx_123/files", "PUT /api/v1/sandbox/sessions/sbx_123/files",
		"POST /api/v1/sandbox/sessions/sbx_123/files/list", "POST /api/v1/sandbox/sessions/sbx_123/processes",
		"POST /api/v1/sandbox/sessions/sbx_123/ports", "DELETE /api/v1/sandbox/sessions/sbx_123",
	} {
		if !seen[expected] {
			t.Errorf("missing request %s", expected)
		}
	}
}

func TestGenerationPathUsesCanonicalMusicEndpoint(t *testing.T) {
	path, err := generationPath("music", "musicgen_123")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/music/generations/musicgen_123" {
		t.Fatalf("path = %q", path)
	}
}

func TestGenerationPathRejectsUnknownType(t *testing.T) {
	if _, err := generationPath("document", "job_1"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestStreamableHTTPTransport(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			t.Fatalf("backend path = %q", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{}})
	}))
	defer backend.Close()

	remoteMCP := httptest.NewServer(newHTTPHandler(backend.URL))
	defer remoteMCP.Close()
	httpClient := &http.Client{Transport: bearerTransport{base: http.DefaultTransport}}
	transport := &mcp.StreamableClientTransport{
		Endpoint:             remoteMCP.URL,
		HTTPClient:           httpClient,
		DisableStandaloneSSE: true,
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "http-test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "grouter_list_models", Arguments: map[string]any{"type": "image"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool result = %#v", result)
	}
}

func TestStreamableHTTPSupportsLegacyInitializeAndToolList(t *testing.T) {
	remoteMCP := httptest.NewServer(newHTTPHandler("https://api.example.com/api/v1"))
	defer remoteMCP.Close()

	post := func(body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, remoteMCP.URL, bytes.NewBufferString(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer secret")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	initialize := post(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"legacy-test","version":"1"}}}`)
	if initialize.StatusCode != http.StatusOK {
		defer initialize.Body.Close()
		t.Fatalf("initialize status = %d", initialize.StatusCode)
	}
	initialize.Body.Close()

	list := post(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	defer list.Body.Close()
	if list.StatusCode != http.StatusOK {
		t.Fatalf("tools/list status = %d", list.StatusCode)
	}
	var response struct {
		Result struct {
			Tools []map[string]any `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(list.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if len(response.Result.Tools) != 25 {
		t.Fatalf("tools = %d", len(response.Result.Tools))
	}
}
