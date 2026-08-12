package model

import "testing"

func TestPricingRulesMatchOrderedTypedConditions(t *testing.T) {
	rules, err := ParsePricingRules(`[
		{"name":"768p i2v","when":{"mode":"i2v","resolution":"768p"},"rates":{"per_second_micro_usd":160000}},
		{"name":"2K i2v","when":{"mode":"image-to-video","resolution":"2K","generate_audio":true},"rates":{"per_second_micro_usd":260000}}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	aliasRule, ok := MatchPricingRule(rules, map[string]any{
		"mode":       "image-to-video",
		"resolution": "768p",
	})
	if !ok || aliasRule.Name != "768p i2v" {
		t.Fatalf("mode alias rule = %#v, %v", aliasRule, ok)
	}
	rule, ok := MatchPricingRule(rules, map[string]any{
		"mode":           "image-to-video",
		"resolution":     "2k",
		"generate_audio": true,
	})
	if !ok || rule.Name != "2K i2v" || rule.Rates.PerSecondMicroUSD == nil || *rule.Rates.PerSecondMicroUSD != 260000 {
		t.Fatalf("matched rule = %#v, %v", rule, ok)
	}
	if _, ok := MatchPricingRule(rules, map[string]any{"mode": "text-to-video", "resolution": "2K"}); ok {
		t.Fatal("a partial condition match must not select a rule")
	}
}

func TestRequestVariantConditionsMatchPresenceAndNestedParams(t *testing.T) {
	rules, err := ParsePricingRules(`[
		{"name":"reference","conditions":[{"path":"params.reference_image_urls","operator":"not_empty"}],"upstream_model":"minimax/h3/reference-to-video","params":{"image_field":"reference_image_urls"},"rates":{"per_second_micro_usd":260000}},
		{"name":"image","conditions":[{"path":"input_reference","operator":"exists"}],"upstream_model":"minimax/h3/image-to-video","rates":{"per_second_micro_usd":160000}},
		{"name":"text","upstream_model":"minimax/h3/text-to-video","rates":{"per_second_micro_usd":100000}}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	reference, ok := MatchPricingRule(rules, map[string]any{
		"params": map[string]any{"reference_image_urls": []any{"front.png", "side.png"}},
	})
	if !ok || reference.Name != "reference" || reference.UpstreamModel != "minimax/h3/reference-to-video" || reference.Params["image_field"] != "reference_image_urls" {
		t.Fatalf("reference rule = %#v, %v", reference, ok)
	}
	image, ok := MatchPricingRule(rules, map[string]any{"input_reference": []string{"frame.png"}})
	if !ok || image.Name != "image" {
		t.Fatalf("image rule = %#v, %v", image, ok)
	}
	text, ok := MatchPricingRule(rules, map[string]any{})
	if !ok || text.Name != "text" {
		t.Fatalf("default rule = %#v, %v", text, ok)
	}
}

func TestRequestVariantConditionOperators(t *testing.T) {
	rules, err := ParsePricingRules(`[
		{"conditions":[{"path":"quality","operator":"in","value":["hd","2K"]},{"path":"mask","operator":"not_exists"},{"path":"stream","operator":"not_equals","value":true}],"rates":{"per_request_micro_usd":1}},
		{"conditions":[{"path":"quality","operator":"exists"}],"rates":{"per_request_micro_usd":2}},
		{"rates":{"per_request_micro_usd":3}}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	rule, ok := MatchPricingRule(rules, map[string]any{"quality": "2k", "stream": false})
	if !ok || rule.Rates.PerRequestMicroUSD == nil || *rule.Rates.PerRequestMicroUSD != 1 {
		t.Fatalf("operator rule = %#v, %v", rule, ok)
	}
	if _, ok := LookupPricingParam(map[string]any{"params": map[string]any{"voice": "Rachel"}}, "params.voice"); !ok {
		t.Fatal("nested parameter lookup failed")
	}
}

func TestRequestVariantAnyConditionLogic(t *testing.T) {
	rules, err := ParsePricingRules(`[
		{"name":"reference","condition_logic":"any","conditions":[
			{"path":"params.reference_image_urls","operator":"not_empty"},
			{"path":"params.reference_audio_urls","operator":"not_empty"},
			{"path":"params.reference_video_urls","operator":"not_empty"}
		],"upstream_model":"minimax/h3/reference-to-video","rates":{"per_second_micro_usd":260000}},
		{"name":"default","upstream_model":"minimax/h3/text-to-video","rates":{"per_second_micro_usd":160000}}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"reference_image_urls", "reference_audio_urls", "reference_video_urls"} {
		rule, ok := MatchPricingRule(rules, map[string]any{
			"params": map[string]any{
				"reference_image_urls": []any{},
				"reference_audio_urls": []any{},
				"reference_video_urls": []any{},
				field:                  []any{"reference"},
			},
		})
		if !ok || rule.Name != "reference" || rule.UpstreamModel != "minimax/h3/reference-to-video" {
			t.Fatalf("%s matched rule = %#v, %v", field, rule, ok)
		}
	}
	fallback, ok := MatchPricingRule(rules, map[string]any{
		"params": map[string]any{
			"reference_image_urls": []any{},
			"reference_audio_urls": []any{},
			"reference_video_urls": []any{},
		},
	})
	if !ok || fallback.Name != "default" {
		t.Fatalf("empty references matched rule = %#v, %v", fallback, ok)
	}
}

func TestConditionalChargesCombineResolutionAndParameterOverage(t *testing.T) {
	rules, err := ParsePricingRules(`[{"name":"reference","charges":[
		{"unit":"second","rate_micro_usd":160000,"conditions":[{"path":"resolution","operator":"equals","value":"768p"}]},
		{"unit":"second","rate_micro_usd":260000,"conditions":[{"path":"resolution","operator":"equals","value":"2K"}]},
		{"unit":"parameter_items","rate_micro_usd":80000,"parameter_path":"params.reference_image_urls","included_units":5}
	]}]`)
	if err != nil {
		t.Fatal(err)
	}
	resolved := rules[0].ResolveCharges(map[string]any{
		"resolution": "2k",
		"params": map[string]any{"reference_image_urls": []any{
			"1.png", "2.png", "3.png", "4.png", "5.png", "6.png", "7.png",
		}},
	})
	if resolved.Rates.PerSecondMicroUSD == nil || *resolved.Rates.PerSecondMicroUSD != 260000 {
		t.Fatalf("resolved rates = %#v", resolved.Rates)
	}
	if resolved.ParameterItems != 2 || resolved.ParameterItemsMicroUSD != 160000 {
		t.Fatalf("resolved parameter overage = %#v", resolved)
	}
	if got, want := resolved.Rates.AmountMicroUSD(PricingUsage{Seconds: 10})+resolved.ParameterItemsMicroUSD, int64(2_760_000); got != want {
		t.Fatalf("combined cost = %d, want %d", got, want)
	}

	freeTier := rules[0].ResolveCharges(map[string]any{
		"resolution": "768p",
		"params":     map[string]any{"reference_image_urls": []string{"1.png", "2.png", "3.png"}},
	})
	if freeTier.Rates.PerSecondMicroUSD == nil || *freeTier.Rates.PerSecondMicroUSD != 160000 || freeTier.ParameterItemsMicroUSD != 0 {
		t.Fatalf("free-tier resolution = %#v", freeTier)
	}
}

func TestConditionalChargesDistinguishUnmatchedFromExplicitlyFree(t *testing.T) {
	rules, err := ParsePricingRules(`[{"charges":[
		{"unit":"second","rate_micro_usd":0,"conditions":[{"path":"quality","operator":"equals","value":"free-preview"}]}
	]}]`)
	if err != nil {
		t.Fatal(err)
	}
	free := rules[0].ResolveCharges(map[string]any{"quality": "free-preview"})
	if free.MatchedCharges != 1 || free.Rates.PerSecondMicroUSD == nil || *free.Rates.PerSecondMicroUSD != 0 {
		t.Fatalf("explicit free charge = %#v", free)
	}
	unmatched := rules[0].ResolveCharges(map[string]any{"quality": "production"})
	if unmatched.MatchedCharges != 0 || unmatched.Rates.PerSecondMicroUSD != nil {
		t.Fatalf("unmatched charges = %#v", unmatched)
	}
}

func TestParsePricingRulesRejectsUnsafeShapes(t *testing.T) {
	for _, raw := range []string{
		`{"when":{"resolution":"2K"}}`,
		`[{"when":{},"rates":{}}]`,
		`[{"when":{},"rates":{"per_request_micro_usd":1}},{"when":{"quality":"hd"},"rates":{"per_request_micro_usd":2}}]`,
		`[{"when":{"resolution":"2K"},"rates":{"per_second_micro_usd":-1}}]`,
		`[{"when":{},"rates":{"per_request_micro_usd":1,"per_reqest_micro_usd":2}}]`,
		`[{"conditions":[{"path":"image","operator":"contains"}],"rates":{"per_request_micro_usd":1}}]`,
		`[{"conditions":[{"path":"quality","operator":"in","value":"hd"}],"rates":{"per_request_micro_usd":1}}]`,
		`[{"conditions":[{"path":"","operator":"exists"}],"rates":{"per_request_micro_usd":1}}]`,
		`[{"condition_logic":"xor","conditions":[{"path":"image","operator":"exists"}],"rates":{"per_request_micro_usd":1}}]`,
		`[{"condition_logic":"any","rates":{"per_request_micro_usd":1}}]`,
		`[{"charges":[{"unit":"minute","rate_micro_usd":1}]}]`,
		`[{"charges":[{"unit":"parameter_items","rate_micro_usd":1}]}]`,
		`[{"charges":[{"unit":"parameter_items","rate_micro_usd":1,"parameter_path":"params.images","included_units":-1}]}]`,
		`[{"charges":[{"unit":"second","rate_micro_usd":1,"condition_logic":"any"}]}]`,
	} {
		if _, err := ParsePricingRules(raw); err == nil {
			t.Errorf("ParsePricingRules(%s) unexpectedly succeeded", raw)
		}
	}
}

func TestParseRoutePricingRulesAllowsSellingSubsetOnly(t *testing.T) {
	rules, err := ParseRoutePricingRules(`[{"name":"2K","conditions":[{"path":"resolution","operator":"equals","value":"2K"}],"charges":[{"unit":"second","rate_micro_usd":250000}]}]`)
	if err != nil || len(rules) != 1 {
		t.Fatalf("route rules = %#v, %v", rules, err)
	}
	for _, raw := range []string{
		`[{"upstream_model":"provider/model","rates":{"per_request_micro_usd":1}}]`,
		`[{"params":{"duration":5},"rates":{"per_request_micro_usd":1}}]`,
	} {
		if _, err := ParseRoutePricingRules(raw); err == nil {
			t.Fatalf("route-only validation accepted %s", raw)
		}
	}
}

func TestPricingRatesCombineUsageDimensions(t *testing.T) {
	rules, err := ParsePricingRules(`[{"when":{},"rates":{
		"per_request_micro_usd":100000,
		"per_output_micro_usd":200000,
		"per_second_micro_usd":300000,
		"input_tokens_micro_usd_per_m":1000000,
		"cached_input_tokens_micro_usd_per_m":500000,
		"output_tokens_micro_usd_per_m":2000000,
		"input_characters_micro_usd_per_k":100000,
		"provider_credits_micro_usd_per_k":200000
	}}]`)
	if err != nil {
		t.Fatal(err)
	}
	got := rules[0].Rates.AmountMicroUSD(PricingUsage{
		Requests: 1, Outputs: 2, Seconds: 3, InputTokens: 1_000_000, CachedTokens: 200_000,
		OutputTokens: 500_000, InputCharacters: 1_000, ProviderCredits: 2_000,
	})
	if want := int64(3_800_000); got != want {
		t.Fatalf("combined amount = %d, want %d", got, want)
	}
}

func TestParsePricingRulesKeepsLegacyVideoTierCompatible(t *testing.T) {
	rules, err := ParsePricingRules(`[{"when":{},"price_micro_usd":10000,"price_micro_usd_per_second":20000}]`)
	if err != nil || len(rules) != 1 || rules[0].Rates.PerOutputMicroUSD == nil || *rules[0].Rates.PerOutputMicroUSD != 10000 {
		t.Fatalf("legacy rules = %#v, %v", rules, err)
	}
}

func TestPricingRatesCachedInputFallsBackOnlyWhenOmitted(t *testing.T) {
	inputRate, freeCache := int64(1_000_000), int64(0)
	usage := PricingUsage{InputTokens: 1_000_000, CachedTokens: 250_000}
	if got := (PricingRates{InputTokensMicroUSDPerM: &inputRate}).AmountMicroUSD(usage); got != 1_000_000 {
		t.Fatalf("omitted cached rate cost = %d, want 1000000", got)
	}
	if got := (PricingRates{InputTokensMicroUSDPerM: &inputRate, CachedInputTokensMicroUSDPerM: &freeCache}).AmountMicroUSD(usage); got != 750_000 {
		t.Fatalf("explicitly free cached rate cost = %d, want 750000", got)
	}
	chargeRules, err := ParsePricingRules(`[{"charges":[
		{"unit":"input_tokens","rate_micro_usd":1000000},
		{"unit":"cached_input_tokens","rate_micro_usd":0}
	]}]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := chargeRules[0].ResolveCharges(nil).Rates.AmountMicroUSD(usage); got != 750_000 {
		t.Fatalf("explicitly free conditional-charge cache cost = %d, want 750000", got)
	}

	rules, err := ParsePricingRules(`[{"when":{},"price_micro_usd":0,"price_micro_usd_per_second":0}]`)
	if err != nil || len(rules) != 1 || rules[0].Rates.PerOutputMicroUSD == nil || rules[0].Rates.PerSecondMicroUSD == nil {
		t.Fatalf("zero-valued legacy rule = %#v, %v", rules, err)
	}
}
