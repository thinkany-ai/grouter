// Package mcpserver exposes gRouter's public API as a compact MCP tool set.
package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/grouter/grouter/client"
	"github.com/grouter/grouter/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const Version = "1.0.0"

var schemaCache mcp.SchemaCache

type ListModelsInput struct {
	Type string `json:"type,omitempty" jsonschema:"Optional model type: chat, image, video, audio, or music."`
}

type ChatInput struct {
	Model       string         `json:"model" jsonschema:"Public chat model ID from grouter_list_models."`
	Prompt      string         `json:"prompt" jsonschema:"User message to send to the model."`
	System      string         `json:"system,omitempty" jsonschema:"Optional system instruction."`
	Temperature *float64       `json:"temperature,omitempty" jsonschema:"Optional sampling temperature."`
	MaxTokens   *int           `json:"max_tokens,omitempty" jsonschema:"Optional maximum output tokens."`
	Params      map[string]any `json:"params,omitempty" jsonschema:"Provider-specific request parameters."`
}

type ImageInput struct {
	Model   string         `json:"model" jsonschema:"Public image model ID from grouter_list_models."`
	Prompt  string         `json:"prompt" jsonschema:"Image generation or editing prompt."`
	Images  []string       `json:"images,omitempty" jsonschema:"Optional source image URLs or data URIs for editing."`
	N       *int           `json:"n,omitempty" jsonschema:"Number of images to generate."`
	Size    string         `json:"size,omitempty" jsonschema:"Requested image size, when supported."`
	Quality string         `json:"quality,omitempty" jsonschema:"Requested quality tier, when supported."`
	Async   *bool          `json:"async,omitempty" jsonschema:"Run as a background task. Defaults to true."`
	Params  map[string]any `json:"params,omitempty" jsonschema:"Provider-specific request parameters."`
}

type VideoInput struct {
	Model              string         `json:"model" jsonschema:"Public video model ID from grouter_list_models."`
	Prompt             string         `json:"prompt" jsonschema:"Video generation prompt."`
	Duration           *float64       `json:"duration,omitempty" jsonschema:"Requested duration in seconds."`
	Size               string         `json:"size,omitempty" jsonschema:"Requested frame size, when supported."`
	AspectRatio        string         `json:"aspect_ratio,omitempty" jsonschema:"Requested aspect ratio such as 16:9."`
	Resolution         string         `json:"resolution,omitempty" jsonschema:"Requested resolution tier, when supported."`
	FirstImageURL      string         `json:"first_image_url,omitempty" jsonschema:"Optional first-frame image URL or data URI."`
	LastImageURL       string         `json:"last_image_url,omitempty" jsonschema:"Optional last-frame image URL or data URI."`
	ReferenceImageURLs []string       `json:"reference_image_urls,omitempty" jsonschema:"Optional reference image URLs or data URIs."`
	ReferenceAudioURLs []string       `json:"reference_audio_urls,omitempty" jsonschema:"Optional reference audio URLs or data URIs."`
	ReferenceVideoURLs []string       `json:"reference_video_urls,omitempty" jsonschema:"Optional reference video URLs or data URIs."`
	GenerateAudio      *bool          `json:"generate_audio,omitempty" jsonschema:"Ask the video model to generate audio, when supported."`
	Async              *bool          `json:"async,omitempty" jsonschema:"Run as a background task. Defaults to true."`
	Params             map[string]any `json:"params,omitempty" jsonschema:"Provider-specific request parameters."`
}

type AudioInput struct {
	Model          string         `json:"model" jsonschema:"Public audio model ID from grouter_list_models."`
	Prompt         string         `json:"prompt" jsonschema:"Speech, sound-effect, or ambience prompt."`
	Voice          string         `json:"voice,omitempty" jsonschema:"Optional voice name or ID."`
	Speed          *float64       `json:"speed,omitempty" jsonschema:"Optional speaking speed from 0.25 to 4.0."`
	Instructions   string         `json:"instructions,omitempty" jsonschema:"Optional speaking-style instructions."`
	Duration       *float64       `json:"duration,omitempty" jsonschema:"Requested duration in seconds."`
	ReferenceAudio []string       `json:"reference_audio,omitempty" jsonschema:"Optional audio URLs or data URIs for continuation, transformation, or cloning."`
	Format         string         `json:"response_format,omitempty" jsonschema:"Requested audio container such as mp3 or wav."`
	Async          *bool          `json:"async,omitempty" jsonschema:"Run as a background task. Defaults to true."`
	Params         map[string]any `json:"params,omitempty" jsonschema:"Provider-specific request parameters."`
}

