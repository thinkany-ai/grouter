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

// ReplicateProvider relays image, video, audio and music generation to
// replicate.com's predictions API: a job is created with the model's own
// input schema and
// then polled until it succeeds. Official models are addressed by
// "owner/name" (POST /v1/models/{owner}/{name}/predictions); pinning a
// version with "owner/name:versionid" switches to POST /v1/predictions.
//
// Replicate hosts thousands of community models whose input fields differ,
// so only the parameters the caller actually set are translated. Anything
// else a model accepts (resolution, negative prompts, guidance, …) belongs in
// the atomic model's extra params.
type ReplicateProvider struct{}

var errReplicateChatUnsupported = errors.New("replicate provider only supports media generation")

func (p *ReplicateProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return nil, errReplicateChatUnsupported
}

func (p *ReplicateProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return nil, errReplicateChatUnsupported
}

type replicatePrediction struct {
	ID     string          `json:"id"`
	Status string          `json:"status"` // starting | processing | succeeded | failed | canceled
	Output json.RawMessage `json:"output"`
	Error  string          `json:"error"`
	URLs   struct {
		Get string `json:"get"`
	} `json:"urls"`
}

func (p *ReplicateProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	upstreamModel, input := replicateImageInput(req)
	prediction, err := p.createPrediction(provider, upstreamModel, input)
	if err != nil {
		return nil, err
	}
	urls, err := p.awaitPrediction(provider, prediction)
	if err != nil {
		return nil, err
	}
	return imageURLsToOpenAIResult(urls)
}

// SubmitImageTask verifies the key/model by creating a prediction without
// waiting for its output.
func (p *ReplicateProvider) SubmitImageTask(provider *model.Provider, req *ImageRequest) error {
	upstreamModel, input := replicateImageInput(req)
	_, err := p.createPrediction(provider, upstreamModel, input)
	return err
}

func (p *ReplicateProvider) GenerateVideo(provider *model.Provider, req *VideoRequest) (*VideoResult, error) {
	upstreamModel, input := replicateVideoInput(req)
	prediction, err := p.createPrediction(provider, upstreamModel, input)
	if err != nil {
		return nil, err
	}
	urls, err := p.awaitPrediction(provider, prediction)
	if err != nil {
		return nil, err
	}
	return videoURLsToResult(urls, req.BillingSeconds())
}

// SubmitVideoTask verifies the key/model by creating a prediction without
// rendering the clip.
func (p *ReplicateProvider) SubmitVideoTask(provider *model.Provider, req *VideoRequest) error {
	upstreamModel, input := replicateVideoInput(req)
	_, err := p.createPrediction(provider, upstreamModel, input)
	return err
}

// GenerateAudio and GenerateMusic run Replicate's audio and music models
// (musicgen, bark, xtts, …) through the same predictions API. Both families
// share one implementation: on Replicate they are ordinary predictions whose
// only difference is the input schema they expose.
func (p *ReplicateProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateMedia(provider, req)
}

func (p *ReplicateProvider) GenerateMusic(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateMedia(provider, req)
}

// SubmitAudioTask and SubmitMusicTask verify the key/model by creating a
// prediction without waiting for its output.
func (p *ReplicateProvider) SubmitAudioTask(provider *model.Provider, req *MediaRequest) error {
	return p.submitMedia(provider, req)
}

func (p *ReplicateProvider) SubmitMusicTask(provider *model.Provider, req *MediaRequest) error {
	return p.submitMedia(provider, req)
}

func (p *ReplicateProvider) generateMedia(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	upstreamModel, input := replicateMediaInput(req)
	prediction, err := p.createPrediction(provider, upstreamModel, input)
	if err != nil {
		return nil, err
	}
	urls, err := p.awaitPrediction(provider, prediction)
	if err != nil {
		return nil, err
	}
	return mediaURLsToResult(urls, req.BillingSeconds())
}

func (p *ReplicateProvider) submitMedia(provider *model.Provider, req *MediaRequest) error {
	upstreamModel, input := replicateMediaInput(req)
	_, err := p.createPrediction(provider, upstreamModel, input)
	return err
}

