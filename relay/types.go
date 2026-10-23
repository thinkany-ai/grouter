package relay

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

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
	// Params carries provider-specific caller inputs. They override matching
	// model defaults before pricing and forwarding.
	Params map[string]any `json:"params,omitempty"`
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

	// ExtraParams are provider-native model defaults. Explicit request fields
	// win when the provider body is built.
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

	// UpstreamCostUSD is the provider-reported cost of this request
	// (OpenRouter's usage.cost). Never serialized: callers see selling prices.
	UpstreamCostUSD *float64 `json:"-"`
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
	// Params carries provider-specific caller inputs. It is flattened into the
	// provider body and overrides matching model defaults.
	Params map[string]any `json:"params,omitempty"`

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

	// ExtraParams are provider-native model defaults. AdapterParams contains
	// legacy/internal adapter directives retained for saved configurations.
	ExtraParams   map[string]any `json:"-"`
	AdapterParams map[string]any `json:"-"`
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
	Raw            []byte
	ImageCount     int
	Usage          *ImageUsage
	Pricing        *resolvedPricing
	SellingPricing *resolvedPricing
	UpstreamModel  string // exact request-variant endpoint that served the request
	LossRouted     bool   // served by a member priced above the selling price
}

// Seconds is the internal numeric representation of the public duration
// field. The gateway accepts either a JSON string or number and renders it
// back as a string when it appears in a request or task envelope.
type Seconds float64

func (s *Seconds) UnmarshalJSON(data []byte) error {
	var number float64
	if err := json.Unmarshal(data, &number); err == nil {
		*s = Seconds(number)
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return fmt.Errorf("duration must be a number or a numeric string")
	}
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "s"))
	if text == "" {
		*s = 0
		return nil
	}
	parsed, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return fmt.Errorf("duration must be a number or a numeric string")
	}
	*s = Seconds(parsed)
	return nil
}

func (s Seconds) MarshalJSON() ([]byte, error) { return json.Marshal(s.String()) }

// String renders the duration the way video APIs expect it: whole seconds
// without a trailing ".0".
func (s Seconds) String() string {
	return strconv.FormatFloat(float64(s), 'f', -1, 64)
}

// VideoReferences is a former nested reference-content surface retained for
// compatibility. New callers use the top-level reference_*_urls fields.
type VideoReferences struct {
	Images any `json:"images,omitempty"`
	Audio  any `json:"audio,omitempty"`
	Videos any `json:"videos,omitempty"`
}

// VideoInputs is the former nested media input surface. New callers use the
// top-level first_image_url/last_image_url/reference_*_urls fields; this type
// remains so requests produced by older gateway clients keep working.
type VideoInputs struct {
	FirstFrame      any `json:"first_frame,omitempty"`
	LastFrame       any `json:"last_frame,omitempty"`
	ReferenceImages any `json:"reference_images,omitempty"`
	ReferenceAudio  any `json:"reference_audio,omitempty"`
	ReferenceVideos any `json:"reference_videos,omitempty"`
}

