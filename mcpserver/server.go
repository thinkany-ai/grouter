// Package mcpserver exposes gRouter's public API as a compact MCP tool set.
package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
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

type ServiceCallInput struct {
	Service   string         `json:"service" jsonschema:"Configured MCP service or service-route name."`
	Tool      string         `json:"tool" jsonschema:"Tool name exposed by the upstream MCP server."`
	Arguments map[string]any `json:"arguments,omitempty" jsonschema:"Arguments passed to the upstream MCP tool."`
}

type ListServicesInput struct {
	Type string `json:"type,omitempty" jsonschema:"Optional service type: mcp, web, sandbox, or browser."`
}

type WebSearchInput struct {
	Model          string         `json:"model,omitempty" jsonschema:"Optional public search route. Defaults to web-search."`
	Query          string         `json:"query" jsonschema:"Search query."`
	MaxResults     *int           `json:"max_results,omitempty" jsonschema:"Maximum results from 1 to 100. Defaults to 5."`
	Mode           string         `json:"mode,omitempty" jsonschema:"Search mode such as fast, balanced, or deep."`
	Topic          string         `json:"topic,omitempty" jsonschema:"Optional topic or category such as general or news."`
	TimeRange      string         `json:"time_range,omitempty" jsonschema:"Optional recency range such as day, week, month, or year."`
	StartDate      string         `json:"start_date,omitempty" jsonschema:"Optional earliest publication date."`
	EndDate        string         `json:"end_date,omitempty" jsonschema:"Optional latest publication date."`
	IncludeDomains []string       `json:"include_domains,omitempty" jsonschema:"Only return results from these domains."`
	ExcludeDomains []string       `json:"exclude_domains,omitempty" jsonschema:"Exclude results from these domains."`
	Language       string         `json:"language,omitempty" jsonschema:"Preferred result language."`
	Country        string         `json:"country,omitempty" jsonschema:"Preferred result country."`
	SafeSearch     *bool          `json:"safe_search,omitempty" jsonschema:"Enable or disable provider safe search."`
	IncludeContent *bool          `json:"include_content,omitempty" jsonschema:"Include full page content when the search provider supports it."`
	Params         map[string]any `json:"params,omitempty" jsonschema:"Provider-specific search parameters."`
}

type WebFetchInput struct {
	Model         string         `json:"model,omitempty" jsonschema:"Optional public fetch route. Defaults to web-fetch."`
	URLs          []string       `json:"urls" jsonschema:"One or more http or https URLs to retrieve."`
	Format        string         `json:"format,omitempty" jsonschema:"Output format: markdown or text. Defaults to markdown."`
	Mode          string         `json:"mode,omitempty" jsonschema:"Extraction mode such as fast, balanced, or deep."`
	MaxCharacters *int           `json:"max_characters,omitempty" jsonschema:"Maximum returned characters per page. Defaults to 20000."`
	Params        map[string]any `json:"params,omitempty" jsonschema:"Provider-specific fetch parameters."`
}

type BrowserViewportInput struct {
	Width  *int `json:"width,omitempty" jsonschema:"Viewport width from 320 to 3840. Defaults to 1440."`
	Height *int `json:"height,omitempty" jsonschema:"Viewport height from 240 to 2160. Defaults to 900."`
}

type BrowserCreateInput struct {
	Model          string               `json:"model,omitempty" jsonschema:"Optional public browser route. Defaults to browser-default."`
	TimeoutSeconds *int                 `json:"timeout_seconds,omitempty" jsonschema:"Cloud session lifetime from 60 to 21600 seconds. Defaults to 600."`
	Viewport       BrowserViewportInput `json:"viewport,omitempty" jsonschema:"Optional remote browser viewport."`
	Region         string               `json:"region,omitempty" jsonschema:"Optional Browserbase region: us-west-2, us-east-1, eu-central-1, or ap-southeast-1."`
	Proxies        *bool                `json:"proxies,omitempty" jsonschema:"Use the cloud provider's managed proxy when true."`
	Params         map[string]any       `json:"params,omitempty" jsonschema:"Provider-specific cloud browser session parameters."`
}

type BrowserSessionInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud browser session ID returned by grouter_browser_create."`
}

type BrowserNavigateInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud browser session ID."`
	URL       string `json:"url" jsonschema:"Public http or https URL to open in the cloud browser."`
	WaitUntil string `json:"wait_until,omitempty" jsonschema:"Wait condition: load or networkidle. Defaults to load."`
	TimeoutMS *int   `json:"timeout_ms,omitempty" jsonschema:"Operation timeout from 1000 to 120000 milliseconds."`
}