type MusicInput struct {
	Model          string         `json:"model" jsonschema:"Public music model ID from grouter_list_models."`
	Prompt         string         `json:"prompt,omitempty" jsonschema:"Style or musical description."`
	Lyrics         string         `json:"lyrics,omitempty" jsonschema:"Optional lyrics for models that accept them separately."`
	Instrumental   *bool          `json:"instrumental,omitempty" jsonschema:"Generate an instrumental track, when supported."`
	Duration       *float64       `json:"duration,omitempty" jsonschema:"Requested duration in seconds."`
	ReferenceAudio []string       `json:"reference_audio,omitempty" jsonschema:"Optional audio URLs or data URIs for continuation or cover generation."`
	Async          *bool          `json:"async,omitempty" jsonschema:"Run as a background task. Defaults to true."`
	Params         map[string]any `json:"params,omitempty" jsonschema:"Provider-specific request parameters."`
}

type GetGenerationInput struct {
	Type string `json:"type" jsonschema:"Generation type: image, video, audio, or music."`
	ID   string `json:"id" jsonschema:"Generation task ID returned by a generation tool."`
}

// NewServer builds one MCP server backed by a gRouter REST endpoint.
func NewServer(baseURL, apiKey string) (*mcp.Server, error) {
	api, err := client.New(baseURL, apiKey)
	if err != nil {
		return nil, err
	}
	api.AppName = "grouter-mcp"

	server := mcp.NewServer(&mcp.Implementation{
		Name:        "grouter",
		Title:       "gRouter",
		Version:     Version,
		Description: "Route language and media generation models through gRouter.",
	}, &mcp.ServerOptions{
		Instructions: "Use grouter_list_models to discover available models. Generation tools default to asynchronous execution; poll their task with grouter_get_generation until completed or failed.",
		SchemaCache:  &schemaCache,
	})

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	generate := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(true)}

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_list_models", Title: "List gRouter models",
		Description: "List currently available public models, optionally filtered by type. Call this instead of guessing model IDs.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ListModelsInput) (*mcp.CallToolResult, any, error) {
		result, err := api.DoJSON(ctx, http.MethodGet, "/models", nil)
		if err != nil {
			return nil, nil, err
		}
		return nil, filterModels(result, input.Type), nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_chat", Title: "Chat through gRouter",
		Description: "Send one prompt to a routed chat model and return the completion.",
		Annotations: generate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ChatInput) (*mcp.CallToolResult, any, error) {
		messages := make([]map[string]any, 0, 2)
		if input.System != "" {
			messages = append(messages, map[string]any{"role": "system", "content": input.System})
		}
		messages = append(messages, map[string]any{"role": "user", "content": input.Prompt})
		payload := map[string]any{"model": input.Model, "messages": messages, "stream": false}
		putIfNotNil(payload, "temperature", input.Temperature)
		putIfNotNil(payload, "max_tokens", input.MaxTokens)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/chat/completions", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_generate_image", Title: "Generate an image",
		Description: "Generate or edit images. Returns a task by default; use grouter_get_generation to poll it.",
		Annotations: generate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ImageInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"model": input.Model, "prompt": input.Prompt, "async": defaultAsync(input.Async)}
		putIfNotNil(payload, "n", input.N)
		putIfNotEmpty(payload, "size", input.Size)
		putIfNotEmpty(payload, "quality", input.Quality)
		putIfNotEmpty(payload, "image", input.Images)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/images/generations", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_generate_video", Title: "Generate a video",
		Description: "Generate video from text, keyframes, or reference media. Returns a task by default; poll it with grouter_get_generation.",
		Annotations: generate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input VideoInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"model": input.Model, "prompt": input.Prompt, "async": defaultAsync(input.Async)}
		putIfNotNil(payload, "duration", input.Duration)
		putIfNotNil(payload, "generate_audio", input.GenerateAudio)
		putIfNotEmpty(payload, "size", input.Size)
		putIfNotEmpty(payload, "aspect_ratio", input.AspectRatio)
		putIfNotEmpty(payload, "resolution", input.Resolution)
		putIfNotEmpty(payload, "first_image_url", input.FirstImageURL)
		putIfNotEmpty(payload, "last_image_url", input.LastImageURL)
		putIfNotEmpty(payload, "reference_image_urls", input.ReferenceImageURLs)
		putIfNotEmpty(payload, "reference_audio_urls", input.ReferenceAudioURLs)
		putIfNotEmpty(payload, "reference_video_urls", input.ReferenceVideoURLs)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/videos/generations", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_generate_audio", Title: "Generate audio",
		Description: "Generate speech, sound effects, ambience, or transformed audio. Returns a task by default; poll it with grouter_get_generation.",
		Annotations: generate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input AudioInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"model": input.Model, "prompt": input.Prompt, "async": defaultAsync(input.Async)}
		putIfNotNil(payload, "duration", input.Duration)
		putIfNotNil(payload, "speed", input.Speed)
		putIfNotEmpty(payload, "voice", input.Voice)
		putIfNotEmpty(payload, "instructions", input.Instructions)
		putIfNotEmpty(payload, "response_format", input.Format)
		putIfNotEmpty(payload, "audio", input.ReferenceAudio)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/audios/generations", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_generate_music", Title: "Generate music",
		Description: "Generate music from a style prompt, lyrics, or reference audio. Returns a task by default; poll it with grouter_get_generation.",
		Annotations: generate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input MusicInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"model": input.Model, "prompt": input.Prompt, "async": defaultAsync(input.Async)}
		putIfNotNil(payload, "duration", input.Duration)
		putIfNotNil(payload, "instrumental", input.Instrumental)
		putIfNotEmpty(payload, "lyrics", input.Lyrics)
		putIfNotEmpty(payload, "audio", input.ReferenceAudio)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/music/generations", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_get_generation", Title: "Get generation status",
		Description: "Poll an image, video, audio, or music generation task. Completed results contain media URLs.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input GetGenerationInput) (*mcp.CallToolResult, any, error) {
		path, err := generationPath(input.Type, input.ID)
		if err != nil {
			return nil, nil, err
		}
		result, err := api.DoJSON(ctx, http.MethodGet, path, nil)
		return nil, result, err
	})

	return server, nil
}

