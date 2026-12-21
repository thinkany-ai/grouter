package relay

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/grouter/grouter/model"
)

func withFastTokenRouterPolling(t *testing.T) {
	t.Helper()
	oldInterval := tokenRouterPollInterval
	tokenRouterPollInterval = time.Millisecond
	t.Cleanup(func() {
		tokenRouterPollInterval = oldInterval
	})
}

func TestTokenRouterProviderRegistrationAndChatDelegation(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeTokenRouter, APIType: model.APITypeOther}
	if !model.IsModelProviderType(model.ProviderTypeTokenRouter) {
		t.Fatal("ProviderTypeTokenRouter should be a valid model provider type")
	}
	if got := p.DefaultBaseURL(); got != "https://api.tokenrouter.cheap" {
		t.Fatalf("DefaultBaseURL = %q", got)
	}
	if got := model.ProviderTypeName(model.ProviderTypeTokenRouter); got != "TokenRouter" {
		t.Fatalf("ProviderTypeName = %q", got)
	}
	adapter := GetProvider(p)
	tr, ok := adapter.(*TokenRouterProvider)
	if !ok {
		t.Fatalf("GetProvider returned %T, want *TokenRouterProvider", adapter)
	}
	if _, ok := tr.chatAdapter().(*OpenAIProvider); !ok {
		t.Fatalf("default chatAdapter = %T, want *OpenAIProvider", tr.chatAdapter())
	}

	anth := GetProvider(&model.Provider{Type: model.ProviderTypeTokenRouter, APIType: model.APITypeAnthropic}).(*TokenRouterProvider)
	if _, ok := anth.chatAdapter().(*AnthropicProvider); !ok {
		t.Fatalf("anthropic chatAdapter = %T, want *AnthropicProvider", anth.chatAdapter())
	}

	if _, ok := adapter.(VideoProvider); !ok {
		t.Fatal("TokenRouterProvider must implement VideoProvider")
	}
	if _, ok := adapter.(VideoTaskSubmitter); !ok {
		t.Fatal("TokenRouterProvider must implement VideoTaskSubmitter")
	}
	if _, ok := adapter.(ImageProvider); !ok {
		t.Fatal("TokenRouterProvider must implement ImageProvider")
	}
	if _, ok := adapter.(ImageTaskSubmitter); !ok {
		t.Fatal("TokenRouterProvider must implement ImageTaskSubmitter")
	}
	if _, ok := adapter.(AudioProvider); !ok {
		t.Fatal("TokenRouterProvider must implement AudioProvider")
	}
	if _, ok := adapter.(AudioTaskSubmitter); !ok {
		t.Fatal("TokenRouterProvider must implement AudioTaskSubmitter")
	}
}

func TestTokenRouterSeedanceVideoAndDelayedMetadataURL(t *testing.T) {
	withFastTokenRouterPolling(t)

	polls := 0
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tr-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Idempotency-Key") == "" {
			t.Error("missing Idempotency-Key header")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "seedance-2.0" || body["duration"] != float64(6) {
			t.Errorf("body = %#v", body)
		}
		if body["ratio"] != "16:9" || body["resolution"] != "720p" || body["generate_audio"] != false {
			t.Errorf("ratio/resolution/generate_audio mismatch: %#v", body)
		}
		if _, hasAspectRatio := body["aspect_ratio"]; hasAspectRatio {
			t.Errorf("unexpected aspect_ratio key (TokenRouter expects ratio): %#v", body)
		}
		refs, ok := body["referenceImages"].([]any)
		if !ok || len(refs) != 1 || refs[0] != "https://example.com/first.jpg" {
			t.Errorf("seedance-2.0 single image should map to referenceImages: %#v", body)
		}
		w.Write([]byte(`{"id":"task_sd_1","status":"queued"}`))
	})

	mux.HandleFunc("/v1/videos/task_sd_1", func(w http.ResponseWriter, r *http.Request) {
		polls++
		switch polls {
		case 1:
			w.Write([]byte(`{"id":"task_sd_1","status":"in_progress"}`))
		case 2:
			// Completed before metadata.url arrives: adapter must keep polling.
			w.Write([]byte(`{"id":"task_sd_1","status":"completed","metadata":{}}`))
		default:
			w.Write([]byte(`{"id":"task_sd_1","status":"completed","metadata":{"url":"https://cdn.tokenrouter.cheap/sd.mp4","duration":6}}`))
		}
	})

	p := &model.Provider{Type: model.ProviderTypeTokenRouter, Key: "tr-secret", BaseURL: server.URL + "/v1"}
	genAudio := false
	req := &VideoRequest{
		Model:         "seedance-2.0",
		Prompt:        "Slow camera push in",
		Seconds:       6,
		Size:          "1280x720",
		Resolution:    "720P",
		GenerateAudio: &genAudio,
		ImageList:     []string{"https://example.com/first.jpg"},
	}

	res, err := (&TokenRouterProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if polls != 3 {
		t.Fatalf("polls = %d, want 3 (including delayed metadata.url retry)", polls)
	}
	if res.VideoCount != 1 || res.Seconds != 6 {
		t.Fatalf("result = count:%d seconds:%v", res.VideoCount, res.Seconds)
	}
	if u := firstMediaURL(string(res.Raw)); u != "https://cdn.tokenrouter.cheap/sd.mp4" {
		t.Fatalf("url = %q", u)
	}
}

