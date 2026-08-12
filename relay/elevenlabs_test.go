package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

// elevenLabsStub records what the adapter sent and answers with audio bytes,
// the way every ElevenLabs endpoint does.
type elevenLabsStub struct {
	server        *httptest.Server
	path          string
	query         string
	apiKey        string
	body          map[string]any
	contentType   string
	characterCost string
}

func newElevenLabsStub(t *testing.T, contentType string) *elevenLabsStub {
	t.Helper()
	stub := &elevenLabsStub{contentType: contentType}
	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.path, stub.query, stub.apiKey = r.URL.Path, r.URL.RawQuery, r.Header.Get("xi-api-key")
		json.NewDecoder(r.Body).Decode(&stub.body)
		w.Header().Set("Content-Type", stub.contentType)
		if stub.characterCost != "" {
			w.Header().Set("character-cost", stub.characterCost)
		}
		w.Write([]byte("ID3fake-audio-bytes"))
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func TestElevenLabsUsesReportedCharacterCost(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")
	stub.characterCost = "287"

	result, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:  "eleven_v3",
		Prompt: "short input",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Credits != 287 || result.CreditsEstimated {
		t.Fatalf("credits = %d estimated=%v, want exact 287", result.Credits, result.CreditsEstimated)
	}
}

func TestElevenLabsEstimatesSpeechCreditsOnlyWhenHeaderMissing(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")

	result, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:  "eleven_v3",
		Prompt: "你好a",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Credits != 3 || !result.CreditsEstimated {
		t.Fatalf("fallback credits = %d estimated=%v, want 3 estimated", result.Credits, result.CreditsEstimated)
	}

	stub.characterCost = "0"
	result, err = (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:  "eleven_v3",
		Prompt: "paid-looking input",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Credits != 0 || result.CreditsEstimated {
		t.Fatalf("reported free generation must stay exact zero: %+v", result)
	}
}

func TestElevenLabsCharacterCostParser(t *testing.T) {
	for raw, want := range map[string]struct {
		credits  int
		reported bool
	}{
		" 42 ": {42, true},
		"0":    {0, true},
		"":     {0, false},
		"-1":   {0, false},
		"oops": {0, false},
	} {
		gotCredits, gotReported := elevenLabsCharacterCost(raw)
		if gotCredits != want.credits || gotReported != want.reported {
			t.Errorf("character cost %q = (%d, %v), want (%d, %v)", raw, gotCredits, gotReported, want.credits, want.reported)
		}
	}
}

func (s *elevenLabsStub) provider() *model.Provider {
	return &model.Provider{Type: model.ProviderTypeElevenLabs, Key: "xi-key", BaseURL: s.server.URL}
}

func TestElevenLabsSpeechUsesVoiceInPath(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")

	result, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:  "eleven_multilingual_v2",
		Prompt: "hello there",
		Voice:  "voice-abc",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.path != "/v1/text-to-speech/voice-abc" {
		t.Errorf("path = %q", stub.path)
	}
	if stub.apiKey != "xi-key" {
		t.Errorf("auth must use the xi-api-key header, got %q", stub.apiKey)
	}
	if stub.body["text"] != "hello there" || stub.body["model_id"] != "eleven_multilingual_v2" {
		t.Errorf("body = %v", stub.body)
	}
	// The audio comes back as bytes, not a URL, so the pipeline gets it inline
	if len(result.Inline) != 1 || string(result.Inline[0].Data) != "ID3fake-audio-bytes" {
		t.Fatalf("inline audio not captured: %+v", result.Inline)
	}
	if result.Inline[0].ContentType != "audio/mpeg" {
		t.Errorf("content type = %q", result.Inline[0].ContentType)
	}
	if len(result.Raw) != 0 {
		t.Error("Raw must stay empty until the bytes are stored")
	}
}

// The caller's voice wins over the model's pinned default, which in turn wins
// over the sample voice.
func TestElevenLabsVoicePrecedence(t *testing.T) {
	cases := []struct {
		name string
		req  *MediaRequest
		want string
	}{
		{"caller wins", &MediaRequest{Voice: "caller", AdapterParams: map[string]any{"voice_id": "pinned"}}, "caller"},
		{"pinned default", &MediaRequest{AdapterParams: map[string]any{"voice_id": "pinned"}}, "pinned"},
		{"sample voice", &MediaRequest{}, elevenLabsDefaultVoice},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := elevenLabsVoice(tc.req); got != tc.want {
				t.Errorf("voice = %q, want %q", got, tc.want)
			}
		})
	}
}

