package relay

import (
	"github.com/grouter/grouter/model"
)

// resolveServiceModelRoute adapts the new direct service route to the mature
// provider adapter loop. The synthetic Provider/ProviderModel values only live
// for one request; no provider or model database row is created.
func resolveServiceModelRoute(name, serviceType, operationType string) (*model.ModelRoute, error) {
	serviceRoute, err := model.ResolveServiceRoute(serviceType, name)
	if err != nil {
		// Backward-compatible fallback for installations that have not completed
		// the startup migration yet.
		return model.ResolveEnabledRoute(name)
	}
	route := &model.ModelRoute{
		PublicModel: name, ModelType: operationType, MarkupBPS: model.DefaultMarkupBPS,
		Status: 1, InheritPrices: true,
		Members: make([]model.ModelRouteMember, 0, len(serviceRoute.Members)),
	}
	for _, member := range serviceRoute.Members {
		service := member.Service
		provider := serviceProvider(&service)
		atomic := model.ProviderModel{
			ID: -service.ID, Name: service.Name, DisplayName: service.Name,
			UpstreamModel: service.Reference, ModelType: operationType,
			ExtraParams: service.DefaultParams, Status: service.Status,
			Provider: provider,
		}
		route.Members = append(route.Members, model.ModelRouteMember{
			ProviderModelID: atomic.ID, ProviderModel: atomic,
			Priority: member.Priority, Weight: member.Weight, Status: member.Status,
		})
	}
	return route, nil
}

func serviceProvider(service *model.Service) model.Provider {
	return model.Provider{
		ID: service.ID, Name: service.Name, DisplayName: service.Name,
		Type: serviceAdapterProviderType(service.Adapter), APIType: model.APITypeOther,
		Key: service.Key, BaseURL: service.BaseURL, Status: service.Status, Weight: 1,
	}
}

func serviceAdapterProviderType(adapter string) int {
	switch adapter {
	case model.ServiceAdapterTavily:
		return model.ProviderTypeTavily
	case model.ServiceAdapterExa:
		return model.ProviderTypeExa
	case model.ServiceAdapterSearXNG:
		return model.ProviderTypeSearXNG
	case model.ServiceAdapterE2B:
		return model.ProviderTypeE2B
	case model.ServiceAdapterCloudflare:
		return model.ProviderTypeCFSandbox
	case model.ServiceAdapterBoxLite:
		return model.ProviderTypeBoxLite
	case model.ServiceAdapterBrowserbase:
		return model.ProviderTypeBrowserbase
	default:
		return model.ProviderTypeCustom
	}
}

func atomicServiceID(atomic *model.ProviderModel) int {
	if atomic != nil && atomic.ID < 0 {
		return -atomic.ID
	}
	return 0
}
