package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestNormalizeImageInputs(t *testing.T) {
	if got, err := normalizeImageInputs(nil); err != nil || got != nil {
		t.Errorf("nil: got %v, %v", got, err)
	}
	if got, err := normalizeImageInputs("https://a.com/x.png"); err != nil || len(got) != 1 {
		t.Errorf("single string: got %v, %v", got, err)
	}
	if got, err := normalizeImageInputs([]any{"https://a.com/x.png", "data:image/png;base64,aGk"}); err != nil || len(got) != 2 {
		t.Errorf("array: got %v, %v", got, err)
	}
	for _, invalid := range []any{42, []any{1}, "not-a-url", []any{"ftp://x"}} {
		if _, err := normalizeImageInputs(invalid); err == nil {
			t.Errorf("%v should be rejected", invalid)
		}
	}
}

func TestFetchImageBytesDataURI(t *testing.T) {
	data, mime, err := fetchImageBytes("data:image/jpeg;base64,aGVsbG8")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" || mime != "image/jpeg" {
		t.Errorf("got %q %q", data, mime)
	}
}

func TestOpenAIImageEdit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/images/edits") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(64 << 20); err != nil {
			t.Fatalf("not multipart: %v", err)
		}
		if r.FormValue("model") != "gpt-image-2" || r.FormValue("prompt") != "make it snow" {
			t.Errorf("fields not forwarded: %v", r.MultipartForm.Value)
		}
		file, header, err := r.FormFile("image")
		if err != nil {
			t.Fatalf("image file missing: %v", err)
		}
		defer file.Close()
		content, _ := io.ReadAll(file)
		if string(content) != "hello" || header.Header.Get("Content-Type") != "image/png" {
			t.Errorf("image part wrong: %q %s", content, header.Header.Get("Content-Type"))
		}
		w.Write([]byte(`{"created":1,"data":[{"url":"https://img/x.png"}]}`))
	}))
	defer upstream.Close()

	p := &model.Provider{Type: model.ProviderTypeOpenAI, Key: "sk-x", BaseURL: upstream.URL}
	req := &ImageRequest{Model: "gpt-image-2", Prompt: "make it snow", ImageList: []string{"data:image/png;base64,aGVsbG8"}}
	result, err := (&OpenAIProvider{}).GenerateImage(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 1 {
		t.Errorf("image count: got %d, want 1", result.ImageCount)
	}
}

func TestFalImageEdit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openai/gpt-image-2/edit" {
			t.Errorf("edit model not used in path: %s", r.URL.Path)
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		urls, _ := req["image_urls"].([]any)
		if len(urls) != 1 || urls[0] != "https://a.com/x.png" {
			t.Errorf("image_urls not forwarded: %v", req)
		}
		w.Write([]byte(`{"images":[{"url":"https://fal.media/e.png","width":1024,"height":1024,"content_type":"image/png"}]}`))
	}))
	defer upstream.Close()

	p := &model.Provider{Type: model.ProviderTypeFal, Key: "fal-secret", BaseURL: upstream.URL}
	req := &ImageRequest{Model: "openai/gpt-image-2", EditModel: "openai/gpt-image-2/edit", Prompt: "make it snow", ImageList: []string{"https://a.com/x.png"}}
	result, err := (&FalProvider{}).GenerateImage(p, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.ImageCount != 1 {
		t.Errorf("image count: got %d, want 1", result.ImageCount)
	}
}

func TestFalImageEditRequiresEditModel(t *testing.T) {
	p := &model.Provider{Type: model.ProviderTypeFal, Key: "k", BaseURL: "http://localhost:1"}
	req := &ImageRequest{Model: "fal-ai/flux/dev", Prompt: "x", ImageList: []string{"https://a.com/x.png"}}
	if _, err := (&FalProvider{}).GenerateImage(p, req); err == nil || !strings.Contains(err.Error(), "no edit model") {
		t.Errorf("expected edit-model error, got %v", err)
	}
}
