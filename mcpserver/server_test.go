package mcpserver

import (
	"bytes"
	"context"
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
	server, err := NewServer("http://localhost:8080", "secret")
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestServer(t, server)

	want := map[string]bool{
		"grouter_list_models":    true,
		"grouter_chat":           true,
		"grouter_generate_image": true,
		"grouter_generate_video": true,
		"grouter_generate_audio": true,
		"grouter_generate_music": true,
		"grouter_get_generation": true,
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
	if len(response.Result.Tools) != 7 { // the compact tool set
		t.Fatalf("tools = %d", len(response.Result.Tools))
	}
}
