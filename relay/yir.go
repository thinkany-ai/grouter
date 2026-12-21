package relay

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// YirProvider relays image, video, audio and music generation to Yir's
// Standard Async AIGC API (https://gateway.yir.ai).
//
// Requests use Yir's canonical envelope:
//   - POST /v1/videos/generations
//   - POST /v1/images/generations
//   - POST /v1/audio/generations
//
// Every submission sends an Idempotency-Key header and polls
// GET /v1/jobs/{id}/status (with long-poll wait) until terminal, then reads
// GET /v1/jobs/{id} for result files. Public HTTPS URLs are forwarded in
// input.references as {"role": ..., "url": ...}; base64 data URIs are
// uploaded via Yir's Files API (POST /v1/files -> PUT parts -> complete)
// and referenced by file_id.
type YirProvider struct{}

var errYirChatUnsupported = errors.New("yir provider only supports media generation")

var (
	yirHTTPClient       = &http.Client{Timeout: 60 * time.Second}
	yirUploadClient     = &http.Client{Timeout: 5 * time.Minute}
	yirPollWaitSeconds  = 25
	yirPollInterval     = 1 * time.Second
	yirPollTimeout      = falQueueTimeout
	yirFilePollInterval = 1 * time.Second
	yirFileReadyTimeout = 5 * time.Minute
)

func (p *YirProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return nil, errYirChatUnsupported
}

func (p *YirProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return nil, errYirChatUnsupported
}

type yirJob struct {
	ID         string        `json:"id"`
	Object     string        `json:"object"`
	Status     string        `json:"status"` // queued | running | delivering | succeeded | failed | cancelled
	Model      string        `json:"model"`
	Parameters yirJobParams  `json:"parameters"`
	Result     *yirJobResult `json:"result"`
	Error      *yirError     `json:"error"`
}

type yirJobParams struct {
	Duration json.RawMessage `json:"duration"`
}

func (p yirJobParams) durationSeconds() float64 {
	if len(p.Duration) == 0 {
		return 0
	}
	var number float64
	if json.Unmarshal(p.Duration, &number) == nil && number > 0 {
		return number
	}
	var text string
	if json.Unmarshal(p.Duration, &text) == nil {
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(text), "s"))
		if parsed, err := strconv.ParseFloat(text, 64); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}

type yirJobResult struct {
	Availability string        `json:"availability"`
	Files        []yirFileItem `json:"files"`
}

