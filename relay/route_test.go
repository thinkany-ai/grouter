package relay

import (
	"testing"

	"github.com/grouter/grouter/model"
)

func TestRouteHasUsableMember(t *testing.T) {
	tests := []struct {
		name  string
		route model.ModelRoute
		want  bool
	}{
		{name: "empty route"},
		{
			name: "enabled chain",
			route: model.ModelRoute{Members: []model.ModelRouteMember{{
				Status: 1,
				ProviderModel: model.ProviderModel{
					Status:   1,
					Provider: model.Provider{Status: 1},
				},
			}}},
			want: true,
		},
		{
			name: "disabled member",
			route: model.ModelRoute{Members: []model.ModelRouteMember{{
				ProviderModel: model.ProviderModel{Status: 1, Provider: model.Provider{Status: 1}},
			}}},
		},
		{
			name: "disabled atomic model",
			route: model.ModelRoute{Members: []model.ModelRouteMember{{
				Status: 1, ProviderModel: model.ProviderModel{Provider: model.Provider{Status: 1}},
			}}},
		},
		{
			name: "disabled provider",
			route: model.ModelRoute{Members: []model.ModelRouteMember{{
				Status: 1, ProviderModel: model.ProviderModel{Status: 1},
			}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := routeHasUsableMember(&tt.route); got != tt.want {
				t.Fatalf("routeHasUsableMember() = %v, want %v", got, tt.want)
			}
		})
	}
}
