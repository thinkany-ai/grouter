// Package capability is the machine-readable registry for gRouter's public
// integration surfaces. REST discovery, MCP, CLI, and skills refer to these
// stable capability IDs instead of maintaining model-name lists.
package capability

const ManifestVersion = "1.2"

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
