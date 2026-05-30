package api

import (
	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/relay"
)

func SetupRouter() *gin.Engine {
	r := gin.Default()

	// Health check
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	// Auth check endpoint (no middleware)
	r.POST("/api/auth", CheckAuth)

	// Admin API — requires admin key
	admin := r.Group("/api", AdminAuth())
	{
		admin.GET("/channels", ListChannels)
		admin.GET("/channels/:id", GetChannel)
		admin.POST("/channels", CreateChannel)
		admin.PUT("/channels/:id", UpdateChannel)
		admin.DELETE("/channels/:id", DeleteChannel)
		admin.POST("/channels/test", TestChannel)

		admin.GET("/tokens", ListTokens)
		admin.GET("/tokens/:id", GetToken)
		admin.POST("/tokens", CreateToken)
		admin.PUT("/tokens/:id", UpdateToken)
		admin.DELETE("/tokens/:id", DeleteToken)
	}

	// OpenAI-compatible relay API — requires user token
	v1 := r.Group("/api/v1", TokenAuth())
	{
		v1.POST("/chat/completions", relay.ChatCompletions)
		v1.GET("/models", relay.ListModels)
	}

	return r
}