// NewHTTPHandler returns a bearer-authenticated Streamable HTTP MCP handler.
// Authentication itself is enforced by gRouter's TokenAuth middleware; the
// handler forwards that same caller key to the public API.
func NewHTTPHandler() http.Handler {
	return newHTTPHandler("")
}

func newHTTPHandler(baseURL string) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		requestBaseURL := baseURL
		if requestBaseURL == "" {
			requestBaseURL = apiBaseURL(r)
		}
		server, err := NewServer(requestBaseURL, requestAPIKey(r))
		if err != nil {
			return configurationErrorServer(err)
		}
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          18 << 20,
		PropagateRequestCancellation: true,
	})
}

// RunStdio exposes the same tools over stdio for Agent products that cannot
// connect to a remote Streamable HTTP server.
func RunStdio(ctx context.Context, baseURL, apiKey string) error {
	server, err := NewServer(baseURL, apiKey)
	if err != nil {
		return err
	}
	return server.Run(ctx, &mcp.StdioTransport{})
}

func requestAPIKey(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[len("Bearer "):])
	}
	if auth != "" {
		return auth
	}
	return strings.TrimSpace(r.Header.Get("x-api-key"))
}

func apiBaseURL(r *http.Request) string {
	if configured := strings.TrimRight(strings.TrimSpace(config.C.Server.APIBaseURL), "/"); configured != "" {
		return configured
	}
	if publicURL := strings.TrimRight(strings.TrimSpace(config.C.Server.PublicURL), "/"); publicURL != "" {
		return publicURL + "/api/v1"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); forwarded == "http" || forwarded == "https" {
		scheme = forwarded
	}
	host := r.Host
	if forwarded := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0]); forwarded != "" {
		host = forwarded
	}
	return scheme + "://" + host + "/api/v1"
}

func configurationErrorServer(configErr error) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "grouter", Title: "gRouter", Version: Version}, &mcp.ServerOptions{SchemaCache: &schemaCache})
	mcp.AddTool(server, &mcp.Tool{Name: "grouter_configuration_error", Description: "Reports why this gRouter MCP request could not be configured."},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return nil, nil, configErr
		})
	return server
}

func filterModels(result any, modelType string) any {
	modelType = strings.TrimSpace(strings.ToLower(modelType))
	if modelType == "" {
		return result
	}
	envelope, ok := result.(map[string]any)
	if !ok {
		return result
	}
	data, ok := envelope["data"].([]any)
	if !ok {
		return result
	}
	filtered := make([]any, 0, len(data))
	for _, item := range data {
		model, ok := item.(map[string]any)
		if ok && model["model_type"] == modelType {
			filtered = append(filtered, model)
		}
	}
	copy := make(map[string]any, len(envelope))
	for key, value := range envelope {
		copy[key] = value
	}
	copy["data"] = filtered
	return copy
}

func generationPath(kind, id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("generation id is required")
	}
	escapedID := url.PathEscape(id)
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image":
		return "/images/generations/" + escapedID, nil
	case "video":
		return "/videos/generations/" + escapedID, nil
	case "audio":
		return "/audios/generations/" + escapedID, nil
	case "music":
		return "/music/generations/" + escapedID, nil
	default:
		return "", fmt.Errorf("generation type must be image, video, audio, or music")
	}
}

func defaultAsync(value *bool) bool {
	return value == nil || *value
}

func putIfNotNil(payload map[string]any, key string, value any) {
	switch v := value.(type) {
	case *bool:
		if v != nil {
			payload[key] = *v
		}
	case *int:
		if v != nil {
			payload[key] = *v
		}
	case *float64:
		if v != nil {
			payload[key] = *v
		}
	}
}

func putIfNotEmpty(payload map[string]any, key string, value any) {
	switch v := value.(type) {
	case string:
		if v != "" {
			payload[key] = v
		}
	case []string:
		if len(v) > 0 {
			payload[key] = v
		}
	case map[string]any:
		if len(v) > 0 {
			payload[key] = v
		}
	}
}

func boolPtr(value bool) *bool { return &value }
