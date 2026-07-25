package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// APIMartProvider relays image generation to apimart.ai. Requests are
// OpenAI-flavoured but asynchronous: POST /v1/images/generations returns a
// task id which is polled via GET /v1/tasks/{id}. One endpoint serves both
// text-to-image and image-to-image (via image_urls), so no edit model is
// required; when one is configured it overrides the model for edits.
type APIMartProvider struct{}

var errAPIMartChatUnsupported = errors.New("apimart provider only supports image generation")

func (p *APIMartProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return nil, errAPIMartChatUnsupported
}

func (p *APIMartProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return nil, errAPIMartChatUnsupported
}

type apimartTask struct {
	ID       string `json:"id"`
	TaskID   string `json:"task_id"`
	Status   string `json:"status"` // submitted | processing | completed | failed
	Progress int    `json:"progress"`
	Result   struct {
		Images []struct {
			URL []string `json:"url"`
		} `json:"images"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// submitTask submits the generation and returns the API base and task id.
func (p *APIMartProvider) submitTask(provider *model.Provider, req *ImageRequest) (base, taskID string, err error) {
	payload := map[string]any{
		"model":  req.Model,
		"prompt": req.Prompt,
	}
	if req.N != nil {
		payload["n"] = *req.N
	}
	if ratio := aspectRatioFromSize(req.Size); ratio != "" {
		payload["size"] = ratio
	}
	if len(req.ImageList) > 0 {
		if req.EditModel != "" {
			payload["model"] = req.EditModel
		}
		payload["image_urls"] = req.ImageList
	}
	for key, value := range req.ExtraParams {
		payload[key] = value
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}

	base = strings.TrimRight(provider.DefaultBaseURL(), "/")
	raw, err := bearerDo("POST", base+"/v1/images/generations", provider.Key, body)
	if err != nil {
		return "", "", err
	}
	var created struct {
		Code int           `json:"code"`
		Data []apimartTask `json:"data"`
	}
	if err := json.Unmarshal(raw, &created); err != nil || len(created.Data) == 0 {
		return "", "", fmt.Errorf("invalid submit response: %s", string(raw))
	}
	if created.Code != 200 {
		return "", "", fmt.Errorf("submit failed (code %d): %s", created.Code, string(raw))
	}
	taskID = created.Data[0].TaskID
	if taskID == "" {
		taskID = created.Data[0].ID
	}
	if taskID == "" {
		return "", "", fmt.Errorf("submit returned no task id: %s", string(raw))
	}
	return base, taskID, nil
}

// SubmitImageTask verifies the key/model by submitting without polling.
func (p *APIMartProvider) SubmitImageTask(provider *model.Provider, req *ImageRequest) error {
	_, _, err := p.submitTask(provider, req)
	return err
}

func (p *APIMartProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	base, taskID, err := p.submitTask(provider, req)
	if err != nil {
		return nil, err
	}

	pollURL := base + "/v1/tasks/" + taskID
	deadline := time.Now().Add(taskPollTimeout)
	for {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("apimart task %s timed out after %s", taskID, taskPollTimeout)
		}
		time.Sleep(taskPollInterval)

		raw, err := bearerDo("GET", pollURL, provider.Key, nil)
		if err != nil {
			return nil, err
		}
		var envelope struct {
			Code int         `json:"code"`
			Data apimartTask `json:"data"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, fmt.Errorf("invalid task status response: %s", string(raw))
		}

		switch envelope.Data.Status {
		case "completed":
			urls := make([]string, 0)
			for _, image := range envelope.Data.Result.Images {
				urls = append(urls, image.URL...)
			}
			if len(urls) == 0 {
				return nil, fmt.Errorf("task completed but returned no images: %s", string(raw))
			}
			return imageURLsToOpenAIResult(urls)
		case "failed", "error":
			message := string(raw)
			if envelope.Data.Error != nil && envelope.Data.Error.Message != "" {
				message = envelope.Data.Error.Message
			}
			return nil, fmt.Errorf("apimart task %s failed: %s", taskID, message)
		default:
			// submitted / processing
			continue
		}
	}
}