type yirFileItem struct {
	URL        string `json:"url"`
	MediaType  string `json:"media_type"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	DurationMs int64  `json:"duration_ms"`
}

type yirError struct {
	Code          string `json:"code"`
	Message       string `json:"message"`
	Retryable     bool   `json:"retryable"`
	Action        string `json:"action"`
	ProviderError *struct {
		Provider string `json:"provider"`
		Message  string `json:"message"`
	} `json:"provider_error"`
}

type yirJobStatus struct {
	ID     string    `json:"id"`
	Status string    `json:"status"`
	Error  *yirError `json:"error"`
}

type yirUploadFile struct {
	ID     string `json:"id"`
	Status string `json:"status"` // pending_upload | processing | ready | expired | failed
	Upload *struct {
		Type  string `json:"type"`
		Parts []struct {
			PartNumber int    `json:"part_number"`
			Size       int64  `json:"size"`
			URL        string `json:"url"`
		} `json:"parts"`
	} `json:"upload"`
}

type yirSubmitHeaders struct {
	IdempotencyKey string
	Referral       string
}

// GenerateVideo submits a video job to Yir and waits for completion.
func (p *YirProvider) GenerateVideo(provider *model.Provider, req *VideoRequest) (*VideoResult, error) {
	base, job, err := p.submitVideo(provider, req)
	if err != nil {
		return nil, err
	}
	finished, err := p.awaitJob(provider, base, job)
	if err != nil {
		return nil, err
	}
	return yirVideoResult(finished, req)
}

// SubmitVideoTask verifies the key/model by submitting a video job without polling.
func (p *YirProvider) SubmitVideoTask(provider *model.Provider, req *VideoRequest) error {
	_, _, err := p.submitVideo(provider, req)
	return err
}

func (p *YirProvider) submitVideo(provider *model.Provider, req *VideoRequest) (string, *yirJob, error) {
	payload, headers, err := p.buildVideoPayload(provider, req)
	if err != nil {
		return "", nil, err
	}
	return p.submit(provider, "/v1/videos/generations", payload, headers)
}

// GenerateImage submits an image job to Yir and waits for completion.
func (p *YirProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	base, job, err := p.submitImage(provider, req)
	if err != nil {
		return nil, err
	}
	finished, err := p.awaitJob(provider, base, job)
	if err != nil {
		return nil, err
	}
	urls := yirCollectFileURLs(finished, "")
	if len(urls) == 0 {
		return nil, fmt.Errorf("yir job %s succeeded but returned no images", finished.ID)
	}
	return imageURLsToOpenAIResult(urls)
}

// SubmitImageTask verifies the key/model by submitting an image job without polling.
func (p *YirProvider) SubmitImageTask(provider *model.Provider, req *ImageRequest) error {
	_, _, err := p.submitImage(provider, req)
	return err
}

func (p *YirProvider) submitImage(provider *model.Provider, req *ImageRequest) (string, *yirJob, error) {
	payload, headers, err := p.buildImagePayload(provider, req)
	if err != nil {
		return "", nil, err
	}
	return p.submit(provider, "/v1/images/generations", payload, headers)
}

// GenerateAudio submits an audio (speech / SFX) job to Yir and waits for completion.
func (p *YirProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateAudio(provider, req)
}

// GenerateMusic submits a music job to Yir and waits for completion.
func (p *YirProvider) GenerateMusic(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateAudio(provider, req)
}

// SubmitAudioTask verifies the key/model by submitting an audio job without polling.
func (p *YirProvider) SubmitAudioTask(provider *model.Provider, req *MediaRequest) error {
	_, _, err := p.submitAudio(provider, req)
	return err
}

// SubmitMusicTask verifies the key/model by submitting a music job without polling.
func (p *YirProvider) SubmitMusicTask(provider *model.Provider, req *MediaRequest) error {
	_, _, err := p.submitAudio(provider, req)
	return err
}

func (p *YirProvider) generateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	base, job, err := p.submitAudio(provider, req)
	if err != nil {
		return nil, err
	}
	finished, err := p.awaitJob(provider, base, job)
	if err != nil {
		return nil, err
	}
	return yirAudioResult(finished, req)
}

func (p *YirProvider) submitAudio(provider *model.Provider, req *MediaRequest) (string, *yirJob, error) {
	payload, headers, err := p.buildAudioPayload(provider, req)
	if err != nil {
		return "", nil, err
	}
	return p.submit(provider, "/v1/audio/generations", payload, headers)
}

// buildVideoPayload translates a canonical gRouter VideoRequest into Yir's
// POST /v1/videos/generations body.
func (p *YirProvider) buildVideoPayload(provider *model.Provider, req *VideoRequest) (map[string]any, yirSubmitHeaders, error) {
	topLevel, inputExtras, paramExtras, headers := splitYirExtraParams(req.ExtraParams)

	upstreamModel := req.Model
	if len(req.ImageList) > 0 && req.EditModel != "" {
		upstreamModel = req.EditModel
	}

	input := map[string]any{}
	if explicitRefs, ok := inputExtras["references"]; ok {
		refs, err := p.resolveExplicitReferences(provider, explicitRefs)
		if err != nil {
			return nil, headers, err
		}
		input["type"] = inferYirVideoInputType(refs)
		if len(refs) > 0 {
			input["references"] = refs
		}
	} else if hasVideoReferences(req) {
		refs := make([]map[string]any, 0, len(req.ReferenceImageList)+len(req.ReferenceVideoList)+len(req.ReferenceAudioList))
		for _, src := range req.ReferenceImageList {
			ref, err := p.resolveReference(provider, "reference_image", src)
			if err != nil {
				return nil, headers, err
			}
			refs = append(refs, ref)
		}
		for _, src := range req.ReferenceVideoList {
			ref, err := p.resolveReference(provider, "reference_video", src)
			if err != nil {
				return nil, headers, err
			}
			refs = append(refs, ref)
		}
		for _, src := range req.ReferenceAudioList {
			ref, err := p.resolveReference(provider, "reference_audio", src)
			if err != nil {
				return nil, headers, err
			}
			refs = append(refs, ref)
		}
		input["type"] = "reference"
		input["references"] = refs
	} else {
		keyframes, err := normalizeYirExtraSources(inputExtras["keyframes"], "keyframes")
		if err != nil {
			return nil, headers, err
		}
		if len(req.ImageList) > 0 || req.LastFrame != "" || len(keyframes) > 0 {
			refs := make([]map[string]any, 0, len(req.ImageList)+len(keyframes)+1)
			if len(req.ImageList) > 0 {
				ref, err := p.resolveReference(provider, "first_frame", req.ImageList[0])
				if err != nil {
					return nil, headers, err
				}
				refs = append(refs, ref)
				for _, extraFrame := range req.ImageList[1:] {
					kf, err := p.resolveReference(provider, "keyframe", extraFrame)
					if err != nil {
						return nil, headers, err
					}
					refs = append(refs, kf)
				}
			}
			for _, kfSrc := range keyframes {
				kf, err := p.resolveReference(provider, "keyframe", kfSrc)
				if err != nil {
					return nil, headers, err
				}
				refs = append(refs, kf)
			}
			if req.LastFrame != "" {
				ref, err := p.resolveReference(provider, "last_frame", req.LastFrame)
				if err != nil {
					return nil, headers, err
				}
				refs = append(refs, ref)
			}
			input["type"] = "image"
			input["references"] = refs
		} else {
			input["type"] = "text"
		}
	}

	if override, ok := inputExtras["input_type"].(string); ok && strings.TrimSpace(override) != "" {
		input["type"] = strings.TrimSpace(override)
	}
	if strings.TrimSpace(req.Prompt) != "" {
		input["prompt"] = req.Prompt
	}

	parameters := map[string]any{}
	if req.Seconds > 0 {
		parameters["duration"] = yirDurationValue(req.Seconds)
	}
	if req.Resolution != "" {
		parameters["resolution"] = req.Resolution
	}
	_, hasExplicitSize := paramExtras["size"]
	if ratio := strings.TrimSpace(req.AspectRatio); ratio != "" {
		parameters["aspect_ratio"] = ratio
	} else if !hasExplicitSize && req.Size != "" {
		if ratio := aspectRatioFromSize(req.Size); ratio != "" {
			parameters["aspect_ratio"] = ratio
		} else if isYirPixelSize(req.Size) {
			parameters["size"] = strings.TrimSpace(req.Size)
		}
	}
	if req.GenerateAudio != nil {
		parameters["generate_audio"] = *req.GenerateAudio
	}
	if req.N != nil {
		parameters["n"] = *req.N
	}
	applyParamDefaults(parameters, paramExtras)

	payload := map[string]any{
		"model":      upstreamModel,
		"input":      input,
		"parameters": parameters,
	}
	applyYirTopLevel(payload, topLevel, req.User)
	return payload, headers, nil
}

// buildImagePayload translates a canonical gRouter ImageRequest into Yir's
// POST /v1/images/generations body.
func (p *YirProvider) buildImagePayload(provider *model.Provider, req *ImageRequest) (map[string]any, yirSubmitHeaders, error) {
	topLevel, inputExtras, paramExtras, headers := splitYirExtraParams(req.ExtraParams)

	upstreamModel := req.Model
	if len(req.ImageList) > 0 && req.EditModel != "" {
		upstreamModel = req.EditModel
	}

	input := map[string]any{}
	if explicitRefs, ok := inputExtras["references"]; ok {
		refs, err := p.resolveExplicitReferences(provider, explicitRefs)
		if err != nil {
			return nil, headers, err
		}
		if len(refs) > 0 {
			input["type"] = "image"
			input["references"] = refs
		} else {
			input["type"] = "text"
		}
	} else {
		masks, err := normalizeYirExtraSources(inputExtras["mask"], "mask")
		if err != nil {
			return nil, headers, err
		}
		refVideosRaw := inputExtras["reference_video_urls"]
		if refVideosRaw == nil {
			refVideosRaw = inputExtras["reference_video"]
		}
		refVideos, err := normalizeYirExtraSources(refVideosRaw, "reference_video")
		if err != nil {
			return nil, headers, err
		}
		if len(req.ImageList) > 0 || len(masks) > 0 || len(refVideos) > 0 {
			refs := make([]map[string]any, 0, len(req.ImageList)+len(masks)+len(refVideos))
			for _, src := range req.ImageList {
				ref, err := p.resolveReference(provider, "reference_image", src)
				if err != nil {
					return nil, headers, err
				}
				refs = append(refs, ref)
			}
			for _, src := range masks {
				ref, err := p.resolveReference(provider, "mask", src)
				if err != nil {
					return nil, headers, err
				}
				refs = append(refs, ref)
			}
			for _, src := range refVideos {
				ref, err := p.resolveReference(provider, "reference_video", src)
				if err != nil {
					return nil, headers, err
				}
				refs = append(refs, ref)
			}
			input["type"] = "image"
			input["references"] = refs
		} else {
			input["type"] = "text"
		}
	}

	if override, ok := inputExtras["input_type"].(string); ok && strings.TrimSpace(override) != "" {
		input["type"] = strings.TrimSpace(override)
	}
	if strings.TrimSpace(req.Prompt) != "" && input["type"] != "upscale" {
		input["prompt"] = req.Prompt
	}

	parameters := map[string]any{}
	_, hasExplicitSize := paramExtras["size"]
	_, hasExplicitRatio := paramExtras["aspect_ratio"]
	if size := strings.TrimSpace(req.Size); size != "" && !strings.EqualFold(size, "auto") && !hasExplicitSize {
		if ratio := aspectRatioFromSize(size); ratio != "" {
			if !hasExplicitRatio {
				parameters["aspect_ratio"] = ratio
			}
		} else if isYirPixelSize(size) {
			parameters["size"] = size
		}
	}
	if quality := strings.TrimSpace(req.Quality); quality != "" && !strings.EqualFold(quality, "auto") {
		parameters["quality"] = quality
	}
	if req.Background != "" {
		parameters["background"] = req.Background
	}
	if req.OutputFormat != "" {
		parameters["output_format"] = req.OutputFormat
	}
	if req.N != nil {
		parameters["n"] = *req.N
	}
	applyParamDefaults(parameters, paramExtras)

	payload := map[string]any{
		"model":      upstreamModel,
		"input":      input,
		"parameters": parameters,
	}
	applyYirTopLevel(payload, topLevel, req.User)
	return payload, headers, nil
}

// buildAudioPayload translates a canonical gRouter MediaRequest (audio or
// music) into Yir's POST /v1/audio/generations body.
func (p *YirProvider) buildAudioPayload(provider *model.Provider, req *MediaRequest) (map[string]any, yirSubmitHeaders, error) {
	topLevel, inputExtras, paramExtras, headers := splitYirExtraParams(req.ExtraParams)

	upstreamModel := req.Model
	if len(req.AudioList) > 0 && req.EditModel != "" {
		upstreamModel = req.EditModel
	}

	input := map[string]any{}
	if explicitRefs, ok := inputExtras["references"]; ok {
		refs, err := p.resolveExplicitReferences(provider, explicitRefs)
		if err != nil {
			return nil, headers, err
		}
		if len(refs) > 0 {
			input["type"] = "reference"
			input["references"] = refs
		} else {
			input["type"] = "text"
		}
	} else if len(req.AudioList) > 0 {
		refs := make([]map[string]any, 0, len(req.AudioList))
		for _, src := range req.AudioList {
			ref, err := p.resolveReference(provider, "reference_audio", src)
			if err != nil {
				return nil, headers, err
			}
			refs = append(refs, ref)
		}
		input["type"] = "reference"
		input["references"] = refs
	} else {
		input["type"] = "text"
	}

	if override, ok := inputExtras["input_type"].(string); ok && strings.TrimSpace(override) != "" {
		input["type"] = strings.TrimSpace(override)
	}
	if strings.TrimSpace(req.Prompt) != "" {
		input["prompt"] = req.Prompt
	}
	if strings.TrimSpace(req.Lyrics) != "" {
		input["lyrics"] = req.Lyrics
	}

	parameters := map[string]any{}
	if req.Seconds > 0 {
		parameters["duration"] = int(math.Round(float64(req.Seconds)))
	}
	if req.Instrumental != nil {
		parameters["instrumental"] = *req.Instrumental
	}
	if req.Voice != "" {
		parameters["voice"] = req.Voice
	}
	if req.N != nil {
		parameters["n"] = *req.N
	}
	applyParamDefaults(parameters, paramExtras)

	payload := map[string]any{
		"model": upstreamModel,
		"input": input,
	}
	if len(parameters) > 0 {
		payload["parameters"] = parameters
	}
	applyYirTopLevel(payload, topLevel, req.User)
	return payload, headers, nil
}

// splitYirExtraParams routes configured defaults and caller params into Yir's
// distinct buckets: top-level request controls, input overrides, headers, and
// model generation parameters.
func splitYirExtraParams(extras map[string]any) (topLevel, inputExtras, paramExtras map[string]any, headers yirSubmitHeaders) {
	for key, value := range extras {
		switch key {
		case "routing", "max_cost", "webhook_url", "billing_mode", "end_user":
			if topLevel == nil {
				topLevel = make(map[string]any, 2)
			}
			topLevel[key] = value
		case "input_type", "references", "keyframes", "mask", "reference_video", "reference_video_urls":
			if inputExtras == nil {
				inputExtras = make(map[string]any, 2)
			}
			inputExtras[key] = value
		case "idempotency_key":
			if s, ok := value.(string); ok {
				headers.IdempotencyKey = strings.TrimSpace(s)
			}
		case "yir_referral":
			if s, ok := value.(string); ok {
				headers.Referral = strings.TrimSpace(s)
			}
		default:
			if paramExtras == nil {
				paramExtras = make(map[string]any, len(extras))
			}
			paramExtras[key] = value
		}
	}
	return topLevel, inputExtras, paramExtras, headers
}

func applyYirTopLevel(payload, topLevel map[string]any, user string) {
	if trimmed := strings.TrimSpace(user); trimmed != "" {
		payload["end_user"] = trimmed
	}
	for key, value := range topLevel {
		switch key {
		case "end_user":
			if _, exists := payload["end_user"]; !exists {
				if s, ok := value.(string); ok && strings.TrimSpace(s) != "" {
					payload["end_user"] = strings.TrimSpace(s)
				}
			}
		case "max_cost":
			if formatted, ok := formatYirMaxCost(value); ok {
				payload["max_cost"] = formatted
			}
		default:
			payload[key] = value
		}
	}
}

func formatYirMaxCost(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		return trimmed, trimmed != ""
	case float64:
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return "", false
		}
		return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 6, 64), "0"), "."), true
	case int:
		if v < 0 {
			return "", false
		}
		return strconv.Itoa(v), true
	}
	return "", false
}

func yirDurationValue(seconds Seconds) any {
	v := float64(seconds)
	if math.Trunc(v) == v {
		return int(v)
	}
	return v
}

func isYirPixelSize(size string) bool {
	size = strings.TrimSpace(size)
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return false
	}
	w, err1 := strconv.Atoi(parts[0])
	h, err2 := strconv.Atoi(parts[1])
	return err1 == nil && err2 == nil && w > 0 && h > 0 && !strings.HasPrefix(parts[0], "0") && !strings.HasPrefix(parts[1], "0")
}

func inferYirVideoInputType(refs []map[string]any) string {
	if len(refs) == 0 {
		return "text"
	}
	for _, ref := range refs {
		role, _ := ref["role"].(string)
		switch role {
		case "first_frame", "keyframe", "last_frame":
			continue
		default:
			return "reference"
		}
	}
	return "image"
}

func normalizeYirExtraSources(raw any, field string) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	var items []string
	switch v := raw.(type) {
	case string:
		items = []string{v}
	case []string:
		items = append(items, v...)
	case []any:
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%s must be a string or an array of strings", field)
			}
			items = append(items, s)
		}
	default:
		return nil, fmt.Errorf("%s must be a string or an array of strings", field)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func (p *YirProvider) resolveReference(provider *model.Provider, role, source string) (map[string]any, error) {
	source = strings.TrimSpace(source)
	ref := map[string]any{"role": role}
	switch {
	case strings.HasPrefix(source, "file_"):
		ref["file_id"] = source
	case strings.HasPrefix(source, "data:"):
		fileID, err := p.uploadDataURI(provider, source)
		if err != nil {
			return nil, err
		}
		ref["file_id"] = fileID
	default:
		ref["url"] = source
	}
	return ref, nil
}

func (p *YirProvider) resolveExplicitReferences(provider *model.Provider, raw any) ([]map[string]any, error) {
	items, ok := raw.([]any)
	if !ok {
		if typed, ok := raw.([]map[string]any); ok {
			items = make([]any, len(typed))
			for i, entry := range typed {
				items[i] = entry
			}
		} else {
			return nil, errors.New("references must be an array of reference objects")
		}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("each item in references must be an object")
		}
		cloned := copyRequestParams(m)
		if src, ok := cloned["url"].(string); ok && strings.HasPrefix(strings.TrimSpace(src), "data:") {
			fileID, err := p.uploadDataURI(provider, strings.TrimSpace(src))
			if err != nil {
				return nil, err
			}
			delete(cloned, "url")
			cloned["file_id"] = fileID
		}
		out = append(out, cloned)
	}
	return out, nil
}

// uploadDataURI decodes a base64 data URI and uploads it through Yir's
// three-step Files API (create plan -> PUT parts -> complete + wait ready),
// returning a ready file_id.
func (p *YirProvider) uploadDataURI(provider *model.Provider, dataURI string) (string, error) {
	data, mediaType, ext, err := decodeYirDataURI(dataURI)
	if err != nil {
		return "", err
	}
	base := yirBaseURL(provider)
	planBody, err := json.Marshal(map[string]any{
		"files": []map[string]any{{
			"name":       "input." + ext,
			"media_type": mediaType,
			"size":       len(data),
		}},
		"upload_mode": "auto",
	})
	if err != nil {
		return "", err
	}
	raw, err := yirDo("POST", base+"/v1/files", provider.Key, planBody, yirSubmitHeaders{
		IdempotencyKey: yirIdempotencyKey(),
	})
	if err != nil {
		return "", fmt.Errorf("yir create upload plan: %w", err)
	}
	var created struct {
		Files []yirUploadFile `json:"files"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || len(created.Files) == 0 || created.Files[0].ID == "" {
		return "", fmt.Errorf("yir invalid upload plan response: %s", string(raw))
	}
	file := created.Files[0]
	if file.Upload == nil || len(file.Upload.Parts) == 0 {
		return "", fmt.Errorf("yir upload plan for %s returned no upload parts", file.ID)
	}

	parts := append([]struct {
		PartNumber int    `json:"part_number"`
		Size       int64  `json:"size"`
		URL        string `json:"url"`
	}(nil), file.Upload.Parts...)
	sort.Slice(parts, func(i, j int) bool { return parts[i].PartNumber < parts[j].PartNumber })

	offset := int64(0)
	totalLen := int64(len(data))
	for _, part := range parts {
		if part.Size <= 0 || offset+part.Size > totalLen {
			return "", fmt.Errorf("yir upload part %d size %d exceeds payload length %d", part.PartNumber, part.Size, totalLen)
		}
		chunk := data[offset : offset+part.Size]
		offset += part.Size
		if err := yirPutUploadPart(part.URL, chunk); err != nil {
			return "", fmt.Errorf("yir upload part %d for %s: %w", part.PartNumber, file.ID, err)
		}
	}
	if offset != totalLen {
		return "", fmt.Errorf("yir upload parts covered %d of %d bytes", offset, totalLen)
	}

	completeRaw, err := yirDo("POST", base+"/v1/files/"+url.PathEscape(file.ID)+"/complete", provider.Key, []byte("{}"), yirSubmitHeaders{})
	if err != nil {
		return "", fmt.Errorf("yir complete upload %s: %w", file.ID, err)
	}
	var state yirUploadFile
	if err := json.Unmarshal(completeRaw, &state); err != nil {
		return "", fmt.Errorf("yir invalid file complete response: %s", string(completeRaw))
	}
	return p.awaitFileReady(provider, base, file.ID, state.Status)
}

