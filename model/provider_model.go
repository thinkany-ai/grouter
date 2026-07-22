package model

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Model types: what kind of API a public model serves
const (
	ModelTypeChat  = "chat"
	ModelTypeImage = "image"
)

func IsValidModelType(t string) bool {
	return t == ModelTypeChat || t == ModelTypeImage
}

// ProviderModel is one atomic model: a concrete upstream model on a concrete
// provider, with its cost prices (micro-USD; per 1M tokens for text, per
// image for images) and optional extra request params. Routing lives on
// ModelRoute/ModelRouteMember; the legacy fields below only feed the one-time
// route migration.
type ProviderModel struct {
	ID         int      `json:"id" gorm:"primaryKey;autoIncrement"`
	ProviderID int      `json:"provider_id" gorm:"not null;index;uniqueIndex:idx_provider_model_name"`
	Provider   Provider `json:"provider" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	// Name is the required, provider-scoped unique identifier for this atomic
	// model entry (stored in the "model_name" column; the physical "name"
	// column predates this field and now holds the optional DisplayName).
	Name                    string `json:"name" gorm:"column:model_name;size:255;not null;uniqueIndex:idx_provider_model_name"`
	DisplayName             string `json:"display_name" gorm:"column:name;size:255"` // optional human-friendly label
	UpstreamModel           string `json:"upstream_model" gorm:"size:255;not null"`
	ModelType               string `json:"model_type" gorm:"size:32;not null;default:chat;index"`
	InputPriceMicroUSDPerM  int64  `json:"input_price_micro_usd_per_m" gorm:"not null;default:0"`
	OutputPriceMicroUSDPerM int64  `json:"output_price_micro_usd_per_m" gorm:"not null;default:0"`
	// Cache-hit input price; 0 means not configured (cached tokens are then
	// billed at the full input price)
	CachedInputPriceMicroUSDPerM int64  `json:"cached_input_price_micro_usd_per_m" gorm:"not null;default:0"`
	ImagePriceMicroUSD           int64  `json:"image_price_micro_usd" gorm:"not null;default:0"`
	ExtraParams                  string `json:"extra_params" gorm:"type:text"` // JSON object merged into the upstream request body
	Status                       int    `json:"status" gorm:"not null;default:1;index"`
	// RouteProvisioned records that the one-time default public route decision
	// has been made for this atomic model. It prevents an intentionally deleted
	// route from being recreated on every restart.
	RouteProvisioned bool      `json:"-" gorm:"not null;default:false;index"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`

	// Legacy columns, used only by the one-time migration to model_routes.
	// PublicModel's uniqueness (per provider) is enforced by a partial index
	// (see migrateProviderModelIndexes) that ignores empty values, since rows
	// created through the Models UI never set it.
	PublicModel string `json:"-" gorm:"size:255;index"`
	MarkupBPS   int    `json:"-" gorm:"not null;default:10000"`
	Priority    int    `json:"-" gorm:"not null;default:0"`
	Weight      int    `json:"-" gorm:"not null;default:1"`
}

func (ProviderModel) TableName() string { return "provider_models" }

func (m *ProviderModel) BeforeCreate(tx *gorm.DB) error {
	if m.ModelType == "" {
		m.ModelType = ModelTypeChat
	}
	if m.MarkupBPS == 0 {
		m.MarkupBPS = 10000
	}
	if m.Weight == 0 {
		m.Weight = 1
	}
	if m.Status == 0 {
		m.Status = 1
	}
	return nil
}

func GetAllProviderModels() ([]ProviderModel, error) {
	var models []ProviderModel
	err := DB.Preload("Provider").Order("provider_id ASC, upstream_model ASC, id ASC").Find(&models).Error
	return models, err
}

func GetProviderModelByID(id int) (*ProviderModel, error) {
	var m ProviderModel
	err := DB.Preload("Provider").First(&m, id).Error
	return &m, err
}

func CreateProviderModel(m *ProviderModel) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(m).Error; err != nil {
			return err
		}
		return provisionDefaultRoute(tx, m)
	})
}

func UpdateProviderModel(m *ProviderModel) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(m).Error; err != nil {
			return err
		}
		return provisionDefaultRoute(tx, m)
	})
}
func DeleteProviderModel(id int) error { return DB.Delete(&ProviderModel{}, id).Error }

// migrateProviderModelIndexes replaces any plain unique index gorm may have
// created on (provider_id, public_model) with a partial one that ignores
// empty public_model values. public_model is only ever set by the one-time
// legacy migration; rows created through the Models UI leave it empty, and a
// plain unique index would let only one such row exist per provider.
func migrateProviderModelIndexes() error {
	// Already in the desired partial form? Done. This is the steady state,
	// so restarts normally never touch the index at all.
	var def string
	DB.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_provider_model_mapping'`).Scan(&def)
	if strings.Contains(def, "WHERE") {
		return nil
	}

	// Replace the plain index under an advisory lock so overlapping starts
	// (e.g. hot-reload swapping instances) can't race each other into a
	// pg_class duplicate-name error.
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('grouter:idx_provider_model_mapping'))`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DROP INDEX IF EXISTS idx_provider_model_mapping`).Error; err != nil {
			return err
		}
		return tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_provider_model_mapping ON provider_models (provider_id, public_model) WHERE public_model <> ''`).Error
	})
}

// uniqueProviderModelName returns base, or base suffixed with "-2", "-3", ...
// until it no longer collides with another model_name on the same provider.
func uniqueProviderModelName(providerID int, base string, excludeID int) string {
	name := base
	for suffix := 2; ; suffix++ {
		var count int64
		q := DB.Model(&ProviderModel{}).Where("provider_id = ? AND model_name = ?", providerID, name)
		if excludeID > 0 {
			q = q.Where("id != ?", excludeID)
		}
		q.Count(&count)
		if count == 0 {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, suffix)
	}
}

// SyncLegacyProviderModels imports mappings entered through the provider form.
// It only creates missing rows and never overwrites pricing configured in Models.
func SyncLegacyProviderModels(p *Provider) error {
	for _, entry := range p.Models {
		publicModel, upstreamModel := ExtractModelName(entry), ExtractModelID(entry)
		m := ProviderModel{
			ProviderID: p.ID, Name: uniqueProviderModelName(p.ID, upstreamModel, 0),
			PublicModel: publicModel, UpstreamModel: upstreamModel,
			Priority: p.Priority, Weight: p.Weight, Status: p.Status, MarkupBPS: 10000,
		}
		// FirstOrCreate only uses m's fields when no existing row matches the
		// where clause; an existing row's Name is left untouched.
		if err := DB.Where("provider_id = ? AND public_model = ?", p.ID, publicModel).FirstOrCreate(&m).Error; err != nil {
			return err
		}
	}
	return nil
}

func migrateLegacyProviderModels() error {
	providers, err := GetAllProviders()
	if err != nil {
		return err
	}
	for _, p := range providers {
		if err := SyncLegacyProviderModels(&p); err != nil {
			return err
		}
	}
	return nil
}