// VideoRequest mirrors OpenAI's POST /v1/videos parameters, plus the gateway
// extensions shared with the images endpoint (async, reference content).
// Optional fields are omitted when unset so upstreams never see parameters
// the caller did not ask for.
type VideoRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	// Mode is an optional request discriminator available to variant rules.
	// Common values are text-to-video, image-to-video, and reference-to-video;
	// t2v/i2v/r2v are accepted aliases. Canonical inputs take precedence; mode
	// is only needed by legacy clients that have no
	// inspectable source field.
	Mode string `json:"mode,omitempty"`
	// Seconds is the normalized internal duration. The public JSON field is
	// duration; UnmarshalJSON below still accepts seconds from older clients.
	Seconds Seconds `json:"duration,omitempty"`
	Size    string  `json:"size,omitempty"`
	// AspectRatio is the provider-neutral ratio (for example 16:9). When both
	// it and Size are present, the explicit ratio wins.
	AspectRatio string `json:"aspect_ratio,omitempty"`
	// Resolution is a gateway extension for providers whose quality tier is
	// independent from aspect ratio (for example 768p versus 2K on fal).
	Resolution    string `json:"resolution,omitempty"`
	Quality       string `json:"quality,omitempty"`
	GenerateAudio *bool  `json:"generate_audio,omitempty"`
	N             *int   `json:"n,omitempty"`
	Seed          *int   `json:"seed,omitempty"`
	User          string `json:"user,omitempty"`
	// Params carries provider-specific caller inputs such as generate_audio.
	// Explicit caller values override atomic-model defaults.
	Params map[string]any `json:"params,omitempty"`

	// These five top-level fields are the canonical provider-neutral video
	// inputs. URL fields accept an http(s) URL or base64 data URI; reference
	// fields accept either one value or an array.
	FirstImageURL      any `json:"first_image_url,omitempty"`
	LastImageURL       any `json:"last_image_url,omitempty"`
	ReferenceImageURLs any `json:"reference_image_urls,omitempty"`
	ReferenceAudioURLs any `json:"reference_audio_urls,omitempty"`
	ReferenceVideoURLs any `json:"reference_video_urls,omitempty"`

	// InputReference is the former OpenAI-compatible image-to-video source.
	// Upstream OpenAI takes
	// an uploaded file; here it is an http(s) URL or a base64 data URI (a
	// multipart upload is converted to one). Image is the same thing under the
	// images endpoint's name, accepted so both endpoints feel alike.
	InputReference any `json:"input_reference,omitempty"`
	Image          any `json:"image,omitempty"`
	// Inputs is the former nested media input object. InputReference/Image,
	// Inputs, and References are retained as compatibility aliases.
	Inputs *VideoInputs `json:"inputs,omitempty"`
	// References is an older reference-content object.
	References *VideoReferences `json:"references,omitempty"`

	// Async selects the execution mode. Unset defaults to true — the request
	// returns a queued video object immediately, as OpenAI's videos API does.
	// Set it to false to block until the clip is ready.
	Async *bool `json:"async,omitempty"`

	// ImageList is InputReference/Image normalized by the handler; EditModel
	// is the atomic model's image-to-video model id, set during routing.
	ImageList          []string `json:"-"`
	LastFrame          string   `json:"-"`
	ReferenceImageList []string `json:"-"`
	ReferenceAudioList []string `json:"-"`
	ReferenceVideoList []string `json:"-"`
	EditModel          string   `json:"-"`

	// ExtraParams are provider-native model defaults. AdapterParams contains
	// legacy/internal adapter directives retained for saved configurations.
	ExtraParams   map[string]any `json:"-"`
	AdapterParams map[string]any `json:"-"`
}

// UnmarshalJSON accepts the former seconds request key while making duration
// canonical on every newly marshaled/stored request. When both are present,
// duration wins.
func (r *VideoRequest) UnmarshalJSON(data []byte) error {
	type requestAlias VideoRequest
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	aux := struct {
		*requestAlias
		LegacySeconds *Seconds `json:"seconds,omitempty"`
	}{requestAlias: (*requestAlias)(r)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if _, hasDuration := fields["duration"]; !hasDuration && aux.LegacySeconds != nil {
		r.Seconds = *aux.LegacySeconds
	}
	return nil
}

// IsAsync reports whether the request runs as a background task.
func (r *VideoRequest) IsAsync() bool { return r.Async == nil || *r.Async }

// BillingSeconds is the clip length one generation is priced on: what the
// caller asked for, or the model's configured default_seconds when it asked
// for nothing (video models then produce a fixed length of their own, and a
// per-second price would otherwise have nothing to multiply).
func (r *VideoRequest) BillingSeconds() float64 {
	if r.Seconds > 0 {
		return float64(r.Seconds)
	}
	if seconds, ok := numberParam(r.AdapterParams["default_seconds"]); ok && seconds > 0 {
		return seconds
	}
	return 0
}

// VideoResult carries a finished generation: the response body in the
// gateway's video shape ({"data":[{"url":…}]}) plus the fields needed for
// billing.
type VideoResult struct {
	Raw            []byte
	VideoCount     int
	Seconds        float64 // total generated duration when the upstream reports it
	Usage          *ImageUsage
	Pricing        *resolvedPricing
	SellingPricing *resolvedPricing
	UpstreamModel  string // exact mode-specific endpoint that served the request
	LossRouted     bool   // served by a member priced above the selling price
}

// MediaRequest is the request shape of the gateway's audio and music
// generation endpoints. The two families differ only in which models serve
// them and which prices they bill against, so they share one type. Optional
// fields are omitted when unset so upstreams never see a parameter the caller
// did not ask for.
type MediaRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	// Seconds is the normalized internal duration. The public JSON field is
	// duration; UnmarshalJSON below still accepts seconds from older clients.
	Seconds Seconds `json:"duration,omitempty"`
	N       *int    `json:"n,omitempty"`
	Seed    *int    `json:"seed,omitempty"`
	User    string  `json:"user,omitempty"`
	// Params carries provider-specific caller inputs. Explicit caller values
	// override model defaults before the request is priced and forwarded.
	Params map[string]any `json:"params,omitempty"`

	// Voice names the speaker for speech models. Lyrics carries the words for
	// music models that take them apart from the style prompt, and
	// Instrumental asks such a model for a track without vocals.
	Voice        string `json:"voice,omitempty"`
	Lyrics       string `json:"lyrics,omitempty"`
	Instrumental *bool  `json:"instrumental,omitempty"`
	// Speed and Instructions are the OpenAI speech controls. They also pass
	// through to providers whose TTS schema exposes the same fields.
	Speed        *float64 `json:"speed,omitempty"`
	Instructions string   `json:"instructions,omitempty"`
	// ResponseFormat is the container the caller wants back ("mp3", "wav", …).
	ResponseFormat string `json:"response_format,omitempty"`

	// Audio is the reference track for continuation, cover and audio-to-audio
	// models: an http(s) URL or a base64 data URI, or an array of either.
	Audio any `json:"audio,omitempty"`

	// Async selects the execution mode. Unset defaults to true — the request
	// returns a queued object immediately, as the videos endpoint does. Set it
	// to false to block until the file is ready.
	Async *bool `json:"async,omitempty"`

	// AudioList is Audio normalized by the handler; EditModel is the atomic
	// model's audio-to-audio model id, set during routing.
	AudioList []string `json:"-"`
	EditModel string   `json:"-"`

	// ExtraParams are provider-native model defaults. AdapterParams contains
	// legacy/internal adapter directives retained for saved configurations.
	ExtraParams   map[string]any `json:"-"`
	AdapterParams map[string]any `json:"-"`
}

