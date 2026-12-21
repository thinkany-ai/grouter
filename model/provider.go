package model

import (
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

// Provider types
const (
	ProviderTypeOpenAI     = 1
	ProviderTypeAnthropic  = 2
	ProviderTypeAzure      = 3
	ProviderTypeGemini     = 4
	ProviderTypeCustom     = 5
	ProviderTypeOpenRouter = 6
	ProviderTypeFal        = 7
	ProviderTypeDeepSeek   = 8
	ProviderTypeMiniMax    = 9
	ProviderTypeGLM        = 10
	ProviderTypeKie        = 11
	ProviderTypeAPIMart    = 12
	ProviderTypeReplicate  = 13
	ProviderTypeElevenLabs = 14
	// Provider types 15..21 belonged to retired service/runtime integrations
	// and remain reserved so legacy database rows stay excluded from models.
	ProviderTypeYir         = 22
	ProviderTypeTokenRouter = 23
)

// IsModelProviderType reports whether a provider kind belongs in the model catalog.
func IsModelProviderType(providerType int) bool {
	return (providerType >= ProviderTypeOpenAI && providerType <= ProviderTypeElevenLabs) ||
		providerType == ProviderTypeYir ||
		providerType == ProviderTypeTokenRouter
}

// API types (wire protocol)
const (
	APITypeOpenAI      = "openai"
	APITypeAnthropic   = "anthropic"
	APITypeOther       = "other"        // non-standard upstream, e.g. fal's {base}/{model}
	APITypeOpenAIImage = "openai-image" // legacy alias of "other"
)

type Provider struct {
	ID int `json:"id" gorm:"primaryKey;autoIncrement"`
	// UserID is the owner; 0 = platform (admin-managed). Future BYOK users
	// bring their own upstream keys as user-owned providers.
	UserID        int            `json:"user_id" gorm:"not null;default:0;index"`
	Name          string         `json:"name" gorm:"size:128;not null"`
	DisplayName   string         `json:"display_name" gorm:"size:255"`           // optional human-friendly label
	Type          int            `json:"type" gorm:"not null"`                   // 1=OpenAI, 2=Anthropic, 3=Azure, 4=Gemini, 5=Custom
	APIType       string         `json:"api_type" gorm:"size:32;default:openai"` // "openai" or "anthropic"
	Key           string         `json:"-" gorm:"size:1024;not null"`            // provider API key, encrypted at rest when security.encryption_key is set
	BaseURL       string         `json:"base_url" gorm:"size:512"`               // custom base URL
	Models        pq.StringArray `json:"models" gorm:"type:text[]"`              // "display_name:model_id" or "model_id"
	TestModel     string         `json:"test_model" gorm:"size:255"`             // model id used by the console connectivity test
	TestModelType string         `json:"test_model_type" gorm:"size:32"`         // model type of TestModel; empty = guess from the provider
	// Outcome of the most recent one-click connectivity test from the console
	LastTestAt        *time.Time `json:"last_test_at"`
	LastTestOK        bool       `json:"last_test_ok" gorm:"not null;default:false"`
	LastTestLatencyMs int64      `json:"last_test_latency_ms" gorm:"not null;default:0"`
	LastTestError     string     `json:"last_test_error" gorm:"size:1024"`
	// Upstream account balance, as last fetched from the provider. The unit is
	// USD, CNY, credits or characters depending on what the provider reports.
	BalanceValue     *float64   `json:"balance_value"`
	BalanceUnit      string     `json:"balance_unit" gorm:"size:16"`
	BalanceCheckedAt *time.Time `json:"balance_checked_at"`
	BalanceError     string     `json:"balance_error" gorm:"size:512"` // why the last fetch failed or is unsupported
	// LowBalanceThreshold flags the provider when its balance drops below it
	// (same unit as the balance); nil disables the warning.
	LowBalanceThreshold      *float64       `json:"low_balance_threshold"`
	Status                   int            `json:"status" gorm:"default:1"`   // 1=enabled, 0=disabled
	Priority                 int            `json:"priority" gorm:"default:0"` // higher = preferred
	Weight                   int            `json:"weight" gorm:"default:1"`   // load balancing weight
	OpenRouterOrder          pq.StringArray `json:"openrouter_order" gorm:"type:text[]"`
	OpenRouterOnly           pq.StringArray `json:"openrouter_only" gorm:"type:text[]"`
	OpenRouterIgnore         pq.StringArray `json:"openrouter_ignore" gorm:"type:text[]"`
	OpenRouterAllowFallbacks *bool          `json:"openrouter_allow_fallbacks"`
	CreatedAt                time.Time      `json:"created_at"`
	UpdatedAt                time.Time      `json:"updated_at"`

	plainKey string `gorm:"-" json:"-"` // holds the plaintext across save hooks
}

// ExtractModelID extracts the model_id from a "name:id" or "id" string
func ExtractModelID(entry string) string {
	if idx := strings.Index(entry, ":"); idx >= 0 {
		return strings.TrimSpace(entry[idx+1:])
	}
	return strings.TrimSpace(entry)
}

// ExtractModelName extracts the display name from a "name:id" or "id" string
func ExtractModelName(entry string) string {
	if idx := strings.Index(entry, ":"); idx >= 0 {
		return strings.TrimSpace(entry[:idx])
	}
	return strings.TrimSpace(entry)
}

// ModelIDs returns all model IDs for this provider
func (p *Provider) ModelIDs() []string {
	ids := make([]string, 0, len(p.Models))
	for _, m := range p.Models {
		ids = append(ids, ExtractModelID(m))
	}
	return ids
}

// FindUpstreamModelID finds the upstream model_id for a given request model
func (p *Provider) FindUpstreamModelID(requestModel string) string {
	for _, m := range p.Models {
		id := ExtractModelID(m)
		name := ExtractModelName(m)
		if id == requestModel || name == requestModel {
			return id
		}
	}
	return requestModel
}

func GetEnabledProvidersForModel(modelID string) ([]Provider, error) {
	// We need to check if modelID matches any entry's model_id part
	// Since entries can be "name:id" or "id", we query all enabled providers
	// and filter in Go for accuracy
	var all []Provider
	err := DB.Where("status = 1").Order("priority DESC, weight DESC").Find(&all).Error
	if err != nil {
		return nil, err
	}

	var matched []Provider
	for _, p := range all {
		for _, m := range p.Models {
			id := ExtractModelID(m)
			name := ExtractModelName(m)
			if id == modelID || name == modelID {
				matched = append(matched, p)
				break
			}
		}
	}
	return matched, nil
}

func GetProviderByID(id int) (*Provider, error) {
	var p Provider
	err := DB.First(&p, id).Error
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func GetAllProviders() ([]Provider, error) {
	var providers []Provider
	err := DB.Order("id DESC").Find(&providers).Error
	return providers, err
}

func CreateProvider(p *Provider) error {
	return DB.Create(p).Error
}

func UpdateProvider(p *Provider) error {
	return DB.Save(p).Error
}

// RecordProviderTest stores a connectivity test outcome without touching the
// rest of the row, so it cannot race with a concurrent configuration edit.
// RecordProviderBalance stores a balance fetch outcome without touching the
// rest of the row. On failure the previous value is kept, so a transient
// error does not blank out the last known balance.
func RecordProviderBalance(p *Provider, at time.Time, value *float64, unit, errMsg string) error {
	if len(errMsg) > 512 {
		errMsg = errMsg[:512]
	}
	updates := map[string]any{"balance_checked_at": at, "balance_error": errMsg}
	p.BalanceCheckedAt, p.BalanceError = &at, errMsg
	if value != nil {
		updates["balance_value"], updates["balance_unit"] = *value, unit
		p.BalanceValue, p.BalanceUnit = value, unit
	}
	return DB.Model(&Provider{}).Where("id = ?", p.ID).Updates(updates).Error
}

func RecordProviderTest(p *Provider, at time.Time, ok bool, latencyMs int64, errMsg string) error {
	if len(errMsg) > 1024 {
		errMsg = errMsg[:1024]
	}
	p.LastTestAt, p.LastTestOK, p.LastTestLatencyMs, p.LastTestError = &at, ok, latencyMs, errMsg
	return DB.Model(&Provider{}).Where("id = ?", p.ID).Updates(map[string]any{
		"last_test_at": at, "last_test_ok": ok, "last_test_latency_ms": latencyMs, "last_test_error": errMsg,
	}).Error
}

// ValidateProviderName checks a platform provider name. It prefixes every
// directly callable model id ("provider/model"), so it must be unique and
// cannot itself contain a slash. excludeID skips the provider being renamed.
func ValidateProviderName(name string, excludeID int) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("name is required")
	}
	if strings.Contains(name, "/") {
		return fmt.Errorf("provider name cannot contain \"/\"")
	}
	var count int64
	if err := DB.Model(&Provider{}).Where("name = ? AND user_id = 0 AND id <> ?", name, excludeID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("a provider named %q already exists", name)
	}
	return nil
}

