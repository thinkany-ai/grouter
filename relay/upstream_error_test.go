package relay

import (
	"encoding/json"
	"testing"
)

func TestNewUpstreamErrorParsesFalDetailList(t *testing.T) {
	body := []byte(`{"detail":[{"loc":["body","prompt"],"msg":"The content could not be processed because it contained material flagged by a content checker.","type":"content_policy_violation","input":{"prompt":"…","openai_api_key":null}}]}`)
	err := newUpstreamError(422, body)

	if err.Status != 422 {
		t.Fatalf("status = %d, want 422", err.Status)
	}
	if err.Type != "content_policy_violation" {
		t.Fatalf("type = %q, want content_policy_violation", err.Type)
	}
	want := "The content could not be processed because it contained material flagged by a content checker."
	if err.Message != want {
		t.Fatalf("message = %q, want %q", err.Message, want)
	}
	if err.Body != string(body) {
		t.Fatalf("raw body should be preserved for logs")
	}
}

func TestNewUpstreamErrorParsesDetailString(t *testing.T) {
	err := newUpstreamError(401, []byte(`{"detail":"invalid key credentials"}`))
	if err.Message != "invalid key credentials" {
		t.Fatalf("message = %q", err.Message)
	}
	if err.Type != "upstream_error" {
		t.Fatalf("type = %q, want upstream_error", err.Type)
	}
}

func TestNewUpstreamErrorParsesOpenAIShape(t *testing.T) {
	err := newUpstreamError(400, []byte(`{"error":{"message":"Invalid image size","type":"invalid_request_error","code":"invalid_size"}}`))
	if err.Message != "Invalid image size" {
		t.Fatalf("message = %q", err.Message)
	}
	if err.Type != "invalid_request_error" {
		t.Fatalf("type = %q", err.Type)
	}
}

func TestNewUpstreamErrorFallsBackToRawBody(t *testing.T) {
	err := newUpstreamError(502, []byte("Bad Gateway"))
	if err.Message != "Bad Gateway" {
		t.Fatalf("message = %q", err.Message)
	}
	if err.Type != "upstream_error" {
		t.Fatalf("type = %q", err.Type)
	}
}

func TestErrorPayloadReportsEveryAttempt(t *testing.T) {
	routeErr := &RouteError{Attempts: []*UpstreamError{
		{Provider: "openai", Status: 429, Type: "rate_limit_exceeded", Message: "slow down"},
		{Provider: "fal", Status: 422, Type: "content_policy_violation", Message: "flagged"},
	}}

	payload := errorPayload(routeErr, "upstream_error")
	if payload["message"] != "flagged" {
		t.Fatalf("message = %v, want the last attempt's", payload["message"])
	}
	if payload["code"] != 422 {
		t.Fatalf("code = %v, want 422", payload["code"])
	}
	if payload["provider"] != "fal" {
		t.Fatalf("provider = %v, want fal", payload["provider"])
	}
	attempts, ok := payload["errors"].([]map[string]any)
	if !ok || len(attempts) != 2 {
		t.Fatalf("errors = %v, want both attempts", payload["errors"])
	}
	if attempts[0]["provider"] != "openai" {
		t.Fatalf("first attempt = %v", attempts[0])
	}
}

func TestErrorPayloadOmitsAttemptsForSingleFailure(t *testing.T) {
	payload := errorPayload(&RouteError{Attempts: []*UpstreamError{
		{Provider: "fal", Status: 422, Type: "content_policy_violation", Message: "flagged"},
	}}, "upstream_error")
	if _, ok := payload["errors"]; ok {
		t.Fatalf("single failure should not carry an errors list: %v", payload)
	}
}

func TestTaskErrorRoundTrip(t *testing.T) {
	stored := encodeTaskError(&RouteError{Attempts: []*UpstreamError{
		{Provider: "fal", Status: 422, Type: "content_policy_violation", Message: "flagged"},
	}})

	var decoded map[string]any
	if err := json.Unmarshal([]byte(stored), &decoded); err != nil {
		t.Fatalf("stored value is not JSON: %v", err)
	}

	payload := decodeTaskError(stored)
	if payload["message"] != "flagged" || payload["type"] != "content_policy_violation" {
		t.Fatalf("decoded = %v", payload)
	}
}

func TestDecodeTaskErrorAcceptsLegacyPlainMessage(t *testing.T) {
	payload := decodeTaskError("all providers failed")
	if payload["message"] != "all providers failed" {
		t.Fatalf("message = %v", payload["message"])
	}
	if payload["type"] != "upstream_error" {
		t.Fatalf("type = %v", payload["type"])
	}
}