func TestTokenRouterSeedance25ReferencesAndAutoDuration(t *testing.T) {
	withFastTokenRouterPolling(t)

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["duration"] != float64(-1) || body["ratio"] != "adaptive" || body["watermark"] != false {
			t.Errorf("seedance-2.5 params = %#v", body)
		}
		if imgs, _ := body["referenceImages"].([]any); len(imgs) != 1 || imgs[0] != "https://example.com/a.jpg" {
			t.Errorf("referenceImages = %#v", body["referenceImages"])
		}
		if vids, _ := body["referenceVideos"].([]any); len(vids) != 1 || vids[0] != "https://example.com/v.mp4" {
			t.Errorf("referenceVideos = %#v", body["referenceVideos"])
		}
		if auds, _ := body["referenceAudios"].([]any); len(auds) != 1 || auds[0] != "https://example.com/a.mp3" {
			t.Errorf("referenceAudios = %#v", body["referenceAudios"])
		}
		w.Write([]byte(`{"id":"task_sd25","status":"completed","metadata":{"url":"https://cdn.tokenrouter.cheap/sd25.mp4","duration":10}}`))
	})

	req := &VideoRequest{
		Model:              "seedance-2.5",
		Prompt:             "Follow motion",
		AspectRatio:        "adaptive",
		Resolution:         "480p",
		ReferenceImageList: []string{"https://example.com/a.jpg"},
		ReferenceVideoList: []string{"https://example.com/v.mp4"},
		ReferenceAudioList: []string{"https://example.com/a.mp3"},
		ExtraParams:        map[string]any{"duration": float64(-1), "watermark": false},
	}
	if err := applyVideoDefaultDuration(&req.Seconds, req.ExtraParams); err != nil {
		t.Fatalf("applyVideoDefaultDuration rejected -1: %v", err)
	}
	if req.Seconds != 0 || req.ExtraParams["duration"] != float64(-1) {
		t.Fatalf("-1 duration should remain in ExtraParams: seconds=%v extra=%#v", req.Seconds, req.ExtraParams)
	}

	p := &model.Provider{Type: model.ProviderTypeTokenRouter, Key: "k", BaseURL: server.URL}
	res, err := (&TokenRouterProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.Seconds != 10 {
		t.Fatalf("seconds = %v, want 10 (from metadata.duration)", res.Seconds)
	}
}