func DeleteProvider(id int) error {
	return DB.Delete(&Provider{}, id).Error
}

func (p *Provider) DefaultBaseURL() string {
	if p.BaseURL != "" {
		return p.BaseURL
	}
	switch p.Type {
	case ProviderTypeOpenAI:
		return "https://api.openai.com"
	case ProviderTypeAnthropic:
		return "https://api.anthropic.com"
	case ProviderTypeAzure:
		return p.BaseURL // Azure always needs explicit base URL
	case ProviderTypeGemini:
		return "https://generativelanguage.googleapis.com"
	case ProviderTypeOpenRouter:
		return "https://openrouter.ai/api"
	case ProviderTypeFal:
		return "https://fal.run"
	case ProviderTypeDeepSeek:
		return "https://api.deepseek.com"
	case ProviderTypeMiniMax:
		return "https://api.minimax.io/anthropic"
	case ProviderTypeGLM:
		return "https://api.z.ai/api/anthropic"
	case ProviderTypeKie:
		return "https://api.kie.ai"
	case ProviderTypeAPIMart:
		return "https://api.apimart.ai"
	case ProviderTypeReplicate:
		return "https://api.replicate.com"
	case ProviderTypeElevenLabs:
		return "https://api.elevenlabs.io"
	case ProviderTypeYir:
		return "https://gateway.yir.ai"
	case ProviderTypeTokenRouter:
		return "https://api.tokenrouter.cheap"
	default:
		return p.BaseURL
	}
}

