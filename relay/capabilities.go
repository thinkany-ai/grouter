package relay

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/capability"
)

// ListCapabilities describes the stable REST, MCP, CLI, and skill surfaces.
// Model names remain dynamic and are discovered through /models.
func ListCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"object":   "capability_manifest",
		"version":  capability.ManifestVersion,
		"name":     "grouter",
		"models":   "/api/v1/models",
		"mcp":      gin.H{"transport": "streamable-http", "path": "/mcp", "authentication": "bearer"},
		"cli":      gin.H{"binary": "grouter-cli", "environment": []string{"GROUTER_BASE_URL", "GROUTER_API_KEY"}},
		"skill":    gin.H{"name": "grouter", "path": "/skills/grouter/SKILL.md"},
		"features": capability.Definitions(),
	})
}
