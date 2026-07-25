package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// KieProvider relays image generation to kie.ai's task-based jobs API:
// POST /api/v1/jobs/createTask returns a taskId which is then polled via
// GET /api/v1/jobs/recordInfo. Like fal, kie splits text-to-image and
// image-to-image into separate model ids (e.g. "gpt-image-2-text-to-image"
// vs "gpt-image-2-image-to-image"), so edits use the atomic model's
// configured edit model.
type KieProvider struct{}

var errKieChatUnsupported = errors.New("kie.ai provider only supports image generation")

// Shared polling bounds for task-based image providers (kie, apimart).
const (
	taskPollInterval = 2 * time.Second
	taskPollTimeout  = 10 * time.Minute
)

func (p *KieProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return nil, errKieChatUnsupported
}

func (p *KieProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return nil, errKieChatUnsupported
}

type kieCreateTaskRequest struct {
	Model string         `json:"model"`
	Input map[string]any `json:"input"`
}

type kieEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

type kieTaskRecord struct {
	TaskID     string `json:"taskId"`
	State      string `json:"state"` // waiting | queuing | generating | success | fail
	ResultJSON string `json:"resultJson"`
	FailCode   string `json:"failCode"`
	FailMsg    string `json:"failMsg"`
}

// kieImageField returns the input field kie expects source images under —
// the name varies per model family ("input_urls" for gpt-image models,
// "image_input" for nano-banana). The "image_field" extra param overrides
// it for models these heuristics don't know.
func kieImageField(model string, extraParams map[string]any) string {
	if override, ok := extraParams["image_field"].(string); ok && override != "" {
		return override
	}
	switch {
	case strings.Contains(model, "gpt-image"):
		return "input_urls"
	case strings.Contains(model, "nano-banana"):
		return "image_input"
	default:
		return "image_urls"
	}
}

// submitTask creates a kie job and returns the API base plus the task id.
func (p *KieProvider) submitTask(provider *model.Provider, req *ImageRequest) (base, taskID string, err error) {
	upstreamModel := req.Model
	input := map[string]any{"prompt": req.Prompt}
	if len(req.ImageList) > 0 {
		// A configured edit model takes over for image-to-image (kie splits
		// the modes for some families, e.g. gpt-image-2); models that serve
		// both modes under one id just receive the source images.
		if req.EditModel != "" {
			upstreamModel = req.EditModel
		}
		input[kieImageField(upstreamModel, req.ExtraParams)] = req.ImageList
	}
	if ratio := aspectRatioFromSize(req.Size); ratio != "" {
		input["aspect_ratio"] = ratio
	}
	// Extra params (e.g. resolution) target kie's input object; image_field
	// is adapter configuration, never forwarded
	for key, value := range req.ExtraParams {
		if key == "image_field" {
			continue
		}
		input[key] = value
	}

	body, err := json.Marshal(kieCreateTaskRequest{Model: upstreamModel, Input: input})
	if err != nil {
		return "", "", err
	}

	base = strings.TrimRight(provider.DefaultBaseURL(), "/")
	raw, err := bearerDo("POST", base+"/api/v1/jobs/createTask", provider.Key, body)
	if err != nil {
		return "", "", err
	}
	var created kieEnvelope
	if err := json.Unmarshal(raw, &created); err != nil {
		return "", "", fmt.Errorf("invalid create task response: %s", string(raw))
	}
	if created.Code != 200 {
		return "", "", fmt.Errorf("create task failed (code %d): %s", created.Code, created.Msg)
	}
	var task kieTaskRecord
	if err := json.Unmarshal(created.Data, &task); err != nil || task.TaskID == "" {
		return "", "", fmt.Errorf("create task returned no task id: %s", string(raw))
	}
	return base, task.TaskID, nil
}

// SubmitImageTask verifies the key/model by creating a task without polling.
func (p *KieProvider) SubmitImageTask(provider *model.Provider, req *ImageRequest) error {
	_, _, err := p.submitTask(provider, req)
	return err
}

func (p *KieProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	base, taskID, err := p.submitTask(provider, req)
	if err != nil {
		return nil, err
	}

	pollURL := base + "/api/v1/jobs/recordInfo?taskId=" + url.QueryEscape(taskID)
	deadline := time.Now().Add(taskPollTimeout)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("kie task %s timed out after %s", taskID, taskPollTimeout)
		}
		time.Sleep(taskPollInterval)

		raw, err := bearerDo("GET", pollURL, provider.Key, nil)
		if err != nil {
			return nil, err
		}
		var envelope kieEnvelope
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, fmt.Errorf("invalid task status response: %s", string(raw))
		}
		if envelope.Code != 200 {
			return nil, fmt.Errorf("task query failed (code %d): %s", envelope.Code, envelope.Msg)
		}
		var record kieTaskRecord
		if err := json.Unmarshal(envelope.Data, &record); err != nil {
			return nil, fmt.Errorf("invalid task record: %s", string(raw))
		}

		switch record.State {
		case "success":
			var result struct {
				ResultURLs []string `json:"resultUrls"`
			}
			if err := json.Unmarshal([]byte(record.ResultJSON), &result); err != nil || len(result.ResultURLs) == 0 {
				return nil, fmt.Errorf("task succeeded but returned no images: %s", record.ResultJSON)
			}
			return imageURLsToOpenAIResult(result.ResultURLs)
		case "fail":
			return nil, fmt.Errorf("kie task %s failed (%s): %s", taskID, record.FailCode, record.FailMsg)
		default:
			// waiting / queuing / generating
			continue
		}
	}
}

// bearerDo performs a Bearer-authenticated JSON request, treating any 2xx
// status as success.
func bearerDo(method, url, key string, body []byte) ([]byte, error) {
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
	httpReq.Header.Set("Authorization", "Bearer "+key)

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

// imageURLsToOpenAIResult wraps hosted image URLs in the OpenAI Images API
// response shape.
func imageURLsToOpenAIResult(urls []string) (*ImageResult, error) {
	data := make([]map[string]any, 0, len(urls))
	for _, u := range urls {
		data = append(data, map[string]any{"url": u})
	}
	out, err := json.Marshal(map[string]any{
		"created": time.Now().Unix(),
		"data":    data,
	})
	if err != nil {
		return nil, err
	}
	return &ImageResult{Raw: out, ImageCount: len(urls)}, nil
}

// aspectRatioFromSize converts an OpenAI "WxH" size (or an already-ratio
// "W:H" value) into the aspect-ratio format task providers expect. Returns
// "" for auto/empty/unsupported sizes so the provider default applies.
func aspectRatioFromSize(size string) string {
	supported := map[string]bool{
		"1:1": true, "3:2": true, "2:3": true, "4:3": true, "3:4": true,
		"5:4": true, "4:5": true, "16:9": true, "9:16": true, "2:1": true,
		"1:2": true, "3:1": true, "1:3": true, "21:9": true, "9:21": true,
	}
	if supported[size] {
		return size
	}
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return ""
	}
	w, err1 := strconv.Atoi(parts[0])
	h, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return ""
	}
	g := gcd(w, h)
	ratio := fmt.Sprintf("%d:%d", w/g, h/g)
	if supported[ratio] {
		return ratio
	}
	return ""
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}
