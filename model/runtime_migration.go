package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"gorm.io/gorm"
)

const settingKeyRuntimeModelsMigrated = "runtime_models_v1"

// These shapes are retained only to migrate installations that briefly used
// separate runtime_profiles/runtime_routes tables. Runtime configuration now
// lives exclusively in ProviderModel and ModelRoute.
type legacyRuntimeProfile struct {
	ID                     int
	UserID                 int
	Name                   string
	DisplayName            string
	RuntimeType            string
	ProviderID             int
	RuntimeRef             string
	DefaultParams          string
	CostMicroUSDPerRequest int64
	CostMicroUSDPerSecond  int64
	Status                 int
}

func (legacyRuntimeProfile) TableName() string { return "runtime_profiles" }

type legacyRuntimeRoute struct {
	ID                      int
	UserID                  int
	Name                    string
	DisplayName             string
	RuntimeType             string
	PriceMicroUSDPerRequest int64
	PriceMicroUSDPerSecond  int64
	MarkupBPS               int
	UseMarkup               bool
	Status                  int
}

func (legacyRuntimeRoute) TableName() string { return "runtime_routes" }

type legacyRuntimeRouteMember struct {
	ID               int
	RuntimeRouteID   int
	RuntimeProfileID int
	Priority         int
	Weight           int
	Status           int
}

func (legacyRuntimeRouteMember) TableName() string { return "runtime_route_members" }

func runtimePricingRules(upstream string, perRequest, perSecond int64) string {
	rates := PricingRates{PerRequestMicroUSD: &perRequest, PerSecondMicroUSD: &perSecond}
	raw, _ := json.Marshal([]PricingRule{{UpstreamModel: upstream, Rates: rates}})
	return string(raw)
}

func routeRuntimePricingRules(perRequest, perSecond int64) string {
	rates := PricingRates{PerRequestMicroUSD: &perRequest, PerSecondMicroUSD: &perSecond}
	raw, _ := json.Marshal([]PricingRule{{Rates: rates}})
	return string(raw)
}

