package relay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// TokenRouterProvider relays chat, video, image and speech generation to
// TokenRouter (https://api.tokenrouter.cheap).
//
// Routing across TokenRouter's endpoints:
//   - Chat: delegated to OpenAI (/v1/chat/completions) or Anthropic (/v1/messages)
//     according to the provider's api_type.
//   - Video: Seedance (2.5 / 2.0 / regional), MiniMax-H3 / H3-Max and standard
//     models use POST /v1/videos + GET /v1/videos/{id}; Kling video models use
//     POST /v1/video/generate + GET /v1/video/tasks/{id}.
//   - Image: POST /v1/images/generations with Prefer: respond-async (falling
//     back to synchronous 200 responses); Midjourney and Kling image models
//     poll GET /v1/video/tasks/{id}; GPT Image 2.5/2.6 edits use multipart
//     POST /v1/images/edits.
//   - Audio (TTS): POST /v1/audio/speech (Speech 2.8 HD/Turbo and compatible
//     OpenAI speech models).
type TokenRouterProvider struct {
	chat Provider
}

var (
	tokenRouterHTTPClient      = &http.Client{Timeout: 5 * time.Minute}
	tokenRouterPollInterval    = 3 * time.Second
	tokenRouterPollTimeout     = falQueueTimeout
	tokenRouterEmptyURLRetries = 12
)

func (p *TokenRouterProvider) chatAdapter() Provider {
	if p.chat == nil {
		return &OpenAIProvider{}
	}
	return p.chat
}

func (p *TokenRouterProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return p.chatAdapter().Send(provider, req)
}

func (p *TokenRouterProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return p.chatAdapter().Stream(provider, req, writer, flusher)
}

type tokenRouterTask struct {
	ID        string          `json:"id"`
	TaskID    string          `json:"task_id"`
	Object    string          `json:"object"`
	Status    string          `json:"status"` // queued | in_progress | processing | completed | failed | cancelled | indeterminate
	Seconds   json.RawMessage `json:"seconds"`
	URL       string          `json:"url"`
	PollURL   string          `json:"poll_url"`
	ResultURL string          `json:"result_url"`
	Outputs   json.RawMessage `json:"outputs"`
	Data      json.RawMessage `json:"data"`
	Metadata  *struct {
		URL         string  `json:"url"`
		DownloadURL string  `json:"download_url"`
		Duration    float64 `json:"duration"`
		Usage       *struct {
			BilledSeconds float64 `json:"billed_seconds"`
		} `json:"usage"`
	} `json:"metadata"`
	Error *struct {
		Code    json.RawMessage `json:"code"`
		Type    string          `json:"type"`
		Message string          `json:"message"`
	} `json:"error"`
}

func (t *tokenRouterTask) publicID() string {
	if t.ID != "" {
		return t.ID
	}
	return t.TaskID
}

func (t *tokenRouterTask) durationSeconds() float64 {
	if t.Metadata != nil && t.Metadata.Duration > 0 {
		return t.Metadata.Duration
	}
	if len(t.Seconds) > 0 {
		var s Seconds
		if json.Unmarshal(t.Seconds, &s) == nil && s > 0 {
			return float64(s)
		}
	}
	if t.Metadata != nil && t.Metadata.Usage != nil && t.Metadata.Usage.BilledSeconds > 0 {
		return t.Metadata.Usage.BilledSeconds
	}
	return 0
}

func (t *tokenRouterTask) mediaURLs() []string {
	if t.Metadata != nil && strings.TrimSpace(t.Metadata.URL) != "" {
		return []string{strings.TrimSpace(t.Metadata.URL)}
	}
	if urls := collectMediaURLs(t.Outputs); len(urls) > 0 {
		return urls
	}
	if u := strings.TrimSpace(t.URL); u != "" {
		return []string{u}
	}
	if urls := collectMediaURLs(t.Data); len(urls) > 0 {
		return urls
	}
	return nil
}

