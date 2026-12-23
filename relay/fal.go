package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// FalProvider relays media generation to fal.ai (https://fal.run/{model-id}):
// images, video, audio and music. fal is media only; chat requests are
// rejected so routing falls through to the next provider.
type FalProvider struct{}

var errFalChatUnsupported = errors.New("fal.ai provider only supports media generation")

func (p *FalProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return nil, errFalChatUnsupported
}

func (p *FalProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return nil, errFalChatUnsupported
}

type falImageSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

type falImageRequest struct {
	Prompt       string        `json:"prompt"`
	NumImages    *int          `json:"num_images,omitempty"`
	ImageSize    *falImageSize `json:"image_size,omitempty"`
	OutputFormat string        `json:"output_format,omitempty"`
	// ImageURLs carries the source images for edit (image-to-image) models;
	// fal accepts both hosted URLs and base64 data URIs
	ImageURLs []string `json:"image_urls,omitempty"`
}

type falImageResponse struct {
	Images []struct {
		URL         string `json:"url"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		ContentType string `json:"content_type"`
	} `json:"images"`
}

// falQueuePollInterval and falQueueTimeout bound the status polling loop for
// fal's queue API. Video and audio models can take substantially longer than
// images; the timeout is a safety net so a lost job never pins a goroutine
// forever.
const (
	falQueuePollInterval = 1500 * time.Millisecond
	falQueueTimeout      = 30 * time.Minute
)

// GenerateImage translates an OpenAI-format request to fal's schema and the
// fal response back to OpenAI's format. The upstream model is the fal model
// id (e.g. "fal-ai/flux/dev") and becomes part of the URL. OpenAI params
// without a fal equivalent (quality, style, background, ...) are dropped;
// fal returns hosted URLs, so response_format=b64_json is not honored.
//
// Against fal's official endpoint the request goes through the queue API
// (submit + status polling), which fal recommends over the blocking
// fal.run endpoint. Custom base URLs keep the direct synchronous call.
func (p *FalProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	upstreamModel, body, err := falBuildImageRequest(req)
	if err != nil {
		return nil, err
	}

	base := provider.DefaultBaseURL()
	if queueBase := falQueueBaseURL(base); queueBase != "" {
		return falGenerateViaQueue(queueBase, provider.Key, upstreamModel, body)
	}
	return falGenerateSync(base, provider.Key, upstreamModel, body)
}

// SubmitImageTask verifies the key/model by queueing a job without waiting
// for the result. Custom (non-queue) base URLs fall back to a full
// synchronous generation, which is the only call they support.
func (p *FalProvider) SubmitImageTask(provider *model.Provider, req *ImageRequest) error {
	upstreamModel, body, err := falBuildImageRequest(req)
	if err != nil {
		return err
	}

	base := provider.DefaultBaseURL()
	queueBase := falQueueBaseURL(base)
	if queueBase == "" {
		_, err := falGenerateSync(base, provider.Key, upstreamModel, body)
		return err
	}

	_, err = falSubmitQueue(queueBase, provider.Key, upstreamModel, body)
	return err
}

// falBuildImageRequest translates the OpenAI-format request into fal's body
// and resolves which fal model id serves it (edit model for image-to-image).
func falBuildImageRequest(req *ImageRequest) (upstreamModel string, body []byte, err error) {
	upstreamModel = req.Model
	falReq := falImageRequest{
		Prompt:       req.Prompt,
		NumImages:    req.N,
		OutputFormat: req.OutputFormat,
	}
	falReq.ImageSize = parseFalImageSize(req.Size)

	if len(req.ImageList) > 0 {
		// fal splits text-to-image and image-to-image into separate model
		// ids; edits need the dedicated edit model configured on the atomic
		// model. Failing here lets routing try the next provider.
		if req.EditModel == "" {
			return "", nil, fmt.Errorf("model %s has no edit model configured for image editing", req.Model)
		}
		upstreamModel = req.EditModel
		falReq.ImageURLs = req.ImageList
	}

	body, err = json.Marshal(falReq)
	if err != nil {
		return "", nil, err
	}
	return upstreamModel, mergeExtraParams(body, req.ExtraParams), nil
}

type falVideoRequest struct {
	Prompt string `json:"prompt"`
	// Duration is a number for most fal models but a string ("8s") for the
	// Veo family, hence the untyped field. Only sent when the caller asked
	// for a specific length.
	Duration    any    `json:"duration,omitempty"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
	Resolution  string `json:"resolution,omitempty"`
	Seed        *int   `json:"seed,omitempty"`
	// ImageURL is the source frame for image-to-video models; fal accepts
	// both hosted URLs and base64 data URIs
	ImageURL string `json:"image_url,omitempty"`
}

type falVideoResponse struct {
	Video  *falFile  `json:"video"`
	Videos []falFile `json:"videos"`
}

type falFile struct {
	URL string `json:"url"`
}

// GenerateVideo translates an OpenAI-format video request to fal's schema and
// the fal response back to the gateway's video shape. Only parameters the
// caller actually set are forwarded (size becomes aspect_ratio, seconds
// becomes duration); everything else a model supports — resolution, audio,
// negative prompts — belongs in the atomic model's extra params, since fal
// model schemas differ too much to guess at.
func (p *FalProvider) GenerateVideo(provider *model.Provider, req *VideoRequest) (*VideoResult, error) {
	upstreamModel, body, err := falBuildVideoRequest(req)
	if err != nil {
		return nil, err
	}

	base := provider.DefaultBaseURL()
	queueBase := falQueueBaseURL(base)
	if queueBase == "" {
		raw, err := falDo("POST", strings.TrimRight(base, "/")+"/"+strings.TrimLeft(upstreamModel, "/"), provider.Key, body)
		if err != nil {
			return nil, err
		}
		return falConvertVideoResponse(raw, req)
	}

	raw, err := falRunQueue(queueBase, provider.Key, upstreamModel, body)
	if err != nil {
		return nil, err
	}
	return falConvertVideoResponse(raw, req)
}

// SubmitVideoTask verifies the key/model by queueing a job without rendering
// the clip, which would cost money and take minutes.
func (p *FalProvider) SubmitVideoTask(provider *model.Provider, req *VideoRequest) error {
	upstreamModel, body, err := falBuildVideoRequest(req)
	if err != nil {
		return err
	}

	base := provider.DefaultBaseURL()
	queueBase := falQueueBaseURL(base)
	if queueBase == "" {
		_, err := falDo("POST", strings.TrimRight(base, "/")+"/"+strings.TrimLeft(upstreamModel, "/"), provider.Key, body)
		return err
	}
	_, err = falSubmitQueue(queueBase, provider.Key, upstreamModel, body)
	return err
}

// falBuildVideoRequest translates the request into fal's body and resolves
// which fal model id serves it (the image-to-video model when a source frame
// is present).
func falBuildVideoRequest(req *VideoRequest) (upstreamModel string, body []byte, err error) {
	upstreamModel = req.Model
	falReq := falVideoRequest{
		Prompt:      req.Prompt,
		AspectRatio: videoAspectRatio(req),
		Resolution:  req.Resolution,
		Seed:        req.Seed,
	}

	var sourceField string
	var sourceValue any
	if len(req.ImageList) > 0 {
		// fal splits text-to-video and image-to-video into separate model ids;
		// a source frame needs the model's configured edit model. Failing here
		// lets routing try the next provider.
		if req.EditModel == "" {
			return "", nil, fmt.Errorf("model %s has no image-to-video model configured", req.Model)
		}
		upstreamModel = req.EditModel
		// Most fal video models take one first frame. A mode-specific
		// image_field override can target reference endpoints and preserves a
		// list when several source images were supplied.
		sourceField = mediaParamField(req.AdapterParams, "image_field", "image_url")
		sourceValue = req.ImageList[0]
		if sourceField != "image_url" && len(req.ImageList) > 1 {
			sourceValue = req.ImageList
		}
	}
	if req.Seconds > 0 {
		falReq.Duration = falDurationValue(upstreamModel, req.Seconds, req.AdapterParams)
	}

	body, err = json.Marshal(falReq)
	if err != nil {
		return "", nil, err
	}
	canonical := make(map[string]any)
	if sourceField != "" {
		canonical[sourceField] = sourceValue
	}
	applyVideoLastFrameParam(canonical, req, "end_image_url")
	imageField, audioField, videoField := falReferenceFields(upstreamModel)
	applyVideoReferenceParams(canonical, req, imageField, audioField, videoField)
	applyCommonVideoParams(canonical, req)
	body = mergeExtraParams(body, canonical)
	return upstreamModel, mergeExtraParams(body, req.ExtraParams), nil
}

// falReferenceFields picks the default reference-to-video field names from
// the resolved fal upstream endpoint (not the public gateway alias). Seedance
// reference endpoints (e.g. bytedance/seedance-2.0/us/reference-to-video,
// bytedance/seedance-2.5/reference-to-video, bytedance/seedance-2.6/reference-to-video)
// use image_urls/audio_urls/video_urls instead of reference_*_urls. Explicit
// adapter directives in extra_params still take precedence.
func falReferenceFields(upstreamModel string) (imageField, audioField, videoField string) {
	normalized := strings.ToLower(strings.Trim(upstreamModel, "/"))
	if strings.Contains(normalized, "bytedance/seedance") && strings.HasSuffix(normalized, "/reference-to-video") {
		return "image_urls", "audio_urls", "video_urls"
	}
	return "reference_image_urls", "reference_audio_urls", "reference_video_urls"
}

// falDurationValue renders the clip length the way a model's schema expects
// it. The Veo family takes a suffixed string ("8s"), everything else a plain
// number. The "duration_format" extra param ("seconds" | "string" | "number")
// overrides the guess for models these heuristics don't know.
func falDurationValue(model string, seconds Seconds, extraParams map[string]any) any {
	format, _ := extraParams["duration_format"].(string)
	if format == "" {
		format = "number"
		if strings.Contains(strings.ToLower(model), "veo") {
			format = "seconds"
		}
	}
	switch format {
	case "seconds":
		return seconds.String() + "s"
	case "string":
		return seconds.String()
	default:
		return float64(seconds)
	}
}

// falConvertVideoResponse converts a fal video payload into the gateway's
// video shape.
func falConvertVideoResponse(raw []byte, req *VideoRequest) (*VideoResult, error) {
	var falResp falVideoResponse
	if err := json.Unmarshal(raw, &falResp); err != nil {
		return nil, fmt.Errorf("invalid upstream response: %w", err)
	}

	urls := make([]string, 0, 1)
	if falResp.Video != nil && falResp.Video.URL != "" {
		urls = append(urls, falResp.Video.URL)
	}
	for _, video := range falResp.Videos {
		if video.URL != "" {
			urls = append(urls, video.URL)
		}
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("upstream returned no videos: %s", string(raw))
	}
	return videoURLsToResult(urls, req.BillingSeconds())
}

// GenerateAudio and GenerateMusic run fal's audio and music models (ElevenLabs
// TTS, stable-audio, minimax-music, …) through the same queue API as video.
// The two families share one implementation: on fal they are ordinary models
// whose only difference is which schema they happen to expose.
func (p *FalProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateMedia(provider, req)
}

func (p *FalProvider) GenerateMusic(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateMedia(provider, req)
}

// SubmitAudioTask and SubmitMusicTask verify the key/model by queueing a job
// without generating the file, which costs money and takes time.
func (p *FalProvider) SubmitAudioTask(provider *model.Provider, req *MediaRequest) error {
	return p.submitMedia(provider, req)
}

func (p *FalProvider) SubmitMusicTask(provider *model.Provider, req *MediaRequest) error {
	return p.submitMedia(provider, req)
}

func (p *FalProvider) generateMedia(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	upstreamModel, body, err := falBuildMediaRequest(req)
	if err != nil {
		return nil, err
	}

	base := provider.DefaultBaseURL()
	queueBase := falQueueBaseURL(base)

	var raw []byte
	if queueBase == "" {
		raw, err = falDo("POST", strings.TrimRight(base, "/")+"/"+strings.TrimLeft(upstreamModel, "/"), provider.Key, body)
	} else {
		raw, err = falRunQueue(queueBase, provider.Key, upstreamModel, body)
	}
	if err != nil {
		return nil, err
	}

	urls := mediaOutputURLs(raw, req.AdapterParams)
	if len(urls) == 0 {
		return nil, fmt.Errorf("upstream returned no audio: %s", string(raw))
	}
	return mediaURLsToResult(urls, req.BillingSeconds())
}

func (p *FalProvider) submitMedia(provider *model.Provider, req *MediaRequest) error {
	upstreamModel, body, err := falBuildMediaRequest(req)
	if err != nil {
		return err
	}

	base := provider.DefaultBaseURL()
	queueBase := falQueueBaseURL(base)
	if queueBase == "" {
		_, err := falDo("POST", strings.TrimRight(base, "/")+"/"+strings.TrimLeft(upstreamModel, "/"), provider.Key, body)
		return err
	}
	_, err = falSubmitQueue(queueBase, provider.Key, upstreamModel, body)
	return err
}

// falBuildMediaRequest translates an audio or music request into fal's body.
// The input is assembled as a map rather than a struct because fal audio
// schemas share almost nothing: the prompt is "prompt" on music models and
// "text" on TTS ones, so every field name here is overridable through the
// atomic model's extra params.
func falBuildMediaRequest(req *MediaRequest) (upstreamModel string, body []byte, err error) {
	upstreamModel = req.Model
	input := map[string]any{}

	if req.Prompt != "" {
		input[mediaParamField(req.AdapterParams, "prompt_field", "prompt")] = req.Prompt
	}
	lyrics := req.Lyrics
	if lyrics == "" && falRequiresLyrics(upstreamModel) {
		// Music 3 requires a lyrics string even though the gateway's music
		// contract deliberately allows prompt-only requests. Turn the prompt
		// into a minimal, valid verse so callers do not need model-specific
		// knowledge just to submit a generation. An explicit lyrics value
		// always wins above this compatibility fallback.
		lyrics = "[verse]\n" + strings.TrimSpace(req.Prompt)
	}
	if lyrics != "" {
		input["lyrics"] = lyrics
	}
	if req.Voice != "" {
		input["voice"] = req.Voice
	}
	if req.Speed != nil {
		input["speed"] = *req.Speed
	}
	if req.Instructions != "" {
		input["instructions"] = req.Instructions
	}
	if req.Instrumental != nil {
		input["instrumental"] = *req.Instrumental
	}
	if req.ResponseFormat != "" {
		input["output_format"] = req.ResponseFormat
	}
	if req.Seed != nil {
		input["seed"] = *req.Seed
	}
	if len(req.AudioList) > 0 {
		// Some families ship continuation and cover as a separate model id;
		// a configured audio-to-audio model wins when set.
		if req.EditModel != "" {
			upstreamModel = req.EditModel
		}
		input[mediaParamField(req.AdapterParams, "audio_field", "reference_audio_url")] = req.AudioList[0]
	}
	if req.Seconds > 0 {
		durationField := mediaParamField(req.AdapterParams, "duration_field", "duration")
		input[durationField] = falDurationValue(upstreamModel, req.Seconds, req.AdapterParams)
	}

	body, err = json.Marshal(input)
	if err != nil {
		return "", nil, err
	}
	return upstreamModel, mergeExtraParams(body, req.ExtraParams), nil
}

// falRequiresLyrics identifies fal endpoints whose public schema requires a
// separate lyrics field in addition to the music description prompt.
func falRequiresLyrics(upstreamModel string) bool {
	return strings.Trim(strings.TrimSpace(upstreamModel), "/") == "minimax/music-3"
}

// falQueueBaseURL maps fal's public endpoint to its queue endpoint. Custom
// base URLs (proxies, tests) return "" and use the synchronous path.
func falQueueBaseURL(base string) string {
	trimmed := strings.TrimRight(base, "/")
	switch {
	case strings.HasSuffix(trimmed, "://queue.fal.run"):
		return trimmed
	case strings.HasSuffix(trimmed, "://fal.run"):
		return strings.Replace(trimmed, "://fal.run", "://queue.fal.run", 1)
	}
	return ""
}

func falGenerateSync(base, key, model string, body []byte) (*ImageResult, error) {
	url := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(model, "/")
	raw, err := falDo("POST", url, key, body)
	if err != nil {
		return nil, err
	}
	return falConvertResponse(raw)
}

type falQueueSubmitResponse struct {
	RequestID   string `json:"request_id"`
	StatusURL   string `json:"status_url"`
	ResponseURL string `json:"response_url"`
}

type falQueueStatus struct {
	Status string `json:"status"` // IN_QUEUE | IN_PROGRESS | COMPLETED
}

// falSubmitQueue submits a job to queue.fal.run and returns its handle.
func falSubmitQueue(queueBase, key, model string, body []byte) (*falQueueSubmitResponse, error) {
	submitURL := strings.TrimRight(queueBase, "/") + "/" + strings.TrimLeft(model, "/")
	raw, err := falDo("POST", submitURL, key, body)
	if err != nil {
		return nil, err
	}
	var submitted falQueueSubmitResponse
	if err := json.Unmarshal(raw, &submitted); err != nil || submitted.StatusURL == "" || submitted.ResponseURL == "" {
		return nil, fmt.Errorf("invalid queue submit response: %s", string(raw))
	}
	return &submitted, nil
}

// falGenerateViaQueue runs an image job through the queue API and converts
// the final response.
func falGenerateViaQueue(queueBase, key, model string, body []byte) (*ImageResult, error) {
	raw, err := falRunQueue(queueBase, key, model, body)
	if err != nil {
		return nil, err
	}
	return falConvertResponse(raw)
}

// falRunQueue submits the job to queue.fal.run, polls its status until
// completion and returns the raw final response.
func falRunQueue(queueBase, key, model string, body []byte) ([]byte, error) {
	submitted, err := falSubmitQueue(queueBase, key, model, body)
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(falQueueTimeout)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("fal queue request %s timed out after %s", submitted.RequestID, falQueueTimeout)
		}
		time.Sleep(falQueuePollInterval)

		statusRaw, err := falDo("GET", submitted.StatusURL, key, nil)
		if err != nil {
			return nil, err
		}
		var status falQueueStatus
		if err := json.Unmarshal(statusRaw, &status); err != nil {
			return nil, fmt.Errorf("invalid queue status response: %s", string(statusRaw))
		}
		switch status.Status {
		case "IN_QUEUE", "IN_PROGRESS":
			continue
		case "COMPLETED":
			return falDo("GET", submitted.ResponseURL, key, nil)
		default:
			return nil, fmt.Errorf("fal queue request %s ended with status %s: %s", submitted.RequestID, status.Status, string(statusRaw))
		}
	}
}

