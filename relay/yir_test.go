package relay

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/grouter/grouter/model"
)

func withFastYirPolling(t *testing.T) {
	t.Helper()
	oldWait := yirPollWaitSeconds
	oldInterval := yirPollInterval
	oldFileInterval := yirFilePollInterval
	yirPollWaitSeconds = 1
	yirPollInterval = time.Millisecond
	yirFilePollInterval = time.Millisecond
	t.Cleanup(func() {
		yirPollWaitSeconds = oldWait
		yirPollInterval = oldInterval
		yirFilePollInterval = oldFileInterval
	})
}

func TestYirProviderRegistrationAndDefaults(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeYir, APIType: model.APITypeOther}
	if !model.IsModelProviderType(model.ProviderTypeYir) {
		t.Fatal("ProviderTypeYir should be a valid model provider type")
	}
	if got := p.DefaultBaseURL(); got != "https://gateway.yir.ai" {
		t.Fatalf("DefaultBaseURL = %q, want https://gateway.yir.ai", got)
	}
	if got := model.ProviderTypeName(model.ProviderTypeYir); got != "Yir" {
		t.Fatalf("ProviderTypeName = %q, want Yir", got)
	}
	adapter := GetProvider(p)
	if _, ok := adapter.(*YirProvider); !ok {
		t.Fatalf("GetProvider returned %T, want *YirProvider", adapter)
	}
	if _, ok := adapter.(ImageProvider); !ok {
		t.Fatal("YirProvider must implement ImageProvider")
	}
	if _, ok := adapter.(ImageTaskSubmitter); !ok {
		t.Fatal("YirProvider must implement ImageTaskSubmitter")
	}
	if _, ok := adapter.(VideoProvider); !ok {
		t.Fatal("YirProvider must implement VideoProvider")
	}
	if _, ok := adapter.(VideoTaskSubmitter); !ok {
		t.Fatal("YirProvider must implement VideoTaskSubmitter")
	}
	if _, ok := adapter.(AudioProvider); !ok {
		t.Fatal("YirProvider must implement AudioProvider")
	}
	if _, ok := adapter.(AudioTaskSubmitter); !ok {
		t.Fatal("YirProvider must implement AudioTaskSubmitter")
	}
	if _, ok := adapter.(MusicProvider); !ok {
		t.Fatal("YirProvider must implement MusicProvider")
	}
	if _, ok := adapter.(MusicTaskSubmitter); !ok {
		t.Fatal("YirProvider must implement MusicTaskSubmitter")
	}
	if _, err := adapter.Send(p, &ChatRequest{Model: "m"}); !errors.Is(err, errYirChatUnsupported) {
		t.Fatalf("Send error = %v, want errYirChatUnsupported", err)
	}
}

