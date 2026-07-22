package relay

import (
	"reflect"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestApplyOpenRouterRouting(t *testing.T) {
	allowFallbacks := false
	provider := &model.Provider{
		Type:                     model.ProviderTypeOpenRouter,
		OpenRouterOrder:          []string{"amazon-bedrock", "google-vertex"},
		OpenRouterOnly:           []string{"amazon-bedrock"},
		OpenRouterIgnore:         []string{"anthropic"},
		OpenRouterAllowFallbacks: &allowFallbacks,
	}
	req := &ChatRequest{}

	applyOpenRouterRouting(provider, req)

	if req.Provider == nil {
		t.Fatal("expected OpenRouter provider routing")
	}
	if !reflect.DeepEqual(req.Provider.Order, []string{"amazon-bedrock", "google-vertex"}) {
		t.Fatalf("unexpected order: %#v", req.Provider.Order)
	}
	if req.Provider.AllowFallbacks == nil || *req.Provider.AllowFallbacks {
		t.Fatal("expected allow_fallbacks=false to be preserved")
	}
}

func TestApplyOpenRouterRoutingIgnoresOtherProviderTypes(t *testing.T) {
	req := &ChatRequest{}
	applyOpenRouterRouting(&model.Provider{Type: model.ProviderTypeCustom}, req)
	if req.Provider != nil {
		t.Fatal("did not expect OpenRouter routing for a custom provider")
	}
}
