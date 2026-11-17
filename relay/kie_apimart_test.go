package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestAspectRatioFromSize(t *testing.T) {
	cases := map[string]string{
		"1024x1024": "1:1",
		"1024x768":  "4:3",
		"1024x1536": "2:3",
		"1920x1080": "16:9",
		"16:9":      "16:9",
		"auto":      "",
		"":          "",
		"1023x997":  "", // unsupported reduced ratio
	}
	for size, want := range cases {
		if got := aspectRatioFromSize(size); got != want {
			t.Errorf("aspectRatioFromSize(%q) = %q, want %q", size, got, want)
		}
	}
}

func TestKieGenerateImage(t *testing.T) {
	polls := 0
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer kie-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		var req kieCreateTaskRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "gpt-image-2-image-to-image" {
			t.Errorf("edit model not used: %s", req.Model)
		}
		if req.Input["prompt"] != "make it snow" {
			t.Errorf("prompt not forwarded: %v", req.Input)
		}
		urls, _ := req.Input["input_urls"].([]any)
		if len(urls) != 1 || urls[0] != "https://a.com/x.png" {
			t.Errorf("input_urls not forwarded: %v", req.Input)
		}
		if req.Input["aspect_ratio"] != "1:1" {
			t.Errorf("size not translated: %v", req.Input)
		}
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_1"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("taskId") != "task_1" {
			t.Errorf("taskId not passed: %s", r.URL.RawQuery)
		}
		polls++
		if polls < 2 {
			w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_1","state":"generating"}}`))
			return
		}
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_1","state":"success","resultJson":"{\"resultUrls\":[\"https://kie.example/i.png\"]}"}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeKie, Key: "kie-secret", BaseURL: server.URL}
	req := &ImageRequest{Model: "gpt-image-2-text-to-image", EditModel: "gpt-image-2-image-to-image", Prompt: "make it snow", Size: "1024x1024", ImageList: []string{"https://a.com/x.png"}}
	result, err := (&KieProvider{}).GenerateImage(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 1 {
		t.Errorf("image count: got %d, want 1", result.ImageCount)
	}
	var resp struct {
		Data []map[string]string `json:"data"`
	}
	if err := json.Unmarshal(result.Raw, &resp); err != nil || resp.Data[0]["url"] != "https://kie.example/i.png" {
		t.Errorf("response not in OpenAI format: %s", result.Raw)
	}
}

func TestKieEditWithoutEditModelUsesSameModel(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		var req kieCreateTaskRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "nano-banana-pro" {
			t.Errorf("expected same model, got %s", req.Model)
		}
		urls, _ := req.Input["image_input"].([]any)
		if len(urls) != 1 || urls[0] != "https://a.com/x.png" {
			t.Errorf("image_input not forwarded for nano-banana: %v", req.Input)
		}
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_nb"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_nb","state":"success","resultJson":"{\"resultUrls\":[\"https://kie.example/nb.png\"]}"}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeKie, Key: "k", BaseURL: server.URL}
	req := &ImageRequest{Model: "nano-banana-pro", Prompt: "x", ImageList: []string{"https://a.com/x.png"}}
	result, err := (&KieProvider{}).GenerateImage(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 1 {
		t.Errorf("image count: got %d, want 1", result.ImageCount)
	}
}

func TestKieImageField(t *testing.T) {
	if got := kieImageField("gpt-image-2-image-to-image", nil); got != "input_urls" {
		t.Errorf("gpt-image family: got %s", got)
	}
	if got := kieImageField("nano-banana-pro", nil); got != "image_input" {
		t.Errorf("nano-banana family: got %s", got)
	}
	if got := kieImageField("some-other-model", nil); got != "image_urls" {
		t.Errorf("default: got %s", got)
	}
	if got := kieImageField("some-other-model", map[string]any{"image_field": "source_images"}); got != "source_images" {
		t.Errorf("override: got %s", got)
	}
}

func TestKieTaskFailure(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/api/v1/jobs/createTask", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_2"}}`))
	})
	mux.HandleFunc("/api/v1/jobs/recordInfo", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"msg":"success","data":{"taskId":"task_2","state":"fail","failCode":"500","failMsg":"content flagged"}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeKie, Key: "k", BaseURL: server.URL}
	_, err := (&KieProvider{}).GenerateImage(p, &ImageRequest{Model: "m", Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "content flagged") {
		t.Errorf("expected failure message, got %v", err)
	}
}

func TestAPIMartGenerateImage(t *testing.T) {
	polls := 0
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer am-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["model"] != "gpt-image-2" || req["prompt"] != "a cat" {
			t.Errorf("fields not forwarded: %v", req)
		}
		urls, _ := req["image_urls"].([]any)
		if len(urls) != 1 {
			t.Errorf("image_urls not forwarded: %v", req)
		}
		w.Write([]byte(`{"code":200,"data":[{"status":"submitted","task_id":"task_am_1"}]}`))
	})
	mux.HandleFunc("/v1/tasks/task_am_1", func(w http.ResponseWriter, r *http.Request) {
		polls++
		if polls < 2 {
			w.Write([]byte(`{"code":200,"data":{"id":"task_am_1","status":"processing","progress":50}}`))
			return
		}
		w.Write([]byte(`{"code":200,"data":{"id":"task_am_1","status":"completed","result":{"images":[{"url":["https://am.example/i.png"]}]}}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeAPIMart, Key: "am-secret", BaseURL: server.URL}
	// No edit model configured: apimart serves i2i on the same model
	req := &ImageRequest{Model: "gpt-image-2", Prompt: "a cat", ImageList: []string{"https://a.com/x.png"}}
	result, err := (&APIMartProvider{}).GenerateImage(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 1 {
		t.Errorf("image count: got %d, want 1", result.ImageCount)
	}
	var resp struct {
		Data []map[string]string `json:"data"`
	}
	if err := json.Unmarshal(result.Raw, &resp); err != nil || resp.Data[0]["url"] != "https://am.example/i.png" {
		t.Errorf("response not in OpenAI format: %s", result.Raw)
	}
}

