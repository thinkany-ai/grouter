package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// UpstreamVariant maps one public generation mode to the concrete provider
// endpoint that serves it. Params are model-owned overrides applied only for
// this mode; they may be upstream inputs or gateway adapter directives such
// as image_field and duration_field.
type UpstreamVariant struct {
	Mode          string         `json:"mode"`
	UpstreamModel string         `json:"upstream_model"`
	Params        map[string]any `json:"params,omitempty"`
}

// NormalizeGenerationMode gives common aliases one stable spelling while
// leaving provider-specific modes available for future adapters.
func NormalizeGenerationMode(mode string) string {
	mode = strings.ToLower(strings.TrimSpace(mode))
	mode = strings.ReplaceAll(mode, "_", "-")
	switch mode {
	case "t2v":
		return "text-to-video"
	case "i2v":
		return "image-to-video"
	case "r2v", "reference-video":
		return "reference-to-video"
	default:
		return mode
	}
}

// ParseUpstreamVariants strictly validates the persisted ordered variant
// list. Empty input keeps the legacy UpstreamModel/EditUpstreamModel behavior.
func ParseUpstreamVariants(raw string) ([]UpstreamVariant, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if !strings.HasPrefix(trimmed, "[") {
		return nil, fmt.Errorf("upstream_variants must be a JSON array")
	}
	var variants []UpstreamVariant
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&variants); err != nil {
		return nil, fmt.Errorf("upstream_variants must be a JSON array: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("upstream_variants must contain exactly one JSON array")
	}
	seen := make(map[string]bool, len(variants))
	for i := range variants {
		variants[i].Mode = NormalizeGenerationMode(variants[i].Mode)
		variants[i].UpstreamModel = strings.TrimSpace(variants[i].UpstreamModel)
		if variants[i].Mode == "" {
			return nil, fmt.Errorf("upstream variant %d must have a mode", i+1)
		}
		if variants[i].UpstreamModel == "" {
			return nil, fmt.Errorf("upstream variant %d must have an upstream model", i+1)
		}
		if seen[variants[i].Mode] {
			return nil, fmt.Errorf("upstream mode %q is configured more than once", variants[i].Mode)
		}
		seen[variants[i].Mode] = true
		for key := range variants[i].Params {
			if strings.TrimSpace(key) == "" {
				return nil, fmt.Errorf("upstream variant %d contains an empty parameter name", i+1)
			}
		}
	}
	return variants, nil
}

// MatchUpstreamVariant selects the exact normalized mode. Configured variant
// lists are exhaustive so an unknown mode never falls through to a wrong and
// potentially differently priced endpoint.
func MatchUpstreamVariant(variants []UpstreamVariant, mode string) (*UpstreamVariant, bool) {
	mode = NormalizeGenerationMode(mode)
	for i := range variants {
		if variants[i].Mode == mode {
			return &variants[i], true
		}
	}
	return nil, false
}
