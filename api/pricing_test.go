package api

import (
	"testing"

	"github.com/grouter/grouter/model"
)

func TestRoutePricingPrecedence(t *testing.T) {
	served := &model.ProviderModel{ModelType: model.ModelTypeChat, InputPriceMicroUSDPerM: 1_000_000, OutputPriceMicroUSDPerM: 4_000_000}

	flat := routePricing(&model.ModelRoute{ModelType: model.ModelTypeChat, InputPriceMicroUSDPerM: 2_000_000, MarkupBPS: 15000}, served)
	if len(flat) != 1 || len(flat[0].Charges) != 1 || flat[0].Charges[0].Unit != "input_tokens" || flat[0].Charges[0].RateMicroUSD != 2_000_000 {
		t.Fatalf("flat route prices should win without markup, got %+v", flat)
	}

	markup := routePricing(&model.ModelRoute{ModelType: model.ModelTypeChat, MarkupBPS: 15000}, served)
	if got := markup[0].Charges; len(got) != 2 || got[0].RateMicroUSD != 1_500_000 || got[1].RateMicroUSD != 6_000_000 {
		t.Fatalf("unpriced route should bill served cost x markup, got %+v", got)
	}

	rules := routePricing(&model.ModelRoute{ModelType: model.ModelTypeVideo, InputPriceMicroUSDPerM: 9, PricingRules: `[{"name":"hd","conditions":[{"path":"resolution","operator":"equals","value":"1080p"}],"charges":[{"unit":"second","rate_micro_usd":300000}]},{"charges":[{"unit":"second","rate_micro_usd":100000}]}]`}, served)
	if len(rules) != 2 || rules[0].Name != "hd" || len(rules[0].Conditions) != 1 || rules[1].Charges[0].RateMicroUSD != 100000 {
		t.Fatalf("selling rules should take precedence, got %+v", rules)
	}
}

func TestModelPricingBillingModesAndGroupMarkup(t *testing.T) {
	audio := modelPricing(&model.ProviderModel{ModelType: model.ModelTypeAudio, BillingMode: model.BillingModeInputCharacters, CreditPriceMicroUSDPerK: 30000, AudioPriceMicroUSD: 5})
	if got := audio[0].Charges; len(got) != 1 || got[0].Unit != "input_characters" || got[0].RateMicroUSD != 30000 {
		t.Fatalf("character-billed audio should price per character, got %+v", got)
	}
	scaled := scalePricing(audio, 20000)
	if scaled[0].Charges[0].RateMicroUSD != 60000 || audio[0].Charges[0].RateMicroUSD != 30000 {
		t.Fatalf("group markup should scale a copy, got %+v / %+v", scaled, audio)
	}
	free := modelPricing(&model.ProviderModel{ModelType: model.ModelTypeChat})
	if len(free) != 1 || len(free[0].Charges) != 0 {
		t.Fatalf("zero-priced model should have no charges, got %+v", free)
	}
}
