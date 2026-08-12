package relay

import (
	"encoding/json"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestRequestVariantRulesSelectEndpointsForEveryModelFamily(t *testing.T) {
	tools := json.RawMessage(`[{"type":"function","function":{"name":"lookup"}}]`)
	tests := []struct {
		name      string
		condition string
		context   map[string]any
		endpoint  string
	}{
		{
			name:      "chat",
			condition: `{"path":"has_tools","operator":"equals","value":true}`,
			context:   chatPricingContext(&ChatRequest{Tools: tools}),
			endpoint:  "provider/tool-model",
		},
		{
			name:      "image",
			condition: `{"path":"image","operator":"not_empty"}`,
			context:   imagePricingContext(&ImageRequest{Prompt: "edit", ImageList: []string{"frame.png"}}),
			endpoint:  "provider/image-edit-model",
		},
		{
			name:      "video",
			condition: `{"path":"reference_image_urls","operator":"not_empty"}`,
			context: videoPricingContext(&VideoRequest{
				Prompt:             "keep identity",
				ReferenceImageList: []string{"front.png", "side.png"},
			}),
			endpoint: "provider/reference-video-model",
		},
		{
			name:      "audio",
			condition: `{"path":"audio","operator":"exists"}`,
			context:   mediaPricingContext(audioKind, &MediaRequest{Prompt: "continue", AudioList: []string{"track.mp3"}}),
			endpoint:  "provider/audio-to-audio-model",
		},
		{
			name:      "music",
			condition: `{"path":"lyrics","operator":"not_empty"}`,
			context:   mediaPricingContext(musicKind, &MediaRequest{Prompt: "pop", Lyrics: "hello"}),
			endpoint:  "provider/lyrics-model",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			atomic := &model.ProviderModel{
				Name:          tc.name,
				UpstreamModel: "provider/default-model",
				ExtraParams:   `{"global":"kept","resolution":"768p"}`,
				PricingRules: `[
					{"name":"matched","conditions":[` + tc.condition + `],"upstream_model":"` + tc.endpoint + `","params":{"resolution":"2K","variant_only":true},"rates":{"per_request_micro_usd":1000}},
					{"name":"default","upstream_model":"provider/default-model","rates":{"per_request_micro_usd":500}}
				]`,
			}
			variant, err := resolveModelRule(atomic, tc.context, atomic.UpstreamModel, parseExtraParams(atomic.ExtraParams))
			if err != nil {
				t.Fatal(err)
			}
			if !variant.ExplicitEndpoint || variant.UpstreamModel != tc.endpoint {
				t.Fatalf("selected variant = %#v", variant)
			}
			if variant.ConfiguredParams["global"] != "kept" || variant.ConfiguredParams["resolution"] != "2K" || variant.ConfiguredParams["variant_only"] != true {
				t.Fatalf("configured params = %#v", variant.ConfiguredParams)
			}
			if variant.Pricing == nil || variant.Pricing.RuleName != "matched" || variant.Pricing.Rates.PerRequestMicroUSD == nil || *variant.Pricing.Rates.PerRequestMicroUSD != 1000 {
				t.Fatalf("resolved pricing = %#v", variant.Pricing)
			}
		})
	}
}

func TestRequestVariantFallsBackOrRejectsBeforeUpstream(t *testing.T) {
	legacy := &model.ProviderModel{Name: "legacy", UpstreamModel: "provider/default", ExtraParams: `{"quality":"standard"}`}
	variant, err := resolveModelRule(legacy, map[string]any{}, legacy.UpstreamModel, parseExtraParams(legacy.ExtraParams))
	if err != nil || variant.UpstreamModel != legacy.UpstreamModel || variant.ExplicitEndpoint || variant.Pricing != nil {
		t.Fatalf("legacy fallback = %#v, %v", variant, err)
	}

	strict := &model.ProviderModel{
		Name:          "strict",
		UpstreamModel: "provider/default",
		PricingRules:  `[{"conditions":[{"path":"quality","operator":"equals","value":"hd"}],"upstream_model":"provider/hd","rates":{"per_request_micro_usd":1}}]`,
	}
	if _, err := resolveModelRule(strict, map[string]any{"quality": "standard"}, strict.UpstreamModel, nil); err == nil {
		t.Fatal("an unmatched request variant must be rejected")
	}
}