// voice_id belongs in the URL, so it must never be merged into the body.
func TestElevenLabsDoesNotSendVoiceIDInBody(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")

	adapter, upstream := splitAdapterParams(map[string]any{
		"voice_id":       "pinned-voice",
		"language_code":  "en",
		"voice_settings": map[string]any{"stability": 0.5},
	})
	if _, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:         "eleven_multilingual_v2",
		Prompt:        "hi",
		AdapterParams: adapter,
		ExtraParams:   upstream,
	}); err != nil {
		t.Fatal(err)
	}
	if stub.path != "/v1/text-to-speech/pinned-voice" {
		t.Errorf("pinned voice not used in the path: %q", stub.path)
	}
	if _, leaked := stub.body["voice_id"]; leaked {
		t.Errorf("voice_id leaked into the body: %v", stub.body)
	}
	// A model's genuine upstream params still travel
	if stub.body["language_code"] != "en" || stub.body["voice_settings"] == nil {
		t.Errorf("model params not forwarded: %v", stub.body)
	}
}

func TestElevenLabsRoutesSoundModelsToSoundGeneration(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")

	if _, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:   "eleven_text_to_sound_v2",
		Prompt:  "rain on a tin roof",
		Seconds: 12,
	}); err != nil {
		t.Fatal(err)
	}
	if stub.path != "/v1/sound-generation" {
		t.Errorf("path = %q, want the sound-effects endpoint", stub.path)
	}
	if stub.body["duration_seconds"] != float64(12) {
		t.Errorf("duration_seconds = %v", stub.body["duration_seconds"])
	}
}

// Sound effects only accept 0.5–30s, so a length outside that is left off and
// the model auto-detects instead of the request 422ing.
func TestElevenLabsOmitsOutOfRangeSoundDuration(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")

	if _, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:   "eleven_text_to_sound_v2",
		Prompt:  "long ambience",
		Seconds: 120,
	}); err != nil {
		t.Fatal(err)
	}
	if _, sent := stub.body["duration_seconds"]; sent {
		t.Errorf("an out-of-range duration must not be forwarded: %v", stub.body)
	}
}