func TestTokenRouterMiniMaxH3AndRegionalSeedanceKeyframes(t *testing.T) {
	genAudio := true

	// MiniMax-H3: normalizes 768p -> 768P, uses first_image/last_image, omits generate_audio.
	h3Payload, _ := buildTokenRouterVideoPayload("MiniMax-H3", &VideoRequest{
		Model:         "MiniMax-H3",
		Prompt:        "Morning city",
		Seconds:       4,
		Resolution:    "768p",
		ImageList:     []string{"https://example.com/start.png"},
		LastFrame:     "https://example.com/end.png",
		GenerateAudio: &genAudio,
	})
	if h3Payload["resolution"] != "768P" {
		t.Errorf("MiniMax-H3 resolution = %v, want 768P", h3Payload["resolution"])
	}
	if h3Payload["first_image"] != "https://example.com/start.png" || h3Payload["last_image"] != "https://example.com/end.png" {
		t.Errorf("MiniMax-H3 frames = %#v", h3Payload)
	}
	if _, hasAudio := h3Payload["generate_audio"]; hasAudio {
		t.Errorf("MiniMax-H3 must not receive generate_audio: %#v", h3Payload)
	}

	// Regional Seedance (-global): single first_image_url maps to first_image.
	regPayload, _ := buildTokenRouterVideoPayload("seedance-2.0-global", &VideoRequest{
		Model:      "seedance-2.0-global",
		Prompt:     "Sunrise",
		Seconds:    5,
		Resolution: "720p",
		ImageList:  []string{"https://example.com/start.png"},
	})
	if regPayload["first_image"] != "https://example.com/start.png" {
		t.Errorf("regional seedance first_image = %#v", regPayload)
	}
	if _, hasRefs := regPayload["referenceImages"]; hasRefs {
		t.Errorf("regional seedance single frame should use first_image, not referenceImages: %#v", regPayload)
	}
}

func TestTokenRouterKlingVideo(t *testing.T) {
	withFastTokenRouterPolling(t)

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/video/generate", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "kling-4-5-preview" || body["resolution"] != "480p" || body["duration"] != float64(4) {
			t.Errorf("kling body = %#v", body)
		}
		if body["audio"] != false {
			t.Errorf("kling audio = %#v, want false", body["audio"])
		}
		if _, hasRatio := body["aspect_ratio"]; hasRatio {
			t.Errorf("kling with images must omit aspect_ratio: %#v", body)
		}
		imgs := body["images"].([]any)
		if len(imgs) != 2 {
			t.Fatalf("kling images len = %d, want 2", len(imgs))
		}
		if imgs[0].(map[string]any)["usage"] != "first_frame" || imgs[1].(map[string]any)["usage"] != "last_frame" {
			t.Errorf("kling images = %#v", imgs)
		}
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"task_kling_1","status":"queued"}`))
	})
	mux.HandleFunc("/v1/video/tasks/task_kling_1", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"task_kling_1","status":"completed","outputs":["https://cdn.tokenrouter.cheap/kling.mp4"]}`))
	})

	p := &model.Provider{Type: model.ProviderTypeTokenRouter, Key: "k", BaseURL: server.URL}
	audio := false
	res, err := (&TokenRouterProvider{}).GenerateVideo(p, &VideoRequest{
		Model:         "kling-4-5-preview",
		Prompt:        "Move from bookstore to greenhouse",
		Seconds:       4,
		Resolution:    "480p",
		AspectRatio:   "16:9",
		GenerateAudio: &audio,
		ImageList:     []string{"https://example.com/first.jpg"},
		LastFrame:     "https://example.com/last.jpg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if u := firstMediaURL(string(res.Raw)); u != "https://cdn.tokenrouter.cheap/kling.mp4" {
		t.Fatalf("kling url = %q", u)
	}
}

