package model

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Model types: what kind of API a public model serves
const (
	ModelTypeChat  = "chat"
	ModelTypeImage = "image"
	ModelTypeVideo = "video"
	// ModelTypeAudio is generic audio generation (speech, sound effects,
	// ambience); ModelTypeMusic is music generation. Both produce hosted
	// files through the async task API, and both price per generated file
	// plus per second of output.
	ModelTypeAudio = "audio"
	ModelTypeMusic = "music"
)

// Usage billing modes describe where an audio or music
// model's provider cost comes from. The unit-priced modes both store a
// USD-per-1K rate in CreditPriceMicroUSDPerK; they differ in where the
// quantity comes from.
const (
	BillingModeMedia           = "media"
	BillingModeInputCharacters = "input_characters"
	BillingModeProviderCredits = "provider_credits"
)

func IsValidModelType(t string) bool {
	switch t {
	case ModelTypeChat, ModelTypeImage, ModelTypeVideo, ModelTypeAudio, ModelTypeMusic:
		return true
	}
	return false
}

// IsGenerationModelType defines the supported model catalog.
func IsGenerationModelType(t string) bool {
	switch t {
	case ModelTypeChat, ModelTypeImage, ModelTypeVideo, ModelTypeAudio, ModelTypeMusic:
		return true
	}
	return false
}

// inputModalities lists the accepted input modalities in display order.
var inputModalities = []string{"text", "image", "audio", "video"}

// NormalizeInputModalities validates a comma-separated modality list and
// returns it deduplicated in canonical order.
func NormalizeInputModalities(raw string) (string, error) {
	seen := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if !slices.Contains(inputModalities, item) {
			return "", fmt.Errorf("invalid input modality: %s", item)
		}
		seen[item] = true
	}
	out := make([]string, 0, len(seen))
	for _, item := range inputModalities {
		if seen[item] {
			out = append(out, item)
		}
	}
	return strings.Join(out, ","), nil
}

// InputModalityList returns the declared input modalities; nil when unknown.
func (m *ProviderModel) InputModalityList() []string {
	if m.InputModalities == "" {
		return nil
	}
	return strings.Split(m.InputModalities, ",")
}

func IsValidBillingMode(mode string) bool {
	switch mode {
	case BillingModeMedia, BillingModeInputCharacters, BillingModeProviderCredits:
		return true
	}
	return false
}