type BrowserObserveInput struct {
	SessionID         string `json:"session_id" jsonschema:"Cloud browser session ID."`
	MaxElements       *int   `json:"max_elements,omitempty" jsonschema:"Maximum interactive elements from 1 to 500. Defaults to 100."`
	MaxTextCharacters *int   `json:"max_text_characters,omitempty" jsonschema:"Maximum visible-text characters from 0 to 100000. Defaults to 20000."`
	TimeoutMS         *int   `json:"timeout_ms,omitempty" jsonschema:"Operation timeout from 1000 to 120000 milliseconds."`
}

type BrowserActInput struct {
	SessionID   string  `json:"session_id" jsonschema:"Cloud browser session ID."`
	PageVersion *int    `json:"page_version,omitempty" jsonschema:"Page version returned by observe. Required when acting on an element ref."`
	Action      string  `json:"action" jsonschema:"Action: click, type, press, select, scroll, or wait."`
	Ref         string  `json:"ref,omitempty" jsonschema:"Element ref returned by the latest observe call."`
	Text        string  `json:"text,omitempty" jsonschema:"Text to enter for a type action."`
	Key         string  `json:"key,omitempty" jsonschema:"Key for a press action, such as Enter, Tab, Escape, or ArrowDown."`
	Value       string  `json:"value,omitempty" jsonschema:"Option value or visible text for a select action."`
	Clear       *bool   `json:"clear,omitempty" jsonschema:"Clear the current field before typing. Defaults to true."`
	DeltaX      float64 `json:"delta_x,omitempty" jsonschema:"Horizontal pixels for a scroll action."`
	DeltaY      float64 `json:"delta_y,omitempty" jsonschema:"Vertical pixels for a scroll action. Defaults to 600 when both deltas are zero."`
	TimeoutMS   *int    `json:"timeout_ms,omitempty" jsonschema:"Operation timeout; for wait this is the wait duration up to 30000 milliseconds."`
}

type BrowserScreenshotInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud browser session ID."`
	FullPage  *bool  `json:"full_page,omitempty" jsonschema:"Capture the entire page instead of only the viewport."`
	Format    string `json:"format,omitempty" jsonschema:"Image format: png or jpeg. Defaults to png."`
	Quality   *int   `json:"quality,omitempty" jsonschema:"JPEG quality from 0 to 100."`
	TimeoutMS *int   `json:"timeout_ms,omitempty" jsonschema:"Operation timeout from 1000 to 120000 milliseconds."`
}

type SandboxCreateInput struct {
	Model          string         `json:"model,omitempty" jsonschema:"Optional public sandbox model or route. Defaults to sandbox-default."`
	TimeoutSeconds *int           `json:"timeout_seconds,omitempty" jsonschema:"Cloud sandbox lifetime from 60 to 21600 seconds. Defaults to 900."`
	Params         map[string]any `json:"params,omitempty" jsonschema:"Provider-specific sandbox creation parameters."`
}

type SandboxSessionInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud sandbox session ID returned by grouter_sandbox_create."`
}

type SandboxExecInput struct {
	SessionID      string            `json:"session_id" jsonschema:"Cloud sandbox session ID."`
	Command        string            `json:"command" jsonschema:"Shell command to execute in the cloud sandbox."`
	Cwd            string            `json:"cwd,omitempty" jsonschema:"Working directory. Defaults to the session workspace."`
	Env            map[string]string `json:"env,omitempty" jsonschema:"Environment variables for this command."`
	TimeoutSeconds *int              `json:"timeout_seconds,omitempty" jsonschema:"Execution timeout from 1 to 3600 seconds. Defaults to 120."`
	Background     *bool             `json:"background,omitempty" jsonschema:"Run in the background and return a process ID and log path."`
}

type SandboxFileInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud sandbox session ID."`
	Path      string `json:"path" jsonschema:"Absolute path or path relative to the session workspace."`
	Encoding  string `json:"encoding,omitempty" jsonschema:"Content encoding: utf8 or base64. Defaults to utf8."`
}

type SandboxWriteFileInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud sandbox session ID."`
	Path      string `json:"path" jsonschema:"Absolute path or path relative to the session workspace."`
	Content   string `json:"content" jsonschema:"File content encoded according to encoding."`
	Encoding  string `json:"encoding,omitempty" jsonschema:"Content encoding: utf8 or base64. Defaults to utf8."`
}

