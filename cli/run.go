// Package cli implements the grouter-cli command used by people, scripts,
// skills, and Agent products that only support local stdio MCP servers.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/grouter/grouter/client"
	"github.com/grouter/grouter/mcpserver"
)

const usage = `Usage: grouter-cli [global options] <command> [options]

Global options:
  --base-url URL    gRouter API base (env: GROUTER_BASE_URL)
  --api-key KEY     gRouter API key (env: GROUTER_API_KEY)

Commands:
  capabilities      Show machine-readable gRouter capabilities
  models            List available models, optionally by type
  chat              Generate a chat completion
  image             Generate or edit images
  video             Generate video
  audio             Generate speech, sound effects, or ambience
  music             Generate music
  get               Poll a generation task
  mcp               Run the same tools as a local stdio MCP server

All non-binary results are printed as JSON. Use <command> --help for fields.
`

// Run executes one CLI invocation and returns a process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	global := flag.NewFlagSet("grouter-cli", flag.ContinueOnError)
	global.SetOutput(stderr)
	baseURL := global.String("base-url", os.Getenv("GROUTER_BASE_URL"), "gRouter API base URL")
	apiKey := global.String("api-key", os.Getenv("GROUTER_API_KEY"), "gRouter API key")
	global.Usage = func() { _, _ = io.WriteString(stderr, usage) }
	if err := global.Parse(args); err != nil {
		return 2
	}
	remaining := global.Args()
	if len(remaining) == 0 || remaining[0] == "help" || remaining[0] == "--help" || remaining[0] == "-h" {
		_, _ = io.WriteString(stdout, usage)
		return 0
	}

	command, commandArgs := remaining[0], remaining[1:]
	if hasHelp(commandArgs) {
		if command == "mcp" {
			fmt.Fprintln(stdout, "Usage: grouter-cli [global options] mcp\n\nRun a local stdio MCP server backed by the configured remote gRouter API.")
			return 0
		}
		_, err := runCommand(ctx, nil, command, commandArgs, stderr)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if command == "mcp" {
		if err := mcpserver.RunStdio(ctx, *baseURL, *apiKey); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}

	api, err := client.New(*baseURL, *apiKey)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	api.AppName = "grouter-cli"
	result, err := runCommand(ctx, api, command, commandArgs, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, err)
		return 1
	}
	if result == nil {
		return 0
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func runCommand(ctx context.Context, api *client.Client, command string, args []string, stderr io.Writer) (any, error) {
	switch command {
	case "capabilities":
		fs := commandFlags(command, stderr)
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		return api.DoJSON(ctx, http.MethodGet, "/capabilities", nil)
	case "models":
		fs := commandFlags(command, stderr)
		modelType := fs.String("type", "", "filter: chat, image, video, audio, music, search, fetch, sandbox, or browser")
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		result, err := api.DoJSON(ctx, http.MethodGet, "/models", nil)
		if err != nil {
			return nil, err
		}
		return filterModels(result, *modelType), nil
	case "chat":
		return runChat(ctx, api, args, stderr)
	case "image":
		return runImage(ctx, api, args, stderr)
	case "video":
		return runVideo(ctx, api, args, stderr)
	case "audio":
		return runAudio(ctx, api, args, stderr)
	case "music":
		return runMusic(ctx, api, args, stderr)
	case "get":
		return runGet(ctx, api, args, stderr)
	default:
		return nil, fmt.Errorf("unknown command %q", command)
	}
}

func runChat(ctx context.Context, api *client.Client, args []string, stderr io.Writer) (any, error) {
	fs := commandFlags("chat", stderr)
	model := fs.String("model", "", "public chat model ID (required)")
	prompt := fs.String("prompt", "", "user message (required)")
	system := fs.String("system", "", "optional system instruction")
	temperature := optionalFloat(fs, "temperature", "sampling temperature")
	maxTokens := optionalInt(fs, "max-tokens", "maximum output tokens")
	params := paramFlags{}
	fs.Var(&params, "param", "provider parameter key=value; repeatable; values accept JSON")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := require(*model, "model"); err != nil {
		return nil, err
	}
	if err := require(*prompt, "prompt"); err != nil {
		return nil, err
	}
	messages := make([]map[string]any, 0, 2)
	if *system != "" {
		messages = append(messages, map[string]any{"role": "system", "content": *system})
	}
	messages = append(messages, map[string]any{"role": "user", "content": *prompt})
	payload := map[string]any{"model": *model, "messages": messages, "stream": false}
	putOptional(payload, "temperature", temperature)
	putOptional(payload, "max_tokens", maxTokens)
	putParams(payload, params)
	return api.DoJSON(ctx, http.MethodPost, "/chat/completions", payload)
}

func runImage(ctx context.Context, api *client.Client, args []string, stderr io.Writer) (any, error) {
	fs := commandFlags("image", stderr)
	model := fs.String("model", "", "public image model ID (required)")
	prompt := fs.String("prompt", "", "generation or editing prompt (required)")
	size := fs.String("size", "", "image size")
	quality := fs.String("quality", "", "quality tier")
	n := optionalInt(fs, "n", "number of outputs")
	async := fs.Bool("async", true, "run as a background task")
	images := stringFlags{}
	params := paramFlags{}
	fs.Var(&images, "image", "source image URL or data URI; repeatable")
	fs.Var(&params, "param", "provider parameter key=value; repeatable; values accept JSON")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := requirePair(*model, "model", *prompt, "prompt"); err != nil {
		return nil, err
	}
	payload := map[string]any{"model": *model, "prompt": *prompt, "async": *async}
	putString(payload, "size", *size)
	putString(payload, "quality", *quality)
	putOptional(payload, "n", n)
	putSlice(payload, "image", images)
	putParams(payload, params)
	return api.DoJSON(ctx, http.MethodPost, "/images/generations", payload)
}

func runVideo(ctx context.Context, api *client.Client, args []string, stderr io.Writer) (any, error) {
	fs := commandFlags("video", stderr)
	model := fs.String("model", "", "public video model ID (required)")
	prompt := fs.String("prompt", "", "video prompt (required)")
	duration := optionalFloat(fs, "duration", "duration in seconds")
	size := fs.String("size", "", "frame size")
	aspectRatio := fs.String("aspect-ratio", "", "aspect ratio such as 16:9")
	resolution := fs.String("resolution", "", "resolution tier")
	firstImage := fs.String("first-image-url", "", "first-frame URL or data URI")
	lastImage := fs.String("last-image-url", "", "last-frame URL or data URI")
	async := fs.Bool("async", true, "run as a background task")
	referenceImages, referenceAudio, referenceVideos := stringFlags{}, stringFlags{}, stringFlags{}
	params := paramFlags{}
	fs.Var(&referenceImages, "reference-image-url", "reference image; repeatable")
	fs.Var(&referenceAudio, "reference-audio-url", "reference audio; repeatable")
	fs.Var(&referenceVideos, "reference-video-url", "reference video; repeatable")
	fs.Var(&params, "param", "provider parameter key=value; repeatable; values accept JSON")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := requirePair(*model, "model", *prompt, "prompt"); err != nil {
		return nil, err
	}
	payload := map[string]any{"model": *model, "prompt": *prompt, "async": *async}
	putOptional(payload, "duration", duration)
	putString(payload, "size", *size)
	putString(payload, "aspect_ratio", *aspectRatio)
	putString(payload, "resolution", *resolution)
	putString(payload, "first_image_url", *firstImage)
	putString(payload, "last_image_url", *lastImage)
	putSlice(payload, "reference_image_urls", referenceImages)
	putSlice(payload, "reference_audio_urls", referenceAudio)
	putSlice(payload, "reference_video_urls", referenceVideos)
	putParams(payload, params)
	return api.DoJSON(ctx, http.MethodPost, "/videos/generations", payload)
}

func runAudio(ctx context.Context, api *client.Client, args []string, stderr io.Writer) (any, error) {
	fs := commandFlags("audio", stderr)
	model := fs.String("model", "", "public audio model ID (required)")
	prompt := fs.String("prompt", "", "speech, sound-effect, or ambience prompt (required)")
	voice := fs.String("voice", "", "voice name or ID")
	speed := optionalFloat(fs, "speed", "speaking speed from 0.25 to 4.0")
	instructions := fs.String("instructions", "", "speaking-style instructions")
	duration := optionalFloat(fs, "duration", "duration in seconds")
	format := fs.String("format", "", "response format such as mp3 or wav")
	async := fs.Bool("async", true, "run as a background task")
	references := stringFlags{}
	params := paramFlags{}
	fs.Var(&references, "reference-audio", "reference audio URL or data URI; repeatable")
	fs.Var(&params, "param", "provider parameter key=value; repeatable; values accept JSON")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := requirePair(*model, "model", *prompt, "prompt"); err != nil {
		return nil, err
	}
	payload := map[string]any{"model": *model, "prompt": *prompt, "async": *async}
	putString(payload, "voice", *voice)
	putOptional(payload, "speed", speed)
	putString(payload, "instructions", *instructions)
	putString(payload, "response_format", *format)
	putOptional(payload, "duration", duration)
	putSlice(payload, "audio", references)
	putParams(payload, params)
	return api.DoJSON(ctx, http.MethodPost, "/audios/generations", payload)
}

func runMusic(ctx context.Context, api *client.Client, args []string, stderr io.Writer) (any, error) {
	fs := commandFlags("music", stderr)
	model := fs.String("model", "", "public music model ID (required)")
	prompt := fs.String("prompt", "", "style or musical description")
	lyrics := fs.String("lyrics", "", "lyrics")
	instrumental := fs.Bool("instrumental", false, "request an instrumental track")
	duration := optionalFloat(fs, "duration", "duration in seconds")
	async := fs.Bool("async", true, "run as a background task")
	references := stringFlags{}
	params := paramFlags{}
	fs.Var(&references, "reference-audio", "reference audio URL or data URI; repeatable")
	fs.Var(&params, "param", "provider parameter key=value; repeatable; values accept JSON")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := require(*model, "model"); err != nil {
		return nil, err
	}
	if *prompt == "" && *lyrics == "" {
		return nil, fmt.Errorf("prompt or lyrics is required")
	}
	payload := map[string]any{"model": *model, "prompt": *prompt, "instrumental": *instrumental, "async": *async}
	putString(payload, "lyrics", *lyrics)
	putOptional(payload, "duration", duration)
	putSlice(payload, "audio", references)
	putParams(payload, params)
	return api.DoJSON(ctx, http.MethodPost, "/music/generations", payload)
}

func runGet(ctx context.Context, api *client.Client, args []string, stderr io.Writer) (any, error) {
	fs := commandFlags("get", stderr)
	kind := fs.String("type", "", "image, video, audio, or music (required)")
	id := fs.String("id", "", "generation task ID (required)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := requirePair(*kind, "type", *id, "id"); err != nil {
		return nil, err
	}
	var path string
	switch strings.ToLower(*kind) {
	case "image":
		path = "/images/generations/" + url.PathEscape(*id)
	case "video":
		path = "/videos/generations/" + url.PathEscape(*id)
	case "audio":
		path = "/audios/generations/" + url.PathEscape(*id)
	case "music":
		path = "/music/generations/" + url.PathEscape(*id)
	default:
		return nil, fmt.Errorf("type must be image, video, audio, or music")
	}
	return api.DoJSON(ctx, http.MethodGet, path, nil)
}

func commandFlags(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func hasHelp(args []string) bool {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}

type stringFlags []string

func (f *stringFlags) String() string { return strings.Join(*f, ",") }
func (f *stringFlags) Set(value string) error {
	*f = append(*f, value)
	return nil
}

type paramFlags map[string]any

func (f *paramFlags) String() string {
	data, _ := json.Marshal(f)
	return string(data)
}

func (f *paramFlags) Set(value string) error {
	key, raw, ok := strings.Cut(value, "=")
	key = strings.TrimSpace(key)
	if !ok || key == "" {
		return fmt.Errorf("parameter must be key=value")
	}
	if *f == nil {
		*f = paramFlags{}
	}
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		parsed = raw
	}
	(*f)[key] = parsed
	return nil
}

type optionalValue[T any] struct {
	set   bool
	value T
	parse func(string) (T, error)
}

func (v *optionalValue[T]) String() string {
	if !v.set {
		return ""
	}
	return fmt.Sprint(v.value)
}

func (v *optionalValue[T]) Set(raw string) error {
	value, err := v.parse(raw)
	if err != nil {
		return err
	}
	v.value, v.set = value, true
	return nil
}

func optionalInt(fs *flag.FlagSet, name, help string) *optionalValue[int] {
	v := &optionalValue[int]{parse: strconv.Atoi}
	fs.Var(v, name, help)
	return v
}

func optionalFloat(fs *flag.FlagSet, name, help string) *optionalValue[float64] {
	v := &optionalValue[float64]{parse: func(raw string) (float64, error) { return strconv.ParseFloat(raw, 64) }}
	fs.Var(v, name, help)
	return v
}

func require(value, name string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

func requirePair(first, firstName, second, secondName string) error {
	if err := require(first, firstName); err != nil {
		return err
	}
	return require(second, secondName)
}

func putOptional[T any](payload map[string]any, key string, value *optionalValue[T]) {
	if value != nil && value.set {
		payload[key] = value.value
	}
}

func putString(payload map[string]any, key, value string) {
	if value != "" {
		payload[key] = value
	}
}

func putSlice(payload map[string]any, key string, values []string) {
	if len(values) > 0 {
		payload[key] = values
	}
}

func putParams(payload map[string]any, params paramFlags) {
	if len(params) > 0 {
		payload["params"] = map[string]any(params)
	}
}

func filterModels(result any, modelType string) any {
	modelType = strings.ToLower(strings.TrimSpace(modelType))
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
		if model, ok := item.(map[string]any); ok && model["model_type"] == modelType {
			filtered = append(filtered, item)
		}
	}
	envelope["data"] = filtered
	return envelope
}
