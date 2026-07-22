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
}

type falImageResponse struct {
	Images []struct {
		URL         string `json:"url"`
		Width       int    `json:"width"`
		Height      int    `json:"height"`
		ContentType string `json:"content_type"`
	} `json:"images"`
}

// GenerateImage translates an OpenAI-format request to fal's schema and the
// fal response back to OpenAI's format. The upstream model is the fal model
// id (e.g. "fal-ai/flux/dev") and becomes part of the URL. OpenAI params
// without a fal equivalent (quality, style, background, ...) are dropped;
// fal returns hosted URLs, so response_format=b64_json is not honored.
func (p *FalProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	falReq := falImageRequest{
		Prompt:       req.Prompt,
		NumImages:    req.N,
		OutputFormat: req.OutputFormat,
	}
	falReq.ImageSize = parseFalImageSize(req.Size)

	body, err := json.Marshal(falReq)
	if err != nil {
		return nil, err
	}
	body = mergeExtraParams(body, req.ExtraParams)

	url := strings.TrimRight(provider.DefaultBaseURL(), "/") + "/" + strings.TrimLeft(req.Model, "/")
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Key "+provider.Key)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(raw))
	}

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
