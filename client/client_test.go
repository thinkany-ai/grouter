package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewAppendsCanonicalPathToOrigin(t *testing.T) {
	c, err := New("https://example.com/", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL != "https://example.com/api/v1" {
		t.Fatalf("BaseURL = %q", c.BaseURL)
	}
}

func TestDoJSONForwardsAuthenticationAndDecodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/models" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("authorization = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list"})
	}))
	defer server.Close()

	c, err := New(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	result, err := c.DoJSON(context.Background(), http.MethodGet, "/models", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["object"] != "list" {
		t.Fatalf("result = %#v", result)
	}
}

func TestDoJSONReturnsAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "bad model", "type": "invalid_request_error"}})
	}))
	defer server.Close()

	c, _ := New(server.URL, "secret")
	_, err := c.DoJSON(context.Background(), http.MethodGet, "/models", nil)
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.Message != "bad model" || apiErr.Type != "invalid_request_error" {
		t.Fatalf("error = %#v", err)
	}
}
