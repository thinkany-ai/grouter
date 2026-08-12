package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestSpeechVoiceID(t *testing.T) {
	for _, test := range []struct {
		name  string
		value any
		want  string
	}{
		{name: "built in", value: "alloy", want: "alloy"},
		{name: "custom object", value: map[string]any{"id": "voice_123"}, want: "voice_123"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := speechVoiceID(test.value)
			if err != nil || got != test.want {
				t.Fatalf("speechVoiceID() = %q, %v; want %q", got, err, test.want)
			}
		})
	}
	for _, invalid := range []any{nil, "", map[string]any{}, map[string]any{"id": ""}} {
		if _, err := speechVoiceID(invalid); err == nil {
			t.Errorf("speechVoiceID(%v) should fail", invalid)
		}
	}
}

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

func TestDirectSpeechRoutingPreservesInlineAudio(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("mp3"))
	}))
	defer server.Close()

	route := &model.ModelRoute{
		ModelType: model.ModelTypeAudio,
		Members: []model.ModelRouteMember{{
			Weight: 1,
			ProviderModel: model.ProviderModel{
				UpstreamModel: "tts-1",
				Provider: model.Provider{
					ID: 1, Type: model.ProviderTypeOpenAI, APIType: model.APITypeOpenAI,
					BaseURL: server.URL, Key: "secret",
				},
			},
		}},
	}
	req := &MediaRequest{Model: "speech-route", Prompt: "hello", Voice: "alloy"}
	result, _, _, err := generateMediaThroughRouteMode(audioKind, req, route, "req_speech", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Inline) != 1 || string(result.Inline[0].Data) != "mp3" {
		t.Fatalf("inline speech was not preserved: %#v", result)
	}
	if result.Stored || len(result.Raw) != 0 {
		t.Fatalf("direct speech should not be stored: %#v", result)
	}
}

func TestSpeechContentType(t *testing.T) {
	for format, want := range map[string]string{
		"": "audio/mpeg", "mp3": "audio/mpeg", "wav": "audio/wav",
		"opus": "audio/opus", "aac": "audio/aac", "flac": "audio/flac",
		"pcm": "application/octet-stream",
	} {
		if got := speechContentType(format); got != want {
			t.Errorf("speechContentType(%q) = %q, want %q", format, got, want)
		}
	}
}
