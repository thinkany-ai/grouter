package model

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"gorm.io/gorm"
)

const settingKeyServicesMigrated = "services_v2"

func legacyProviderService(providerType int) (serviceType, adapter string, ok bool) {
	switch providerType {
	case ProviderTypeTavily:
		return ServiceTypeWeb, ServiceAdapterTavily, true
	case ProviderTypeExa:
		return ServiceTypeWeb, ServiceAdapterExa, true
	case ProviderTypeSearXNG:
		return ServiceTypeWeb, ServiceAdapterSearXNG, true
	case ProviderTypeBrowserbase:
		return ServiceTypeBrowser, ServiceAdapterBrowserbase, true
	case ProviderTypeE2B:
		return ServiceTypeSandbox, ServiceAdapterE2B, true
	case ProviderTypeCFSandbox:
		return ServiceTypeSandbox, ServiceAdapterCloudflare, true
	case ProviderTypeBoxLite:
		return ServiceTypeSandbox, ServiceAdapterBoxLite, true
	default:
		return "", "", false
	}
}

func legacyModelServiceType(modelType string) (string, bool) {
	switch modelType {
	case ModelTypeSearch, ModelTypeFetch:
		return ServiceTypeWeb, true
	case ModelTypeSandbox:
		return ServiceTypeSandbox, true
	case ModelTypeBrowser:
		return ServiceTypeBrowser, true
	default:
		return "", false
	}
}

// migrateLegacyServices copies the provider/model representation used by the
// previous release into direct services and service routes. Old rows remain as
// a rollback safety net, but new admin APIs and runtime resolution use services.
func migrateLegacyServices() error {
	done, err := getSetting(settingKeyServicesMigrated)
	if err != nil || done == "done" {
		return err
	}

	providers, err := GetAllProviders()
	if err != nil {
		return err
	}
	providerByID := make(map[int]Provider, len(providers))
	for _, provider := range providers {
		providerByID[provider.ID] = provider
	}

	models, err := GetAllProviderModels()
	if err != nil {
		return err
	}
	serviceByModel := make(map[int]int)
	providersWithModels := make(map[int]bool)
	for _, atomic := range models {
		serviceType, isServiceModel := legacyModelServiceType(atomic.ModelType)
		if !isServiceModel {
			continue
		}
		provider, exists := providerByID[atomic.ProviderID]
		if !exists {
			continue
		}
		providerType, adapter, supported := legacyProviderService(provider.Type)
		if !supported || providerType != serviceType {
			continue
		}
		providersWithModels[provider.ID] = true
		status := atomic.Status
		if provider.Status == 0 {
			status = 0
		}
		service := &Service{
			UserID: atomic.UserID, Name: strings.TrimSpace(atomic.Name), ServiceType: serviceType,
			Adapter: adapter, BaseURL: provider.DefaultBaseURL(), Key: provider.Key, Status: status,
			Reference: atomic.UpstreamModel, DefaultParams: atomic.ExtraParams,
			LegacyProviderID: provider.ID, LegacyProviderModelID: atomic.ID,
		}
		if service.Name == "" {
			service.Name = strings.TrimSpace(provider.Name)
		}
		var existing Service
		err := DB.Where("legacy_provider_model_id = ?", atomic.ID).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = DB.Where("user_id = ? AND name = ? AND service_type = ? AND adapter = ?", service.UserID, service.Name, service.ServiceType, service.Adapter).First(&existing).Error
		}
		if err == nil {
			service.ID = existing.ID
			service.CreatedAt = existing.CreatedAt
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		} else {
			service.Name = uniqueServiceName(service.Name, service.UserID)
		}
		if err := SaveService(service); err != nil {
			return fmt.Errorf("migrate model %d to service: %w", atomic.ID, err)
		}
		if status == 0 {
			if err := DB.Exec("UPDATE services SET status = 0 WHERE id = ?", service.ID).Error; err != nil {
				return err
			}
		}
		serviceByModel[atomic.ID] = service.ID
		log.Printf("migrated %s model %q to service %q", atomic.ModelType, atomic.Name, service.Name)
	}

	// A service provider without an atomic model still becomes directly usable
	// under its provider name.
	for _, provider := range providers {
		serviceType, adapter, supported := legacyProviderService(provider.Type)
		if !supported || providersWithModels[provider.ID] {
			continue
		}
		name := strings.TrimSpace(provider.Name)
		if name == "" {
			name = adapter
		}
		service := &Service{
			UserID: provider.UserID, Name: name, ServiceType: serviceType, Adapter: adapter,
			BaseURL: provider.DefaultBaseURL(), Key: provider.Key, Status: provider.Status,
			LegacyProviderID: provider.ID,
		}
		var existing Service
		err := DB.Where("legacy_provider_id = ? AND legacy_provider_model_id = 0", provider.ID).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = DB.Where("user_id = ? AND name = ? AND service_type = ? AND adapter = ?", service.UserID, service.Name, service.ServiceType, service.Adapter).First(&existing).Error
		}
		if err == nil {
			service.ID = existing.ID
			service.CreatedAt = existing.CreatedAt
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		} else {
			service.Name = uniqueServiceName(service.Name, service.UserID)
		}
		if err := SaveService(service); err != nil {
			return fmt.Errorf("migrate provider %d to service: %w", provider.ID, err)
		}
		if provider.Status == 0 {
			if err := DB.Exec("UPDATE services SET status = 0 WHERE id = ?", service.ID).Error; err != nil {
				return err
			}
		}
	}

	routes, err := GetAllModelRoutes()
	if err != nil {
		return err
	}
	for _, oldRoute := range routes {
		serviceType, isServiceRoute := legacyModelServiceType(oldRoute.ModelType)
		if !isServiceRoute {
			continue
		}
		members := make([]ServiceRouteMember, 0, len(oldRoute.Members))
		for _, oldMember := range oldRoute.Members {
			serviceID := serviceByModel[oldMember.ProviderModelID]
			if serviceID == 0 {
				continue
			}
			members = append(members, ServiceRouteMember{
				ServiceID: serviceID, Priority: oldMember.Priority, Weight: oldMember.Weight, Status: oldMember.Status,
			})
		}
		if len(members) == 0 {
			continue
		}
		var route ServiceRoute
		err := DB.Where("legacy_model_route_id = ?", oldRoute.ID).First(&route).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = DB.Where("user_id = ? AND name = ?", oldRoute.UserID, oldRoute.PublicModel).First(&route).Error
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			route = ServiceRoute{UserID: oldRoute.UserID, Name: oldRoute.PublicModel}
		} else if err != nil {
			return err
		}
		route.ServiceType = serviceType
		route.Status = oldRoute.Status
		route.LegacyModelRouteID = oldRoute.ID
		if err := SaveServiceRoute(&route, members); err != nil {
			return fmt.Errorf("migrate route %d to service route: %w", oldRoute.ID, err)
		}
		if oldRoute.Status == 0 {
			if err := DB.Exec("UPDATE service_routes SET status = 0 WHERE id = ?", route.ID).Error; err != nil {
				return err
			}
		}
	}

	return saveSetting(settingKeyServicesMigrated, "done")
}

func uniqueServiceName(base string, userID int) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	for suffix := 1; ; suffix++ {
		name := base
		if suffix > 1 {
			name = fmt.Sprintf("%s-%d", base, suffix)
		}
		var count int64
		DB.Model(&Service{}).Where("user_id = ? AND name = ?", userID, name).Count(&count)
		if count == 0 {
			return name
		}
	}
}
