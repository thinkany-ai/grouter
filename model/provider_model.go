package model

import (
	"fmt"
	"log"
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
	ID int `json:"id" gorm:"primaryKey;autoIncrement"`
	// UserID is the owner; 0 = platform (admin-managed). Names are unique per
	// owner so future BYOK users can reuse a platform model name.
	UserID     int      `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_provider_model_name"`
	ProviderID int      `json:"provider_id" gorm:"not null;index"`
	Provider   Provider `json:"provider" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	// Name is the required, per-owner unique identifier for this atomic model
	// entry (stored in the "model_name" column; the physical "name" column
	// predates this field and now holds the optional DisplayName). Enabled
	// models are directly callable by this name unless an enabled route with
	// the same public name takes precedence.
	Name                    string `json:"name" gorm:"column:model_name;size:255;not null;uniqueIndex:idx_provider_model_name"`
	DisplayName             string `json:"display_name" gorm:"column:name;size:255"` // optional human-friendly label
	UpstreamModel           string `json:"upstream_model" gorm:"size:255;not null"`
	// EditUpstreamModel is the upstream model used for image edit requests
	// (image-to-image) when the provider splits the two modes into separate
	// model ids (e.g. fal's "openai/gpt-image-2/edit"). Empty means the
	// provider serves edits with the same model on its edits endpoint.
	EditUpstreamModel string `json:"edit_upstream_model" gorm:"size:255"`
	ModelType               string `json:"model_type" gorm:"size:32;not null;default:chat;index"`
	InputPriceMicroUSDPerM  int64  `json:"input_price_micro_usd_per_m" gorm:"not null;default:0"`
	OutputPriceMicroUSDPerM int64  `json:"output_price_micro_usd_per_m" gorm:"not null;default:0"`
	// Cache-hit input price; 0 means not configured (cached tokens are then
	// billed at the full input price)
	CachedInputPriceMicroUSDPerM int64  `json:"cached_input_price_micro_usd_per_m" gorm:"not null;default:0"`
	ImagePriceMicroUSD           int64  `json:"image_price_micro_usd" gorm:"not null;default:0"`
	ExtraParams                  string `json:"extra_params" gorm:"type:text"` // JSON object merged into the upstream request body
	Status                       int    `json:"status" gorm:"not null;default:1;index"`
	// Shared is reserved for the community supply pool: a user-owned model
	// that opts in can be attached to platform routes and earn payouts.
	Shared    bool      `json:"shared" gorm:"not null;default:false;index"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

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
	return DB.Create(m).Error
}

func UpdateProviderModel(m *ProviderModel) error {
	return DB.Save(m).Error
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

// uniqueModelName returns base, or base suffixed with "-2", "-3", ...
// until it no longer collides with another platform model_name.
func uniqueModelName(base string, excludeID int) string {
	name := base
	for suffix := 2; ; suffix++ {
		var count int64
		q := DB.Model(&ProviderModel{}).Where("model_name = ? AND user_id = 0", name)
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

// migrateModelNamespaces prepares existing installs for the per-owner unique
// name indexes ((user_id, model_name) on models, (user_id, public_model) on
// routes). For models it renames duplicates (oldest row keeps the name) and
// drops any older-shaped idx_provider_model_name so AutoMigrate can recreate
// it in its current composite form; for routes it drops the legacy global
// unique index on public_model. Runs before AutoMigrate; idempotent.
func migrateModelNamespaces() error {
	if DB.Migrator().HasTable("provider_models") {
		var def string
		DB.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_provider_model_name'`).Scan(&def)
		if def != "" && !strings.Contains(def, "user_id") {
			// Old per-provider composite or the interim global single-column
			// index: names must first be unique within the platform namespace
			type row struct {
				ID        int
				ModelName string
			}
			var rows []row
			if err := DB.Raw(`SELECT id, model_name FROM provider_models ORDER BY id ASC`).Scan(&rows).Error; err != nil {
				return err
			}
			seen := map[string]bool{}
			for _, r := range rows {
				if !seen[r.ModelName] {
					seen[r.ModelName] = true
					continue
				}
				name := r.ModelName
				for suffix := 2; seen[name]; suffix++ {
					name = fmt.Sprintf("%s-%d", r.ModelName, suffix)
				}
				if err := DB.Exec(`UPDATE provider_models SET model_name = ? WHERE id = ?`, name, r.ID).Error; err != nil {
					return err
				}
				seen[name] = true
				log.Printf("renamed duplicate model %d from %q to %q for the unique name index", r.ID, r.ModelName, name)
			}
			if err := DB.Exec(`DROP INDEX IF EXISTS idx_provider_model_name`).Error; err != nil {
				return err
			}
		}
	}

	if DB.Migrator().HasTable("model_routes") {
		// Legacy gorm-named global unique index on public_model alone
		return DB.Exec(`DROP INDEX IF EXISTS idx_model_routes_public_model`).Error
	}
	return nil
}

// SyncLegacyProviderModels imports mappings entered through the provider form.
// It only creates missing rows and never overwrites pricing configured in Models.
func SyncLegacyProviderModels(p *Provider) error {
	for _, entry := range p.Models {
		publicModel, upstreamModel := ExtractModelName(entry), ExtractModelID(entry)
		m := ProviderModel{
			ProviderID: p.ID, Name: uniqueModelName(upstreamModel, 0),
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