// falDo performs an authenticated request against fal and returns the body,
// converting non-2xx statuses into errors. 2xx is a range because the queue
// API answers 202 while a request is still in progress.
func falDo(method, url, key string, body []byte) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequest(method, url, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set("Authorization", "Key "+key)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, newUpstreamError(resp.StatusCode, raw)
	}
	return raw, nil
}

// falConvertResponse converts a fal images payload to the OpenAI Images API
// response shape.
func falConvertResponse(raw []byte) (*ImageResult, error) {
	var falResp falImageResponse
	if err := json.Unmarshal(raw, &falResp); err != nil {
		return nil, fmt.Errorf("invalid upstream response: %w", err)
	}
	if len(falResp.Images) == 0 {
		return nil, fmt.Errorf("upstream returned no images: %s", string(raw))
	}

	data := make([]map[string]any, 0, len(falResp.Images))
	for _, img := range falResp.Images {
		data = append(data, map[string]any{"url": img.URL})
	}
	out, err := json.Marshal(map[string]any{
		"created": time.Now().Unix(),
		"data":    data,
	})
	if err != nil {
		return nil, err
	}

	return &ImageResult{Raw: out, ImageCount: len(falResp.Images)}, nil
}

// parseFalImageSize converts OpenAI's "WxH" size into fal's image_size
// object. "auto", empty, or unparseable sizes are omitted so the fal model
// applies its own default.
func parseFalImageSize(size string) *falImageSize {
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return nil
	}
	w, err1 := strconv.Atoi(parts[0])
	h, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return nil
	}
	return &falImageSize{Width: w, Height: h}
}
