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

// FalProvider relays image generation to fal.ai (https://fal.run/{model-id}).
// fal is image/media only; chat requests are rejected so routing falls
// through to the next provider.
type FalProvider struct{}

var errFalChatUnsupported = errors.New("fal.ai provider only supports image generation")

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
// fal's queue API. Image models finish in seconds to a few minutes; the
// timeout is a safety net so a lost job never pins a goroutine forever.
const (
	falQueuePollInterval = 1500 * time.Millisecond
	falQueueTimeout      = 10 * time.Minute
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

// falGenerateViaQueue submits the job to queue.fal.run and polls its status
// until completion, then fetches and converts the final response.
func falGenerateViaQueue(queueBase, key, model string, body []byte) (*ImageResult, error) {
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
			resultRaw, err := falDo("GET", submitted.ResponseURL, key, nil)
			if err != nil {
				return nil, err
			}
			return falConvertResponse(resultRaw)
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
