package relay

import (
	"testing"

	"github.com/grouter/grouter/model"
)

func TestChatSellingPricesFallback(t *testing.T) {
	atomic := &model.ProviderModel{InputPriceMicroUSDPerM: 140000, CachedInputPriceMicroUSDPerM: 14000, OutputPriceMicroUSDPerM: 280000}

	// Route with no selling price configured bills at the model's prices
	in, cached, out := chatSellingPrices(&model.ModelRoute{}, atomic)
	if in != 140000 || cached != 14000 || out != 280000 {
		t.Fatalf("expected model prices, got %d/%d/%d", in, cached, out)
	}

	// Any configured field makes the route's prices authoritative as a group
	in, cached, out = chatSellingPrices(&model.ModelRoute{InputPriceMicroUSDPerM: 150000}, atomic)
	if in != 150000 || cached != 0 || out != 0 {
		t.Fatalf("expected route prices, got %d/%d/%d", in, cached, out)
	}

	// No atomic model (defensive): route prices pass through
	in, cached, out = chatSellingPrices(&model.ModelRoute{}, nil)
	if in != 0 || cached != 0 || out != 0 {
		t.Fatalf("expected zero prices, got %d/%d/%d", in, cached, out)
	}
}

func TestImageSellingPricesFallback(t *testing.T) {
	atomic := &model.ProviderModel{ImagePriceMicroUSD: 50000, InputPriceMicroUSDPerM: 1000, OutputPriceMicroUSDPerM: 2000}

	image, in, out := imageSellingPrices(&model.ModelRoute{}, atomic)
	if image != 50000 || in != 1000 || out != 2000 {
		t.Fatalf("expected model prices, got %d/%d/%d", image, in, out)
	}

	image, in, out = imageSellingPrices(&model.ModelRoute{ImagePriceMicroUSD: 60000}, atomic)
	if image != 60000 || in != 0 || out != 0 {
		t.Fatalf("expected route prices, got %d/%d/%d", image, in, out)
	}
}
