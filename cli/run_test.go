package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRunImageSendsTypedParamsAndAsyncByDefault(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/images/generations" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "imggen_1", "status": "queued"})
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"--base-url", server.URL,
		"--api-key", "secret",
		"image",
		"--model", "img-model",
		"--prompt", "a lighthouse",
		"--param", "seed=42",
		"--param", "raw=true",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if payload["async"] != true {
		t.Fatalf("async = %#v", payload["async"])
	}
	params := payload["params"].(map[string]any)
	if params["seed"] != float64(42) || params["raw"] != true {
		t.Fatalf("params = %#v", params)
	}
}

func TestRunMusicUsesCanonicalEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/music/generations" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "musicgen_1", "status": "queued"})
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"--base-url", server.URL,
		"--api-key", "secret",
		"music",
		"--model", "music-model",
		"--prompt", "warm ambient music",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
}

func TestCommandHelpDoesNotRequireCredentials(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"image", "--help"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte("-model")) {
		t.Fatalf("help = %q", stderr.String())
	}
}

func TestModelsFilterUsesAdvertisedModelType(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
			map[string]any{"id": "chat-1", "model_type": "chat"},
			map[string]any{"id": "video-1", "model_type": "video"},
		}})
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"--base-url", server.URL, "--api-key", "secret", "models", "--type", "video",
	}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	if bytes.Contains(stdout.Bytes(), []byte("chat-1")) || !bytes.Contains(stdout.Bytes(), []byte("video-1")) {
		t.Fatalf("output = %q", stdout.String())
	}
}
