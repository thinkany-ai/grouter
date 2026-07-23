package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/config"
)

func TestRuntimeMetaUsesExplicitAPIBaseURL(t *testing.T) {
	previous := config.C
	t.Cleanup(func() { config.C = previous })
	config.C.Server.APIBaseURL = "https://api.grouter.ai/v1/"
	config.C.Server.PublicURL = "https://cloud.grouter.ai"

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest("GET", "https://cloud.grouter.ai/api/meta", nil)

	RuntimeMeta(context)

	var response struct {
		APIBaseURL string `json:"api_base_url"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.APIBaseURL != "https://api.grouter.ai/v1" {
		t.Fatalf("api_base_url = %q", response.APIBaseURL)
	}
}