func TestElevenLabsMusicFoldsLyricsIntoPrompt(t *testing.T) {
	stub := newElevenLabsStub(t, "audio/mpeg")
	instrumental := false

	result, err := (&ElevenLabsProvider{}).GenerateMusic(stub.provider(), &MediaRequest{
		Model:        "music_v2",
		Prompt:       "warm lo-fi",
		Lyrics:       "city lights",
		Seconds:      45,
		Instrumental: &instrumental,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.path != "/v1/music" {
		t.Errorf("path = %q", stub.path)
	}
	prompt, _ := stub.body["prompt"].(string)
	if !strings.Contains(prompt, "warm lo-fi") || !strings.Contains(prompt, "city lights") {
		t.Errorf("lyrics should be folded into the prompt, got %q", prompt)
	}
	if stub.body["music_length_ms"] != float64(45000) {
		t.Errorf("music_length_ms = %v, want 45000", stub.body["music_length_ms"])
	}
	if stub.body["force_instrumental"] != false {
		t.Errorf("force_instrumental: false was dropped: %v", stub.body)
	}
	// The requested length is what a per-second price multiplies
	if result.Seconds != 45 {
		t.Errorf("billable seconds = %v, want 45", result.Seconds)
	}
}

func TestElevenLabsMusicLengthIsClamped(t *testing.T) {
	cases := map[float64]int{0: 0, 1: 3000, 45: 45000, 900: 600000}
	for seconds, want := range cases {
		if got := elevenLabsMusicLengthMS(seconds); got != want {
			t.Errorf("elevenLabsMusicLengthMS(%v) = %d, want %d", seconds, got, want)
		}
	}
}

func TestElevenLabsOutputFormatMapping(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"mp3":           "mp3_44100_128",
		"wav":           "wav_44100",
		"opus":          "opus_48000_128",
		"mp3_44100_192": "mp3_44100_192", // already precise, passed through
	}
	for input, want := range cases {
		if got := elevenLabsOutputFormat(input); got != want {
			t.Errorf("elevenLabsOutputFormat(%q) = %q, want %q", input, got, want)
		}
	}
	for format, want := range map[string]string{
		"wav_44100":  "audio/wav",
		"opus_48000": "audio/opus",
		"":           "audio/mpeg",
		"pcm_44100":  "application/octet-stream",
	} {
		if got := elevenLabsContentType(format); got != want {
			t.Errorf("elevenLabsContentType(%q) = %q, want %q", format, got, want)
		}
	}
}

// The docs promise application/octet-stream, so the requested codec is the
// better guide to what the bytes are.
func TestElevenLabsFallsBackToRequestedCodecForContentType(t *testing.T) {
	stub := newElevenLabsStub(t, "application/octet-stream")

	result, err := (&ElevenLabsProvider{}).GenerateAudio(stub.provider(), &MediaRequest{
		Model:          "eleven_multilingual_v2",
		Prompt:         "hi",
		ResponseFormat: "wav",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.query != "output_format=wav_44100" {
		t.Errorf("output_format query = %q", stub.query)
	}
	if result.Inline[0].ContentType != "audio/wav" {
		t.Errorf("content type = %q, want audio/wav", result.Inline[0].ContentType)
	}
}

func TestElevenLabsSurfacesUpstreamErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"detail":{"status":"invalid_api_key","message":"Invalid API key"}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeElevenLabs, Key: "bad", BaseURL: server.URL}
	_, err := (&ElevenLabsProvider{}).GenerateAudio(p, &MediaRequest{Model: "eleven_multilingual_v2", Prompt: "hi"})
	if err == nil {
		t.Fatal("a 401 must be an error")
	}
	upstream, ok := err.(*UpstreamError)
	if !ok || upstream.Status != http.StatusUnauthorized {
		t.Fatalf("expected a parsed upstream error, got %#v", err)
	}
	if !strings.Contains(upstream.Message, "Invalid API key") {
		t.Errorf("message should carry the upstream detail, got %q", upstream.Message)
	}
}

func TestElevenLabsRejectsChat(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeElevenLabs}
	if _, err := (&ElevenLabsProvider{}).Send(p, &ChatRequest{}); err == nil {
		t.Error("chat must be refused so routing falls through")
	}
}

func TestElevenLabsResolvesThroughProviderDispatch(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeElevenLabs, APIType: model.APITypeOther}
	adapter := GetProvider(p)
	if _, ok := adapter.(*ElevenLabsProvider); !ok {
		t.Fatalf("dispatch returned %T", adapter)
	}
	for name, satisfied := range map[string]bool{
		"AudioProvider":         func() bool { _, ok := adapter.(AudioProvider); return ok }(),
		"MusicProvider":         func() bool { _, ok := adapter.(MusicProvider); return ok }(),
		"AudioTaskSubmitter":    func() bool { _, ok := adapter.(AudioTaskSubmitter); return ok }(),
		"MusicTaskSubmitter":    func() bool { _, ok := adapter.(MusicTaskSubmitter); return ok }(),
		"StorageBackedProvider": func() bool { _, ok := adapter.(StorageBackedProvider); return ok }(),
	} {
		if !satisfied {
			t.Errorf("ElevenLabs adapter does not implement %s", name)
		}
	}
	// No base URL configured falls back to the official host
	if got := (&model.Provider{Type: model.ProviderTypeElevenLabs}).DefaultBaseURL(); got != "https://api.elevenlabs.io" {
		t.Errorf("default base URL = %q", got)
	}
}
