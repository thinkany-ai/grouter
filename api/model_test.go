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

func TestModelCatalogRejectsServices(t *testing.T) {
	for _, kind := range []string{"search", "fetch", "sandbox", "browser", "mcp"} {
		if model.IsValidModelType(kind) || providerSupportsModelType(model.ProviderTypeOpenAI, kind) {
			t.Errorf("service type %q accepted as model", kind)
		}
	}
	for kind := 15; kind <= 21; kind++ {
		if providerSupportsModelType(kind, model.ModelTypeChat) {
			t.Errorf("service provider %d accepted", kind)
		}
	}
}

func TestValidatePricingRulesSupportsEveryModelType(t *testing.T) {
	raw := `[{"condition_logic":"any","conditions":[{"path":"quality","operator":"equals","value":"hd"},{"path":"params.variant","operator":"equals","value":"premium"}],"upstream_model":"provider/hd","params":{"quality":"hd"},"charges":[{"unit":"output","rate_micro_usd":260000,"conditions":[{"path":"size","operator":"equals","value":"large"}]},{"unit":"output","rate_micro_usd":160000,"conditions":[{"path":"size","operator":"not_equals","value":"large"}]}]},{"upstream_model":"provider/default","rates":{"per_output_micro_usd":160000}}]`
	for _, modelType := range []string{model.ModelTypeChat, model.ModelTypeImage, model.ModelTypeVideo, model.ModelTypeAudio, model.ModelTypeMusic} {
		if rules, err := validatePricingRules(modelType, raw); err != nil || len(rules) != 2 {
			t.Fatalf("%s pricing rules = %v, %v", modelType, rules, err)
		}
	}
	if _, err := validatePricingRules(model.ModelTypeVideo, `[{"when":{},"rates":{}}]`); err == nil {
		t.Fatal("a rule without charges unexpectedly passed validation")
	}
}