// SafeProvider returns provider info without exposing the API key
type SafeProvider struct {
	ID                       int            `json:"id"`
	UserID                   int            `json:"user_id"`
	Name                     string         `json:"name"`
	DisplayName              string         `json:"display_name"`
	Type                     int            `json:"type"`
	APIType                  string         `json:"api_type"`
	BaseURL                  string         `json:"base_url"`
	Models                   pq.StringArray `json:"models"`
	TestModel                string         `json:"test_model"`
	TestModelType            string         `json:"test_model_type"`
	LastTestAt               *time.Time     `json:"last_test_at"`
	LastTestOK               bool           `json:"last_test_ok"`
	LastTestLatencyMs        int64          `json:"last_test_latency_ms"`
	LastTestError            string         `json:"last_test_error"`
	BalanceValue             *float64       `json:"balance_value"`
	BalanceUnit              string         `json:"balance_unit"`
	BalanceCheckedAt         *time.Time     `json:"balance_checked_at"`
	BalanceError             string         `json:"balance_error"`
	LowBalanceThreshold      *float64       `json:"low_balance_threshold"`
	Status                   int            `json:"status"`
	Priority                 int            `json:"priority"`
	Weight                   int            `json:"weight"`
	OpenRouterOrder          pq.StringArray `json:"openrouter_order"`
	OpenRouterOnly           pq.StringArray `json:"openrouter_only"`
	OpenRouterIgnore         pq.StringArray `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool          `json:"openrouter_allow_fallbacks"`
	CreatedAt                time.Time      `json:"created_at"`
	UpdatedAt                time.Time      `json:"updated_at"`
}

func (p *Provider) Safe() SafeProvider {
	return SafeProvider{
		ID:                       p.ID,
		UserID:                   p.UserID,
		Name:                     p.Name,
		DisplayName:              p.DisplayName,
		Type:                     p.Type,
		APIType:                  p.APIType,
		BaseURL:                  p.BaseURL,
		Models:                   p.Models,
		TestModel:                p.TestModel,
		TestModelType:            p.TestModelType,
		LastTestAt:               p.LastTestAt,
		LastTestOK:               p.LastTestOK,
		LastTestLatencyMs:        p.LastTestLatencyMs,
		LastTestError:            p.LastTestError,
		BalanceValue:             p.BalanceValue,
		BalanceUnit:              p.BalanceUnit,
		BalanceCheckedAt:         p.BalanceCheckedAt,
		BalanceError:             p.BalanceError,
		LowBalanceThreshold:      p.LowBalanceThreshold,
		Status:                   p.Status,
		Priority:                 p.Priority,
		Weight:                   p.Weight,
		OpenRouterOrder:          p.OpenRouterOrder,
		OpenRouterOnly:           p.OpenRouterOnly,
		OpenRouterIgnore:         p.OpenRouterIgnore,
		OpenRouterAllowFallbacks: p.OpenRouterAllowFallbacks,
		CreatedAt:                p.CreatedAt,
		UpdatedAt:                p.UpdatedAt,
	}
}

func ProviderTypeName(t int) string {
	switch t {
	case ProviderTypeOpenAI:
		return "OpenAI"
	case ProviderTypeAnthropic:
		return "Anthropic"
	case ProviderTypeAzure:
		return "Azure OpenAI"
	case ProviderTypeGemini:
		return "Google Gemini"
	case ProviderTypeCustom:
		return "Custom"
	case ProviderTypeOpenRouter:
		return "OpenRouter"
	case ProviderTypeFal:
		return "fal.ai"
	case ProviderTypeDeepSeek:
		return "DeepSeek"
	case ProviderTypeMiniMax:
		return "MiniMax"
	case ProviderTypeGLM:
		return "Z.AI"
	case ProviderTypeKie:
		return "Kie"
	case ProviderTypeAPIMart:
		return "APIMart"
	case ProviderTypeReplicate:
		return "Replicate"
	case ProviderTypeElevenLabs:
		return "ElevenLabs"
	case ProviderTypeYir:
		return "Yir"
	case ProviderTypeTokenRouter:
		return "TokenRouter"
	default:
		return "Unknown"
	}
}

func (Provider) TableName() string {
	return "providers"
}

func (p *Provider) BeforeCreate(tx *gorm.DB) error {
	if p.Weight == 0 {
		p.Weight = 1
	}
	if p.Status == 0 {
		p.Status = 1
	}
	if p.APIType == "" {
		p.APIType = APITypeOpenAI
	}
	return nil
}

func (p *Provider) BeforeSave(tx *gorm.DB) error {
	p.plainKey = p.Key
	stored, err := encryptSecret(p.Key)
	if err != nil {
		return err
	}
	p.Key = stored
	return nil
}

// AfterSave restores the plaintext key so in-memory structs stay usable
// (e.g. relaying right after an update) and never leak ciphertext upstream.
func (p *Provider) AfterSave(tx *gorm.DB) error {
	if p.plainKey != "" {
		p.Key = p.plainKey
		p.plainKey = ""
	}
	return nil
}

func (p *Provider) AfterFind(tx *gorm.DB) error {
	plain, err := decryptSecret(p.Key)
	if err != nil {
		return fmt.Errorf("provider %d (%s): %w", p.ID, p.Name, err)
	}
	p.Key = plain
	return nil
}
