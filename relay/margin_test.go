package relay

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestChatLosesComparesTokenRates(t *testing.T) {
	req := &ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}
	tests := []struct {
		name          string
		atomic        model.ProviderModel
		cachedSelling int64
		want          bool
	}{
		{name: "cheaper on both", atomic: model.ProviderModel{InputPriceMicroUSDPerM: 2_000_000, OutputPriceMicroUSDPerM: 10_000_000}},
		{name: "equal is not a loss", atomic: model.ProviderModel{InputPriceMicroUSDPerM: 3_000_000, OutputPriceMicroUSDPerM: 15_000_000}},
		{name: "output above selling", atomic: model.ProviderModel{InputPriceMicroUSDPerM: 1_000_000, OutputPriceMicroUSDPerM: 16_000_000}, want: true},
		{name: "unpriced subscription channel", atomic: model.ProviderModel{}},
		// Cost bills cache hits at the full input rate; selling discounts them
		{name: "cache discount only on selling", atomic: model.ProviderModel{InputPriceMicroUSDPerM: 3_000_000, OutputPriceMicroUSDPerM: 15_000_000},
			cachedSelling: 300_000, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			route := &model.ModelRoute{InputPriceMicroUSDPerM: 3_000_000, OutputPriceMicroUSDPerM: 15_000_000, CachedInputPriceMicroUSDPerM: tt.cachedSelling}
			if got := chatLoses(req, &tt.atomic, route, nil, nil); got != tt.want {
				t.Fatalf("chatLoses() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestChatLosesWithCostMarkup(t *testing.T) {
	atomic := &model.ProviderModel{InputPriceMicroUSDPerM: 9_000_000, OutputPriceMicroUSDPerM: 9_000_000}
	req := &ChatRequest{}
	if chatLoses(req, atomic, &model.ModelRoute{MarkupBPS: 12000}, nil, nil) {
		t.Fatal("a cost-plus route never sells below cost")
	}
	if !chatLoses(req, atomic, &model.ModelRoute{MarkupBPS: 9000}, nil, nil) {
		t.Fatal("a sub-1x markup sells below cost")
	}
}

func TestVideoLosesUsesRequestedDuration(t *testing.T) {
	// Cost $0.30 per clip; selling $0.05 per second
	atomic := &model.ProviderModel{VideoPriceMicroUSD: 300_000}
	route := &model.ModelRoute{VideoPriceMicroUSDPerSecond: 50_000}
	if videoLoses(&VideoRequest{Seconds: 10}, atomic, route, nil, nil) {
		t.Fatal("10s sells for $0.50 against a $0.30 cost")
	}
	if !videoLoses(&VideoRequest{Seconds: 5}, atomic, route, nil, nil) {
		t.Fatal("5s sells for $0.25 against a $0.30 cost")
	}
}

func TestSellsAtLossIncludesParameterItems(t *testing.T) {
	perOutput := int64(100)
	cost := priceQuote{rates: model.PricingRates{PerOutputMicroUSD: &perOutput}, fixed: 500}
	selling := priceQuote{rates: model.PricingRates{PerOutputMicroUSD: ratePtr(400)}}
	if !sellsAtLoss(cost, selling, model.PricingUsage{Requests: 1, Outputs: 1}, nil) {
		t.Fatal("parameter item charges push the cost above the selling price")
	}
}

func imageUpstream(t *testing.T, hits *[]string, name string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits = append(*hits, name)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"created":1700000000,"data":[{"b64_json":"aaa"}]}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func lossTestRoute(t *testing.T, hits *[]string, block bool) *model.ModelRoute {
	lossy := imageUpstream(t, hits, "lossy")
	profitable := imageUpstream(t, hits, "profitable")
	return &model.ModelRoute{
		PublicModel: "img", ModelType: model.ModelTypeImage, ImagePriceMicroUSD: 40_000, BlockLossRouting: block,
		Members: []model.ModelRouteMember{
			// The lossy member has the higher priority and must still go last
			{Priority: 10, Weight: 1, ProviderModel: model.ProviderModel{ID: 1, UpstreamModel: "m", ImagePriceMicroUSD: 50_000,
				Provider: model.Provider{ID: 101, Name: "lossy", Type: model.ProviderTypeOpenAI, Key: "k", BaseURL: lossy.URL}}},
			{Priority: 0, Weight: 1, ProviderModel: model.ProviderModel{ID: 2, UpstreamModel: "m", ImagePriceMicroUSD: 30_000,
				Provider: model.Provider{ID: 102, Name: "profitable", Type: model.ProviderTypeOpenAI, Key: "k", BaseURL: profitable.URL}}},
		},
	}
}

func TestImageRoutingDefersLossMembers(t *testing.T) {
	var hits []string
	route := lossTestRoute(t, &hits, false)
	result, p, _, err := generateThroughRoute(&ImageRequest{Model: "img", Prompt: "a cat"}, route)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "profitable" || result.LossRouted || strings.Join(hits, ",") != "profitable" {
		t.Fatalf("served by %s (loss=%v), hits %v", p.Name, result.LossRouted, hits)
	}

	// Once the profitable member is gone the loss member is the last resort
	route.Members = route.Members[:1]
	hits = nil
	result, p, _, err = generateThroughRoute(&ImageRequest{Model: "img", Prompt: "a cat"}, route)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "lossy" || !result.LossRouted {
		t.Fatalf("served by %s (loss=%v), want lossy fallback", p.Name, result.LossRouted)
	}
}

func TestImageRoutingBlocksLossMembers(t *testing.T) {
	var hits []string
	route := lossTestRoute(t, &hits, true)
	route.Members = route.Members[:1]
	req := &ImageRequest{Model: "img", Prompt: "a cat"}
	if err := preflightImageRequest(req, route); err == nil || !strings.Contains(err.Error(), "loss") {
		t.Fatalf("preflight should reject a route with only blocked loss members, got %v", err)
	}
	_, _, _, err := generateThroughRoute(req, route)
	if err == nil || len(hits) != 0 {
		t.Fatalf("blocked loss member must not be called: err=%v hits=%v", err, hits)
	}
	if routeErr, ok := err.(*RouteError); !ok || routeErr.Attempts[0].Type != "loss_blocked" {
		t.Fatalf("unexpected error: %#v", err)
	}
}
