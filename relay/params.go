package relay

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// adapterParamKeys are legacy/internal adapter directives. New model
// configuration uses provider-neutral request fields and ordinary default
// params; these keys remain readable so existing installations keep working,
// but they are never sent to the provider.
var adapterParamKeys = map[string]bool{
	"image_field":           true, // renames the source-image input
	"last_frame_field":      true, // maps canonical last_image_url
	"reference_image_field": true, // maps canonical reference_image_urls
	"reference_audio_field": true, // maps canonical reference_audio_urls
	"reference_video_field": true, // maps canonical reference_video_urls
	"duration_field":        true, // renames the clip-length input
	"duration_format":       true, // how the model spells a duration ("8s" vs 8)
	"default_seconds":       true, // clip length this model produces on its own
	"prompt_field":          true, // renames the prompt input (TTS models take "text")
	"audio_field":           true, // renames the reference-audio input
	"output_field":          true, // names the response field holding the generated file
	"group_id":              true, // MiniMax account group the media endpoints are scoped to
	"voice_id":              true, // default speaker; ElevenLabs takes it in the URL path
}

// splitAdapterParams separates adapter directives from the params that are
// forwarded to the upstream.
func splitAdapterParams(extras map[string]any) (adapter, upstream map[string]any) {
	for key, value := range extras {
		if adapterParamKeys[key] {
			if adapter == nil {
				adapter = make(map[string]any, 1)
			}
			adapter[key] = value
			continue
		}
		if upstream == nil {
			upstream = make(map[string]any, len(extras))
		}
		upstream[key] = value
	}
	return adapter, upstream
}

// numberParam reads a numeric adapter directive, accepting both the number
// and the string form (the model form stores values as typed JSON, but a
// hand-written config may quote them).
func numberParam(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		return parsed, err == nil
	}
	return 0, false
}

// applyParamDefaults fills absent keys without replacing request values.
func applyParamDefaults(target, defaults map[string]any) {
	for key, value := range defaults {
		if _, exists := target[key]; !exists {
			target[key] = value
		}
	}
}

// mergeExtraParams fills missing fields in a marshaled provider request from
// model defaults. Explicit caller fields already present in the body win.
// Any error leaves the body unchanged.
func mergeExtraParams(body []byte, defaults map[string]any) []byte {
	if len(defaults) == 0 {
		return body
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	applyParamDefaults(m, defaults)
	merged, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return merged
}

// applyVideoDefaultDuration promotes a configured video duration default into the
// canonical request field. Doing this before provider adaptation keeps wire
// encoding, pricing and result billing on the same effective duration.
func applyVideoDefaultDuration(seconds *Seconds, params map[string]any) error {
	if seconds == nil || *seconds > 0 {
		return nil
	}
	value, ok := params["duration"]
	if !ok {
		return nil
	}
	if text, ok := value.(string); ok && strings.EqualFold(strings.TrimSpace(text), "auto") {
		return nil
	}
	if n, ok := numberParam(value); ok && n == -1 {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("default duration must be a positive number: %w", err)
	}
	var parsed Seconds
	if err := parsed.UnmarshalJSON(raw); err != nil || parsed <= 0 {
		return fmt.Errorf("default duration must be a positive number")
	}
	*seconds = parsed
	delete(params, "duration")
	return nil
}
