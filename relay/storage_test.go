package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestImageExtension(t *testing.T) {
	cases := []struct{ contentType, url, want string }{
		{"image/png", "", ".png"},
		{"image/jpeg; charset=binary", "", ".jpg"},
		{"image/webp", "", ".webp"},
		{"application/octet-stream", "https://v3b.fal.media/files/b/abc.jpeg", ".jpeg"},
		{"", "https://example.com/x", ".png"},
	}
	for _, c := range cases {
		if got := imageExtension(c.contentType, c.url); got != c.want {
			t.Errorf("imageExtension(%q, %q) = %q, want %q", c.contentType, c.url, got, c.want)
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

	publicURL, err := rehostOne(cfg, src.URL+"/gen.png", "req_abc", 0)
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
	if _, err := rehostOne(cfg, src.URL+"/missing.png", "req", 0); err == nil {
		t.Fatal("expected error for 404 source")
	}
}
