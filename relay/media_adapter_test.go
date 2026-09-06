package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func decodeBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("invalid request body %s: %v", body, err)
	}
	return out
}

func TestFalMediaRequestForwardsOnlyWhatTheCallerSet(t *testing.T) {
	seed := 7
	instrumental := true
	upstreamModel, body, err := falBuildMediaRequest(&MediaRequest{
		Model:        "fal-ai/minimax-music",
		Prompt:       "warm lo-fi",
		Lyrics:       "city lights",
		Seconds:      30,
		Seed:         &seed,
		Instrumental: &instrumental,
	})
	if err != nil {
		t.Fatal(err)
	}
	if upstreamModel != "fal-ai/minimax-music" {
		t.Errorf("upstream model = %q", upstreamModel)
	}
	input := decodeBody(t, body)
	if input["prompt"] != "warm lo-fi" || input["lyrics"] != "city lights" {
		t.Errorf("prompt/lyrics not forwarded: %v", input)
	}
	if input["duration"] != float64(30) || input["seed"] != float64(7) || input["instrumental"] != true {
		t.Errorf("duration/seed/instrumental not forwarded: %v", input)
	}
	// Nothing the caller left unset may appear
	for _, absent := range []string{"voice", "output_format", "reference_audio_url"} {
		if _, ok := input[absent]; ok {
			t.Errorf("%s was forwarded despite being unset", absent)
		}
	}
}

func TestFalMiniMaxMusic3FillsRequiredLyricsFromPrompt(t *testing.T) {
	_, body, err := falBuildMediaRequest(&MediaRequest{
		Model:  "minimax/music-3",
		Prompt: "a country folk song about family",
	})
	if err != nil {
		t.Fatal(err)
	}
	input := decodeBody(t, body)
	if input["prompt"] != "a country folk song about family" {
		t.Errorf("prompt = %v", input["prompt"])
	}
	if input["lyrics"] != "[verse]\na country folk song about family" {
		t.Errorf("generated lyrics = %v", input["lyrics"])
	}
}

func TestFalMiniMaxMusic3KeepsExplicitLyrics(t *testing.T) {
	_, body, err := falBuildMediaRequest(&MediaRequest{
		Model:  "/minimax/music-3/",
		Prompt: "warm acoustic folk",
		Lyrics: "[verse]\nHome is where the light stays on",
	})
	if err != nil {
		t.Fatal(err)
	}
	if input := decodeBody(t, body); input["lyrics"] != "[verse]\nHome is where the light stays on" {
		t.Errorf("explicit lyrics were replaced: %v", input)
	}
}

func TestFalDoesNotFillLyricsForOtherModels(t *testing.T) {
	_, body, err := falBuildMediaRequest(&MediaRequest{
		Model:  "other/music-model",
		Prompt: "ambient instrumental",
	})
	if err != nil {
		t.Fatal(err)
	}
	if input := decodeBody(t, body); input["lyrics"] != nil {
		t.Errorf("unexpected generated lyrics: %v", input)
	}
}