// UnmarshalJSON provides the same duration/legacy-seconds behavior as video
// requests for the shared audio and music request shape.
func (r *MediaRequest) UnmarshalJSON(data []byte) error {
	type requestAlias MediaRequest
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	aux := struct {
		*requestAlias
		LegacySeconds *Seconds `json:"seconds,omitempty"`
	}{requestAlias: (*requestAlias)(r)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if _, hasDuration := fields["duration"]; !hasDuration && aux.LegacySeconds != nil {
		r.Seconds = *aux.LegacySeconds
	}
	return nil
}

// IsAsync reports whether the request runs as a background task.
func (r *MediaRequest) IsAsync() bool { return r.Async == nil || *r.Async }

// BillingSeconds is the length one generation is priced on: what the caller
// asked for, or the model's configured default_seconds when it asked for
// nothing (audio and music models then produce a fixed length of their own,
// and a per-second price would otherwise have nothing to multiply).
func (r *MediaRequest) BillingSeconds() float64 {
	if r.Seconds > 0 {
		return float64(r.Seconds)
	}
	if seconds, ok := numberParam(r.AdapterParams["default_seconds"]); ok && seconds > 0 {
		return seconds
	}
	return 0
}

// MediaResult carries a finished audio or music generation: the response body
// in the gateway's media shape ({"data":[{"url":…}]}) plus the fields needed
// for billing.
type MediaResult struct {
	Raw           []byte
	Count         int
	Seconds       float64 // total generated duration when the upstream reports it
	Usage         *ImageUsage
	UpstreamModel string // exact request-variant endpoint that served the request
	// Credits is provider-reported billing usage. ElevenLabs returns it in the
	// character-cost response header. CreditsEstimated is true only when the
	// adapter had to fall back to locally counting the input text.
	Credits          int
	CreditsEstimated bool
	Pricing          *resolvedPricing
	SellingPricing   *resolvedPricing
	LossRouted       bool // served by a member priced above the selling price

	// Inline carries generated audio the upstream answered with as bytes
	// rather than a hosted URL — ElevenLabs replies this way on every
	// endpoint. Raw is empty while it is set: the media pipeline uploads
	// these to object storage and builds Raw from the resulting URLs, so a
	// caller sees the same shape whichever way the upstream replied.
	Inline []InlineMedia

	// Stored marks a result whose files already live in the gateway's own
	// object storage, so the rehosting pass has nothing left to do.
	Stored bool
}

// InlineMedia is one generated file returned as bytes.
type InlineMedia struct {
	Data        []byte
	ContentType string
}

// SSE chunk for streaming
type ChatStreamChunk struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
}
