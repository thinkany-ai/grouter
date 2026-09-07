package api

import (
	"testing"

	"github.com/grouter/grouter/model"
)

func TestProviderModelRequestBillingModeValidation(t *testing.T) {
	tests := []struct {
		name      string
		modelType string
		mode      string
		wantMode  string
		wantOK    bool
	}{
		{"default", model.ModelTypeAudio, "", model.BillingModeMedia, true},
		{"audio characters", model.ModelTypeAudio, model.BillingModeInputCharacters, model.BillingModeInputCharacters, true},
		{"music credits", model.ModelTypeMusic, model.BillingModeProviderCredits, model.BillingModeProviderCredits, true},
		{"search credits", model.ModelTypeSearch, model.BillingModeProviderCredits, model.BillingModeProviderCredits, true},
		{"fetch credits", model.ModelTypeFetch, model.BillingModeProviderCredits, model.BillingModeProviderCredits, true},
		{"search characters", model.ModelTypeSearch, model.BillingModeInputCharacters, model.BillingModeInputCharacters, true},
		{"chat characters", model.ModelTypeChat, model.BillingModeInputCharacters, model.BillingModeInputCharacters, false},
		{"image credits", model.ModelTypeImage, model.BillingModeProviderCredits, model.BillingModeProviderCredits, false},
		{"unknown", model.ModelTypeAudio, "tokens", "tokens", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := ProviderModelRequest{BillingMode: tc.mode}
			gotMode, gotOK := req.normalizedBillingMode(tc.modelType)
			if gotMode != tc.wantMode || gotOK != tc.wantOK {
				t.Fatalf("normalizedBillingMode() = (%q, %v), want (%q, %v)", gotMode, gotOK, tc.wantMode, tc.wantOK)
			}
		})
	}
}

func TestRuntimeModelProviderCompatibility(t *testing.T) {
	for _, providerType := range []int{model.ProviderTypeE2B, model.ProviderTypeCFSandbox, model.ProviderTypeBoxLite} {
		if !providerSupportsModelType(providerType, model.ModelTypeSandbox) {
			t.Fatalf("provider %d should support sandbox models", providerType)
		}
	}
	if providerSupportsModelType(model.ProviderTypeBrowserbase, model.ModelTypeSandbox) {
		t.Fatal("Browserbase must not be accepted for sandbox models")
	}
	if !providerSupportsModelType(model.ProviderTypeBrowserbase, model.ModelTypeBrowser) {
		t.Fatal("Browserbase should support browser models")
	}
	if upstreamModelRequired(model.ModelTypeSandbox) || upstreamModelRequired(model.ModelTypeBrowser) || upstreamModelRequired(model.ModelTypeSearch) {
		t.Fatal("provider-backed services should allow an empty upstream model")
	}
}

func TestValidatePricingRulesSupportsEveryModelType(t *testing.T) {
	raw := `[{"condition_logic":"any","conditions":[{"path":"quality","operator":"equals","value":"hd"},{"path":"params.variant","operator":"equals","value":"premium"}],"upstream_model":"provider/hd","params":{"quality":"hd"},"charges":[{"unit":"output","rate_micro_usd":260000,"conditions":[{"path":"size","operator":"equals","value":"large"}]},{"unit":"output","rate_micro_usd":160000,"conditions":[{"path":"size","operator":"not_equals","value":"large"}]}]},{"upstream_model":"provider/default","rates":{"per_output_micro_usd":160000}}]`
	for _, modelType := range []string{model.ModelTypeChat, model.ModelTypeImage, model.ModelTypeVideo, model.ModelTypeAudio, model.ModelTypeMusic, model.ModelTypeSearch, model.ModelTypeFetch, model.ModelTypeSandbox, model.ModelTypeBrowser} {
		if rules, err := validatePricingRules(modelType, raw); err != nil || len(rules) != 2 {
			t.Fatalf("%s pricing rules = %v, %v", modelType, rules, err)
		}
	}
	if _, err := validatePricingRules(model.ModelTypeVideo, `[{"when":{},"rates":{}}]`); err == nil {
		t.Fatal("a rule without charges unexpectedly passed validation")
	}
}