func (t *tokenRouterTask) taskError(taskID string) error {
	if t.Error != nil && t.Error.Message != "" {
		errType := t.Error.Type
		if errType == "" {
			errType = stringOrNumber(t.Error.Code)
		}
		if errType == "" {
			errType = "tokenrouter_task_" + t.Status
		}
		return &UpstreamError{
			Type:    errType,
			Message: truncateMessage(t.Error.Message),
		}
	}
	return fmt.Errorf("tokenrouter task %s %s", taskID, t.Status)
}

// GenerateVideo submits a video job to TokenRouter and waits for completion.
func (p *TokenRouterProvider) GenerateVideo(provider *model.Provider, req *VideoRequest) (*VideoResult, error) {
	base, pollPath, task, err := p.submitVideo(provider, req)
	if err != nil {
		return nil, err
	}
	finished, urls, err := p.awaitVideoTask(provider, base, pollPath, task)
	if err != nil {
		return nil, err
	}
	seconds := req.BillingSeconds()
	if seconds <= 0 {
		seconds = finished.durationSeconds()
	}
	return videoURLsToResult(urls, seconds)
}

// SubmitVideoTask verifies the key/model by submitting a video job without polling.
func (p *TokenRouterProvider) SubmitVideoTask(provider *model.Provider, req *VideoRequest) error {
	_, _, _, err := p.submitVideo(provider, req)
	return err
}

func (p *TokenRouterProvider) submitVideo(provider *model.Provider, req *VideoRequest) (base, pollPath string, task *tokenRouterTask, err error) {
	upstreamModel := req.Model
	if len(req.ImageList) > 0 && req.EditModel != "" {
		upstreamModel = req.EditModel
	}

	var submitPath string
	var payload map[string]any
	var idempotencyKey string
	if tokenRouterIsKlingModel(upstreamModel) {
		submitPath = "/v1/video/generate"
		pollPath = "/v1/video/tasks/"
		payload, idempotencyKey = buildTokenRouterKlingVideoPayload(upstreamModel, req)
	} else {
		submitPath = "/v1/videos"
		pollPath = "/v1/videos/"
		payload, idempotencyKey = buildTokenRouterVideoPayload(upstreamModel, req)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", "", nil, err
	}
	if idempotencyKey == "" {
		idempotencyKey = yirIdempotencyKey()
	}
	base = tokenRouterBaseURL(provider)
	headers := map[string]string{"Idempotency-Key": idempotencyKey}
	_, raw, err := tokenRouterDo(http.MethodPost, base+submitPath, provider.Key, body, headers)
	if err != nil {
		return "", "", nil, err
	}
	var created tokenRouterTask
	if err := json.Unmarshal(raw, &created); err != nil || created.publicID() == "" {
		return "", "", nil, fmt.Errorf("tokenrouter invalid video submit response: %s", string(raw))
	}
	return base, pollPath, &created, nil
}