// replicateMediaInput builds the prediction input for an audio or music
// request. Replicate audio models name their prompt field inconsistently
// ("prompt" on musicgen, "text" on the TTS ones), so it is overridable.
func replicateMediaInput(req *MediaRequest) (upstreamModel string, input map[string]any) {
	upstreamModel = req.Model
	input = map[string]any{}
	if req.Prompt != "" {
		input[mediaParamField(req.AdapterParams, "prompt_field", "prompt")] = req.Prompt
	}
	if req.Lyrics != "" {
		input["lyrics"] = req.Lyrics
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
	if req.Seconds > 0 {
		input[mediaParamField(req.AdapterParams, "duration_field", "duration")] = float64(req.Seconds)
	}
	if req.Seed != nil {
		input["seed"] = *req.Seed
	}
	if len(req.AudioList) > 0 {
		if req.EditModel != "" {
			upstreamModel = req.EditModel
		}
		input[mediaParamField(req.AdapterParams, "audio_field", "audio")] = req.AudioList[0]
	}
	return upstreamModel, replicateMergeExtras(input, req.ExtraParams)
}

// replicateImageInput builds the prediction input for an image request and
// resolves which model serves it.
func replicateImageInput(req *ImageRequest) (upstreamModel string, input map[string]any) {
	upstreamModel = req.Model
	input = map[string]any{"prompt": req.Prompt}
	if req.N != nil {
		input["num_outputs"] = *req.N
	}
	if ratio := aspectRatioFromSize(req.Size); ratio != "" {
		input["aspect_ratio"] = ratio
	}
	if len(req.ImageList) > 0 {
		if req.EditModel != "" {
			upstreamModel = req.EditModel
		}
		input[replicateImageField(upstreamModel, req.AdapterParams)] = req.ImageList[0]
	}
	return upstreamModel, replicateMergeExtras(input, req.ExtraParams)
}

// replicateVideoInput builds the prediction input for a video request.
func replicateVideoInput(req *VideoRequest) (upstreamModel string, input map[string]any) {
	upstreamModel = req.Model
	input = map[string]any{"prompt": req.Prompt}
	if req.Seconds > 0 {
		input["duration"] = float64(req.Seconds)
	}
	if ratio := videoAspectRatio(req); ratio != "" {
		input["aspect_ratio"] = ratio
	}
	if req.Resolution != "" {
		input["resolution"] = req.Resolution
	}
	if req.Seed != nil {
		input["seed"] = *req.Seed
	}
	if len(req.ImageList) > 0 {
		// Some families ship image-to-video as a separate model, others take a
		// start frame on the same one; a configured model wins when set.
		if req.EditModel != "" {
			upstreamModel = req.EditModel
		}
		input[replicateImageField(upstreamModel, req.AdapterParams)] = req.ImageList[0]
	}
	applyVideoLastFrameParam(input, req, "end_image")
	applyVideoReferenceParams(input, req, "reference_images", "reference_audio", "reference_videos")
	applyCommonVideoParams(input, req)
	return upstreamModel, replicateMergeExtras(input, req.ExtraParams)
}

// replicateImageField returns the input field a model expects its source
// image under. The name is model-specific on Replicate, so known families are
// mapped by name and the "image_field" extra param covers the rest.
func replicateImageField(model string, extraParams map[string]any) string {
	if override, ok := extraParams["image_field"].(string); ok && override != "" {
		return override
	}
	switch name := strings.ToLower(model); {
	case strings.Contains(name, "kling"):
		return "start_image"
	case strings.Contains(name, "minimax"), strings.Contains(name, "hailuo"):
		return "first_frame_image"
	default:
		return "image"
	}
}

// replicateMergeExtras fills absent prediction inputs from model defaults.
func replicateMergeExtras(input map[string]any, extraParams map[string]any) map[string]any {
	applyParamDefaults(input, extraParams)
	return input
}

// createPrediction starts a job and returns the accepted prediction.
func (p *ReplicateProvider) createPrediction(provider *model.Provider, upstreamModel string, input map[string]any) (*replicatePrediction, error) {
	base := strings.TrimRight(provider.DefaultBaseURL(), "/")

	payload := map[string]any{"input": input}
	url := base + "/v1/models/" + strings.Trim(upstreamModel, "/") + "/predictions"
	if strings.Contains(upstreamModel, ":") {
		// "owner/name:versionid" pins an exact version, which the generic
		// predictions endpoint takes in the body instead of the path.
		payload["version"] = upstreamModel
		url = base + "/v1/predictions"
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	raw, err := bearerDo("POST", url, provider.Key, body)
	if err != nil {
		return nil, err
	}

	var prediction replicatePrediction
	if err := json.Unmarshal(raw, &prediction); err != nil || prediction.ID == "" {
		return nil, fmt.Errorf("invalid create prediction response: %s", string(raw))
	}
	if prediction.URLs.Get == "" {
		prediction.URLs.Get = base + "/v1/predictions/" + prediction.ID
	}
	return &prediction, nil
}

// awaitPrediction polls a prediction to completion and returns the file URLs
// it produced.
func (p *ReplicateProvider) awaitPrediction(provider *model.Provider, prediction *replicatePrediction) ([]string, error) {
	deadline := time.Now().Add(taskPollTimeout)
	current := prediction
	for {
		switch current.Status {
		case "succeeded":
			urls := collectMediaURLs(current.Output)
			if len(urls) == 0 {
				return nil, fmt.Errorf("prediction %s succeeded but returned no files: %s", current.ID, string(current.Output))
			}
			return urls, nil
		case "failed", "canceled":
			message := current.Error
			if message == "" {
				message = current.Status
			}
			return nil, fmt.Errorf("replicate prediction %s failed: %s", current.ID, message)
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("replicate prediction %s timed out after %s", current.ID, taskPollTimeout)
		}
		time.Sleep(taskPollInterval)

		raw, err := bearerDo("GET", current.URLs.Get, provider.Key, nil)
		if err != nil {
			return nil, err
		}
		var next replicatePrediction
		if err := json.Unmarshal(raw, &next); err != nil {
			return nil, fmt.Errorf("invalid prediction status response: %s", string(raw))
		}
		if next.URLs.Get == "" {
			next.URLs.Get = current.URLs.Get
		}
		current = &next
	}
}
