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
	"unicode/utf8"

	"github.com/grouter/grouter/model"
)

// ElevenLabsProvider relays speech, sound effects and music to elevenlabs.io.
// Every one of its endpoints answers with the audio bytes themselves rather
// than a hosted URL, so results come back as MediaResult.Inline and the media
// pipeline lands them in object storage (see storeInlineMedia) — which makes
// storage a hard requirement for this provider.
//
// ElevenLabs is audio only; chat requests are rejected so routing falls
// through to the next provider.
type ElevenLabsProvider struct{}

var errElevenLabsChatUnsupported = errors.New("elevenlabs provider only supports audio and music generation")

func (p *ElevenLabsProvider) Send(provider *model.Provider, req *ChatRequest) (*ChatResponse, error) {
	return nil, errElevenLabsChatUnsupported
}

func (p *ElevenLabsProvider) Stream(provider *model.Provider, req *ChatRequest, writer io.Writer, flusher func()) (*Usage, error) {
	return nil, errElevenLabsChatUnsupported
}

// RequiresObjectStorage reports that this provider's results cannot be served
// without object storage, since ElevenLabs never hands back a URL.
func (p *ElevenLabsProvider) RequiresObjectStorage() bool { return true }

// elevenLabsDefaultVoice is ElevenLabs' long-standing sample voice ("Rachel").
// Text-to-speech takes the voice in the URL path, so a request has to name
// one; this is what a model that pins no voice_id and a caller that asks for
// no voice fall back to.
const elevenLabsDefaultVoice = "21m00Tcm4TlvDq8ikWAM"

// Standard ElevenAPI credits are worth $0.10 per 1,000. Operators can
// override this on the atomic model for a custom contract.
const elevenLabsDefaultCreditPriceMicroUSDPerK int64 = 100_000

// elevenLabsMaxAudioBytes caps a single response. The whole file is held in
// memory to sign the storage upload, so this mirrors the rehosting cap.
const elevenLabsMaxAudioBytes = maxRehostAudioBytes

// GenerateAudio routes to text-to-speech or to sound effects. Sound models are
// recognised by their model id ("eleven_text_to_sound_v2"); everything else is
// speech, which is what the audio family overwhelmingly means here.
func (p *ElevenLabsProvider) GenerateAudio(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	if elevenLabsIsSoundModel(req.Model) {
		return p.generateSoundEffect(provider, req)
	}
	return p.generateSpeech(provider, req)
}

// GenerateMusic calls ElevenLabs Music. The upstream model is its model_id
// ("music_v1" / "music_v2").
func (p *ElevenLabsProvider) GenerateMusic(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	body := map[string]any{}
	if req.Model != "" {
		body["model_id"] = req.Model
	}
	// ElevenLabs Music takes one free-form prompt and has no separate lyrics
	// field, so a caller that sent lyrics gets them folded into the prompt.
	prompt := req.Prompt
	if req.Lyrics != "" {
		if prompt != "" {
			prompt += "\n\n"
		}
		prompt += "Lyrics:\n" + req.Lyrics
	}
	if prompt != "" {
		body["prompt"] = prompt
	}
	if req.Instrumental != nil {
		body["force_instrumental"] = *req.Instrumental
	}
	if req.Seed != nil {
		body["seed"] = *req.Seed
	}
	// music_length_ms is only honored alongside a prompt, and the API rejects
	// anything outside 3s–10min.
	seconds := req.BillingSeconds()
	if lengthMS := elevenLabsMusicLengthMS(seconds); lengthMS > 0 {
		body["music_length_ms"] = lengthMS
	}

	return p.postAudio(provider, "/v1/music", body, req, seconds, 0)
}

// SubmitAudioTask and SubmitMusicTask exist so connectivity tests reach
// ElevenLabs at all. Its APIs are synchronous — there is no job to queue — so
// a test performs a real (short, inexpensive) generation, the same trade-off
// the image and MiniMax tests make.
func (p *ElevenLabsProvider) SubmitAudioTask(provider *model.Provider, req *MediaRequest) error {
	_, err := p.GenerateAudio(provider, req)
	return err
}

func (p *ElevenLabsProvider) SubmitMusicTask(provider *model.Provider, req *MediaRequest) error {
	_, err := p.GenerateMusic(provider, req)
	return err
}

// generateSpeech calls POST /v1/text-to-speech/{voice_id}.
func (p *ElevenLabsProvider) generateSpeech(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	body := map[string]any{"text": req.Prompt}
	if req.Model != "" {
		body["model_id"] = req.Model
	}
	if req.Seed != nil {
		body["seed"] = *req.Seed
	}
	if req.Speed != nil {
		body["voice_settings"] = map[string]any{"speed": *req.Speed}
	}

	voice := elevenLabsVoice(req)
	path := "/v1/text-to-speech/" + url.PathEscape(voice)
	// The response header supplies exact credits. Keep the old duration
	// fallback as well so an explicitly configured per-second component
	// remains backward compatible.
	return p.postAudio(provider, path, body, req, req.BillingSeconds(), utf8.RuneCountInString(req.Prompt))
}

// generateSoundEffect calls POST /v1/sound-generation.
func (p *ElevenLabsProvider) generateSoundEffect(provider *model.Provider, req *MediaRequest) (*MediaResult, error) {
	body := map[string]any{"text": req.Prompt}
	if req.Model != "" {
		body["model_id"] = req.Model
	}
	seconds := req.BillingSeconds()
	// The endpoint accepts 0.5–30s and auto-detects a length when omitted.
	if req.Seconds > 0 && float64(req.Seconds) >= 0.5 && float64(req.Seconds) <= 30 {
		body["duration_seconds"] = float64(req.Seconds)
	}
	return p.postAudio(provider, "/v1/sound-generation", body, req, seconds, 0)
}

