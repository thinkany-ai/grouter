package api

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// SetupRouter panics on a conflicting route, so registering every route is
// itself the assertion for collection routes next to wildcard item routes.
func TestSetupRouterRegistersMediaRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	routes := SetupRouter().Routes()

	registered := map[string]bool{}
	for _, route := range routes {
		registered[route.Method+" "+route.Path] = true
	}

	for _, want := range []string{
		"POST /mcp",
		"POST /api/v1/chat/completions",
		"GET /api/v1/capabilities",
		"POST /api/v1/images/generations",
		"GET /api/v1/images/generations/:id",
		"POST /api/v1/videos/generations",
		"GET /api/v1/videos/generations",
		"GET /api/v1/videos/generations/:id",
		"DELETE /api/v1/videos/generations/:id",
		"GET /api/v1/videos/generations/:id/content",
		"POST /api/v1/videos",
		"GET /api/v1/videos",
		"GET /api/v1/videos/:id",
		"DELETE /api/v1/videos/:id",
		"GET /api/v1/videos/:id/content",
		"POST /api/v1/audios/generations",
		"GET /api/v1/audios/generations",
		"GET /api/v1/audios/generations/:id",
		"DELETE /api/v1/audios/generations/:id",
		"GET /api/v1/audios/generations/:id/content",
		"POST /api/v1/music/generations",
		"GET /api/v1/music/generations",
		"GET /api/v1/music/generations/:id",
		"DELETE /api/v1/music/generations/:id",
		"GET /api/v1/music/generations/:id/content",
		"POST /api/v1/web/search",
		"POST /api/v1/web/fetch",
		"GET /api/v1/services",
		"POST /api/v1/services/:name/tools/call",
		"POST /api/v1/browser/sessions",
		"GET /api/v1/browser/sessions/:id",
		"POST /api/v1/browser/sessions/:id/navigate",
		"POST /api/v1/browser/sessions/:id/observe",
		"POST /api/v1/browser/sessions/:id/actions",
		"POST /api/v1/browser/sessions/:id/screenshots",
		"DELETE /api/v1/browser/sessions/:id",
		"GET /api/services",
		"POST /api/services",
		"GET /api/service-routes",
		"POST /api/service-routes",
		"GET /api/user-groups",
		"POST /api/user-groups",
		"PUT /api/user-groups/:id",
		"DELETE /api/user-groups/:id",
		"PUT /api/users/:id/group",
	} {
		if !registered[want] {
			t.Errorf("route %s is not registered", want)
		}
	}

	for _, removed := range []string{
		"POST /api/v1/audio/speech",
		"POST /api/v1/audio/generations",
		"GET /api/v1/audio/generations",
		"POST /api/v1/music",
		"GET /api/v1/music",
		"GET /api/v1/music/:id",
		"DELETE /api/v1/music/:id",
		"GET /api/v1/music/:id/content",
	} {
		if registered[removed] {
			t.Errorf("legacy audio route %s is still registered", removed)
		}
	}
}