// buildTokenRouterVideoPayload translates a canonical VideoRequest to
// TokenRouter's POST /v1/videos JSON schema (Seedance 2.5/2.0/regional,
// MiniMax-H3 / H3-Max, etc.).
func buildTokenRouterVideoPayload(upstreamModel string, req *VideoRequest) (map[string]any, string) {
	extra, idempotencyKey := splitTokenRouterExtras(req.ExtraParams)
	isMiniMaxH3 := tokenRouterIsMiniMaxH3(upstreamModel)

	payload := map[string]any{
		"model": upstreamModel,
	}
	if strings.TrimSpace(req.Prompt) != "" {
		payload["prompt"] = req.Prompt
	}
	if req.Seconds > 0 {
		payload["duration"] = yirDurationValue(req.Seconds)
	}
	if res := tokenRouterNormalizeResolution(upstreamModel, req.Resolution); res != "" {
		payload["resolution"] = res
	}
	if ratio := videoAspectRatio(req); ratio != "" {
		payload["ratio"] = ratio
	} else if rawRatio, ok := extra["aspect_ratio"].(string); ok && strings.TrimSpace(rawRatio) != "" {
		if _, hasRatio := extra["ratio"]; !hasRatio {
			payload["ratio"] = strings.TrimSpace(rawRatio)
		}
		delete(extra, "aspect_ratio")
	}

	if len(req.ImageList) > 0 || req.LastFrame != "" {
		if req.LastFrame != "" {
			if len(req.ImageList) > 0 {
				payload[mediaParamField(req.AdapterParams, "image_field", "first_image")] = req.ImageList[0]
			}
			applyVideoLastFrameParam(payload, req, "last_image")
		} else if override, ok := req.AdapterParams["image_field"].(string); ok && override != "" {
			if override == "referenceImages" || override == "images" {
				payload[override] = append([]string(nil), req.ImageList...)
			} else {
				payload[override] = req.ImageList[0]
			}
		} else if tokenRouterUsesFirstImageForSingleFrame(upstreamModel) {
			payload["first_image"] = req.ImageList[0]
		} else {
			// Standard Seedance 2.0 / 2.5 / doubao-seedance-2.0 non-regional
			// models expect single/multi image-to-video inputs under referenceImages.
			payload["referenceImages"] = append([]string(nil), req.ImageList...)
		}
	}

	applyVideoReferenceParams(payload, req, "referenceImages", "referenceAudios", "referenceVideos")

	if !isMiniMaxH3 {
		if req.GenerateAudio != nil {
			payload["generate_audio"] = *req.GenerateAudio
		}
		if req.Seed != nil {
			payload["seed"] = *req.Seed
		}
		if req.N != nil {
			payload["n"] = *req.N
		}
		if strings.TrimSpace(req.User) != "" {
			payload["user"] = strings.TrimSpace(req.User)
		}
	}

	applyParamDefaults(payload, extra)
	return payload, idempotencyKey
}

// buildTokenRouterKlingVideoPayload translates a canonical VideoRequest to
// TokenRouter's Kling endpoint (POST /v1/video/generate).
func buildTokenRouterKlingVideoPayload(upstreamModel string, req *VideoRequest) (map[string]any, string) {
	extra, idempotencyKey := splitTokenRouterExtras(req.ExtraParams)

	payload := map[string]any{
		"model": upstreamModel,
	}
	if strings.TrimSpace(req.Prompt) != "" {
		payload["prompt"] = req.Prompt
	}
	if req.Seconds > 0 {
		payload["duration"] = yirDurationValue(req.Seconds)
	}
	if req.Resolution != "" {
		payload["resolution"] = strings.ToLower(strings.TrimSpace(req.Resolution))
	}
	if req.GenerateAudio != nil {
		payload["audio"] = *req.GenerateAudio
	}
	if len(req.ImageList) == 0 && len(req.ReferenceImageList) == 0 {
		if ratio := videoAspectRatio(req); ratio != "" {
			payload["aspect_ratio"] = ratio
		}
	}

	if len(req.ImageList) > 0 || req.LastFrame != "" {
		images := make([]map[string]any, 0, len(req.ImageList)+1)
		if len(req.ImageList) > 0 {
			images = append(images, map[string]any{"usage": "first_frame", "url": req.ImageList[0]})
		}
		if req.LastFrame != "" {
			images = append(images, map[string]any{"usage": "last_frame", "url": req.LastFrame})
		}
		payload["images"] = images
	} else if len(req.ReferenceImageList) > 0 {
		images := make([]map[string]any, 0, len(req.ReferenceImageList))
		for _, u := range req.ReferenceImageList {
			images = append(images, map[string]any{"url": u})
		}
		payload["images"] = images
	}

	if len(req.ReferenceVideoList) > 0 {
		videos := make([]map[string]any, 0, len(req.ReferenceVideoList))
		for _, u := range req.ReferenceVideoList {
			videos = append(videos, map[string]any{"url": u})
		}
		payload["videos"] = videos
	}
	if len(req.ReferenceAudioList) > 0 {
		audios := make([]map[string]any, 0, len(req.ReferenceAudioList))
		for _, u := range req.ReferenceAudioList {
			audios = append(audios, map[string]any{"url": u})
		}
		payload["audios"] = audios
	}

	applyParamDefaults(payload, extra)
	return payload, idempotencyKey
}