func TestYirVideoTextToVideoAndPolling(t *testing.T) {
	withFastYirPolling(t)

	statusPolls := 0
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer yir-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		if key := r.Header.Get("Idempotency-Key"); key == "" {
			t.Error("missing required Idempotency-Key header")
		}
		if ref := r.Header.Get("Yir-Referral"); ref != "partner123" {
			t.Errorf("Yir-Referral = %q, want partner123", ref)
		}

		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["model"] != "bytedance/seedance-2.0" {
			t.Errorf("model = %v", body["model"])
		}
		if body["end_user"] != "user_hash_42" {
			t.Errorf("end_user = %v", body["end_user"])
		}
		if body["max_cost"] != "1.25" {
			t.Errorf("max_cost = %#v, want \"1.25\"", body["max_cost"])
		}
		routing, _ := body["routing"].(map[string]any)
		if routing["preference"] != "cost" {
			t.Errorf("routing = %#v", body["routing"])
		}

		input, _ := body["input"].(map[string]any)
		if input["type"] != "text" || input["prompt"] != "A paper boat drifting down a rain-covered street" {
			t.Errorf("input = %#v", input)
		}
		if _, hasRefs := input["references"]; hasRefs {
			t.Errorf("text mode must not send references: %#v", input)
		}

		params, _ := body["parameters"].(map[string]any)
		if params["duration"] != float64(5) || params["resolution"] != "720p" || params["aspect_ratio"] != "16:9" {
			t.Errorf("parameters = %#v", params)
		}
		if params["generate_audio"] != true || params["n"] != float64(1) || params["return_last_frame"] != true {
			t.Errorf("parameters = %#v", params)
		}
		for _, forbidden := range []string{"seed", "quality", "routing", "max_cost", "yir_referral"} {
			if _, exists := params[forbidden]; exists {
				t.Errorf("unexpected parameter %q leaked into parameters: %#v", forbidden, params)
			}
		}

		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"job_vid_1","object":"job","status":"queued","model":"bytedance/seedance-2.0"}`))
	})

	mux.HandleFunc("/v1/jobs/job_vid_1/status", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("wait") != "1" {
			t.Errorf("wait query = %q, want 1", r.URL.Query().Get("wait"))
		}
		statusPolls++
		if statusPolls == 1 {
			w.Write([]byte(`{"id":"job_vid_1","status":"running","error":null}`))
			return
		}
		w.Write([]byte(`{"id":"job_vid_1","status":"succeeded","error":null}`))
	})

	mux.HandleFunc("/v1/jobs/job_vid_1", func(w http.ResponseWriter, r *http.Request) {
		// Includes an auxiliary last-frame image alongside the video clip.
		w.Write([]byte(`{
			"id":"job_vid_1",
			"object":"job",
			"status":"succeeded",
			"parameters":{"duration":5},
			"result":{
				"availability":"available",
				"files":[
					{"url":"https://cdn.yir.ai/clip.mp4","media_type":"video/mp4","duration_ms":5000},
					{"url":"https://cdn.yir.ai/last_frame.png","media_type":"image/png"}
				]
			}
		}`))
	})

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "yir-secret", BaseURL: server.URL + "/v1"}
	genAudio := true
	n := 1
	seed := 99
	req := &VideoRequest{
		Model:         "bytedance/seedance-2.0",
		Prompt:        "A paper boat drifting down a rain-covered street",
		Seconds:       5,
		Size:          "1280x720",
		Resolution:    "720p",
		Quality:       "high",
		GenerateAudio: &genAudio,
		N:             &n,
		Seed:          &seed,
		User:          " user_hash_42 ",
		ExtraParams: map[string]any{
			"routing":           map[string]any{"preference": "cost", "fallback": true},
			"max_cost":          1.25,
			"yir_referral":      "partner123",
			"return_last_frame": true,
		},
	}

	result, err := (&YirProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.VideoCount != 1 || result.Seconds != 5 {
		t.Fatalf("result = count:%d seconds:%v, want 1 / 5", result.VideoCount, result.Seconds)
	}
	if u := firstMediaURL(string(result.Raw)); u != "https://cdn.yir.ai/clip.mp4" {
		t.Fatalf("clip url = %q, want https://cdn.yir.ai/clip.mp4", u)
	}
	if statusPolls != 2 {
		t.Fatalf("statusPolls = %d, want 2", statusPolls)
	}
}

func TestYirVideoImageToVideoWithDataURIUploadAndKeyframes(t *testing.T) {
	withFastYirPolling(t)

	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-png-bytes")
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	var uploadedBytes []byte
	var filePolls int

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/files", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") == "" {
			t.Error("file create missing Idempotency-Key")
		}
		var req struct {
			Files []struct {
				Name      string `json:"name"`
				MediaType string `json:"media_type"`
				Size      int    `json:"size"`
			} `json:"files"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if len(req.Files) != 1 || req.Files[0].MediaType != "image/png" || req.Files[0].Size != len(pngBytes) {
			t.Errorf("unexpected file plan request: %+v", req.Files)
		}
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{
			"files":[{
				"id":"file_11111111-1111-4111-8111-111111111111",
				"object":"file",
				"status":"pending_upload",
				"upload":{
					"type":"multipart",
					"parts":[{"part_number":1,"size":` + jsonInt(len(pngBytes)) + `,"url":"` + server.URL + `/upload/part1"}]
				}
			}]
		}`))
	})

	mux.HandleFunc("/upload/part1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("upload method = %s, want PUT", r.Method)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("upload part PUT must not include Authorization header")
		}
		uploadedBytes, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/v1/files/file_11111111-1111-4111-8111-111111111111/complete", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"file_11111111-1111-4111-8111-111111111111","status":"processing"}`))
	})

	mux.HandleFunc("/v1/files/file_11111111-1111-4111-8111-111111111111", func(w http.ResponseWriter, r *http.Request) {
		filePolls++
		w.Write([]byte(`{"id":"file_11111111-1111-4111-8111-111111111111","status":"ready"}`))
	})

	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		input, _ := body["input"].(map[string]any)
		if input["type"] != "image" {
			t.Errorf("input.type = %v, want image", input["type"])
		}
		refs, _ := input["references"].([]any)
		if len(refs) != 3 {
			t.Fatalf("references len = %d, want 3: %#v", len(refs), refs)
		}
		r0 := refs[0].(map[string]any)
		r1 := refs[1].(map[string]any)
		r2 := refs[2].(map[string]any)
		if r0["role"] != "first_frame" || r0["file_id"] != "file_11111111-1111-4111-8111-111111111111" {
			t.Errorf("first_frame ref = %#v", r0)
		}
		if r1["role"] != "keyframe" || r1["url"] != "https://example.com/mid.png" {
			t.Errorf("keyframe ref = %#v", r1)
		}
		if r2["role"] != "last_frame" || r2["url"] != "https://example.com/end.png" {
			t.Errorf("last_frame ref = %#v", r2)
		}
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{
			"id":"job_i2v",
			"status":"succeeded",
			"result":{"files":[{"url":"https://cdn.yir.ai/i2v.mp4","media_type":"video/mp4","duration_ms":4000}]}
		}`))
	})

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "yir-key", BaseURL: server.URL}
	req := &VideoRequest{
		Model:       "kuaishou/kling-4.0",
		Prompt:      "Smooth camera pan",
		ImageList:   []string{dataURI},
		LastFrame:   "https://example.com/end.png",
		ExtraParams: map[string]any{"keyframes": []string{"https://example.com/mid.png"}},
	}

	result, err := (&YirProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if string(uploadedBytes) != string(pngBytes) {
		t.Fatalf("uploaded bytes mismatch: got %q", string(uploadedBytes))
	}
	if filePolls != 1 {
		t.Fatalf("filePolls = %d, want 1", filePolls)
	}
	if result.Seconds != 4 {
		t.Fatalf("seconds = %v, want 4 (from duration_ms)", result.Seconds)
	}
}

func TestYirVideoReferenceToVideoAndAutoDuration(t *testing.T) {
	withFastYirPolling(t)

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		input := body["input"].(map[string]any)
		if input["type"] != "reference" {
			t.Errorf("input.type = %v, want reference", input["type"])
		}
		refs := input["references"].([]any)
		if len(refs) != 3 {
			t.Fatalf("references len = %d, want 3", len(refs))
		}
		wantRoles := []string{"reference_image", "reference_video", "reference_audio"}
		for i, wantRole := range wantRoles {
			entry := refs[i].(map[string]any)
			if entry["role"] != wantRole {
				t.Errorf("ref[%d].role = %v, want %s", i, entry["role"], wantRole)
			}
		}
		params := body["parameters"].(map[string]any)
		if params["duration"] != "auto" || params["task_type"] != "edit" {
			t.Errorf("parameters = %#v", params)
		}
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{
			"id":"job_r2v",
			"status":"succeeded",
			"parameters":{"duration":"auto"},
			"result":{"files":[{"url":"https://cdn.yir.ai/r2v.mp4","media_type":"video/mp4","duration_ms":7500}]}
		}`))
	})

	req := &VideoRequest{
		Model:              "bytedance/seedance-2.5",
		Prompt:             "Keep the character and match the motion",
		ReferenceImageList: []string{"https://example.com/char.png"},
		ReferenceVideoList: []string{"https://example.com/motion.mp4"},
		ReferenceAudioList: []string{"https://example.com/voice.mp3"},
		ExtraParams: map[string]any{
			"duration":  "auto",
			"task_type": "edit",
		},
	}
	if err := applyVideoDefaultDuration(&req.Seconds, req.ExtraParams); err != nil {
		t.Fatalf("applyVideoDefaultDuration rejected auto: %v", err)
	}
	if req.Seconds != 0 || req.ExtraParams["duration"] != "auto" {
		t.Fatalf("auto duration should remain in ExtraParams: seconds=%v extra=%#v", req.Seconds, req.ExtraParams)
	}

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "yir-key", BaseURL: server.URL}
	result, err := (&YirProvider{}).GenerateVideo(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Seconds != 7.5 {
		t.Fatalf("seconds = %v, want 7.5", result.Seconds)
	}
}

