package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestOpenAIProviderGenerateAudio(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "gpt-4o-mini-tts" || body["input"] != "hello" || body["voice"] != "alloy" {
			t.Errorf("body = %#v", body)
		}
		if body["speed"] != 1.25 || body["instructions"] != "Speak warmly." || body["response_format"] != "wav" {
			t.Errorf("speech options missing: %#v", body)
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("fake-wav"))
	}))
	defer server.Close()

	speed := 1.25
	result, err := (&OpenAIProvider{}).GenerateAudio(
		&model.Provider{BaseURL: server.URL, Key: "secret"},
		&MediaRequest{
			Model: "gpt-4o-mini-tts", Prompt: "hello", Voice: "alloy",
			ResponseFormat: "wav", Speed: &speed, Instructions: "Speak warmly.",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.Count != 1 || len(result.Inline) != 1 {
		t.Fatalf("result = %#v", result)
	}
	if string(result.Inline[0].Data) != "fake-wav" || result.Inline[0].ContentType != "audio/wav" {
		t.Errorf("inline = %#v", result.Inline[0])
	}
}

func TestAudioContentType(t *testing.T) {
	for format, want := range map[string]string{
		"": "audio/mpeg", "mp3": "audio/mpeg", "wav": "audio/wav",
		"opus": "audio/opus", "aac": "audio/aac", "flac": "audio/flac",
		"pcm": "application/octet-stream",
	} {
		if got := audioContentType(format); got != want {
			t.Errorf("audioContentType(%q) = %q, want %q", format, got, want)
		}
	}
}