// awaitVideoTask polls a TokenRouter video task until completed with a usable
// media URL, retrying briefly if status turns completed before metadata.url is
// populated (as documented in TokenRouter's troubleshooting guide).
func (p *TokenRouterProvider) awaitVideoTask(provider *model.Provider, base, pollPath string, initial *tokenRouterTask) (*tokenRouterTask, []string, error) {
	taskID := initial.publicID()
	pollURL := tokenRouterResolveURL(base, initial.PollURL, pollPath+url.PathEscape(taskID))

	current := initial
	emptyCompleted := 0
	deadline := time.Now().Add(tokenRouterPollTimeout)

	for {
		switch strings.ToLower(current.Status) {
		case "completed", "succeeded":
			if urls := current.mediaURLs(); len(urls) > 0 {
				return current, urls, nil
			}
			emptyCompleted++
			if emptyCompleted > tokenRouterEmptyURLRetries {
				return nil, nil, fmt.Errorf("tokenrouter task %s completed but returned no video url", taskID)
			}
		case "failed", "cancelled", "canceled", "error", "indeterminate":
			return nil, nil, current.taskError(taskID)
		}

		if time.Now().After(deadline) {
			return nil, nil, fmt.Errorf("tokenrouter task %s timed out after %s", taskID, tokenRouterPollTimeout)
		}
		time.Sleep(tokenRouterPollInterval)

		_, raw, err := tokenRouterDo(http.MethodGet, pollURL, provider.Key, nil, nil)
		if err != nil {
			return nil, nil, err
		}
		var next tokenRouterTask
		if err := json.Unmarshal(raw, &next); err != nil {
			return nil, nil, fmt.Errorf("tokenrouter invalid task status response: %s", string(raw))
		}
		current = &next
	}
}

// GenerateImage submits an image request to TokenRouter. Midjourney and Kling
// image models poll /v1/video/tasks/{id}; GPT Image 2.5/2.6 edits use
// multipart /v1/images/edits; other models use durable async /v1/images/generations
// with Prefer: respond-async and seamlessly handle synchronous 200 responses too.
func (p *TokenRouterProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	upstreamModel := editModelOrDefault(req)
	if len(req.ImageList) > 0 && tokenRouterNeedsMultipartImageEdit(upstreamModel) {
		endpoint := tokenRouterBaseURL(provider) + "/v1/images/edits"
		return doImageEditRequest(req, endpoint, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+provider.Key)
		})
	}

	base, status, raw, pollFallback, err := p.submitImage(provider, req)
	if err != nil {
		return nil, err
	}
	if status != http.StatusAccepted {
		return parseOpenAIImageResult(raw)
	}

	var task tokenRouterTask
	if err := json.Unmarshal(raw, &task); err != nil || task.publicID() == "" {
		return nil, fmt.Errorf("tokenrouter invalid async image response: %s", string(raw))
	}
	return p.awaitImageTask(provider, base, pollFallback, &task)
}

// SubmitImageTask verifies the key/model by submitting an image task without
// waiting for completion when the upstream accepts async 202.
func (p *TokenRouterProvider) SubmitImageTask(provider *model.Provider, req *ImageRequest) error {
	_, _, _, _, err := p.submitImage(provider, req)
	return err
}