// migrateRuntimeConfigsToModels is idempotent. The old tables are deliberately
// left in place as a rollback safety net, but no request or admin API reads
// them after this migration.
func migrateRuntimeConfigsToModels() error {
	done, err := getSetting(settingKeyRuntimeModelsMigrated)
	if err != nil {
		return err
	}
	if done == "done" {
		return nil
	}
	if !DB.Migrator().HasTable("runtime_profiles") {
		return saveSetting(settingKeyRuntimeModelsMigrated, "done")
	}

	var profiles []legacyRuntimeProfile
	if err := DB.Order("id ASC").Find(&profiles).Error; err != nil {
		return err
	}
	modelByProfile := make(map[int]*ProviderModel, len(profiles))
	for _, profile := range profiles {
		modelType := strings.TrimSpace(profile.RuntimeType)
		if modelType != ModelTypeSandbox && modelType != ModelTypeBrowser {
			continue
		}
		pricingRules := runtimePricingRules(profile.RuntimeRef, profile.CostMicroUSDPerRequest, profile.CostMicroUSDPerSecond)
		baseName := strings.TrimSpace(profile.Name)
		var atomic ProviderModel
		var candidates []ProviderModel
		err := DB.Where("user_id = ? AND provider_id = ? AND model_type = ?", profile.UserID, profile.ProviderID, modelType).
			Order("id ASC").Find(&candidates).Error
		if err == nil {
			err = gorm.ErrRecordNotFound
			for index := range candidates {
				candidate := &candidates[index]
				nameMatches := candidate.Name == baseName || strings.HasPrefix(candidate.Name, baseName+"-")
				configMatches := candidate.UpstreamModel == profile.RuntimeRef && candidate.ExtraParams == profile.DefaultParams && candidate.PricingRules == pricingRules
				if nameMatches && configMatches {
					atomic = *candidate
					err = nil
					break
				}
			}
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			name := uniqueModelName(baseName, 0)
			if name == "" {
				name = uniqueModelName(fmt.Sprintf("%s-%d", modelType, profile.ID), 0)
			}
			desiredStatus := profile.Status
			atomic = ProviderModel{
				UserID: profile.UserID, ProviderID: profile.ProviderID, Name: name,
				DisplayName: profile.DisplayName, UpstreamModel: profile.RuntimeRef,
				ModelType: modelType, PricingRules: pricingRules,
				ExtraParams: profile.DefaultParams, Status: profile.Status,
			}
			if atomic.Status != 0 {
				atomic.Status = 1
			}
			if err := DB.Create(&atomic).Error; err != nil {
				return err
			}
			if desiredStatus == 0 {
				if err := DB.Model(&ProviderModel{}).Where("id = ?", atomic.ID).Update("status", 0).Error; err != nil {
					return err
				}
				atomic.Status = 0
			}
			log.Printf("migrated runtime profile %q to %s model %q", profile.Name, modelType, atomic.Name)
		} else if err != nil {
			return err
		} else {
			atomic.DisplayName = profile.DisplayName
			atomic.UpstreamModel = profile.RuntimeRef
			atomic.ModelType = modelType
			atomic.PricingRules = pricingRules
			atomic.ExtraParams = profile.DefaultParams
			atomic.Status = profile.Status
			if atomic.Status != 0 {
				atomic.Status = 1
			}
			if err := DB.Save(&atomic).Error; err != nil {
				return err
			}
		}
		modelByProfile[profile.ID] = &atomic
	}

	if DB.Migrator().HasTable("runtime_routes") && DB.Migrator().HasTable("runtime_route_members") {
		var routes []legacyRuntimeRoute
		if err := DB.Order("id ASC").Find(&routes).Error; err != nil {
			return err
		}
		for _, legacy := range routes {
			if legacy.RuntimeType != ModelTypeSandbox && legacy.RuntimeType != ModelTypeBrowser {
				continue
			}
			var oldMembers []legacyRuntimeRouteMember
			if err := DB.Where("runtime_route_id = ?", legacy.ID).Order("id ASC").Find(&oldMembers).Error; err != nil {
				return err
			}
			members := make([]ModelRouteMember, 0, len(oldMembers))
			disabledModelIDs := make([]int, 0)
			for _, old := range oldMembers {
				atomic := modelByProfile[old.RuntimeProfileID]
				if atomic == nil {
					continue
				}
				members = append(members, ModelRouteMember{ProviderModelID: atomic.ID, Priority: old.Priority, Weight: old.Weight, Status: old.Status})
				if old.Status == 0 {
					disabledModelIDs = append(disabledModelIDs, atomic.ID)
				}
			}
			if len(members) == 0 {
				continue
			}

			name := strings.TrimSpace(legacy.Name)
			var route ModelRoute
			err := DB.Where("public_model = ? AND user_id = ?", name, legacy.UserID).First(&route).Error
			if err == nil && normalizedRouteType(route.ModelType) != legacy.RuntimeType {
				name, route, err = runtimeRouteCollisionTarget(name, legacy.RuntimeType, legacy.UserID)
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			desiredStatus := legacy.Status
			if errors.Is(err, gorm.ErrRecordNotFound) {
				route = ModelRoute{UserID: legacy.UserID, PublicModel: name}
			}
			route.DisplayName = legacy.DisplayName
			route.ModelType = legacy.RuntimeType
			route.MarkupBPS = legacy.MarkupBPS
			route.Status = legacy.Status
			route.PricingRules = ""
			route.InputPriceMicroUSDPerM = 0
			route.OutputPriceMicroUSDPerM = 0
			route.CachedInputPriceMicroUSDPerM = 0
			route.ImagePriceMicroUSD = 0
			route.VideoPriceMicroUSD = 0
			route.VideoPriceMicroUSDPerSecond = 0
			route.AudioPriceMicroUSD = 0
			route.AudioPriceMicroUSDPerSecond = 0
			route.MusicPriceMicroUSD = 0
			route.MusicPriceMicroUSDPerSecond = 0
			if route.MarkupBPS <= 0 {
				route.MarkupBPS = DefaultMarkupBPS
			}
			if route.Status != 0 {
				route.Status = 1
			}
			if !legacy.UseMarkup {
				route.PricingRules = routeRuntimePricingRules(legacy.PriceMicroUSDPerRequest, legacy.PriceMicroUSDPerSecond)
			}
			if err := SaveModelRoute(&route, members); err != nil {
				return err
			}
			if len(disabledModelIDs) > 0 {
				if err := DB.Model(&ModelRouteMember{}).
					Where("model_route_id = ? AND provider_model_id IN ?", route.ID, disabledModelIDs).
					Update("status", 0).Error; err != nil {
					return err
				}
			}
			if desiredStatus == 0 {
				if err := DB.Model(&ModelRoute{}).Where("id = ?", route.ID).Update("status", 0).Error; err != nil {
					return err
				}
			}
			log.Printf("migrated runtime route %q to %s route %q", legacy.Name, legacy.RuntimeType, route.PublicModel)
		}
	}

	for profileID, atomic := range modelByProfile {
		if DB.Migrator().HasTable("sandbox_sessions") && DB.Migrator().HasColumn("sandbox_sessions", "runtime_profile_id") {
			if err := DB.Exec(`UPDATE sandbox_sessions SET provider_model_id = ?, provider_model_name = ? WHERE runtime_profile_id = ? AND (provider_model_id IS NULL OR provider_model_id = 0)`, atomic.ID, atomic.Name, profileID).Error; err != nil {
				return err
			}
			if DB.Migrator().HasColumn("sandbox_sessions", "runtime_ref") {
				if err := DB.Exec(`UPDATE sandbox_sessions SET upstream_model = COALESCE(NULLIF(upstream_model, ''), runtime_ref) WHERE runtime_profile_id = ?`, profileID).Error; err != nil {
					return err
				}
			}
		}
		if DB.Migrator().HasTable("browser_sessions") && DB.Migrator().HasColumn("browser_sessions", "runtime_profile_id") {
			if err := DB.Exec(`UPDATE browser_sessions SET provider_model_id = ?, upstream_model = COALESCE(NULLIF(upstream_model, ''), ?) WHERE runtime_profile_id = ? AND (provider_model_id IS NULL OR provider_model_id = 0)`, atomic.ID, atomic.UpstreamModel, profileID).Error; err != nil {
				return err
			}
		}
	}
	return saveSetting(settingKeyRuntimeModelsMigrated, "done")
}

func normalizedRouteType(modelType string) string {
	if strings.TrimSpace(modelType) == "" {
		return ModelTypeChat
	}
	return strings.TrimSpace(modelType)
}

// runtimeRouteCollisionTarget finds a stable fallback name when an older
// runtime route shared its name with a model route of another type. Reusing a
// same-typed candidate also makes a partially completed migration resumable.
func runtimeRouteCollisionTarget(base, modelType string, userID int) (string, ModelRoute, error) {
	stem := fmt.Sprintf("%s-%s", base, modelType)
	for suffix := 1; ; suffix++ {
		name := stem
		if suffix > 1 {
			name = fmt.Sprintf("%s-%d", stem, suffix)
		}
		var route ModelRoute
		err := DB.Where("public_model = ? AND user_id = ?", name, userID).First(&route).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && normalizedRouteType(route.ModelType) == modelType) {
			return name, route, err
		}
		if err != nil {
			return "", ModelRoute{}, err
		}
	}
}