func TestAPIMartTaskFailure(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":[{"task_id":"task_am_2"}]}`))
	})
	mux.HandleFunc("/v1/tasks/task_am_2", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"id":"task_am_2","status":"failed","error":{"message":"moderation blocked"}}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeAPIMart, Key: "k", BaseURL: server.URL}
	_, err := (&APIMartProvider{}).GenerateImage(p, &ImageRequest{Model: "gpt-image-2", Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "moderation blocked") {
		t.Errorf("expected failure message, got %v", err)
	}
}

func TestAPIMartGenerateMusic(t *testing.T) {
	var submitted map[string]any
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()

	mux.HandleFunc("/v1/music/generations", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&submitted)
		w.Write([]byte(`{"code":200,"data":[{"status":"submitted","task_id":"task_am_music"}]}`))
	})
	mux.HandleFunc("/v1/music/tasks/task_am_music", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":200,"data":{"id":"task_am_music","status":"completed","result":{"music":[{"audio_url":"https://am.example/a.mp3","duration":121.5},{"audio_url":"https://am.example/b.mp3","duration":118.5}]}}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeAPIMart, Key: "k", BaseURL: server.URL}
	req := &MediaRequest{
		Model: "suno", Prompt: "synthwave, female vocal", Lyrics: "[Verse] night drive",
		Seconds: 120, ResponseFormat: "WAV",
		ExtraParams: map[string]any{"title": "Night Drive", "version": "v6-wild"},
	}
	result, err := (&APIMartProvider{}).GenerateMusic(p, req)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"model": "suno", "custom": true, "prompt": "[Verse] night drive", "style": "synthwave, female vocal",
		"duration": float64(120), "audio_format": "wav", "title": "Night Drive", "version": "v6-wild",
	}
	for key, value := range want {
		if submitted[key] != value {
			t.Errorf("%s: got %v, want %v", key, submitted[key], value)
		}
	}
	if result.Count != 2 || result.Seconds != 240 {
		t.Errorf("usage: got %d files / %vs, want 2 / 240s", result.Count, result.Seconds)
	}
}

func TestAPIMartMusicInspirationMode(t *testing.T) {
	var submitted map[string]any
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/v1/music/generations", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&submitted)
		w.Write([]byte(`{"code":200,"data":[{"task_id":"task_am_m2"}]}`))
	})

	p := &model.Provider{Type: model.ProviderTypeAPIMart, Key: "k", BaseURL: server.URL}
	instrumental := true
	req := &MediaRequest{Model: "suno", Prompt: "lo-fi piano with rain", Seconds: 60, Instrumental: &instrumental}
	if err := (&APIMartProvider{}).SubmitMusicTask(p, req); err != nil {
		t.Fatal(err)
	}
	if submitted["custom"] != false || submitted["prompt"] != "lo-fi piano with rain" || submitted["instrumental"] != true {
		t.Errorf("inspiration request not built: %v", submitted)
	}
	if _, ok := submitted["duration"]; ok {
		t.Errorf("duration only applies in custom mode: %v", submitted)
	}
	if submitted["version"] != "v6" {
		t.Errorf("default version not applied: %v", submitted)
	}
}

func TestAPIMartChat(t *testing.T) {
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer am-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"c1","object":"chat.completion","model":"claude-haiku-5-5","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
	})

	p := &model.Provider{Type: model.ProviderTypeAPIMart, APIType: model.APITypeOther, Key: "am-secret", BaseURL: server.URL}
	adapter := GetProvider(p)
	if _, ok := adapter.(MusicProvider); !ok {
		t.Fatalf("apimart adapter lost media support: %T", adapter)
	}
	resp, err := adapter.Send(p, &ChatRequest{Model: "claude-haiku-5-5", Messages: []ChatMessage{{Role: "user", Content: "hello"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) != 1 {
		t.Errorf("unexpected response: %+v", resp)
	}
	if got := GetProviderAPIType(p); got != model.APITypeOpenAI {
		t.Errorf("api type: got %s, want openai", got)
	}
	p.APIType = model.APITypeAnthropic
	if got := GetProviderAPIType(p); got != model.APITypeAnthropic {
		t.Errorf("anthropic api type hidden by the media wrapper: got %s", got)
	}
}