func (p *TokenRouterProvider) submitImage(provider *model.Provider, req *ImageRequest) (base string, status int, raw []byte, pollFallback string, err error) {
	upstreamModel := req.Model
	if len(req.ImageList) > 0 && req.EditModel != "" {
		upstreamModel = req.EditModel
	}
	extra, idempotencyKey := splitTokenRouterExtras(req.ExtraParams)
	if idempotencyKey == "" {
		idempotencyKey = yirIdempotencyKey()
	}

	isMidjourney := tokenRouterIsMidjourneyModel(upstreamModel)
	isKlingImage := tokenRouterIsKlingModel(upstreamModel)

	payload := map[string]any{
		"model":  upstreamModel,
		"prompt": req.Prompt,
	}
	headers := map[string]string{
		"Idempotency-Key": idempotencyKey,
	}

	switch {
	case isMidjourney:
		pollFallback = "/v1/video/tasks/"
		if req.N != nil && *req.N == 4 {
			payload["n"] = 4
		}
		if len(req.ImageList) > 0 {
			images := make([]map[string]any, 0, len(req.ImageList))
			for _, u := range req.ImageList {
				images = append(images, map[string]any{"url": u})
			}
			payload["images"] = images
		}
	case isKlingImage:
		pollFallback = "/v1/video/tasks/"
		if req.N != nil {
			payload["n"] = *req.N
		}
		if req.Quality != "" {
			payload["quality"] = req.Quality
		}
		if len(req.ImageList) > 0 {
			images := make([]map[string]any, 0, len(req.ImageList))
			for _, u := range req.ImageList {
				images = append(images, map[string]any{"url": u})
			}
			payload["images"] = images
		}
	default:
		pollFallback = "/v1/images/generations/"
		headers["Prefer"] = "respond-async"
		if req.N != nil {
			payload["n"] = *req.N
		}
		if req.Size != "" {
			payload["size"] = req.Size
		}
		if req.Quality != "" {
			payload["quality"] = req.Quality
		}
		if req.Style != "" {
			payload["style"] = req.Style
		}
		if req.ResponseFormat != "" {
			payload["response_format"] = req.ResponseFormat
		}
		if req.OutputFormat != "" {
			payload["output_format"] = req.OutputFormat
		}
		if req.OutputCompression != nil {
			payload["output_compression"] = *req.OutputCompression
		}
		if req.Background != "" {
			payload["background"] = req.Background
		}
		if req.Moderation != "" {
			payload["moderation"] = req.Moderation
		}
		if req.User != "" {
			payload["user"] = req.User
		}
		if len(req.ImageList) > 0 {
			payload["image"] = append([]string(nil), req.ImageList...)
		}
	}

	applyParamDefaults(payload, extra)
	body, err := json.Marshal(payload)
	if err != nil {
		return "", 0, nil, "", err
	}

	base = tokenRouterBaseURL(provider)
	status, raw, err = tokenRouterDo(http.MethodPost, base+"/v1/images/generations", provider.Key, body, headers)
	if err != nil {
		return "", 0, nil, "", err
	}
	return base, status, raw, pollFallback, nil
}

func (p *TokenRouterProvider) awaitImageTask(provider *model.Provider, base, pollFallback string, initial *tokenRouterTask) (*ImageResult, error) {
	taskID := initial.publicID()
	pollURL := tokenRouterResolveURL(base, initial.PollURL, pollFallback+url.PathEscape(taskID))

	current := initial
	deadline := time.Now().Add(tokenRouterPollTimeout)
	for {
		switch strings.ToLower(current.Status) {
		case "completed", "succeeded":
			if urls := current.mediaURLs(); len(urls) > 0 {
				return imageURLsToOpenAIResult(urls)
			}
			resultURL := tokenRouterResolveURL(base, current.ResultURL, "/v1/images/generations/"+url.PathEscape(taskID)+"/content")
			_, raw, err := tokenRouterDo(http.MethodGet, resultURL, provider.Key, nil, nil)
			if err != nil {
				return nil, err
			}
			return parseOpenAIImageResult(raw)
		case "failed", "cancelled", "canceled", "error", "indeterminate":
			return nil, current.taskError(taskID)
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("tokenrouter image task %s timed out after %s", taskID, tokenRouterPollTimeout)
		}
		time.Sleep(tokenRouterPollInterval)

		_, raw, err := tokenRouterDo(http.MethodGet, pollURL, provider.Key, nil, nil)
		if err != nil {
			return nil, err
		}
		var next tokenRouterTask
		if err := json.Unmarshal(raw, &next); err != nil {
			return nil, fmt.Errorf("tokenrouter invalid image task status: %s", string(raw))
		}
		current = &next
	}
}