func TestRequestVariantRejectsUnmatchedChargesButAllowsExplicitZero(t *testing.T) {
	atomic := &model.ProviderModel{
		Name:          "conditional-cost",
		UpstreamModel: "provider/video",
		PricingRules: `[{"upstream_model":"provider/video","charges":[
			{"unit":"second","rate_micro_usd":0,"conditions":[{"path":"resolution","operator":"equals","value":"preview"}]}
		]}]`,
	}
	if _, err := resolveModelRule(atomic, map[string]any{"resolution": "2K"}, atomic.UpstreamModel, nil); err == nil {
		t.Fatal("a matched variant with no matching charge must be rejected")
	}
	variant, err := resolveModelRule(atomic, map[string]any{"resolution": "preview"}, atomic.UpstreamModel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if variant.Pricing == nil || variant.Pricing.MatchedCharges != 1 || variant.Pricing.Rates.PerSecondMicroUSD == nil || *variant.Pricing.Rates.PerSecondMicroUSD != 0 {
		t.Fatalf("explicit zero-price variant = %#v", variant)
	}
}

func TestGenerationPreflightRejectsUnpricedTasks(t *testing.T) {
	imageAtomic := model.ProviderModel{
		Name: "image", UpstreamModel: "provider/image", Provider: model.Provider{Name: "image-provider"},
		PricingRules: `[{"conditions":[{"path":"quality","operator":"equals","value":"hd"}],"upstream_model":"provider/image","rates":{"per_output_micro_usd":1}}]`,
	}
	imageRoute := &model.ModelRoute{Members: []model.ModelRouteMember{{ProviderModel: imageAtomic}}}
	if err := preflightImageRequest(&ImageRequest{Quality: "standard"}, imageRoute); err == nil {
		t.Fatal("an unpriced image task must be rejected before creation")
	}
	if err := preflightImageRequest(&ImageRequest{Quality: "hd"}, imageRoute); err != nil {
		t.Fatalf("priced image task rejected: %v", err)
	}

	videoAtomic := model.ProviderModel{
		Name: "video", UpstreamModel: "provider/video", Provider: model.Provider{Name: "video-provider"},
		PricingRules: `[{"conditions":[{"path":"resolution","operator":"equals","value":"2K"}],"upstream_model":"provider/video","rates":{"per_second_micro_usd":1}}]`,
	}
	videoRoute := &model.ModelRoute{Members: []model.ModelRouteMember{{ProviderModel: videoAtomic}}}
	if err := preflightVideoRequest(&VideoRequest{Resolution: "1080p"}, videoRoute); err == nil {
		t.Fatal("an unpriced video task must be rejected before creation")
	}
	if err := preflightVideoRequest(&VideoRequest{Resolution: "2K"}, videoRoute); err != nil {
		t.Fatalf("priced video task rejected: %v", err)
	}

	mediaAtomic := model.ProviderModel{
		Name: "audio", UpstreamModel: "provider/audio", Provider: model.Provider{Name: "audio-provider"},
		PricingRules: `[{"conditions":[{"path":"voice","operator":"equals","value":"alloy"}],"upstream_model":"provider/audio","rates":{"per_request_micro_usd":1}}]`,
	}
	mediaRoute := &model.ModelRoute{Members: []model.ModelRouteMember{{ProviderModel: mediaAtomic}}}
	if err := preflightMediaRequest(audioKind, &MediaRequest{Voice: "echo"}, mediaRoute); err == nil {
		t.Fatal("an unpriced audio task must be rejected before creation")
	}
	if err := preflightMediaRequest(audioKind, &MediaRequest{Voice: "alloy"}, mediaRoute); err != nil {
		t.Fatalf("priced audio task rejected: %v", err)
	}
}

func TestRouteSellingRulesPreflightAndCharge(t *testing.T) {
	atomic := model.ProviderModel{
		Name: "video", UpstreamModel: "provider/video", Provider: model.Provider{Name: "video-provider"},
		PricingRules: `[{"upstream_model":"provider/video","rates":{"per_second_micro_usd":100000}}]`,
	}
	route := &model.ModelRoute{
		PublicModel: "public-video",
		PricingRules: `[{"name":"2K","conditions":[{"path":"resolution","operator":"equals","value":"2K"}],"charges":[
			{"unit":"output","rate_micro_usd":500000},
			{"unit":"second","rate_micro_usd":250000}
		]}]`,
		Members: []model.ModelRouteMember{{ProviderModel: atomic}},
	}
	if err := preflightVideoRequest(&VideoRequest{Resolution: "1080p", Seconds: 8}, route); err == nil {
		t.Fatal("an unmatched route selling rule must reject the task")
	}
	request := &VideoRequest{Resolution: "2K", Seconds: 8}
	if err := preflightVideoRequest(request, route); err != nil {
		t.Fatalf("matching route selling rule rejected: %v", err)
	}
	pricing, err := resolveRoutePricing(route, videoPricingContext(request))
	if err != nil {
		t.Fatal(err)
	}
	entry := &model.CallLog{CostMicroUSD: 800000}
	pricing.applySelling(entry, model.PricingUsage{Requests: 1, Outputs: 1, Seconds: 8})
	if entry.ChargedMicroUSD != 2_500_000 || entry.CostMicroUSD != 800_000 || entry.SellingPricingRule != "2K" {
		t.Fatalf("selling result = %#v", entry)
	}
}

func TestRouteSellingRulesSeeDefaultsAndCallerOverrides(t *testing.T) {
	atomic := model.ProviderModel{
		Name: "video", UpstreamModel: "provider/video", Provider: model.Provider{Name: "video-provider"},
		ExtraParams:  `{"duration":5}`,
		PricingRules: `[{"upstream_model":"provider/video","rates":{"per_second_micro_usd":1}}]`,
	}
	route := &model.ModelRoute{
		PublicModel:  "default-duration-video",
		PricingRules: `[{"conditions":[{"path":"duration","operator":"equals","value":5}],"rates":{"per_second_micro_usd":2}}]`,
		Members:      []model.ModelRouteMember{{ProviderModel: atomic}},
	}
	if err := preflightVideoRequest(&VideoRequest{}, route); err != nil {
		t.Fatalf("configured duration default should be visible to route pricing: %v", err)
	}
	if err := preflightVideoRequest(&VideoRequest{Seconds: 8}, route); err == nil {
		t.Fatal("caller duration must override the configured default during route pricing")
	}
}

func TestRequestVariantAnyConditionSelectsSharedEndpointAndPrice(t *testing.T) {
	atomic := &model.ProviderModel{
		Name:          "minimax-h3",
		UpstreamModel: "minimax/h3/text-to-video",
		PricingRules: `[
			{"name":"references","condition_logic":"any","conditions":[
				{"path":"reference_image_urls","operator":"not_empty"},
				{"path":"reference_audio_urls","operator":"not_empty"},
				{"path":"reference_video_urls","operator":"not_empty"}
			],"upstream_model":"minimax/h3/reference-to-video","charges":[
				{"unit":"second","rate_micro_usd":160000,"conditions":[{"path":"resolution","operator":"equals","value":"768p"}]},
				{"unit":"second","rate_micro_usd":260000,"conditions":[{"path":"resolution","operator":"equals","value":"2K"}]},
				{"unit":"parameter_items","rate_micro_usd":80000,"parameter_path":"reference_image_urls","included_units":5}
			]},
			{"name":"default","upstream_model":"minimax/h3/text-to-video","rates":{"per_second_micro_usd":160000}}
		]`,
	}
	context := videoPricingContext(&VideoRequest{
		Prompt:     "keep the subject",
		Resolution: "2K",
		ReferenceImageList: []string{
			"1.png", "2.png", "3.png", "4.png", "5.png", "6.png", "7.png",
		},
	})
	variant, err := resolveModelRule(atomic, context, atomic.UpstreamModel, nil)
	if err != nil {
		t.Fatal(err)
	}
	if variant.UpstreamModel != "minimax/h3/reference-to-video" || variant.Pricing == nil || variant.Pricing.RuleName != "references" {
		t.Fatalf("selected variant = %#v", variant)
	}
	if variant.Pricing.Rates.PerSecondMicroUSD == nil || *variant.Pricing.Rates.PerSecondMicroUSD != 260000 {
		t.Fatalf("selected pricing = %#v", variant.Pricing)
	}
	entry := &model.CallLog{}
	variant.Pricing.apply(entry, model.PricingUsage{Requests: 1, Outputs: 1, Seconds: 10}, model.ModelTypeVideo)
	if want := int64(2_760_000); entry.CostMicroUSD != want {
		t.Fatalf("conditional cost = %d, want %d", entry.CostMicroUSD, want)
	}
}
