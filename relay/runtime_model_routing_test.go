package relay

import (
	"encoding/json"
	"testing"

	"github.com/grouter/grouter/model"
)

func runtimeRuleJSON(upstream string, perRequest, perSecond int64) string {
	return modelRulesJSON([]model.PricingRule{{
		UpstreamModel: upstream,
		Rates: model.PricingRates{
			PerRequestMicroUSD: &perRequest,
			PerSecondMicroUSD:  &perSecond,
		},
	}})
}

func modelRulesJSON(rules []model.PricingRule) string {
	raw, err := json.Marshal(rules)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func TestPrepareSandboxCreateUsesModelAndRoutePricing(t *testing.T) {
	atomic := &model.ProviderModel{
		Name: "e2b-python", ModelType: model.ModelTypeSandbox,
		UpstreamModel: "legacy-template", ExtraParams: `{"region":"us"}`,
		PricingRules: runtimeRuleJSON("python-template", 120, 3),
	}
	priceRequest, priceSecond := int64(250), int64(7)
	route := &model.ModelRoute{
		PublicModel: "sandbox-default", ModelType: model.ModelTypeSandbox,
		PricingRules: modelRulesJSON([]model.PricingRule{{Rates: model.PricingRates{
			PerRequestMicroUSD: &priceRequest, PerSecondMicroUSD: &priceSecond,
		}}}),
	}
	req := &SandboxCreateRequest{Model: "sandbox-default", Params: map[string]any{"region": "eu"}}

	spec, cost, selling, variant, err := prepareSandboxCreate(req, atomic, route, 900)
	if err != nil {
		t.Fatal(err)
	}
	if spec.RuntimeRef != "python-template" || variant.UpstreamModel != "python-template" {
		t.Fatalf("runtime ref = %q", spec.RuntimeRef)
	}
	if spec.Params["region"] != "eu" {
		t.Fatalf("caller params should win, got %#v", spec.Params)
	}
	costRequest, costSecond := runtimePriceSnapshot(cost)
	saleRequest, saleSecond := runtimePriceSnapshot(selling)
	if costRequest != 120 || costSecond != 3 || saleRequest != 250 || saleSecond != 7 {
		t.Fatalf("snapshots cost=%d/%d sale=%d/%d", costRequest, costSecond, saleRequest, saleSecond)
	}
}

func TestPrepareBrowserCreateUsesUpstreamAsProjectID(t *testing.T) {
	atomic := &model.ProviderModel{
		Name: "browserbase-prod", ModelType: model.ModelTypeBrowser,
		UpstreamModel: "project_123", PricingRules: runtimeRuleJSON("project_123", 1, 2),
	}
	route := &model.ModelRoute{PublicModel: "browser-default", ModelType: model.ModelTypeBrowser, InheritPrices: true}
	timeout := 600
	req := &BrowserCreateRequest{TimeoutSeconds: &timeout, Viewport: BrowserViewport{Width: 1440, Height: 900}}

	prepared, _, _, _, err := prepareBrowserCreate(req, atomic, route)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Params["project_id"] != "project_123" {
		t.Fatalf("project_id = %#v", prepared.Params["project_id"])
	}
}
