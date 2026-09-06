package main

import (
	"embed"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Public integration instructions contain no credentials and are embedded so
// a deployed gRouter instance can distribute its own Agent skill.
//
//go:embed skills/grouter/SKILL.md skills/grouter/agents/openai.yaml skills/grouter/references/integration.md
var integrationSkills embed.FS

func serveIntegrationSkills(r *gin.Engine) {
	for _, path := range []string{
		"skills/grouter/SKILL.md",
		"skills/grouter/agents/openai.yaml",
		"skills/grouter/references/integration.md",
	} {
		path := path
		r.GET("/"+path, func(c *gin.Context) {
			data, err := integrationSkills.ReadFile(path)
			if err != nil {
				c.Status(http.StatusNotFound)
				return
			}
			contentType := "text/markdown; charset=utf-8"
			if path[len(path)-5:] == ".yaml" {
				contentType = "application/yaml; charset=utf-8"
			}
			c.Data(http.StatusOK, contentType, data)
		})
	}
}