func (p *YirProvider) awaitFileReady(provider *model.Provider, base, fileID, initialStatus string) (string, error) {
	status := initialStatus
	deadline := time.Now().Add(yirFileReadyTimeout)
	for {
		switch status {
		case "ready":
			return fileID, nil
		case "failed", "expired":
			return "", fmt.Errorf("yir file %s %s", fileID, status)
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("yir file %s timed out waiting for ready", fileID)
		}
		time.Sleep(yirFilePollInterval)
		raw, err := yirDo("GET", base+"/v1/files/"+url.PathEscape(fileID), provider.Key, nil, yirSubmitHeaders{})
		if err != nil {
			return "", err
		}
		var state yirUploadFile
		if err := json.Unmarshal(raw, &state); err != nil {
			return "", fmt.Errorf("yir invalid file status response: %s", string(raw))
		}
		status = state.Status
	}
}

func decodeYirDataURI(source string) (data []byte, mediaType, ext string, err error) {
	meta, payload, ok := strings.Cut(source[len("data:"):], ",")
	if !ok {
		return nil, "", "", errors.New("invalid data URI")
	}
	rawMime := strings.ToLower(strings.TrimSpace(strings.Split(meta, ";")[0]))
	if strings.Contains(strings.ToLower(meta), "base64") {
		data, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(payload)
		}
	} else {
		data = []byte(payload)
	}
	if err != nil {
		return nil, "", "", fmt.Errorf("invalid base64 data URI: %w", err)
	}
	if len(data) == 0 {
		return nil, "", "", errors.New("data URI payload is empty")
	}
	mediaType, ext, err = normalizeYirMediaType(rawMime)
	if err != nil {
		return nil, "", "", err
	}
	return data, mediaType, ext, nil
}

