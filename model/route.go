package model

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ModelRoute is a public model: the name callers use, its selling prices,
// and the set of atomic provider models it load-balances across.
// Prices are micro-USD (per 1M tokens for text, per image for images).
type ModelRoute struct {
	ID                      int    `json:"id" gorm:"primaryKey;autoIncrement"`
	PublicModel             string `json:"public_model" gorm:"size:255;not null;uniqueIndex"`
	DisplayName             string `json:"display_name" gorm:"size:255"` // optional human-friendly label
	ModelType               string `json:"model_type" gorm:"size:32;not null;default:chat;index"`
	InputPriceMicroUSDPerM  int64  `json:"input_price_micro_usd_per_m" gorm:"not null;default:0"`
	OutputPriceMicroUSDPerM int64  `json:"output_price_micro_usd_per_m" gorm:"not null;default:0"`
	// Cache-hit input selling price; 0 = charge full input price for cached tokens
	CachedInputPriceMicroUSDPerM int64              `json:"cached_input_price_micro_usd_per_m" gorm:"not null;default:0"`
	ImagePriceMicroUSD           int64              `json:"image_price_micro_usd" gorm:"not null;default:0"`
	Status                       int                `json:"status" gorm:"not null;default:1;index"`
	Members                      []ModelRouteMember `json:"members" gorm:"constraint:OnDelete:CASCADE;"`
	CreatedAt                    time.Time          `json:"created_at"`
	UpdatedAt                    time.Time          `json:"updated_at"`
}

func (ModelRoute) TableName() string { return "model_routes" }

func (r *ModelRoute) BeforeCreate(tx *gorm.DB) error {
	if r.ModelType == "" {
		r.ModelType = ModelTypeChat
	}
	if r.Status == 0 {
		r.Status = 1
	}
	return nil
}

// ModelRouteMember attaches one atomic provider model to a route with its
// routing knobs. Priority groups are tried high-to-low; weight balances
// within a group.
type ModelRouteMember struct {
	ID              int           `json:"id" gorm:"primaryKey;autoIncrement"`
	ModelRouteID    int           `json:"model_route_id" gorm:"not null;index;uniqueIndex:idx_route_member"`
	ProviderModelID int           `json:"provider_model_id" gorm:"not null;uniqueIndex:idx_route_member"`
	ProviderModel   ProviderModel `json:"provider_model" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	Priority        int           `json:"priority" gorm:"not null;default:0"`
	Weight          int           `json:"weight" gorm:"not null;default:1"`
	Status          int           `json:"status" gorm:"not null;default:1"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

func (ModelRouteMember) TableName() string { return "model_route_members" }

func (m *ModelRouteMember) BeforeCreate(tx *gorm.DB) error {
	if m.Weight == 0 {
		m.Weight = 1
	}
	if m.Status == 0 {
		m.Status = 1
	}
	return nil
}

func GetAllModelRoutes() ([]ModelRoute, error) {
	var routes []ModelRoute
	err := DB.Preload("Members", func(db *gorm.DB) *gorm.DB {
		return db.Order("priority DESC, weight DESC, id ASC")
	}).Preload("Members.ProviderModel").Preload("Members.ProviderModel.Provider").
		Order("public_model ASC").Find(&routes).Error
	return routes, err
}

func GetModelRouteByID(id int) (*ModelRoute, error) {
	var r ModelRoute
	err := DB.Preload("Members", func(db *gorm.DB) *gorm.DB {
		return db.Order("priority DESC, weight DESC, id ASC")
	}).Preload("Members.ProviderModel").Preload("Members.ProviderModel.Provider").
		First(&r, id).Error
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// GetEnabledRoute returns the enabled route for a public model with only its
// usable members (member, atomic model and provider all enabled).
func GetEnabledRoute(publicModel string) (*ModelRoute, error) {
	var r ModelRoute
	err := DB.Where("public_model = ? AND status = 1", publicModel).
		Preload("Members", "status = 1").
		Preload("Members.ProviderModel", "status = 1").
		Preload("Members.ProviderModel.Provider", "status = 1").
		First(&r).Error
	if err != nil {
		return nil, err
	}
	// Preload conditions leave disabled associations as zero structs; drop them
	usable := r.Members[:0]
	for _, m := range r.Members {
		if m.ProviderModel.ID != 0 && m.ProviderModel.Provider.ID != 0 {
			usable = append(usable, m)
		}
	}
	r.Members = usable
	return &r, nil
}

// SaveModelRoute persists the route and replaces its member list atomically
func SaveModelRoute(r *ModelRoute, members []ModelRouteMember) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(r).Error; err != nil {
			return err
		}
		if err := tx.Where("model_route_id = ?", r.ID).Delete(&ModelRouteMember{}).Error; err != nil {
			return err
		}
		for i := range members {
			members[i].ID = 0
			members[i].ModelRouteID = r.ID
			if err := tx.Create(&members[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func DeleteModelRoute(id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("model_route_id = ?", id).Delete(&ModelRouteMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(&ModelRoute{}, id).Error
	})
}

// provisionDefaultRoute exposes a newly-created atomic model through the
// public Route namespace. A pre-existing route always wins and is left
// untouched: administrators remain in full control of its members and price.
// The decision is recorded on the model so deleting a route is durable.
func provisionDefaultRoute(tx *gorm.DB, m *ProviderModel) error {
	if m.RouteProvisioned || m.Status != 1 || m.Name == "" {
		return nil
	}

	route := ModelRoute{
		PublicModel:                  m.Name,
		DisplayName:                  m.DisplayName,
		ModelType:                    m.ModelType,
		InputPriceMicroUSDPerM:       m.InputPriceMicroUSDPerM,
		OutputPriceMicroUSDPerM:      m.OutputPriceMicroUSDPerM,
		CachedInputPriceMicroUSDPerM: m.CachedInputPriceMicroUSDPerM,
		ImagePriceMicroUSD:           m.ImagePriceMicroUSD,
		Status:                       1,
	}
	result := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "public_model"}},
		DoNothing: true,
	}).Create(&route)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		member := ModelRouteMember{
			ModelRouteID: route.ID, ProviderModelID: m.ID,
			Priority: 0, Weight: 1, Status: 1,
		}
		if err := tx.Create(&member).Error; err != nil {
			return err
		}
	}

	m.RouteProvisioned = true
	return tx.Model(&ProviderModel{}).Where("id = ?", m.ID).
		Update("route_provisioned", true).Error
}

