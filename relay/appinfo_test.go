package relay

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func appInfoFor(t *testing.T, headers map[string]string) (string, string) {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	for k, v := range headers {
		c.Request.Header.Set(k, v)
	}
	return appInfo(c)
}

func TestAppInfoHeaderAliases(t *testing.T) {
	cases := []struct {
		headers  map[string]string
		wantName string
		wantURL  string
	}{
		{map[string]string{"X-App-Name": "ImgAny", "X-App-URL": "https://imgany.ai"}, "ImgAny", "https://imgany.ai"},
		{map[string]string{"X-Title": "FastClaw", "HTTP-Referer": "https://fastclaw.ai"}, "FastClaw", "https://fastclaw.ai"},
		{map[string]string{"app_name": "FastClaw", "app_url": "https://fastclaw.ai"}, "FastClaw", "https://fastclaw.ai"},
		{map[string]string{"Referer": "https://fallback.example"}, "Unknown", "https://fallback.example"},
		// native headers win over aliases
		{map[string]string{"X-App-Name": "Native", "X-Title": "Alias", "X-App-URL": "https://native.example", "HTTP-Referer": "https://alias.example"}, "Native", "https://native.example"},
		// non-http URLs are dropped
		{map[string]string{"app_url": "javascript:alert(1)"}, "Unknown", ""},
		{nil, "Unknown", ""},
	}
	for i, tc := range cases {
		name, url := appInfoFor(t, tc.headers)
		if name != tc.wantName || url != tc.wantURL {
			t.Errorf("case %d: got (%q, %q), want (%q, %q)", i, name, url, tc.wantName, tc.wantURL)
		}
	}
}
