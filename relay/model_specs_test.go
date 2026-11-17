package relay

import (
	"slices"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestRouteSpecsUseCommonLimits(t *testing.T) {
	member := func(status int, ctx, out int64, modalities string) model.ModelRouteMember {
		return model.ModelRouteMember{Status: status, ProviderModel: model.ProviderModel{
			Status: 1, Provider: model.Provider{Status: 1},
			ContextLength: ctx, MaxOutputTokens: out, InputModalities: modalities,
		}}
	}
	r := &model.ModelRoute{Members: []model.ModelRouteMember{
		member(1, 1_000_000, 384_000, "text,image"),
		member(1, 128_000, 0, "text"),
		member(1, 0, 32_000, ""),
		member(0, 8_000, 1_000, "text"), // disabled members are ignored
	}}
	specs := routeSpecs(r)
	if specs.ContextLength != 128_000 || specs.MaxOutputTokens != 32_000 {
		t.Fatalf("limits = %d/%d, want 128000/32000", specs.ContextLength, specs.MaxOutputTokens)
	}
	if !slices.Equal(specs.InputModalities, []string{"text"}) {
		t.Fatalf("modalities = %v, want [text]", specs.InputModalities)
	}
}
