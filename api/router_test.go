package api

import (
	"testing"

	"github.com/gin-gonic/gin"
)

// SetupRouter panics on a conflicting route, so registering every route is
// itself the assertion — canonical generation paths and compatibility aliases
// both add wildcard segments next to their collection routes.
func TestSetupRouterRegistersMediaRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	routes := SetupRouter().Routes()

	registered := map[string]bool{}
	for _, route := range routes {
		registered[route.Method+" "+route.Path] = true
	}

	for _, want := range []string{
		"POST /api/v1/chat/completions",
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
		"POST /api/v1/audio/speech",
		"POST /api/v1/audio/generations",
		"GET /api/v1/audio/generations",
		"GET /api/v1/audio/generations/:id",
		"DELETE /api/v1/audio/generations/:id",
		"GET /api/v1/audio/generations/:id/content",
		"POST /api/v1/music",
		"GET /api/v1/music",
		"GET /api/v1/music/:id",
		"DELETE /api/v1/music/:id",
		"GET /api/v1/music/:id/content",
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
}
