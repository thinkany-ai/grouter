package relay

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/grouter/grouter/model"
)

// MiniMaxProvider serves MiniMax's speech (T2A) and music APIs, which are
// MiniMax's own shape rather than an OpenAI-compatible one. Chat is delegated
// to whichever adapter the provider's api_type already selected, so adding
// media support leaves MiniMax's existing chat routing untouched.
type MiniMaxProvider struct {
	chat Provider
}

func (p *MiniMaxProvider) chatAdapter() Provider { return p.chat }

func (p *MiniMaxProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return p.chat.Send(provider, req)
}

func (p *MiniMaxProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return p.chat.Stream(provider, req, writer, flusher)
}

// GenerateImage forwards to the delegated chat adapter when it serves images
// (the OpenAI-compatible one does), so wrapping MiniMax does not take away a
// capability it had before.
func (p *MiniMaxProvider) GenerateImage(provider *model.Provider, req *ImageRequest) (*ImageResult, error) {
	adapter, ok := p.chat.(ImageProvider)
	if !ok {
		return nil, fmt.Errorf("minimax provider is not configured for image generation")
	}
	return adapter.GenerateImage(provider, req)
}

// minimaxMediaResponse is the envelope both media endpoints answer with.
// MiniMax reports logical failures in base_resp with HTTP 200, so the status
// code has to be checked even on a successful request.
type minimaxMediaResponse struct {
	Data struct {
		Audio  string `json:"audio"`
		Status int    `json:"status"`
	} `json:"data"`
	ExtraInfo struct {
		AudioLength float64 `json:"audio_length"` // milliseconds
	} `json:"extra_info"`
	BaseResp struct {
		StatusCode int    `json:"status_code"`
		StatusMsg  string `json:"status_msg"`
	} `json:"base_resp"`
}

// GenerateAudio calls MiniMax's text-to-speech endpoint. The prompt is the
// text to read; the voice selects the speaker.
func (p *MiniMaxProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateMedia(provider, "/v1/t2a_v2", minimaxSpeechBody(req), req)
}

// GenerateMusic calls MiniMax's music endpoint, which takes the style as the
// prompt and the words as lyrics.
func (p *MiniMaxProvider) GenerateMusic(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	return p.generateMedia(provider, "/v1/music_generation", minimaxMusicBody(req), req)
}

// SubmitAudioTask and SubmitMusicTask exist so connectivity tests reach
// MiniMax at all. Its media APIs are synchronous — there is no job to queue —
// so a test performs a real (short, inexpensive) generation.
func (p *MiniMaxProvider) SubmitAudioTask(provider *model.Provider, req *MediaRequest) error {
	_, err := p.GenerateAudio(provider, req)
	return err
}

func (p *MiniMaxProvider) SubmitMusicTask(provider *model.Provider, req *MediaRequest) error {
	_, err := p.GenerateMusic(provider, req)
	return err
}

func minimaxSpeechBody(req *MediaRequest) map[string]any {
	body := map[string]any{"model": req.Model, "text": req.Prompt}
	if req.Voice != "" || req.Speed != nil {
		voice := map[string]any{}
		if req.Voice != "" {
			voice["voice_id"] = req.Voice
		}
		if req.Speed != nil {
			voice["speed"] = *req.Speed
		}
		body["voice_setting"] = voice
	}
	return body
}

func minimaxMusicBody(req *MediaRequest) map[string]any {
	body := map[string]any{"model": req.Model}
	if req.Prompt != "" {
		body["prompt"] = req.Prompt
	}
	if req.Lyrics != "" {
		body["lyrics"] = req.Lyrics
	}
	return body
}

// generateMedia posts one media request and converts the response. The
// gateway always asks for output_format=url: MiniMax otherwise answers with
// the audio hex-encoded in the JSON body, which there is nowhere to put in a
// response whose contract is a hosted URL.
func (p *MiniMaxProvider) generateMedia(provider *model.Provider, path string, body map[string]any, req *MediaRequest) (*MediaResult, error) {
	body["output_format"] = "url"
	if req.ResponseFormat != "" {
		body["audio_setting"] = map[string]any{"format": req.ResponseFormat}
	}
	applyParamDefaults(body, req.ExtraParams)

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	endpoint := minimaxAPIBase(provider) + path
	// MiniMax scopes these endpoints to a group on most accounts. The id is
	// account configuration rather than a model input, so it is read from the
	// model's extra params and never sent in the body.
	if groupID := mediaParamField(req.AdapterParams, "group_id", ""); groupID != "" {
		endpoint += "?GroupId=" + url.QueryEscape(groupID)
	}

	raw, err := bearerDo("POST", endpoint, provider.Key, payload)
	if err != nil {
		return nil, err
	}

	var resp minimaxMediaResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("invalid upstream response: %w", err)
	}
	if resp.BaseResp.StatusCode != 0 {
		return nil, &UpstreamError{
			Type:    "upstream_error",
			Message: fmt.Sprintf("minimax error %d: %s", resp.BaseResp.StatusCode, resp.BaseResp.StatusMsg),
			Body:    string(raw),
		}
	}
	if resp.Data.Audio == "" {
		return nil, fmt.Errorf("upstream returned no audio: %s", string(raw))
	}
	if !strings.HasPrefix(resp.Data.Audio, "http://") && !strings.HasPrefix(resp.Data.Audio, "https://") {
		// A non-URL payload means output_format was overridden back to the
		// hex-encoded form through extra params.
		return nil, fmt.Errorf("minimax returned inline audio data rather than a URL; remove any output_format override from the model's extra params")
	}

	// MiniMax reports the generated length in milliseconds, which is a better
	// billing basis than the requested duration.
	seconds := req.BillingSeconds()
	if resp.ExtraInfo.AudioLength > 0 {
		seconds = resp.ExtraInfo.AudioLength / 1000
	}
	return mediaURLsToResult([]string{resp.Data.Audio}, seconds)
}

// minimaxAPIBase resolves the host MiniMax serves its media APIs from. The
// provider's configured base URL points at a chat dialect endpoint
// ("…/anthropic" by default), while audio and music live under /v1 on the bare
// host, so a dialect suffix is trimmed off first.
func minimaxAPIBase(provider *model.Provider) string {
	base := strings.TrimRight(provider.DefaultBaseURL(), "/")
	for _, suffix := range []string{"/anthropic", "/v1"} {
		base = strings.TrimSuffix(base, suffix)
	}
	return base
}