func TestYirImageGenerationAndEdit(t *testing.T) {
	withFastYirPolling(t)

	var seenRequests []map[string]any
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		seenRequests = append(seenRequests, body)
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{
			"id":"job_img",
			"status":"succeeded",
			"result":{"files":[{"url":"https://cdn.yir.ai/out.png","media_type":"image/png"}]}
		}`))
	})

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "k", BaseURL: server.URL}
	n := 1

	// 1) Text-to-image: size 1536x1024 -> aspect_ratio 3:2, quality "auto" stripped.
	res, err := (&YirProvider{}).GenerateImage(p, &ImageRequest{
		Model:       "openai/gpt-image-2",
		Prompt:      "A watercolor fox",
		Size:        "1536x1024",
		Quality:     "auto",
		Style:       "vivid",
		N:           &n,
		ExtraParams: map[string]any{"resolution": "2K"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ImageCount != 1 {
		t.Fatalf("ImageCount = %d, want 1", res.ImageCount)
	}
	req1 := seenRequests[0]
	if req1["input"].(map[string]any)["type"] != "text" {
		t.Errorf("req1 input = %#v", req1["input"])
	}
	p1 := req1["parameters"].(map[string]any)
	if p1["aspect_ratio"] != "3:2" || p1["resolution"] != "2K" || p1["n"] != float64(1) {
		t.Errorf("req1 params = %#v", p1)
	}
	if _, hasQuality := p1["quality"]; hasQuality {
		t.Errorf("quality=auto must not be forwarded: %#v", p1)
	}
	if _, hasStyle := p1["style"]; hasStyle {
		t.Errorf("style must not be forwarded: %#v", p1)
	}

	// 2) Image-to-image with mask and custom pixel size 900x1000.
	_, err = (&YirProvider{}).GenerateImage(p, &ImageRequest{
		Model:      "google/nano-banana-3",
		Prompt:     "Replace the sky",
		Size:       "900x1000",
		Background: "transparent",
		ImageList:  []string{"https://example.com/src.png"},
		ExtraParams: map[string]any{
			"mask": "https://example.com/mask.png",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	req2 := seenRequests[1]
	in2 := req2["input"].(map[string]any)
	refs2 := in2["references"].([]any)
	if in2["type"] != "image" || len(refs2) != 2 {
		t.Fatalf("req2 input = %#v", in2)
	}
	if refs2[0].(map[string]any)["role"] != "reference_image" || refs2[1].(map[string]any)["role"] != "mask" {
		t.Errorf("req2 refs order = %#v", refs2)
	}
	p2 := req2["parameters"].(map[string]any)
	if p2["size"] != "900x1000" || p2["background"] != "transparent" {
		t.Errorf("req2 params = %#v", p2)
	}

	// 3) Upscale input_type omits prompt.
	_, err = (&YirProvider{}).GenerateImage(p, &ImageRequest{
		Model:       "google/nano-banana-3",
		Prompt:      "ignored for upscale",
		ImageList:   []string{"https://example.com/lowres.png"},
		ExtraParams: map[string]any{"input_type": "upscale", "resolution": "4K"},
	})
	if err != nil {
		t.Fatal(err)
	}
	in3 := seenRequests[2]["input"].(map[string]any)
	if in3["type"] != "upscale" {
		t.Errorf("req3 input.type = %v", in3["type"])
	}
	if _, hasPrompt := in3["prompt"]; hasPrompt {
		t.Errorf("upscale mode must omit prompt: %#v", in3)
	}
}

func TestYirAudioAndMusicGeneration(t *testing.T) {
	withFastYirPolling(t)

	var seen []map[string]any
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/audio/generations", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		seen = append(seen, body)
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{
			"id":"job_aud",
			"status":"succeeded",
			"result":{"files":[
				{"url":"https://cdn.yir.ai/track1.mp3","media_type":"audio/mpeg","duration_ms":30500},
				{"url":"https://cdn.yir.ai/track2.mp3","media_type":"audio/mpeg","duration_ms":29500}
			]}
		}`))
	})

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "k", BaseURL: server.URL}
	speed := 1.2
	seed := 7
	// 1) TTS: forwards voice, drops unsupported speed/instructions/seed.
	_, err := (&YirProvider{}).GenerateAudio(p, &MediaRequest{
		Model:          "minimax/speech-2.8-hd",
		Prompt:         "Good morning.",
		Voice:          "English_expressive_narrator",
		Speed:          &speed,
		Instructions:   "cheerful",
		ResponseFormat: "mp3",
		Seed:           &seed,
	})
	if err != nil {
		t.Fatal(err)
	}
	p1 := seen[0]["parameters"].(map[string]any)
	if p1["voice"] != "English_expressive_narrator" {
		t.Errorf("tts params = %#v", p1)
	}
	for _, forbidden := range []string{"speed", "instructions", "response_format", "seed"} {
		if _, exists := p1[forbidden]; exists {
			t.Errorf("unexpected param %q forwarded to Yir audio: %#v", forbidden, p1)
		}
	}

	// 2) Music cover with reference audio and lyrics.
	res, err := (&YirProvider{}).GenerateMusic(p, &MediaRequest{
		Model:     "suno/suno-v6",
		Prompt:    "Acoustic folk",
		Lyrics:    "[Verse]\nMorning light",
		AudioList: []string{"https://example.com/original.mp3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	in2 := seen[1]["input"].(map[string]any)
	if in2["type"] != "reference" || in2["lyrics"] != "[Verse]\nMorning light" {
		t.Errorf("music cover input = %#v", in2)
	}
	refs2 := in2["references"].([]any)
	if len(refs2) != 1 || refs2[0].(map[string]any)["role"] != "reference_audio" {
		t.Errorf("music cover refs = %#v", refs2)
	}
	if res.Count != 2 || res.Seconds != 60 {
		t.Fatalf("music result = count:%d seconds:%v, want 2 / 60", res.Count, res.Seconds)
	}
}

func TestYirJobFailureReturnsStructuredError(t *testing.T) {
	withFastYirPolling(t)

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"job_fail","status":"queued"}`))
	})
	mux.HandleFunc("/v1/jobs/job_fail/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{
			"id":"job_fail",
			"status":"failed",
			"error":{
				"code":"YIR_CONTENT_REJECTED",
				"message":"Output blocked by content safety",
				"retryable":false,
				"provider_error":{"provider":"seedance","message":"safety policy violation"}
			}
		}`))
	})

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "k", BaseURL: server.URL}
	_, err := (&YirProvider{}).GenerateVideo(p, &VideoRequest{Model: "bytedance/seedance-2.0", Prompt: "test"})
	if err == nil {
		t.Fatal("expected error for failed Yir job")
	}
	var upstreamErr *UpstreamError
	if !errors.As(err, &upstreamErr) {
		t.Fatalf("expected *UpstreamError, got %T: %v", err, err)
	}
	if upstreamErr.Type != "YIR_CONTENT_REJECTED" {
		t.Errorf("Type = %q, want YIR_CONTENT_REJECTED", upstreamErr.Type)
	}
	if !strings.Contains(upstreamErr.Message, "safety policy violation") {
		t.Errorf("Message = %q, expected provider_error detail", upstreamErr.Message)
	}
}

