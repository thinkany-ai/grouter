package model

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ModelRoute is a public model: the name callers use, its selling prices,
// and the set of atomic provider models it load-balances across. Prices are
// micro-USD (per 1M tokens for text, per image for images, per clip and/or
// per second for video).
type ModelRoute struct {
	ID int `json:"id" gorm:"primaryKey;autoIncrement"`
	// UserID is the owner; 0 = platform. Public names are unique per owner.
	UserID                  int    `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_route_public_model"`
	PublicModel             string `json:"public_model" gorm:"size:255;not null;uniqueIndex:idx_route_public_model"`
	DisplayName             string `json:"display_name" gorm:"size:255"` // optional human-friendly label
	ModelType               string `json:"model_type" gorm:"size:32;not null;default:chat;index"`
	InputPriceMicroUSDPerM  int64  `json:"input_price_micro_usd_per_m" gorm:"not null;default:0"`
	OutputPriceMicroUSDPerM int64  `json:"output_price_micro_usd_per_m" gorm:"not null;default:0"`
	// Cache-hit input selling price; 0 = charge full input price for cached tokens
	CachedInputPriceMicroUSDPerM int64 `json:"cached_input_price_micro_usd_per_m" gorm:"not null;default:0"`
	ImagePriceMicroUSD           int64 `json:"image_price_micro_usd" gorm:"not null;default:0"`
	// Video selling prices, charged as clip price + seconds × per-second price
	VideoPriceMicroUSD          int64 `json:"video_price_micro_usd" gorm:"not null;default:0"`
	VideoPriceMicroUSDPerSecond int64 `json:"video_price_micro_usd_per_second" gorm:"not null;default:0"`
	// Audio and music selling prices, charged the same way as video
	AudioPriceMicroUSD          int64 `json:"audio_price_micro_usd" gorm:"not null;default:0"`
	AudioPriceMicroUSDPerSecond int64 `json:"audio_price_micro_usd_per_second" gorm:"not null;default:0"`
	MusicPriceMicroUSD          int64 `json:"music_price_micro_usd" gorm:"not null;default:0"`
	MusicPriceMicroUSDPerSecond int64 `json:"music_price_micro_usd_per_second" gorm:"not null;default:0"`
	// PricingRules is the ordered caller-facing selling-price configuration.
	// When present it replaces the legacy flat selling prices and cost markup:
	// every request must match one rule before a provider is called.
	PricingRules string `json:"pricing_rules" gorm:"type:text"`
	// MarkupBPS multiplies the served model's provider cost when this route
	// does not configure selling-price rules or flat prices. 10000 = 1.00x.
	MarkupBPS int `json:"markup_bps" gorm:"not null;default:10000"`
	// BlockLossRouting forbids serving a request through a member whose cost
	// exceeds the selling price. By default such members are kept as a last
	// resort, tried only after every profitable member has failed.
	BlockLossRouting bool               `json:"block_loss_routing" gorm:"not null;default:false"`
	Status           int                `json:"status" gorm:"not null;default:1;index"`
	Members          []ModelRouteMember `json:"members" gorm:"constraint:OnDelete:CASCADE;"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
	// InheritPrices marks the synthetic route used for directly called atomic
	// models. It is runtime-only and makes billing use the served model's
	// actual calculated cost even though the synthetic row mirrors its prices.
	InheritPrices bool `json:"-" gorm:"-"`
}

func (ModelRoute) TableName() string { return "model_routes" }

func (r *ModelRoute) BeforeCreate(tx *gorm.DB) error {
	if r.ModelType == "" {
		r.ModelType = ModelTypeChat
	}
	if r.MarkupBPS <= 0 {
		r.MarkupBPS = 10000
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
		Order("id DESC").Find(&routes).Error
	return routes, err
}

// SetModelRouteStatus enables (1) or disables (0) a route in place.
func SetModelRouteStatus(id, status int) error {
	return DB.Model(&ModelRoute{}).Where("id = ?", id).Update("status", status).Error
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
	// user_id = 0: only the platform namespace is publicly routable for now;
	// per-user resolution arrives with BYOK
	err := DB.Where("public_model = ? AND status = 1 AND user_id = 0", publicModel).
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
	if r.ModelType == "" {
		r.ModelType = ModelTypeChat
	}
	if !IsValidModelType(r.ModelType) {
		return fmt.Errorf("invalid model type %q", r.ModelType)
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		for _, member := range members {
			var atomic ProviderModel
			if err := tx.Select("id", "model_type").First(&atomic, member.ProviderModelID).Error; err != nil {
				return fmt.Errorf("load route model %d: %w", member.ProviderModelID, err)
			}
			atomicType := atomic.ModelType
			if atomicType == "" {
				atomicType = ModelTypeChat
			}
			if atomicType != r.ModelType {
				return fmt.Errorf("model %d has type %s, route requires %s", atomic.ID, atomicType, r.ModelType)
			}
		}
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

// ResolveEnabledRoute resolves a caller-visible model name. An enabled route
// with this public name always wins. Callers allowed direct model access
// (administrators debugging a channel) may also name an enabled atomic model,
// served through a synthetic single-member route billed at its configured
// prices. For everyone else a name that is not an enabled route is simply
// not found, so callers always pay route prices and get route failover.
func ResolveEnabledRoute(name string, allowDirect bool) (*ModelRoute, error) {
	r, err := GetEnabledRoute(name)
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) || !allowDirect {
		return nil, err
	}

	m, err := resolveEnabledModel(name)
	if err != nil {
		return nil, err
	}
	return &ModelRoute{
		PublicModel:                  name,
		DisplayName:                  m.DisplayName,
		ModelType:                    m.ModelType,
		InputPriceMicroUSDPerM:       m.InputPriceMicroUSDPerM,
		OutputPriceMicroUSDPerM:      m.OutputPriceMicroUSDPerM,
		CachedInputPriceMicroUSDPerM: m.CachedInputPriceMicroUSDPerM,
		ImagePriceMicroUSD:           m.ImagePriceMicroUSD,
		VideoPriceMicroUSD:           m.VideoPriceMicroUSD,
		VideoPriceMicroUSDPerSecond:  m.VideoPriceMicroUSDPerSecond,
		AudioPriceMicroUSD:           m.AudioPriceMicroUSD,
		AudioPriceMicroUSDPerSecond:  m.AudioPriceMicroUSDPerSecond,
		MusicPriceMicroUSD:           m.MusicPriceMicroUSD,
		MusicPriceMicroUSDPerSecond:  m.MusicPriceMicroUSDPerSecond,
		MarkupBPS:                    10000,
		Status:                       1,
		InheritPrices:                true,
		Members: []ModelRouteMember{{
			ProviderModelID: m.ID, ProviderModel: *m,
			Priority: 0, Weight: 1, Status: 1,
		}},
	}, nil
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
	if err := DB.Preload("Provider").Where("public_model <> '' AND model_type IN ?", []string{ModelTypeChat, ModelTypeImage, ModelTypeVideo, ModelTypeAudio, ModelTypeMusic}).Order("public_model ASC, priority DESC, id ASC").Find(&legacy).Error; err != nil {
		return err
	}
	if len(legacy) == 0 {
		return nil
	}

	byPublic := map[string][]ProviderModel{}
	order := []string{}
	for _, m := range legacy {
		if !IsModelProviderType(m.Provider.Type) {
			continue
		}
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

// resolveEnabledModel finds the directly called atomic model for a public
// name. "provider/name" selects one provider's model; a bare name works when
// it is unambiguous and otherwise resolves to the oldest enabled match, which
// keeps names from before per-provider uniqueness stable. Model names may
// contain "/" themselves, so the bare lookup also runs for slashed names.
func resolveEnabledModel(name string) (*ProviderModel, error) {
	enabled := func() *gorm.DB {
		return DB.Joins("Provider").
			Where("provider_models.status = 1 AND provider_models.user_id = 0 AND \"Provider\".status = 1")
	}
	if providerName, modelName, ok := strings.Cut(name, "/"); ok {
		var m ProviderModel
		err := enabled().Where("\"Provider\".name = ? AND provider_models.model_name = ?", providerName, modelName).First(&m).Error
		if err == nil {
			return &m, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	var m ProviderModel
	if err := enabled().Where("provider_models.model_name = ?", name).Order("provider_models.id ASC").First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}