func parseOpenAIImageResult(raw []byte) (*ImageResult, error) {
	var meta struct {
		Data  []json.RawMessage `json:"data"`
		Usage *ImageUsage       `json:"usage"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("invalid upstream image response: %w", err)
	}
	return &ImageResult{Raw: raw, ImageCount: len(meta.Data), Usage: meta.Usage}, nil
}

// GenerateAudio relays speech synthesis (e.g. Speech 2.8 HD/Turbo) through
// TokenRouter's OpenAI-compatible POST /v1/audio/speech endpoint.
func (p *TokenRouterProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	speechReq := *req
	if speechReq.Voice == "" {
		// TokenRouter's Speech 2.8 maps OpenAI voice names like "alloy" to a
		// default Mandarin or English voice automatically.
		speechReq.Voice = "alloy"
	}
	return (&OpenAIProvider{}).GenerateAudio(provider, &speechReq)
}

// SubmitAudioTask verifies the speech key/model via a short synthesis request.
func (p *TokenRouterProvider) SubmitAudioTask(provider *model.Provider, req *MediaRequest) error {
	_, err := p.GenerateAudio(provider, req)
	return err
}

func splitTokenRouterExtras(extras map[string]any) (map[string]any, string) {
	if len(extras) == 0 {
		return nil, ""
	}
	out := make(map[string]any, len(extras))
	var idempotencyKey string
	for key, value := range extras {
		if key == "idempotency_key" {
			if s, ok := value.(string); ok {
				idempotencyKey = strings.TrimSpace(s)
			}
			continue
		}
		out[key] = value
	}
	return out, idempotencyKey
}

func tokenRouterBaseURL(provider *model.Provider) string {
	base := strings.TrimRight(strings.TrimSpace(provider.DefaultBaseURL()), "/")
	return strings.TrimSuffix(base, "/v1")
}

func tokenRouterResolveURL(base, explicit, fallbackPath string) string {
	explicit = strings.TrimSpace(explicit)
	if explicit == "" {
		return base + fallbackPath
	}
	if strings.HasPrefix(explicit, "http://") || strings.HasPrefix(explicit, "https://") {
		return explicit
	}
	return base + "/" + strings.TrimLeft(explicit, "/")
}

func tokenRouterIsKlingModel(modelID string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelID)), "kling")
}

func tokenRouterIsMidjourneyModel(modelID string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelID)), "midjourney")
}

func tokenRouterIsMiniMaxH3(modelID string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelID)), "minimax-h3")
}

func tokenRouterUsesFirstImageForSingleFrame(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	if strings.HasPrefix(lower, "minimax-h3") {
		return true
	}
	if strings.Contains(lower, "seedance") && (strings.HasSuffix(lower, "-global") || strings.HasSuffix(lower, "-cn")) {
		return true
	}
	return false
}

func tokenRouterNeedsMultipartImageEdit(modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	return strings.HasPrefix(lower, "gpt-image-2.5") || strings.HasPrefix(lower, "gpt-image-2.6")
}

func tokenRouterNormalizeResolution(modelID, resolution string) string {
	res := strings.TrimSpace(resolution)
	if res == "" {
		return ""
	}
	lowerModel := strings.ToLower(strings.TrimSpace(modelID))
	if strings.HasPrefix(lowerModel, "minimax-h3") {
		switch strings.ToLower(res) {
		case "480p":
			return "480P"
		case "768p":
			return "768P"
		case "2k":
			return "2K"
		}
	}
	if strings.Contains(lowerModel, "seedance") {
		switch strings.ToLower(res) {
		case "480p", "720p", "1080p", "4k":
			return strings.ToLower(res)
		}
	}
	return res
}

func tokenRouterDo(method, targetURL, key string, body []byte, extraHeaders map[string]string) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequest(method, targetURL, reader)
	if err != nil {
		return 0, nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+key)
	httpReq.Header.Set("Accept", "application/json")
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extraHeaders {
		if v != "" {
			httpReq.Header.Set(k, v)
		}
	}

	resp, err := tokenRouterHTTPClient.Do(httpReq)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, raw, newUpstreamError(resp.StatusCode, raw)
	}
	return resp.StatusCode, raw, nil
}