// postAudio sends one request and wraps the audio it returns as inline bytes.
// billableSeconds is the duration to price the call on, 0 when unknown.
// fallbackCredits is only set for text-to-speech, where a missing
// character-cost header can be estimated from the submitted text.
func (p *ElevenLabsProvider) postAudio(provider *model.Provider, path string, body map[string]any, req *MediaRequest, billableSeconds float64, fallbackCredits int) (*MediaResult, error) {
	applyParamDefaults(body, req.ExtraParams)

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	outputFormat := elevenLabsOutputFormat(req.ResponseFormat)
	endpoint := strings.TrimRight(provider.DefaultBaseURL(), "/") + path
	if outputFormat != "" {
		endpoint += "?output_format=" + url.QueryEscape(outputFormat)
	}

	data, contentType, credits, creditsReported, err := elevenLabsDo(endpoint, provider.Key, payload)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("upstream returned no audio")
	}
	if contentType == "" || !strings.HasPrefix(contentType, "audio/") {
		// The endpoints document application/octet-stream, so the requested
		// codec is the better guide to what the bytes actually are.
		contentType = elevenLabsContentType(outputFormat)
	}
	creditsEstimated := false
	if !creditsReported && fallbackCredits > 0 {
		credits = fallbackCredits
		creditsEstimated = true
	}

	return &MediaResult{
		Inline:           []InlineMedia{{Data: data, ContentType: contentType}},
		Count:            1,
		Seconds:          billableSeconds,
		Credits:          credits,
		CreditsEstimated: creditsEstimated,
	}, nil
}

// elevenLabsDo performs an xi-api-key authenticated request and returns the
// response body, content type and exact character-cost credit debit. Failures
// are parsed by the shared upstream-error reader, which already understands
// the FastAPI "detail" shape ElevenLabs uses.
func elevenLabsDo(endpoint, key string, body []byte) ([]byte, string, int, bool, error) {
	httpReq, err := http.NewRequest("POST", endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, "", 0, false, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("xi-api-key", key)

	resp, err := storageHTTPClient.Do(httpReq)
	if err != nil {
		return nil, "", 0, false, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, elevenLabsMaxAudioBytes+1))
	if err != nil {
		return nil, "", 0, false, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", 0, false, newUpstreamError(resp.StatusCode, raw)
	}
	if len(raw) > elevenLabsMaxAudioBytes {
		return nil, "", 0, false, fmt.Errorf("upstream audio exceeds %d bytes", elevenLabsMaxAudioBytes)
	}
	mediaType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	credits, creditsReported := elevenLabsCharacterCost(resp.Header.Get("character-cost"))
	return raw, strings.TrimSpace(mediaType), credits, creditsReported, nil
}

// elevenLabsCharacterCost parses the exact credit debit returned by
// ElevenLabs. A reported zero is meaningful (for example a free
// regeneration), so the boolean distinguishes it from a missing header.
func elevenLabsCharacterCost(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	credits, err := strconv.Atoi(raw)
	if err != nil || credits < 0 {
		return 0, false
	}
	return credits, true
}

// elevenLabsVoice resolves the speaker: the caller's choice first, then the
// voice_id pinned on the model, then the sample voice. The caller wins so the
// request's own voice field is never inert; pinning voice_id sets the default
// for callers that name none.
func elevenLabsVoice(req *MediaRequest) string {
	if req.Voice != "" {
		return req.Voice
	}
	if pinned := mediaParamField(req.AdapterParams, "voice_id", ""); pinned != "" {
		return pinned
	}
	return elevenLabsDefaultVoice
}

// elevenLabsIsSoundModel reports whether a model id names the sound-effects
// family rather than a speech one.
func elevenLabsIsSoundModel(model string) bool {
	return strings.Contains(strings.ToLower(model), "sound")
}

// elevenLabsMusicLengthMS converts a requested length to the API's
// millisecond field, returning 0 when there is nothing usable to send.
// Out-of-range values are clamped rather than rejected: the caller asked for
// a length, and the nearest one the API accepts beats a 422.
func elevenLabsMusicLengthMS(seconds float64) int {
	if seconds <= 0 {
		return 0
	}
	const minMS, maxMS = 3000, 600000
	ms := int(seconds * 1000)
	if ms < minMS {
		return minMS
	}
	if ms > maxMS {
		return maxMS
	}
	return ms
}

// elevenLabsOutputFormat maps the gateway's response_format onto ElevenLabs'
// codec_rate_bitrate strings. A value that already carries a rate is passed
// through untouched, so an operator can pin "mp3_44100_192" precisely.
func elevenLabsOutputFormat(responseFormat string) string {
	format := strings.ToLower(strings.TrimSpace(responseFormat))
	if format == "" || strings.Contains(format, "_") {
		return format
	}
	switch format {
	case "mp3":
		return "mp3_44100_128"
	case "wav":
		return "wav_44100"
	case "opus":
		return "opus_48000_128"
	case "pcm":
		return "pcm_44100"
	case "ulaw":
		return "ulaw_8000"
	case "alaw":
		return "alaw_8000"
	}
	return format
}

// elevenLabsContentType names the bytes an output format produces, used when
// the response does not say. PCM and the telephony codecs are raw samples
// with no container, so they stay generic.
func elevenLabsContentType(outputFormat string) string {
	codec, _, _ := strings.Cut(outputFormat, "_")
	switch codec {
	case "wav":
		return "audio/wav"
	case "opus":
		return "audio/opus"
	case "", "mp3":
		return "audio/mpeg"
	default:
		return "application/octet-stream"
	}
}
