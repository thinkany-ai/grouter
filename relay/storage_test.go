package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestMediaExtension(t *testing.T) {
	cases := []struct{ contentType, url, mediaType, want string }{
		{"image/png", "", model.ModelTypeImage, ".png"},
		{"image/jpeg; charset=binary", "", model.ModelTypeImage, ".jpg"},
		{"image/webp", "", model.ModelTypeImage, ".webp"},
		{"application/octet-stream", "https://v3b.fal.media/files/b/abc.jpeg", model.ModelTypeImage, ".jpeg"},
		{"", "https://example.com/x", model.ModelTypeImage, ".png"},
		{"video/mp4", "", model.ModelTypeVideo, ".mp4"},
		{"video/webm", "", model.ModelTypeVideo, ".webm"},
		{"application/octet-stream", "https://v3.fal.media/files/b/out.mp4", model.ModelTypeVideo, ".mp4"},
		{"", "https://example.com/clip", model.ModelTypeVideo, ".mp4"},
		{"audio/mpeg", "", model.ModelTypeAudio, ".mp3"},
		{"audio/wav", "", model.ModelTypeAudio, ".wav"},
		{"audio/x-m4a", "", model.ModelTypeAudio, ".m4a"},
		{"audio/flac; charset=binary", "", model.ModelTypeMusic, ".flac"},
		{"application/octet-stream", "https://cdn.example.com/t/track.wav", model.ModelTypeMusic, ".wav"},
		{"", "https://example.com/track", model.ModelTypeMusic, ".mp3"},
		{"", "https://example.com/speech", model.ModelTypeAudio, ".mp3"},
	}
	for _, c := range cases {
		if got := mediaExtension(c.contentType, c.url, c.mediaType); got != c.want {
			t.Errorf("mediaExtension(%q, %q, %q) = %q, want %q", c.contentType, c.url, c.mediaType, got, c.want)
		}
	}
}

// The whole object is held in memory to sign the upload, so each family gets
// a cap sized to what it actually produces.
func TestRehostLimitPerMediaType(t *testing.T) {
	cases := map[string]int{
		model.ModelTypeImage: maxRehostImageBytes,
		model.ModelTypeVideo: maxRehostVideoBytes,
		model.ModelTypeAudio: maxRehostAudioBytes,
		model.ModelTypeMusic: maxRehostAudioBytes,
	}
	for mediaType, want := range cases {
		if got := rehostLimit(mediaType); got != want {
			t.Errorf("rehostLimit(%q) = %d, want %d", mediaType, got, want)
		}
	}
}

func TestS3EncodePath(t *testing.T) {
	if got := s3EncodePath("a/b c/d~e.png"); got != "a/b%20c/d~e.png" {
		t.Errorf("s3EncodePath = %q", got)
	}
}

func TestRehostOne(t *testing.T) {
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("fake-png-bytes"))
	}))
	defer src.Close()

	var gotPath, gotAuth, gotBody string
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b := make([]byte, r.ContentLength)
		r.Body.Read(b)
		gotBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))
	defer store.Close()

	cfg := &model.StorageConfig{
		Endpoint:        store.URL,
		Region:          "auto",
		Bucket:          "images",
		AccessKeyID:     "AKID",
		SecretAccessKey: "SECRET",
		PublicBaseURL:   "https://img.example.com",
		PathPrefix:      "grouter",
	}

	publicURL, err := rehostOne(cfg, src.URL+"/gen.png", "req_abc", 0, model.ModelTypeImage)
	if err != nil {
		t.Fatalf("rehostOne: %v", err)
	}
	if !strings.HasPrefix(publicURL, "https://img.example.com/grouter/") || !strings.HasSuffix(publicURL, "/req_abc-0.png") {
		t.Errorf("unexpected public URL %q", publicURL)
	}
	if !strings.HasPrefix(gotPath, "/images/grouter/") || !strings.HasSuffix(gotPath, "/req_abc-0.png") {
		t.Errorf("unexpected upload path %q", gotPath)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=AKID/") ||
		!strings.Contains(gotAuth, "/auto/s3/aws4_request") ||
		!strings.Contains(gotAuth, "SignedHeaders=content-type;host;x-amz-content-sha256;x-amz-date") {
		t.Errorf("unexpected Authorization header %q", gotAuth)
	}
	if gotBody != "fake-png-bytes" {
		t.Errorf("uploaded body = %q", gotBody)
	}
}

func TestRehostOneFailsOnUpstreamError(t *testing.T) {
	src := httptest.NewServer(http.NotFoundHandler())
	defer src.Close()
	cfg := &model.StorageConfig{Endpoint: "http://127.0.0.1:0", Bucket: "b", AccessKeyID: "a", SecretAccessKey: "s", PublicBaseURL: "https://x"}
	if _, err := rehostOne(cfg, src.URL+"/missing.png", "req", 0, model.ModelTypeImage); err == nil {
		t.Fatal("expected error for 404 source")
	}
}