func normalizeYirMediaType(mime string) (mediaType, ext string, err error) {
	switch mime {
	case "image/jpeg", "image/jpg":
		return "image/jpeg", "jpg", nil
	case "image/png", "":
		return "image/png", "png", nil
	case "image/webp":
		return "image/webp", "webp", nil
	case "video/mp4":
		return "video/mp4", "mp4", nil
	case "video/webm":
		return "video/webm", "webm", nil
	case "audio/mpeg", "audio/mp3":
		return "audio/mpeg", "mp3", nil
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio/wav", "wav", nil
	default:
		return "", "", fmt.Errorf("yir files API does not support media type %q", mime)
	}
}

func yirPutUploadPart(partURL string, chunk []byte) error {
	httpReq, err := http.NewRequest(http.MethodPut, partURL, bytes.NewReader(chunk))
	if err != nil {
		return err
	}
	// Yir docs: do NOT send the Yir API key to storage upload part URLs.
	resp, err := yirUploadClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}

func (p *YirProvider) submit(provider *model.Provider, path string, payload map[string]any, headers yirSubmitHeaders) (string, *yirJob, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", nil, err
	}
	if headers.IdempotencyKey == "" {
		headers.IdempotencyKey = yirIdempotencyKey()
	}

	base := yirBaseURL(provider)
	raw, err := yirDo(http.MethodPost, base+path, provider.Key, body, headers)
	if err != nil {
		return "", nil, err
	}
	var job yirJob
	if err := json.Unmarshal(raw, &job); err != nil || job.ID == "" {
		return "", nil, fmt.Errorf("yir invalid submit response: %s", string(raw))
	}
	return base, &job, nil
}

