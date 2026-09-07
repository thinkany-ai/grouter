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

	account := r.Group("/api", SessionAuth())
	{
		account.GET("/auth/me", CurrentUser)
		account.POST("/auth/logout", Logout)
		account.PUT("/auth/password", ChangePassword)
		account.GET("/apikeys", ListApiKeys)
		account.GET("/apikeys/:id", GetApiKey)
		account.POST("/apikeys", CreateApiKey)
		account.PUT("/apikeys/:id", UpdateApiKey)
		account.DELETE("/apikeys/:id", DeleteApiKey)
		account.GET("/logs", ListLogs)
		account.GET("/wallet", GetMyWallet)
		account.POST("/wallet/redeem", RedeemCode)
		account.GET("/playground/models", ListPlaygroundModels)
	}

	admin := r.Group("/api", SessionAuth(), AdminOnly())
	{
		admin.GET("/providers", ListProviders)
		admin.GET("/providers/:id", GetProvider)
		admin.POST("/providers", CreateProvider)
		admin.PUT("/providers/:id", UpdateProvider)
		admin.DELETE("/providers/:id", DeleteProvider)
		admin.POST("/providers/test", TestProvider)
		admin.GET("/models", ListProviderModels)
		admin.POST("/models", CreateProviderModel)
		admin.PUT("/models/:id", UpdateProviderModel)
		admin.DELETE("/models/:id", DeleteProviderModel)
		admin.GET("/routes", ListRoutes)
		admin.GET("/routes/:id", GetRoute)
		admin.POST("/routes", CreateRoute)
		admin.PUT("/routes/:id", UpdateRoute)
		admin.DELETE("/routes/:id", DeleteRoute)
		admin.GET("/services", ListServices)
		admin.GET("/services/:id", GetService)
		admin.POST("/services", CreateService)
		admin.PUT("/services/:id", UpdateService)
		admin.DELETE("/services/:id", DeleteService)
		admin.GET("/service-routes", ListServiceRoutes)
		admin.GET("/service-routes/:id", GetServiceRoute)
		admin.POST("/service-routes", CreateServiceRoute)
		admin.PUT("/service-routes/:id", UpdateServiceRoute)
		admin.DELETE("/service-routes/:id", DeleteServiceRoute)
		admin.GET("/redemption-codes", ListRedemptionCodes)
		admin.POST("/redemption-codes", CreateRedemptionCode)
		admin.GET("/settings/storage", GetStorageSettings)
		admin.PUT("/settings/storage", UpdateStorageSettings)
		admin.POST("/settings/storage/test", TestStorageSettings)
		admin.GET("/users", ListUsers)
		admin.POST("/users", CreateUser)
		admin.PUT("/users/:id/group", UpdateUserGroup)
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
		// MCP web tools delegate to these native, bearer-authenticated
		// endpoints so they share routing, allow-lists, billing and logs.
		v1.POST("/web/search", relay.WebSearch)
		v1.POST("/web/fetch", relay.WebFetch)
		v1.POST("/services/:name/tools/call", relay.CallMCPService)
		v1.GET("/services", relay.ListServices)
		// Sandboxes are cloud-only stateful runtimes. Routing and failover happen
		// at creation, then the session remains pinned to one service.
		v1.POST("/sandbox/sessions", relay.CreateSandbox)
		v1.GET("/sandbox/sessions/:id", relay.GetSandbox)
		v1.POST("/sandbox/sessions/:id/exec", relay.ExecSandbox)
		v1.GET("/sandbox/sessions/:id/files", relay.ReadSandboxFile)
		v1.PUT("/sandbox/sessions/:id/files", relay.WriteSandboxFile)
		v1.POST("/sandbox/sessions/:id/files/list", relay.ListSandboxFiles)
		v1.POST("/sandbox/sessions/:id/processes", relay.ManageSandboxProcess)
		v1.POST("/sandbox/sessions/:id/ports", relay.ExposeSandboxPort)
		v1.DELETE("/sandbox/sessions/:id", relay.CloseSandbox)
		// Cloud browser sessions are stateful resources. Service selection and
		// failover happen at creation; all later operations stay pinned to the
		// selected remote session.
		v1.POST("/browser/sessions", relay.CreateBrowserSession)
		v1.GET("/browser/sessions/:id", relay.GetBrowserSession)
		v1.POST("/browser/sessions/:id/navigate", relay.NavigateBrowser)
		v1.POST("/browser/sessions/:id/observe", relay.ObserveBrowser)
		v1.POST("/browser/sessions/:id/actions", relay.ActBrowser)
		v1.POST("/browser/sessions/:id/screenshots", relay.ScreenshotBrowser)
		v1.DELETE("/browser/sessions/:id", relay.CloseBrowser)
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
