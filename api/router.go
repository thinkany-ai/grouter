package api

import (
	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/mcpserver"
	"github.com/grouter/grouter/relay"
)

func SetupRouter() *gin.Engine {
	r := gin.Default()
	r.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
	r.GET("/api/meta", RuntimeMeta)
	r.POST("/api/auth/login", Login)

	management := r.Group("/api/admin", AdminTokenAuth())
	{
		management.GET("/users", AdminListUsers)
		management.POST("/users", CreateUser)
		management.POST("/users/:id/credit", CreditUser)
		management.GET("/users/:id/wallet", AdminUserScope(), GetMyWallet)
		management.GET("/users/:id/apikeys", AdminUserScope(), ListApiKeys)
		management.POST("/users/:id/apikeys", AdminUserScope(), AdminCreateApiKey)
		management.PUT("/users/:id/apikeys/:key_id", AdminUserScope(), AdminUpdateApiKey)
		management.DELETE("/users/:id/apikeys/:key_id", AdminUserScope(), AdminDeleteApiKey)
		management.GET("/users/:id", AdminUserScope(), AdminGetUser)
		management.PATCH("/users/:id", AdminUserScope(), AdminUpdateUser)
		management.GET("/users/:id/logs", AdminUserScope(), ListLogs)
		management.GET("/users/:id/logs/:log_id", AdminUserScope(), AdminGetUserLog)
		management.GET("/users/:id/usage", AdminUserScope(), AdminGetUserUsage)
		management.GET("/users/:id/models", AdminUserScope(), AdminUserPolicy(), ListAvailableModels)
	}

	account := r.Group("/api", SessionAuth())
	{
		account.GET("/auth/me", CurrentUser)
		account.POST("/auth/logout", Logout)
		account.PUT("/auth/password", ChangePassword)
		account.GET("/playground/models", ListPlaygroundModels)
		account.GET("/available-models", ListAvailableModels)
	}

	// The scriptable account API also accepts management-scope API keys
	selfService := r.Group("/api", AccountAuth())
	{
		selfService.GET("/apikeys", ListApiKeys)
		selfService.GET("/apikeys/:id", GetApiKey)
		selfService.POST("/apikeys", CreateApiKey)
		selfService.PUT("/apikeys/:id", UpdateApiKey)
		selfService.DELETE("/apikeys/:id", DeleteApiKey)
		selfService.GET("/logs", ListLogs)
		selfService.GET("/logs/facets", ListLogFacets)
		selfService.GET("/logs/:id", GetLog)
		selfService.GET("/wallet", GetMyWallet)
		selfService.POST("/wallet/redeem", RedeemCode)
	}

	admin := r.Group("/api", SessionAuth(), AdminOnly())
	{
		admin.GET("/providers", ListProviders)
		admin.GET("/providers/:id", GetProvider)
		admin.POST("/providers", CreateProvider)
		admin.PUT("/providers/:id", UpdateProvider)
		admin.DELETE("/providers/:id", DeleteProvider)
		admin.POST("/providers/test", TestProvider)
		admin.POST("/providers/:id/test", TestSavedProvider)
		admin.POST("/providers/:id/balance", RefreshProviderBalance)
		admin.POST("/providers/balances", RefreshProviderBalances)
		admin.GET("/models", ListProviderModels)
		admin.GET("/models/health", ModelHealth)
		admin.POST("/models", CreateProviderModel)
		admin.PUT("/models/:id", UpdateProviderModel)
		admin.DELETE("/models/:id", DeleteProviderModel)
		admin.PUT("/models/:id/status", SetProviderModelStatus)
		admin.PUT("/routes/:id/status", SetRouteStatus)
		admin.POST("/models/:id/test", TestSavedProviderModel)
		admin.GET("/routes", ListRoutes)
		admin.GET("/routes/:id", GetRoute)
		admin.POST("/routes", CreateRoute)
		admin.PUT("/routes/:id", UpdateRoute)
		admin.DELETE("/routes/:id", DeleteRoute)
		admin.GET("/redemption-codes", ListRedemptionCodes)
		admin.POST("/redemption-codes", CreateRedemptionCode)
		admin.GET("/settings/storage", GetStorageSettings)
		admin.PUT("/settings/storage", UpdateStorageSettings)
		admin.POST("/settings/storage/test", TestStorageSettings)
		admin.GET("/users", ListUsers)
		admin.POST("/users", CreateUser)
		admin.PUT("/users/:id/group", UpdateUserGroup)
		admin.PUT("/users/:id/role", UpdateUserRole)
		admin.POST("/users/:id/credit", CreditUser)
		admin.GET("/users/:id/wallet", GetUserWallet)
		admin.GET("/user-groups", ListUserGroups)
		admin.POST("/user-groups", CreateUserGroup)
		admin.PUT("/user-groups/:id", UpdateUserGroupDefinition)
		admin.DELETE("/user-groups/:id", DeleteUserGroup)
	}

	v1 := r.Group("/api/v1", TokenAuth())
	{
		v1.POST("/chat/completions", relay.ChatCompletions)
		v1.POST("/images/generations", relay.ImagesGenerations)
		v1.GET("/images/generations/:id", relay.GetImageGeneration)
		// gRouter's canonical generation surface uses resource collections plus
		// /generations consistently across images, videos, audios and music.
		v1.POST("/videos/generations", relay.CreateVideo)
		v1.GET("/videos/generations", relay.ListVideos)
		v1.GET("/videos/generations/:id", relay.GetVideo)
		v1.DELETE("/videos/generations/:id", relay.DeleteVideo)
		v1.GET("/videos/generations/:id/content", relay.GetVideoContent)
		// OpenAI-compatible aliases retained for existing SDK integrations.
		v1.POST("/videos", relay.CreateVideo)
		v1.GET("/videos", relay.ListVideos)
		v1.GET("/videos/:id", relay.GetVideo)
		v1.DELETE("/videos/:id", relay.DeleteVideo)
		v1.GET("/videos/:id/content", relay.GetVideoContent)
		// Generic audio generation follows the same task-oriented surface.
		v1.POST("/audios/generations", relay.CreateAudio)
		v1.GET("/audios/generations", relay.ListAudio)
		v1.GET("/audios/generations/:id", relay.GetAudio)
		v1.DELETE("/audios/generations/:id", relay.DeleteAudio)
		v1.GET("/audios/generations/:id/content", relay.GetAudioContent)
		v1.POST("/music/generations", relay.CreateMusic)
		v1.GET("/music/generations", relay.ListMusic)
		v1.GET("/music/generations/:id", relay.GetMusic)
		v1.DELETE("/music/generations/:id", relay.DeleteMusic)
		v1.GET("/music/generations/:id/content", relay.GetMusicContent)
		v1.GET("/models", relay.ListModels)
		v1.GET("/capabilities", relay.ListCapabilities)
		// Anthropic SDKs append "/v1/messages" to their base URL, so a caller
		// who points one at the OpenAI base (…/api/v1) lands here; serve it
		// instead of forcing them onto the /api/anthropic base.
		v1.POST("/v1/messages", relay.AnthropicMessages)
		v1.POST("/messages", relay.AnthropicMessages)
	}

	// Anthropic Messages API surface: same keys, routing and billing,
	// requests and responses in Anthropic's native format
	anthropicV1 := r.Group("/api/anthropic/v1", TokenAuth())
	{
		anthropicV1.POST("/messages", relay.AnthropicMessages)
	}

	// Remote MCP uses the same bearer API keys, user model allow-list, wallet,
	// and billing behavior as the REST endpoints it delegates to.
	r.Any("/mcp", TokenAuth(), gin.WrapH(mcpserver.NewHTTPHandler()))
	return r
}