func TestTokenRouterImageAsyncAndMidjourney(t *testing.T) {
	withFastTokenRouterPolling(t)

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if r.Header.Get("Idempotency-Key") == "" {
			t.Error("missing Idempotency-Key")
		}
		if body["model"] == "midjourney-v8-2" {
			if r.Header.Get("Prefer") != "" {
				t.Errorf("midjourney should not require Prefer header, got %q", r.Header.Get("Prefer"))
			}
			for _, forbidden := range []string{"size", "quality", "response_format"} {
				if _, exists := body[forbidden]; exists {
					t.Errorf("midjourney must omit %q: %#v", forbidden, body)
				}
			}
			imgs := body["images"].([]any)
			if len(imgs) != 1 || imgs[0].(map[string]any)["url"] != "https://example.com/ref.png" {
				t.Errorf("midjourney images = %#v", body["images"])
			}
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"task_mj","status":"queued"}`))
			return
		}

		if r.Header.Get("Prefer") != "respond-async" {
			t.Errorf("Prefer = %q, want respond-async", r.Header.Get("Prefer"))
		}
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"task_gptimg","status":"queued","poll_url":"/v1/images/generations/task_gptimg"}`))
	})

	mux.HandleFunc("/v1/images/generations/task_gptimg", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"task_gptimg","status":"completed","result_url":"/v1/images/generations/task_gptimg/content"}`))
	})
	mux.HandleFunc("/v1/images/generations/task_gptimg/content", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"created":1750000000,"data":[{"url":"https://cdn.tokenrouter.cheap/img.png"}],"usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}`))
	})
	mux.HandleFunc("/v1/video/tasks/task_mj", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"task_mj","status":"completed","outputs":["https://cdn.tr/1.png","https://cdn.tr/2.png","https://cdn.tr/3.png","https://cdn.tr/4.png"]}`))
	})

	p := &model.Provider{Type: model.ProviderTypeTokenRouter, Key: "k", BaseURL: server.URL}
	tr := &TokenRouterProvider{}

	// 1) Standard async GPT Image 2
	res1, err := tr.GenerateImage(p, &ImageRequest{Model: "gpt-image-2", Prompt: "dashboard", Size: "1024x1024", Quality: "low"})
	if err != nil {
		t.Fatal(err)
	}
	if res1.ImageCount != 1 || res1.Usage == nil || res1.Usage.TotalTokens != 30 {
		t.Fatalf("gpt-image-2 result = %+v", res1)
	}

	// 2) Midjourney V8.2
	res2, err := tr.GenerateImage(p, &ImageRequest{
		Model:          "midjourney-v8-2",
		Prompt:         "koi pond --ar 16:9",
		Size:           "1024x1024",
		Quality:        "high",
		ResponseFormat: "url",
		ImageList:      []string{"https://example.com/ref.png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.ImageCount != 4 {
		t.Fatalf("midjourney ImageCount = %d, want 4", res2.ImageCount)
	}
}

func TestTokenRouterSpeechAudio(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "speech-2.8-turbo" || body["input"] != "你好" || body["voice"] != "alloy" {
			t.Errorf("speech body = %#v", body)
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Write([]byte("fake-mp3-bytes"))
	})

	p := &model.Provider{Type: model.ProviderTypeTokenRouter, Key: "k", BaseURL: server.URL}
	res, err := (&TokenRouterProvider{}).GenerateAudio(p, &MediaRequest{
		Model:  "speech-2.8-turbo",
		Prompt: "你好",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Count != 1 || len(res.Inline) != 1 || string(res.Inline[0].Data) != "fake-mp3-bytes" {
		t.Fatalf("unexpected speech result: %+v", res)
	}
}

func TestTokenRouterTaskFailureAndSubmitOnly(t *testing.T) {
	withFastTokenRouterPolling(t)

	polled := false
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["prompt"] == "submit-only" {
			w.Write([]byte(`{"id":"task_sub","status":"queued"}`))
			return
		}
		w.Write([]byte(`{"id":"task_err","status":"queued"}`))
	})
	mux.HandleFunc("/v1/videos/task_sub", func(w http.ResponseWriter, r *http.Request) {
		polled = true
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/v1/videos/task_err", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"task_err","status":"failed","error":{"code":"ImageDownloadFailure","message":"upstream could not fetch image"}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeTokenRouter, Key: "k", BaseURL: server.URL}
	tr := &TokenRouterProvider{}
	if err := tr.SubmitVideoTask(p, &VideoRequest{Model: "seedance-2.0-mini", Prompt: "submit-only"}); err != nil {
		t.Fatal(err)
	}
	if polled {
		t.Fatal("SubmitVideoTask must not poll")
	}

	_, err := tr.GenerateVideo(p, &VideoRequest{Model: "seedance-2.0-mini", Prompt: "fail"})
	var upstreamErr *UpstreamError
	if !errors.As(err, &upstreamErr) {
		t.Fatalf("expected *UpstreamError, got %T: %v", err, err)
	}
	if upstreamErr.Type != "ImageDownloadFailure" {
		t.Errorf("Type = %q, want ImageDownloadFailure", upstreamErr.Type)
	}
}