func TestYirSubmitTasksDoNotPoll(t *testing.T) {
	polled := false
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"job_v","status":"queued"}`))
	})
	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"job_i","status":"queued"}`))
	})
	mux.HandleFunc("/v1/audio/generations", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		w.Write([]byte(`{"id":"job_a","status":"queued"}`))
	})
	mux.HandleFunc("/v1/jobs/", func(w http.ResponseWriter, r *http.Request) {
		polled = true
		w.WriteHeader(http.StatusInternalServerError)
	})

	p := &model.Provider{Type: model.ProviderTypeYir, Key: "k", BaseURL: server.URL}
	yir := &YirProvider{}
	if err := yir.SubmitVideoTask(p, &VideoRequest{Model: "bytedance/seedance-2.0", Prompt: "lake"}); err != nil {
		t.Fatal(err)
	}
	if err := yir.SubmitImageTask(p, &ImageRequest{Model: "openai/gpt-image-2", Prompt: "circle"}); err != nil {
		t.Fatal(err)
	}
	if err := yir.SubmitAudioTask(p, &MediaRequest{Model: "minimax/speech-2.8-hd", Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	if err := yir.SubmitMusicTask(p, &MediaRequest{Model: "minimax/music-2.6", Prompt: "piano"}); err != nil {
		t.Fatal(err)
	}
	if polled {
		t.Fatal("submit-only connectivity tests must not poll job status")
	}
}

func jsonInt(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
