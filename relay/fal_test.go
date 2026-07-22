package relay

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestFalGenerateImage(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/fal-ai/flux/dev" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Key fal-secret" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["prompt"] != "a cat" {
			t.Errorf("prompt not forwarded: %v", req)
		}
		if req["num_images"] != float64(2) {
			t.Errorf("n not translated to num_images: %v", req)
		}
		size, _ := req["image_size"].(map[string]any)
		if size["width"] != float64(1536) || size["height"] != float64(1024) {
			t.Errorf("size not translated: %v", req["image_size"])
		}
		if _, has := req["quality"]; has {
			t.Errorf("unsupported OpenAI param leaked to fal: %v", req)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"images":[{"url":"https://fal.media/a.png","width":1536,"height":1024,"content_type":"image/png"},{"url":"https://fal.media/b.png","width":1536,"height":1024,"content_type":"image/png"}],"seed":42,"prompt":"a cat"}`))
	}))
	defer upstream.Close()

	n := 2
	p := &model.Provider{Type: model.ProviderTypeFal, Key: "fal-secret", BaseURL: upstream.URL}
	req := &ImageRequest{Model: "fal-ai/flux/dev", Prompt: "a cat", N: &n, Size: "1536x1024", Quality: "high"}
	result, err := (&FalProvider{}).GenerateImage(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 2 {
		t.Errorf("image count: got %d, want 2", result.ImageCount)
	}

	var resp struct {
		Created int64               `json:"created"`
		Data    []map[string]string `json:"data"`
	}
	if err := json.Unmarshal(result.Raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Created == 0 || len(resp.Data) != 2 || resp.Data[0]["url"] != "https://fal.media/a.png" {
		t.Errorf("response not in OpenAI format: %s", result.Raw)
	}
}

func TestFalRejectsChat(t *testing.T) {
	if _, err := (&FalProvider{}).Send(&model.Provider{}, &ChatRequest{}); err == nil {
		t.Error("expected chat to be rejected")
	}
}

func TestParseFalImageSize(t *testing.T) {
	if s := parseFalImageSize("1024x1536"); s == nil || s.Width != 1024 || s.Height != 1536 {
		t.Errorf("1024x1536: got %+v", s)
	}
	for _, invalid := range []string{"", "auto", "square_hd", "0x100", "axb"} {
		if s := parseFalImageSize(invalid); s != nil {
			t.Errorf("%q should be omitted, got %+v", invalid, s)
		}
	}
}