// awaitJob waits until a Yir job reaches a terminal state using long-poll
// GET /v1/jobs/{id}/status, then reads GET /v1/jobs/{id} for the result files.
func (p *YirProvider) awaitJob(provider *model.Provider, base string, initial *yirJob) (*yirJob, error) {
	if initial != nil {
		switch initial.Status {
		case "succeeded":
			if initial.Result != nil && len(initial.Result.Files) > 0 {
				return initial, nil
			}
			return p.fetchJob(provider, base, initial.ID)
		case "failed", "cancelled":
			return nil, yirJobError(initial.ID, initial.Status, initial.Error)
		}
	}

	statusURL := base + "/v1/jobs/" + url.PathEscape(initial.ID) + "/status"
	if yirPollWaitSeconds > 0 {
		wait := yirPollWaitSeconds
		if wait > 30 {
			wait = 30
		}
		statusURL += "?wait=" + strconv.Itoa(wait)
	}

	deadline := time.Now().Add(yirPollTimeout)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("yir job %s timed out after %s", initial.ID, yirPollTimeout)
		}

		pollStart := time.Now()
		raw, err := yirDo(http.MethodGet, statusURL, provider.Key, nil, yirSubmitHeaders{})
		if err != nil {
			return nil, err
		}
		var status yirJobStatus
		if err := json.Unmarshal(raw, &status); err != nil {
			return nil, fmt.Errorf("yir invalid job status response: %s", string(raw))
		}

		switch status.Status {
		case "succeeded":
			return p.fetchJob(provider, base, initial.ID)
		case "failed", "cancelled":
			return nil, yirJobError(initial.ID, status.Status, status.Error)
		default:
			// queued | running | delivering
			if elapsed := time.Since(pollStart); elapsed < yirPollInterval {
				time.Sleep(yirPollInterval - elapsed)
			}
		}
	}
}