// TTS models take the prompt under "text" and the reference clip under their
// own name, which is what the field overrides exist for.
func TestFalMediaRequestHonorsFieldOverrides(t *testing.T) {
	_, body, err := falBuildMediaRequest(&MediaRequest{
		Model:     "fal-ai/elevenlabs/tts",
		Prompt:    "hello there",
		AudioList: []string{"https://x/ref.mp3"},
		AdapterParams: map[string]any{
			"prompt_field": "text",
			"audio_field":  "audio_url",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	input := decodeBody(t, body)
	if input["text"] != "hello there" {
		t.Errorf("prompt_field override ignored: %v", input)
	}
	if _, ok := input["prompt"]; ok {
		t.Error("the default prompt field should not be sent when overridden")
	}
	if input["audio_url"] != "https://x/ref.mp3" {
		t.Errorf("audio_field override ignored: %v", input)
	}
}

// A reference track switches to the configured audio-to-audio model, the same
// way a source frame switches a video model.
func TestFalMediaRequestSwitchesToEditModel(t *testing.T) {
	upstreamModel, body, err := falBuildMediaRequest(&MediaRequest{
		Model:     "fal-ai/minimax-music",
		Prompt:    "cover it",
		EditModel: "fal-ai/minimax-music/upload-to-music",
		AudioList: []string{"https://x/ref.mp3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if upstreamModel != "fal-ai/minimax-music/upload-to-music" {
		t.Errorf("upstream model = %q, want the edit model", upstreamModel)
	}
	if input := decodeBody(t, body); input["reference_audio_url"] != "https://x/ref.mp3" {
		t.Errorf("reference track not forwarded: %v", input)
	}
}

func TestFalMediaRequestMergesExtraParams(t *testing.T) {
	_, body, err := falBuildMediaRequest(&MediaRequest{
		Model:       "fal-ai/stable-audio",
		Prompt:      "rain",
		ExtraParams: map[string]any{"steps": 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if input := decodeBody(t, body); input["steps"] != float64(100) {
		t.Errorf("extra params not merged: %v", input)
	}
}

func TestReplicateMediaInputTranslatesRequest(t *testing.T) {
	seed := 3
	upstreamModel, input := replicateMediaInput(&MediaRequest{
		Model:   "meta/musicgen",
		Prompt:  "acoustic folk",
		Seconds: 20,
		Seed:    &seed,
	})
	if upstreamModel != "meta/musicgen" {
		t.Errorf("upstream model = %q", upstreamModel)
	}
	if input["prompt"] != "acoustic folk" || input["duration"] != float64(20) || input["seed"] != 3 {
		t.Errorf("unexpected prediction input: %v", input)
	}
	if _, ok := input["voice"]; ok {
		t.Error("unset fields must not be forwarded")
	}
}

func TestReplicateMediaInputHonorsFieldOverrides(t *testing.T) {
	_, input := replicateMediaInput(&MediaRequest{
		Model:     "suno-ai/bark",
		Prompt:    "hello",
		AudioList: []string{"https://x/ref.wav"},
		AdapterParams: map[string]any{
			"prompt_field":   "text",
			"audio_field":    "audio_prompt",
			"duration_field": "max_length",
		},
	})
	if input["text"] != "hello" || input["audio_prompt"] != "https://x/ref.wav" {
		t.Errorf("field overrides ignored: %v", input)
	}
}

func TestKieMediaInputSplitsStyleFromLyrics(t *testing.T) {
	instrumental := false
	upstreamModel, input := kieMediaInput(&MediaRequest{
		Model:        "suno/v5",
		Prompt:       "dream pop",
		Lyrics:       "the tide comes in",
		Instrumental: &instrumental,
		Seconds:      60,
	})
	if upstreamModel != "suno/v5" {
		t.Errorf("upstream model = %q", upstreamModel)
	}
	if input["prompt"] != "dream pop" || input["lyrics"] != "the tide comes in" {
		t.Errorf("style and lyrics not sent separately: %v", input)
	}
	// false is a meaningful value here, so the pointer must survive as one
	if input["instrumental"] != false {
		t.Errorf("instrumental: false was dropped: %v", input)
	}
	if input["duration"] != float64(60) {
		t.Errorf("duration = %v", input["duration"])
	}
	if _, ok := input["voice"]; ok {
		t.Error("unset fields must not be forwarded")
	}
}

func TestKieMediaInputSwitchesToEditModel(t *testing.T) {
	upstreamModel, input := kieMediaInput(&MediaRequest{
		Model:         "suno/v5",
		Prompt:        "cover it",
		EditModel:     "suno/v5-cover",
		AudioList:     []string{"https://x/ref.mp3"},
		AdapterParams: map[string]any{"audio_field": "uploadUrl"},
	})
	if upstreamModel != "suno/v5-cover" {
		t.Errorf("upstream model = %q, want the edit model", upstreamModel)
	}
	if input["uploadUrl"] != "https://x/ref.mp3" {
		t.Errorf("audio_field override ignored: %v", input)
	}
}

// MiniMax's media APIs live under /v1 on the bare host, while the provider's
// base URL points at whichever chat dialect it was configured for.
func TestMiniMaxAPIBaseStripsDialectSuffix(t *testing.T) {
	cases := map[string]string{
		"https://api.minimax.io/anthropic":  "https://api.minimax.io",
		"https://api.minimax.io/anthropic/": "https://api.minimax.io",
		"https://api.minimax.io/v1":         "https://api.minimax.io",
		"https://proxy.example.com":         "https://proxy.example.com",
	}
	for base, want := range cases {
		got := minimaxAPIBase(&model.Provider{Type: model.ProviderTypeMiniMax, BaseURL: base})
		if got != want {
			t.Errorf("minimaxAPIBase(%q) = %q, want %q", base, got, want)
		}
	}
	// No configured base URL falls back to the provider default
	if got := minimaxAPIBase(&model.Provider{Type: model.ProviderTypeMiniMax}); got != "https://api.minimax.io" {
		t.Errorf("default base = %q", got)
	}
}

func TestMiniMaxBodiesMatchEachAPI(t *testing.T) {
	speech := minimaxSpeechBody(&MediaRequest{Model: "speech-02-hd", Prompt: "hello", Voice: "male-qn-qingse"})
	if speech["text"] != "hello" {
		t.Errorf("speech takes the prompt as text: %v", speech)
	}
	voice, ok := speech["voice_setting"].(map[string]any)
	if !ok || voice["voice_id"] != "male-qn-qingse" {
		t.Errorf("voice not mapped to voice_setting: %v", speech)
	}

	music := minimaxMusicBody(&MediaRequest{Model: "music-1.5", Prompt: "lo-fi", Lyrics: "words"})
	if music["prompt"] != "lo-fi" || music["lyrics"] != "words" {
		t.Errorf("music body = %v", music)
	}
	if _, ok := music["text"]; ok {
		t.Error("music must not send the speech endpoint's text field")
	}
}

// Wrapping MiniMax for media must not change which adapter serves its chat.
func TestGetProviderWrapsMiniMaxWithoutChangingChat(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeMiniMax, APIType: model.APITypeAnthropic}
	adapter, ok := GetProvider(p).(*MiniMaxProvider)
	if !ok {
		t.Fatalf("MiniMax should resolve to the MiniMax adapter, got %T", GetProvider(p))
	}
	if _, ok := adapter.chat.(*AnthropicProvider); !ok {
		t.Errorf("chat should stay on the Anthropic adapter, got %T", adapter.chat)
	}

	p.APIType = model.APITypeOpenAI
	adapter = GetProvider(p).(*MiniMaxProvider)
	if _, ok := adapter.chat.(*OpenAIProvider); !ok {
		t.Errorf("chat should follow api_type, got %T", adapter.chat)
	}

	// Every other provider type is untouched by the wrapper
	if _, ok := GetProvider(&model.Provider{Type: model.ProviderTypeFal, APIType: model.APITypeOther}).(*FalProvider); !ok {
		t.Error("non-MiniMax providers must not be wrapped")
	}
}

// End-to-end through the fal adapter: request translation, response parsing
// and the billable duration a per-second price multiplies.
func TestFalAudioGenerationEndToEnd(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{"audio":{"url":"https://v3.fal.media/out.mp3"}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeFal, Key: "k", BaseURL: server.URL}
	req := &MediaRequest{
		Model:         "fal-ai/stable-audio",
		Prompt:        "rain on a tin roof",
		ExtraParams:   map[string]any{"steps": 100},
		AdapterParams: map[string]any{"default_seconds": float64(10)},
	}
	result, err := (&FalProvider{}).GenerateAudio(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if gotBody["prompt"] != "rain on a tin roof" || gotBody["steps"] != float64(100) {
		t.Errorf("request not translated: %v", gotBody)
	}
	if _, leaked := gotBody["default_seconds"]; leaked {
		t.Errorf("billing directive leaked upstream: %v", gotBody)
	}
	if result.Count != 1 || result.Seconds != 10 {
		t.Errorf("result = (count %d, seconds %v), want (1, 10)", result.Count, result.Seconds)
	}
	// 10s × $0.005/s = $0.05
	if cost := mediaAmountMicroUSD(result.Count, mediaDuration(*req, result), 0, 5_000); cost != 50_000 {
		t.Errorf("cost = %d µ$, want 50000", cost)
	}
}

// MiniMax answers HTTP 200 for logical failures, so base_resp is what decides.
func TestMiniMaxReportsBaseRespFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"base_resp":{"status_code":1004,"status_msg":"invalid api key"}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeMiniMax, Key: "k", BaseURL: server.URL}
	_, err := (&MiniMaxProvider{chat: &OpenAIProvider{}}).GenerateMusic(p, &MediaRequest{Model: "music-1.5", Prompt: "lo-fi"})
	if err == nil {
		t.Fatal("a non-zero base_resp status must be an error")
	}
	if !strings.Contains(err.Error(), "invalid api key") {
		t.Errorf("error should carry the upstream message, got %v", err)
	}
}

func TestMiniMaxMusicEndToEnd(t *testing.T) {
	var gotBody map[string]any
	var gotPath, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		json.NewDecoder(r.Body).Decode(&gotBody)
		w.Write([]byte(`{"data":{"audio":"https://cdn.minimax.io/t.mp3","status":2},"extra_info":{"audio_length":32500},"base_resp":{"status_code":0,"status_msg":"success"}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeMiniMax, Key: "k", BaseURL: server.URL}
	req := &MediaRequest{
		Model:         "music-1.5",
		Prompt:        "warm lo-fi",
		Lyrics:        "city lights",
		AdapterParams: map[string]any{"group_id": "g-42"},
	}
	result, err := (&MiniMaxProvider{chat: &OpenAIProvider{}}).GenerateMusic(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/music_generation" {
		t.Errorf("path = %q", gotPath)
	}
	if gotQuery != "GroupId=g-42" {
		t.Errorf("group id should travel in the query, got %q", gotQuery)
	}
	if _, leaked := gotBody["group_id"]; leaked {
		t.Errorf("group_id must not be sent in the body: %v", gotBody)
	}
	// The gateway's contract is a hosted URL, so it always asks for one
	if gotBody["output_format"] != "url" {
		t.Errorf("output_format = %v, want url", gotBody["output_format"])
	}
	// The reported length beats anything the caller guessed
	if result.Seconds != 32.5 || result.Count != 1 {
		t.Errorf("result = (count %d, seconds %v), want (1, 32.5)", result.Count, result.Seconds)
	}
}

// Without a URL there is nothing to hand back, and silently succeeding would
// store an unusable result on the task.
func TestMiniMaxRejectsInlineAudioData(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"audio":"ffd8ffe000104a46","status":2},"base_resp":{"status_code":0}}`))
	}))
	defer server.Close()

	p := &model.Provider{Type: model.ProviderTypeMiniMax, Key: "k", BaseURL: server.URL}
	_, err := (&MiniMaxProvider{chat: &OpenAIProvider{}}).GenerateAudio(p, &MediaRequest{Model: "speech-02-hd", Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "rather than a URL") {
		t.Errorf("hex-encoded audio should be reported clearly, got %v", err)
	}
}

// Routing skips adapters that do not serve a family, so the ones that do have
// to satisfy the interfaces.
func TestAdaptersImplementTheMediaInterfaces(t *testing.T) {
	for name, adapter := range map[string]Provider{
		"fal":       &FalProvider{},
		"replicate": &ReplicateProvider{},
		"kie":       &KieProvider{},
		"minimax":   &MiniMaxProvider{chat: &OpenAIProvider{}},
	} {
		if _, ok := adapter.(AudioProvider); !ok {
			t.Errorf("%s does not implement AudioProvider", name)
		}
		if _, ok := adapter.(MusicProvider); !ok {
			t.Errorf("%s does not implement MusicProvider", name)
		}
		if _, ok := adapter.(AudioTaskSubmitter); !ok {
			t.Errorf("%s does not implement AudioTaskSubmitter", name)
		}
		if _, ok := adapter.(MusicTaskSubmitter); !ok {
			t.Errorf("%s does not implement MusicTaskSubmitter", name)
		}
	}
	// Adapters with no audio support must stay unroutable for it
	if _, ok := Provider(&AnthropicProvider{}).(AudioProvider); ok {
		t.Error("the Anthropic adapter must not claim audio support")
	}
}