// ProviderModel is one atomic model: a concrete upstream model on a concrete
// provider, with its cost prices (micro-USD; per 1M tokens for text, per
// image for images) and optional extra request params. Routing lives on
// ModelRoute/ModelRouteMember; the legacy fields below only feed the one-time
// route migration.
type ProviderModel struct {
	ID int `json:"id" gorm:"primaryKey;autoIncrement"`
	// UserID is the owner; 0 = platform (admin-managed). Names are unique per
	// owner and provider, so the same model name can exist on several
	// providers; "provider/name" (QualifiedName) identifies one globally.
	UserID     int      `json:"user_id" gorm:"not null;default:0;uniqueIndex:idx_provider_model_name"`
	ProviderID int      `json:"provider_id" gorm:"not null;index;uniqueIndex:idx_provider_model_name"`
	Provider   Provider `json:"provider" gorm:"constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	// Name is the required, per-provider unique identifier for this atomic
	// model entry (stored in the "model_name" column; the physical "name"
	// column predates this field and now holds the optional DisplayName).
	// Enabled models are directly callable as "provider/name", or by the bare
	// name unless an enabled route with the same public name takes precedence.
	Name          string `json:"name" gorm:"column:model_name;size:255;not null;uniqueIndex:idx_provider_model_name"`
	DisplayName   string `json:"display_name" gorm:"column:name;size:255"` // optional human-friendly label
	UpstreamModel string `json:"upstream_model" gorm:"size:255;not null"`
	// EditUpstreamModel is the upstream model used when the request carries
	// source images and the provider splits that mode into a separate model id:
	// image-to-image for image models (e.g. fal's "openai/gpt-image-2/edit"),
	// image-to-video for video models (e.g. fal's
	// "fal-ai/kling-video/v2.5-turbo/pro/image-to-video"), audio-to-audio for
	// audio and music models that split continuation/cover into their own id.
	// Empty means the same model serves both modes.
	EditUpstreamModel       string `json:"edit_upstream_model" gorm:"size:255"`
	ModelType               string `json:"model_type" gorm:"size:32;not null;default:chat;index"`
	InputPriceMicroUSDPerM  int64  `json:"input_price_micro_usd_per_m" gorm:"not null;default:0"`
	OutputPriceMicroUSDPerM int64  `json:"output_price_micro_usd_per_m" gorm:"not null;default:0"`
	// Cache-hit input price; 0 means not configured (cached tokens are then
	// billed at the full input price)
	CachedInputPriceMicroUSDPerM int64 `json:"cached_input_price_micro_usd_per_m" gorm:"not null;default:0"`
	ImagePriceMicroUSD           int64 `json:"image_price_micro_usd" gorm:"not null;default:0"`
	// Video cost is the sum of both fields: a flat price per generated clip
	// plus a price per second of output. Providers price either way (per clip
	// for fixed-length models, per second for Veo/Kling-style ones), so a
	// model normally sets just one of them.
	VideoPriceMicroUSD          int64 `json:"video_price_micro_usd" gorm:"not null;default:0"`
	VideoPriceMicroUSDPerSecond int64 `json:"video_price_micro_usd_per_second" gorm:"not null;default:0"`
	// Audio and music cost, priced like video: a flat price per generated
	// file plus a price per second of output. A model normally sets one.
	AudioPriceMicroUSD          int64 `json:"audio_price_micro_usd" gorm:"not null;default:0"`
	AudioPriceMicroUSDPerSecond int64 `json:"audio_price_micro_usd_per_second" gorm:"not null;default:0"`
	MusicPriceMicroUSD          int64 `json:"music_price_micro_usd" gorm:"not null;default:0"`
	MusicPriceMicroUSDPerSecond int64 `json:"music_price_micro_usd_per_second" gorm:"not null;default:0"`
	// BillingMode selects per-file/per-second pricing, locally counted input
	// characters, or provider-reported credits.
	BillingMode string `json:"billing_mode" gorm:"size:32;not null;default:media"`
	// CreditPriceMicroUSDPerK converts the selected character/credit quantity
	// into dollars. The historical field name is retained for compatibility;
	// BillingMode determines its unit.
	CreditPriceMicroUSDPerK int64 `json:"credit_price_micro_usd_per_k" gorm:"not null;default:0"`
	// PricingRules is the ordered, unified request-variant configuration used
	// by every model family. A rule matches effective request parameters, picks
	// a provider endpoint and model-owned overrides, then combines additive,
	// optionally conditional charges per request, output, second, token,
	// character, provider credit, or parameter-array item. The scalar columns
	// remain as a legacy fallback.
	PricingRules string `json:"pricing_rules" gorm:"type:text"`
	// UpstreamVariants is the video-only predecessor of request-variant rules.
	// It remains readable for compatibility; the model panel migrates it into
	// PricingRules and clears it on the next save.
	UpstreamVariants string `json:"upstream_variants" gorm:"type:text"`
	ExtraParams      string `json:"extra_params" gorm:"type:text"` // JSON defaults; explicit caller params win
	// Model specs advertised to callers. InputModalities is a comma-separated
	// subset of text,image,audio,video; empty and zero mean unknown.
	InputModalities string `json:"input_modalities" gorm:"size:64"`
	ContextLength   int64  `json:"context_length" gorm:"not null;default:0"`
	MaxOutputTokens int64  `json:"max_output_tokens" gorm:"not null;default:0"`
	Status          int    `json:"status" gorm:"not null;default:1;index"`
	// Shared is reserved for the community supply pool: a user-owned model
	// that opts in can be attached to platform routes and earn payouts.
	Shared bool `json:"shared" gorm:"not null;default:false;index"`
	// Outcome of the most recent one-click connectivity test from the console
	LastTestAt        *time.Time `json:"last_test_at"`
	LastTestOK        bool       `json:"last_test_ok" gorm:"not null;default:false"`
	LastTestLatencyMs int64      `json:"last_test_latency_ms" gorm:"not null;default:0"`
	LastTestError     string     `json:"last_test_error" gorm:"size:1024"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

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
	if m.BillingMode == "" {
		m.BillingMode = BillingModeMedia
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
	err := DB.Preload("Provider").Order("id DESC").Find(&models).Error
	return models, err
}

func GetProviderModelByID(id int) (*ProviderModel, error) {
	var m ProviderModel
	err := DB.Preload("Provider").First(&m, id).Error
	return &m, err
}

// RecordProviderModelTest stores a connectivity test outcome without touching
// the rest of the row, so it cannot race with a concurrent configuration edit.
func RecordProviderModelTest(m *ProviderModel, at time.Time, ok bool, latencyMs int64, errMsg string) error {
	if len(errMsg) > 1024 {
		errMsg = errMsg[:1024]
	}
	m.LastTestAt, m.LastTestOK, m.LastTestLatencyMs, m.LastTestError = &at, ok, latencyMs, errMsg
	return DB.Model(&ProviderModel{}).Where("id = ?", m.ID).Updates(map[string]any{
		"last_test_at": at, "last_test_ok": ok, "last_test_latency_ms": latencyMs, "last_test_error": errMsg,
	}).Error
}

// SetProviderModelStatus enables (1) or disables (0) a model in place.
func SetProviderModelStatus(id, status int) error {
	return DB.Model(&ProviderModel{}).Where("id = ?", id).Update("status", status).Error
}

// TestUpstreamModel is the endpoint a connectivity test calls: the default
// (conditionless) request variant's endpoint, else the first variant's, else
// the model's legacy upstream model.
func (m *ProviderModel) TestUpstreamModel() string {
	rules, err := ParsePricingRules(m.PricingRules)
	if err == nil && len(rules) > 0 {
		rule := &rules[0]
		for i := range rules {
			if len(rules[i].When) == 0 && len(rules[i].Conditions) == 0 {
				rule = &rules[i]
				break
			}
		}
		if endpoint := strings.TrimSpace(rule.UpstreamModel); endpoint != "" {
			return endpoint
		}
	}
	return strings.TrimSpace(m.UpstreamModel)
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

// QualifiedName is the globally unique "provider/name" id of a model; the
// Provider association must be loaded.
func (m *ProviderModel) QualifiedName() string {
	return m.Provider.Name + "/" + m.Name
}

// uniqueModelName returns base, or base suffixed with "-2", "-3", ...
// until it no longer collides with another platform model_name on the
// same provider.
func uniqueModelName(providerID int, base string, excludeID int) string {
	name := base
	for suffix := 2; ; suffix++ {
		var count int64
		q := DB.Model(&ProviderModel{}).Where("model_name = ? AND user_id = 0 AND provider_id = ?", name, providerID)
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

// migrateModelNamespaces prepares existing installs for the unique name
// indexes ((user_id, provider_id, model_name) on models, (user_id,
// public_model) on routes). Every earlier model index shape was at least as
// strict as the current one, so it is simply dropped for AutoMigrate to
// recreate; for routes it drops the legacy global unique index on
// public_model. Runs before AutoMigrate; idempotent.
func migrateModelNamespaces() error {
	if DB.Migrator().HasTable("provider_models") {
		var def string
		DB.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_provider_model_name'`).Scan(&def)
		if def != "" && !(strings.Contains(def, "user_id") && strings.Contains(def, "provider_id")) {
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
	if !IsModelProviderType(p.Type) {
		return nil
	}
	for _, entry := range p.Models {
		publicModel, upstreamModel := ExtractModelName(entry), ExtractModelID(entry)
		m := ProviderModel{
			ProviderID: p.ID, Name: uniqueModelName(p.ID, upstreamModel, 0),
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
