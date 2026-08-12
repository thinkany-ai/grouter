package model

import "testing"

func TestParseUpstreamVariantsNormalizesAndMatchesModes(t *testing.T) {
	variants, err := ParseUpstreamVariants(`[
		{"mode":"t2v","upstream_model":"minimax/h3/text-to-video"},
		{"mode":"image_to_video","upstream_model":"minimax/h3/image-to-video"},
		{"mode":"R2V","upstream_model":"minimax/h3/reference-to-video","params":{"image_field":"reference_image_urls"}}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(variants) != 3 || variants[0].Mode != "text-to-video" || variants[1].Mode != "image-to-video" || variants[2].Mode != "reference-to-video" {
		t.Fatalf("normalized variants = %#v", variants)
	}
	matched, ok := MatchUpstreamVariant(variants, "r2v")
	if !ok || matched.UpstreamModel != "minimax/h3/reference-to-video" || matched.Params["image_field"] != "reference_image_urls" {
		t.Fatalf("matched variant = %#v, %v", matched, ok)
	}
	if _, ok := MatchUpstreamVariant(variants, "video-to-video"); ok {
		t.Fatal("an unknown mode must not fall through to another endpoint")
	}
}

func TestParseUpstreamVariantsRejectsUnsafeShapes(t *testing.T) {
	for _, raw := range []string{
		`{"mode":"t2v","upstream_model":"model"}`,
		`null`,
		`[{"mode":"t2v","upstream_model":"model"},{"mode":"text-to-video","upstream_model":"other"}]`,
		`[{"mode":"","upstream_model":"model"}]`,
		`[{"mode":"t2v","upstream_model":""}]`,
		`[{"mode":"t2v","upstream_model":"model","unknown":true}]`,
		`[{"mode":"t2v","upstream_model":"model"}] trailing`,
	} {
		if _, err := ParseUpstreamVariants(raw); err == nil {
			t.Errorf("ParseUpstreamVariants(%s) unexpectedly succeeded", raw)
		}
	}
}
