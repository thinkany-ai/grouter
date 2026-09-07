// Package capability is the machine-readable registry for gRouter's public
// integration surfaces. REST discovery, MCP, CLI, and skills refer to these
// stable capability IDs instead of maintaining model-name lists.
package capability

const ManifestVersion = "1.1"

type Endpoint struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

type Definition struct {
	ID          string    `json:"id"`
	ModelType   string    `json:"model_type"`
	Description string    `json:"description"`
	Endpoint    Endpoint  `json:"endpoint"`
	Poll        *Endpoint `json:"poll,omitempty"`
	MCPTool     string    `json:"mcp_tool"`
	CLICommand  string    `json:"cli_command"`
	Async       bool      `json:"async"`
}

var definitions = []Definition{
	{
		ID: "chat.completions", ModelType: "chat",
		Description: "Generate a chat completion through a routed language model.",
		Endpoint:    Endpoint{Method: "POST", Path: "/chat/completions"},
		MCPTool:     "grouter_chat", CLICommand: "chat",
	},
	{
		ID: "images.generate", ModelType: "image",
		Description: "Generate or edit images from a prompt and optional source images.",
		Endpoint:    Endpoint{Method: "POST", Path: "/images/generations"},
		Poll:        &Endpoint{Method: "GET", Path: "/images/generations/{id}"},
		MCPTool:     "grouter_generate_image", CLICommand: "image", Async: true,
	},
	{
		ID: "videos.generate", ModelType: "video",
		Description: "Generate video from text, keyframes, or reference media.",
		Endpoint:    Endpoint{Method: "POST", Path: "/videos/generations"},
		Poll:        &Endpoint{Method: "GET", Path: "/videos/generations/{id}"},
		MCPTool:     "grouter_generate_video", CLICommand: "video", Async: true,
	},
	{
		ID: "audios.generate", ModelType: "audio",
		Description: "Generate speech, sound effects, ambience, or transformed audio.",
		Endpoint:    Endpoint{Method: "POST", Path: "/audios/generations"},
		Poll:        &Endpoint{Method: "GET", Path: "/audios/generations/{id}"},
		MCPTool:     "grouter_generate_audio", CLICommand: "audio", Async: true,
	},
	{
		ID: "music.generate", ModelType: "music",
		Description: "Generate music from a style prompt, lyrics, or reference audio.",
		Endpoint:    Endpoint{Method: "POST", Path: "/music/generations"},
		Poll:        &Endpoint{Method: "GET", Path: "/music/generations/{id}"},
		MCPTool:     "grouter_generate_music", CLICommand: "music", Async: true,
	},
	{
		ID: "web.search", ModelType: "search",
		Description: "Search the web through a routed search provider.",
		Endpoint:    Endpoint{Method: "POST", Path: "/web/search"},
		MCPTool:     "grouter_web_search",
	},
	{
		ID: "web.fetch", ModelType: "fetch",
		Description: "Fetch clean content from one or more web pages through a routed extraction provider.",
		Endpoint:    Endpoint{Method: "POST", Path: "/web/fetch"},
		MCPTool:     "grouter_web_fetch",
	},
	{
		ID: "service.call", ModelType: "mcp",
		Description: "Call a tool on a directly configured or routed MCP service.",
		Endpoint:    Endpoint{Method: "POST", Path: "/services/{name}/tools/call"},
		MCPTool:     "grouter_service_call",
	},
	{
		ID: "sandbox.create", ModelType: "sandbox",
		Description: "Create a stateful session on a routed cloud sandbox provider.",
		Endpoint:    Endpoint{Method: "POST", Path: "/sandbox/sessions"}, MCPTool: "grouter_sandbox_create",
	},
	{
		ID: "sandbox.exec", ModelType: "sandbox",
		Description: "Execute a foreground command or start a background process in a cloud sandbox.",
		Endpoint:    Endpoint{Method: "POST", Path: "/sandbox/sessions/{id}/exec"}, MCPTool: "grouter_sandbox_exec",
	},
	{
		ID: "sandbox.files", ModelType: "sandbox",
		Description: "Read, write, and list files in a cloud sandbox.",
		Endpoint:    Endpoint{Method: "GET", Path: "/sandbox/sessions/{id}/files"}, MCPTool: "grouter_sandbox_read_file",
	},
	{
		ID: "sandbox.ports", ModelType: "sandbox",
		Description: "Expose a cloud sandbox port using the provider's managed tunnel.",
		Endpoint:    Endpoint{Method: "POST", Path: "/sandbox/sessions/{id}/ports"}, MCPTool: "grouter_sandbox_expose_port",
	},
	{
		ID: "sandbox.close", ModelType: "sandbox",
		Description: "Release a cloud sandbox and finalize duration billing.",
		Endpoint:    Endpoint{Method: "DELETE", Path: "/sandbox/sessions/{id}"}, MCPTool: "grouter_sandbox_close",
	},
	{
		ID: "browser.create", ModelType: "browser",
		Description: "Create a stateful browser session on a routed cloud browser provider.",
		Endpoint:    Endpoint{Method: "POST", Path: "/browser/sessions"},
		MCPTool:     "grouter_browser_create",
	},
	{
		ID: "browser.navigate", ModelType: "browser",
		Description: "Navigate a cloud browser session to a public URL.",
		Endpoint:    Endpoint{Method: "POST", Path: "/browser/sessions/{id}/navigate"},
		MCPTool:     "grouter_browser_navigate",
	},
	{
		ID: "browser.observe", ModelType: "browser",
		Description: "Read visible text and interactive element refs from a cloud browser page.",
		Endpoint:    Endpoint{Method: "POST", Path: "/browser/sessions/{id}/observe"},
		MCPTool:     "grouter_browser_observe",
	},
	{
		ID: "browser.act", ModelType: "browser",
		Description: "Perform a controlled action in a cloud browser session.",
		Endpoint:    Endpoint{Method: "POST", Path: "/browser/sessions/{id}/actions"},
		MCPTool:     "grouter_browser_act",
	},
	{
		ID: "browser.screenshot", ModelType: "browser",
		Description: "Capture the current cloud browser page as MCP image content.",
		Endpoint:    Endpoint{Method: "POST", Path: "/browser/sessions/{id}/screenshots"},
		MCPTool:     "grouter_browser_screenshot",
	},
	{
		ID: "browser.close", ModelType: "browser",
		Description: "Release a cloud browser session and stop provider usage.",
		Endpoint:    Endpoint{Method: "DELETE", Path: "/browser/sessions/{id}"},
		MCPTool:     "grouter_browser_close",
	},
}

// Definitions returns a copy so callers cannot mutate the registry.
func Definitions() []Definition {
	return append([]Definition(nil), definitions...)
}

// IDsForModelType returns the stable operations exposed by a model family.
func IDsForModelType(modelType string) []string {
	ids := make([]string, 0, 1)
	for _, definition := range definitions {
		if definition.ModelType == modelType {
			ids = append(ids, definition.ID)
		}
	}
	return ids
}
