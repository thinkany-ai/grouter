package relay

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestModelAllowed(t *testing.T) {
	c, _ := gin.CreateTestContext(nil)
	if !modelAllowed(c, "anything") {
		t.Fatal("an unrestricted request should allow every model")
	}

	c.Set("model_access_restricted", true)
	c.Set("allowed_models", map[string]bool{"allowed": true})
	if !modelAllowed(c, "allowed") {
		t.Fatal("allow-listed model was rejected")
	}
	if modelAllowed(c, "blocked") {
		t.Fatal("model outside the allow-list was accepted")
	}
}