func (p *YirProvider) fetchJob(provider *model.Provider, base, jobID string) (*yirJob, error) {
	raw, err := yirDo(http.MethodGet, base+"/v1/jobs/"+url.PathEscape(jobID), provider.Key, nil, yirSubmitHeaders{})
	if err != nil {
		return nil, err
	}
	var job yirJob
	if err := json.Unmarshal(raw, &job); err != nil {
		return nil, fmt.Errorf("yir invalid job response: %s", string(raw))
	}
	if job.Status == "failed" || job.Status == "cancelled" {
		return nil, yirJobError(jobID, job.Status, job.Error)
	}
	return &job, nil
}

func yirJobError(jobID, status string, jobErr *yirError) error {
	if jobErr != nil && jobErr.Message != "" {
		msg := jobErr.Message
		if jobErr.ProviderError != nil && jobErr.ProviderError.Message != "" && !strings.Contains(msg, jobErr.ProviderError.Message) {
			msg += " (" + jobErr.ProviderError.Message + ")"
		}
		errType := jobErr.Code
		if errType == "" {
			errType = "yir_job_" + status
		}
		return &UpstreamError{
			Type:    errType,
			Message: truncateMessage(msg),
		}
	}
	return fmt.Errorf("yir job %s %s", jobID, status)
}