// provisionExistingDefaultRoutes performs the one-time upgrade for atomic
// models created before the public Route-only namespace was introduced.
func provisionExistingDefaultRoutes() error {
	var models []ProviderModel
	if err := DB.Where("route_provisioned = ? AND status = 1", false).
		Order("id ASC").Find(&models).Error; err != nil {
		return err
	}
	for i := range models {
		if err := DB.Transaction(func(tx *gorm.DB) error {
			return provisionDefaultRoute(tx, &models[i])
		}); err != nil {
			return err
		}
	}
	return nil
}

// migrateLegacyRoutes converts pre-route provider_models rows (which carried
// public_model + priority/weight + markup) into routes with members. Runs
// only when no routes exist yet; selling prices default to cost × markup of
// the first row per public model.
func migrateLegacyRoutes() error {
	var routeCount int64
	if err := DB.Model(&ModelRoute{}).Count(&routeCount).Error; err != nil {
		return err
	}
	if routeCount > 0 {
		return nil
	}

	var legacy []ProviderModel
	if err := DB.Where("public_model <> ''").Order("public_model ASC, priority DESC, id ASC").Find(&legacy).Error; err != nil {
		return err
	}
	if len(legacy) == 0 {
		return nil
	}

	byPublic := map[string][]ProviderModel{}
	order := []string{}
	for _, m := range legacy {
		if _, ok := byPublic[m.PublicModel]; !ok {
			order = append(order, m.PublicModel)
		}
		byPublic[m.PublicModel] = append(byPublic[m.PublicModel], m)
	}

	for _, public := range order {
		rows := byPublic[public]
		first := rows[0]
		markup := int64(first.MarkupBPS)
		if markup <= 0 {
			markup = 10000
		}
		route := ModelRoute{
			PublicModel:             public,
			ModelType:               first.ModelType,
			InputPriceMicroUSDPerM:  first.InputPriceMicroUSDPerM * markup / 10000,
			OutputPriceMicroUSDPerM: first.OutputPriceMicroUSDPerM * markup / 10000,
			ImagePriceMicroUSD:      first.ImagePriceMicroUSD * markup / 10000,
			Status:                  1,
		}
		members := make([]ModelRouteMember, 0, len(rows))
		for _, m := range rows {
			members = append(members, ModelRouteMember{
				ProviderModelID: m.ID, Priority: m.Priority, Weight: m.Weight, Status: m.Status,
			})
		}
		if err := SaveModelRoute(&route, members); err != nil {
			return err
		}
	}
	return nil
}
