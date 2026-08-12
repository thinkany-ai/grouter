package relay

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func modelAllowed(c *gin.Context, name string) bool {
	if !c.GetBool("model_access_restricted") {
		return true
	}
	allowed, ok := c.Get("allowed_models")
	if !ok {
		return false
	}
	models, ok := allowed.(map[string]bool)
	return ok && models[name]
}

func rejectModelAccess(c *gin.Context, name string) {
	c.JSON(http.StatusForbidden, gin.H{"error": map[string]string{
		"message": "model is not available to your user group: " + name,
		"type":    "permission_error",
	}})
}