func yirVideoResult(job *yirJob, req *VideoRequest) (*VideoResult, error) {
	urls, totalDurationMs := yirCollectMediaFiles(job, "video/")
	if len(urls) == 0 {
		return nil, fmt.Errorf("yir job %s succeeded but returned no videos", job.ID)
	}
	if seconds := req.BillingSeconds(); seconds > 0 {
		return videoURLsToResult(urls, seconds)
	}
	if seconds := job.Parameters.durationSeconds(); seconds > 0 {
		return videoURLsToResult(urls, seconds)
	}
	if totalDurationMs > 0 {
		totalSeconds := float64(totalDurationMs) / 1000.0
		data := make([]map[string]any, 0, len(urls))
		for _, u := range urls {
			data = append(data, map[string]any{"url": u})
		}
		out, err := json.Marshal(map[string]any{
			"created": time.Now().Unix(),
			"data":    data,
			"seconds": totalSeconds,
		})
		if err != nil {
			return nil, err
		}
		return &VideoResult{Raw: out, VideoCount: len(urls), Seconds: totalSeconds}, nil
	}
	return videoURLsToResult(urls, 0)
}

func yirAudioResult(job *yirJob, req *MediaRequest) (*MediaResult, error) {
	urls, totalDurationMs := yirCollectMediaFiles(job, "audio/")
	if len(urls) == 0 {
		return nil, fmt.Errorf("yir job %s succeeded but returned no audio", job.ID)
	}
	if totalDurationMs > 0 {
		reported := float64(totalDurationMs) / 1000.0
		raw, err := mediaPayload(urls, reported)
		if err != nil {
			return nil, err
		}
		return &MediaResult{Raw: raw, Count: len(urls), Seconds: reported}, nil
	}
	if seconds := job.Parameters.durationSeconds(); seconds > 0 {
		return mediaURLsToResult(urls, seconds)
	}
	return mediaURLsToResult(urls, req.BillingSeconds())
}

