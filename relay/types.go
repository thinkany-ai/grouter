package relay

import "encoding/json"

// OpenAI-compatible request/response types

type ChatRequest struct {
	Model         string                     `json:"model"`
	Messages      []ChatMessage              `json:"messages"`
	Stream        bool                       `json:"stream,omitempty"`
	StreamOptions *StreamOptions             `json:"stream_options,omitempty"`
	Temperature   *float64                   `json:"temperature,omitempty"`
	TopP          *float64                   `json:"top_p,omitempty"`
	MaxTokens     *int                       `json:"max_tokens,omitempty"`
	Stop          any                        `json:"stop,omitempty"`
	Provider      *OpenRouterProviderRouting `json:"provider,omitempty"`
	// PromptCacheKey (OpenAI param) also pins provider affinity in routing
	PromptCacheKey string `json:"prompt_cache_key,omitempty"`

	// Function calling. Kept as raw JSON so every upstream dialect of the
	// tool schema survives the round trip byte for byte — we only route
	// these, we never interpret them. Dropping them (which is what an
	// absent field does, since binding discards unknown keys) leaves the
	// model unaware it has tools at all: it answers in prose, or invents a
	// plausible-looking call in the text.
	Tools             json.RawMessage `json:"tools,omitempty"`
	ToolChoice        json.RawMessage `json:"tool_choice,omitempty"`
	ParallelToolCalls *bool           `json:"parallel_tool_calls,omitempty"`

	// ExtraParams from the atomic model config, merged into the upstream
	// request body just before sending (in the upstream API's format)
	ExtraParams map[string]any `json:"-"`
}

// StreamOptions requests usage accounting on the final SSE chunk
// for OpenAI-compatible upstreams (openai.com/spec "stream_options")
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type OpenRouterProviderRouting struct {
	Order          []string `json:"order,omitempty"`
	Only           []string `json:"only,omitempty"`
	Ignore         []string `json:"ignore,omitempty"`
	AllowFallbacks *bool    `json:"allow_fallbacks,omitempty"`
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"` // string or []ContentPart
	// Reasoning models (DeepSeek thinking mode etc.) return their thoughts
	// here; passed through so clients don't lose it
	ReasoningContent string `json:"reasoning_content,omitempty"`

	// Function calling, both directions: the assistant's calls come back
	// here, and the client replays them plus the matching `role: "tool"`
	// results on the next turn. A multi-turn tool conversation needs all
	// three fields to survive.
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ToolCall struct {
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Index    *int             `json:"index,omitempty"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name string `json:"name,omitempty"`
	// Streamed in fragments, so it stays a string all the way through
	Arguments string `json:"arguments,omitempty"`
}

type ContentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

type ImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type ChatResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   *Usage   `json:"usage,omitempty"`
}

type Choice struct {
	Index        int          `json:"index"`
	Message      *ChatMessage `json:"message,omitempty"`
	Delta        *ChatMessage `json:"delta,omitempty"`
	FinishReason *string      `json:"finish_reason"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`

	// Cache accounting, populated when the upstream reports it and passed
	// through to clients. OpenAI-compatible upstreams use
	// prompt_tokens_details.cached_tokens; DeepSeek additionally reports
	// prompt_cache_hit_tokens at the top level.
	PromptTokensDetails  *PromptTokensDetails `json:"prompt_tokens_details,omitempty"`
	PromptCacheHitTokens int                  `json:"prompt_cache_hit_tokens,omitempty"`
}

type PromptTokensDetails struct {
	CachedTokens int `json:"cached_tokens"`
}

// CachedPromptTokens returns how many prompt tokens were cache hits,
// normalized across the upstream-specific fields and capped at PromptTokens.
func (u *Usage) CachedPromptTokens() int {
	if u == nil {
		return 0
	}
	cached := u.PromptCacheHitTokens
	if u.PromptTokensDetails != nil && u.PromptTokensDetails.CachedTokens > cached {
		cached = u.PromptTokensDetails.CachedTokens
	}
	if cached > u.PromptTokens {
		cached = u.PromptTokens
	}
	return cached
}

// ImageRequest mirrors OpenAI's POST /v1/images/generations parameters.
// Optional fields use omitempty/pointers so parameters the caller didn't set
// are never forwarded upstream (models reject params they don't support).
type ImageRequest struct {
	Model             string `json:"model"`
	Prompt            string `json:"prompt"`
	N                 *int   `json:"n,omitempty"`
	Size              string `json:"size,omitempty"`
	Quality           string `json:"quality,omitempty"`
	Style             string `json:"style,omitempty"`
	ResponseFormat    string `json:"response_format,omitempty"`
	OutputFormat      string `json:"output_format,omitempty"`
	OutputCompression *int   `json:"output_compression,omitempty"`
	Background        string `json:"background,omitempty"`
	Moderation        string `json:"moderation,omitempty"`
	Stream            *bool  `json:"stream,omitempty"`
	PartialImages     *int   `json:"partial_images,omitempty"`
	User              string `json:"user,omitempty"`

	// Async is a gateway extension to the OpenAI Images API: when true the
	// request returns a task envelope immediately and runs in the background
	// (poll GET /v1/images/generations/{id}). Cleared before the request is
	// forwarded upstream.
	Async bool `json:"async,omitempty"`

	// Image is a gateway extension: source image(s) that switch the request
	// to edit (image-to-image) mode. Accepts a string or an array of strings;
	// each entry is an http(s) URL or a base64 data URI.
	Image any `json:"image,omitempty"`

	// ImageList is Image normalized by the handler; EditModel is the atomic
	// model's edit-mode upstream model id, set during routing.
	ImageList []string `json:"-"`
	EditModel string   `json:"-"`

	// ExtraParams from the atomic model config, merged into the upstream
	// request body just before sending
	ExtraParams map[string]any `json:"-"`
}

// ImageUsage is the token usage reported by gpt-image-* models
// (dall-e models report no usage; billing falls back to per-image price)
type ImageUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// ImageResult carries the upstream response verbatim plus the fields the
// gateway needs for billing. Raw is relayed to the client untouched so
// upstream fields are never silently dropped.
type ImageResult struct {
	Raw        []byte
	ImageCount int
	Usage      *ImageUsage
}

// SSE chunk for streaming
type ChatStreamChunk struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
}