type SandboxProcessInput struct {
	SessionID string `json:"session_id" jsonschema:"Cloud sandbox session ID."`
	Action    string `json:"action" jsonschema:"Process action: status, kill, or logs."`
	ProcessID string `json:"process_id" jsonschema:"Process ID returned by a background sandbox execution."`
	Signal    *int   `json:"signal,omitempty" jsonschema:"Signal for kill: 2, 9, or 15. Defaults to 15."`
	LogPath   string `json:"log_path,omitempty" jsonschema:"Log path returned by a background sandbox execution; required for logs."`
}

type SandboxExposePortInput struct {
	SessionID string         `json:"session_id" jsonschema:"Cloud sandbox session ID."`
	Port      int            `json:"port" jsonschema:"Container port from 1 to 65535."`
	Params    map[string]any `json:"params,omitempty" jsonschema:"Provider-specific tunnel parameters."`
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
		Description: "Route models, web tools, cloud sandboxes, and cloud browser automation through gRouter.",
	}, &mcp.ServerOptions{
		Instructions: "Use grouter_list_models to discover generation models and grouter_list_services to discover MCP, web, sandbox, and browser services/routes. Search, fetch, sandbox, and browser tools have conventional default route names. Use grouter_service_call for tools exposed by a configured upstream MCP server. Always close sandbox and browser sessions when work is complete. Generation tools default to asynchronous execution; poll their task with grouter_get_generation until completed or failed.",
		SchemaCache:  &schemaCache,
	})

	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	webRead := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: boolPtr(true)}
	generate := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(true)}
	browserMutate := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(true)}
	browserClose := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: true, OpenWorldHint: boolPtr(true)}
	sandboxMutate := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(true)}
	sandboxRead := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: boolPtr(true)}
	sandboxClose := &mcp.ToolAnnotations{ReadOnlyHint: false, DestructiveHint: boolPtr(true), IdempotentHint: true, OpenWorldHint: boolPtr(true)}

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
		Name: "grouter_service_call", Title: "Call routed MCP service",
		Description: "Call a tool on a configured MCP server or MCP service route. gRouter load-balances and fails over between route members.",
		Annotations: generate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ServiceCallInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"tool": input.Tool, "arguments": input.Arguments}
		path := "/services/" + url.PathEscape(input.Service) + "/tools/call"
		result, err := api.DoJSON(ctx, http.MethodPost, path, payload)
		if err != nil {
			return nil, nil, err
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return nil, nil, err
		}
		var forwarded mcp.CallToolResult
		if err := json.Unmarshal(encoded, &forwarded); err != nil {
			return nil, nil, err
		}
		return &forwarded, nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_list_services", Title: "List gRouter services",
		Description: "List configured service and service-route names without exposing their remote addresses or credentials.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input ListServicesInput) (*mcp.CallToolResult, any, error) {
		path := "/services"
		if input.Type != "" {
			path += "?type=" + url.QueryEscape(input.Type)
		}
		result, err := api.DoJSON(ctx, http.MethodGet, path, nil)
		return nil, result, err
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
		Name: "grouter_web_search", Title: "Search the web",
		Description: "Search the public web through gRouter's load-balanced search providers. Returns normalized titles, URLs, snippets, scores, and optional page content.",
		Annotations: webRead,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input WebSearchInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"query": input.Query}
		putIfNotEmpty(payload, "model", input.Model)
		putIfNotNil(payload, "max_results", input.MaxResults)
		putIfNotNil(payload, "safe_search", input.SafeSearch)
		putIfNotNil(payload, "include_content", input.IncludeContent)
		putIfNotEmpty(payload, "mode", input.Mode)
		putIfNotEmpty(payload, "topic", input.Topic)
		putIfNotEmpty(payload, "time_range", input.TimeRange)
		putIfNotEmpty(payload, "start_date", input.StartDate)
		putIfNotEmpty(payload, "end_date", input.EndDate)
		putIfNotEmpty(payload, "include_domains", input.IncludeDomains)
		putIfNotEmpty(payload, "exclude_domains", input.ExcludeDomains)
		putIfNotEmpty(payload, "language", input.Language)
		putIfNotEmpty(payload, "country", input.Country)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/web/search", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_web_fetch", Title: "Fetch web pages",
		Description: "Fetch clean content from known web URLs through gRouter's load-balanced extraction providers.",
		Annotations: webRead,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input WebFetchInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"urls": input.URLs}
		putIfNotEmpty(payload, "model", input.Model)
		putIfNotEmpty(payload, "format", input.Format)
		putIfNotEmpty(payload, "mode", input.Mode)
		putIfNotNil(payload, "max_characters", input.MaxCharacters)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/web/fetch", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_browser_create", Title: "Create cloud browser",
		Description: "Create a stateful browser in a configured cloud provider. Provider load balancing occurs once; later calls remain pinned to the returned session_id.",
		Annotations: browserMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BrowserCreateInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{}
		putIfNotEmpty(payload, "model", input.Model)
		putIfNotNil(payload, "timeout_seconds", input.TimeoutSeconds)
		putIfNotEmpty(payload, "region", input.Region)
		putIfNotNil(payload, "proxies", input.Proxies)
		putIfNotEmpty(payload, "params", input.Params)
		viewport := map[string]any{}
		putIfNotNil(viewport, "width", input.Viewport.Width)
		putIfNotNil(viewport, "height", input.Viewport.Height)
		putIfNotEmpty(payload, "viewport", viewport)
		result, err := api.DoJSON(ctx, http.MethodPost, "/browser/sessions", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_create", Title: "Create cloud sandbox",
		Description: "Create a stateful cloud code sandbox through a configured E2B, Cloudflare Sandbox Bridge, or remote BoxLite provider. Routing happens once and the returned session stays pinned.",
		Annotations: sandboxMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxCreateInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{}
		putIfNotEmpty(payload, "model", input.Model)
		putIfNotNil(payload, "timeout_seconds", input.TimeoutSeconds)
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, "/sandbox/sessions", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_exec", Title: "Execute in cloud sandbox",
		Description: "Execute a shell command in a cloud sandbox. Supports foreground output or a background process with a returned log path.",
		Annotations: sandboxMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxExecInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"command": input.Command}
		putIfNotEmpty(payload, "cwd", input.Cwd)
		if len(input.Env) > 0 {
			payload["env"] = input.Env
		}
		putIfNotNil(payload, "timeout_seconds", input.TimeoutSeconds)
		putIfNotNil(payload, "background", input.Background)
		result, err := api.DoJSON(ctx, http.MethodPost, sandboxSessionPath(input.SessionID)+"/exec", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_read_file", Title: "Read cloud sandbox file",
		Description: "Read a UTF-8 or binary base64-encoded file from a cloud sandbox.",
		Annotations: sandboxRead,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxFileInput) (*mcp.CallToolResult, any, error) {
		query := url.Values{"path": []string{input.Path}}
		if input.Encoding != "" {
			query.Set("encoding", input.Encoding)
		}
		result, err := api.DoJSON(ctx, http.MethodGet, sandboxSessionPath(input.SessionID)+"/files?"+query.Encode(), nil)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_write_file", Title: "Write cloud sandbox file",
		Description: "Write UTF-8 or base64-encoded content to a file in a cloud sandbox.",
		Annotations: sandboxMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxWriteFileInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"path": input.Path, "content": input.Content}
		putIfNotEmpty(payload, "encoding", input.Encoding)
		result, err := api.DoJSON(ctx, http.MethodPut, sandboxSessionPath(input.SessionID)+"/files", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_list_files", Title: "List cloud sandbox files",
		Description: "List the immediate children of a directory in a cloud sandbox.",
		Annotations: sandboxRead,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxFileInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{}
		putIfNotEmpty(payload, "path", input.Path)
		result, err := api.DoJSON(ctx, http.MethodPost, sandboxSessionPath(input.SessionID)+"/files/list", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_process", Title: "Manage cloud sandbox process",
		Description: "Check, stop, or read logs from a background process started by grouter_sandbox_exec.",
		Annotations: sandboxMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxProcessInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"action": input.Action, "process_id": input.ProcessID}
		putIfNotNil(payload, "signal", input.Signal)
		putIfNotEmpty(payload, "log_path", input.LogPath)
		result, err := api.DoJSON(ctx, http.MethodPost, sandboxSessionPath(input.SessionID)+"/processes", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_expose_port", Title: "Expose cloud sandbox port",
		Description: "Create a provider-managed public tunnel for a service running in the cloud sandbox.",
		Annotations: sandboxMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxExposePortInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"port": input.Port}
		putIfNotEmpty(payload, "params", input.Params)
		result, err := api.DoJSON(ctx, http.MethodPost, sandboxSessionPath(input.SessionID)+"/ports", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_sandbox_close", Title: "Close cloud sandbox",
		Description: "Release a cloud sandbox and finalize duration billing. Always call this when code work is complete.",
		Annotations: sandboxClose,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input SandboxSessionInput) (*mcp.CallToolResult, any, error) {
		result, err := api.DoJSON(ctx, http.MethodDelete, sandboxSessionPath(input.SessionID), nil)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_browser_navigate", Title: "Navigate cloud browser",
		Description: "Open a public URL in an existing cloud browser session.",
		Annotations: browserMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BrowserNavigateInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"url": input.URL}
		putIfNotEmpty(payload, "wait_until", input.WaitUntil)
		putIfNotNil(payload, "timeout_ms", input.TimeoutMS)
		result, err := api.DoJSON(ctx, http.MethodPost, browserSessionPath(input.SessionID)+"/navigate", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_browser_observe", Title: "Observe cloud browser",
		Description: "Return visible page text and interactive elements with short-lived refs. Use the returned page_version with ref-based actions.",
		Annotations: webRead,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BrowserObserveInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{}
		putIfNotNil(payload, "max_elements", input.MaxElements)
		putIfNotNil(payload, "max_text_characters", input.MaxTextCharacters)
		putIfNotNil(payload, "timeout_ms", input.TimeoutMS)
		result, err := api.DoJSON(ctx, http.MethodPost, browserSessionPath(input.SessionID)+"/observe", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_browser_act", Title: "Act in cloud browser",
		Description: "Click, type, press a key, select an option, scroll, or wait in an existing cloud browser. Ref-based actions require the latest page_version.",
		Annotations: browserMutate,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BrowserActInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{"action": input.Action}
		putIfNotNil(payload, "page_version", input.PageVersion)
		putIfNotEmpty(payload, "ref", input.Ref)
		if input.Action == "type" {
			payload["text"] = input.Text
		}
		putIfNotEmpty(payload, "key", input.Key)
		putIfNotEmpty(payload, "value", input.Value)
		putIfNotNil(payload, "clear", input.Clear)
		if input.DeltaX != 0 {
			payload["delta_x"] = input.DeltaX
		}
		if input.DeltaY != 0 {
			payload["delta_y"] = input.DeltaY
		}
		putIfNotNil(payload, "timeout_ms", input.TimeoutMS)
		result, err := api.DoJSON(ctx, http.MethodPost, browserSessionPath(input.SessionID)+"/actions", payload)
		return nil, result, err
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_browser_screenshot", Title: "Screenshot cloud browser",
		Description: "Capture the current cloud browser page. Returns native MCP image content plus page metadata.",
		Annotations: webRead,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BrowserScreenshotInput) (*mcp.CallToolResult, any, error) {
		payload := map[string]any{}
		putIfNotNil(payload, "full_page", input.FullPage)
		putIfNotEmpty(payload, "format", input.Format)
		putIfNotNil(payload, "quality", input.Quality)
		putIfNotNil(payload, "timeout_ms", input.TimeoutMS)
		result, err := api.DoJSON(ctx, http.MethodPost, browserSessionPath(input.SessionID)+"/screenshots", payload)
		if err != nil {
			return nil, nil, err
		}
		metadata, ok := result.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("invalid screenshot response")
		}
		encoded, _ := metadata["image_base64"].(string)
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(data) == 0 {
			return nil, nil, fmt.Errorf("invalid screenshot image data")
		}
		mimeType, _ := metadata["mime_type"].(string)
		structured := make(map[string]any, len(metadata)-1)
		for key, value := range metadata {
			if key != "image_base64" {
				structured[key] = value
			}
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: data, MIMEType: mimeType}}}, structured, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "grouter_browser_close", Title: "Close cloud browser",
		Description: "Release a cloud browser session. Always call this when browser work is complete to stop cloud usage charges.",
		Annotations: browserClose,
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input BrowserSessionInput) (*mcp.CallToolResult, any, error) {
		result, err := api.DoJSON(ctx, http.MethodDelete, browserSessionPath(input.SessionID), nil)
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

func browserSessionPath(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "/browser/sessions/"
	}
	return "/browser/sessions/" + url.PathEscape(id)
}

func sandboxSessionPath(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "/sandbox/sessions/"
	}
	return "/sandbox/sessions/" + url.PathEscape(id)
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