func yirCollectFileURLs(job *yirJob, mediaTypePrefix string) []string {
	urls, _ := yirCollectMediaFiles(job, mediaTypePrefix)
	return urls
}

// yirCollectMediaFiles extracts file URLs and summed duration_ms from a
// completed Yir job. When mediaTypePrefix is non-empty (e.g. "video/"), files
// matching that prefix are preferred so auxiliary outputs like
// return_last_frame images do not inflate VideoCount.
func yirCollectMediaFiles(job *yirJob, mediaTypePrefix string) ([]string, int64) {
	if job == nil || job.Result == nil || len(job.Result.Files) == 0 {
		return nil, 0
	}
	var matchedURLs []string
	var matchedMs int64
	var allURLs []string
	var allMs int64
	for _, f := range job.Result.Files {
		u := strings.TrimSpace(f.URL)
		if u == "" {
			continue
		}
		allURLs = append(allURLs, u)
		allMs += f.DurationMs
		if mediaTypePrefix != "" && strings.HasPrefix(strings.ToLower(f.MediaType), mediaTypePrefix) {
			matchedURLs = append(matchedURLs, u)
			matchedMs += f.DurationMs
		}
	}
	if len(matchedURLs) > 0 {
		return matchedURLs, matchedMs
	}
	return allURLs, allMs
}

func yirBaseURL(provider *model.Provider) string {
	base := strings.TrimRight(strings.TrimSpace(provider.DefaultBaseURL()), "/")
	return strings.TrimSuffix(base, "/v1")
}

func yirIdempotencyKey() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("grouter-%d", time.Now().UnixNano())
	}
	return "grouter-" + hex.EncodeToString(buf[:])
}

func yirDo(method, targetURL, key string, body []byte, headers yirSubmitHeaders) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequest(method, targetURL, reader)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+key)
	httpReq.Header.Set("Accept", "application/json")
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if headers.IdempotencyKey != "" {
		httpReq.Header.Set("Idempotency-Key", headers.IdempotencyKey)
	}
	if headers.Referral != "" {
		httpReq.Header.Set("Yir-Referral", headers.Referral)
	}

	resp, err := yirHTTPClient.Do(httpReq)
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
