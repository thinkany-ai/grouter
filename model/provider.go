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
	ProviderTypeOpenAI      = 1
	ProviderTypeAnthropic   = 2
	ProviderTypeAzure       = 3
	ProviderTypeGemini      = 4
	ProviderTypeCustom      = 5
	ProviderTypeOpenRouter  = 6
	ProviderTypeFal         = 7
	ProviderTypeDeepSeek    = 8
	ProviderTypeMiniMax     = 9
	ProviderTypeGLM         = 10
	ProviderTypeKie         = 11
	ProviderTypeAPIMart     = 12
	ProviderTypeReplicate   = 13
	ProviderTypeElevenLabs  = 14
	ProviderTypeTavily      = 15
	ProviderTypeExa         = 16
	ProviderTypeSearXNG     = 17
	ProviderTypeBrowserbase = 18
	ProviderTypeE2B         = 19
	ProviderTypeCFSandbox   = 20
	ProviderTypeBoxLite     = 21
)

// IsModelProviderType reports whether a legacy provider kind belongs in the
// model catalog. Types 15+ are retained only for migrating older service data.
func IsModelProviderType(providerType int) bool {
	return providerType >= ProviderTypeOpenAI && providerType <= ProviderTypeElevenLabs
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
	UserID                   int            `json:"user_id" gorm:"not null;default:0;index"`
	Name                     string         `json:"name" gorm:"size:128;not null"`
	DisplayName              string         `json:"display_name" gorm:"size:255"`           // optional human-friendly label
	Type                     int            `json:"type" gorm:"not null"`                   // 1=OpenAI, 2=Anthropic, 3=Azure, 4=Gemini, 5=Custom
	APIType                  string         `json:"api_type" gorm:"size:32;default:openai"` // "openai" or "anthropic"
	Key                      string         `json:"-" gorm:"size:1024;not null"`            // provider API key, encrypted at rest when security.encryption_key is set
	BaseURL                  string         `json:"base_url" gorm:"size:512"`               // custom base URL
	Models                   pq.StringArray `json:"models" gorm:"type:text[]"`              // "display_name:model_id" or "model_id"
	Status                   int            `json:"status" gorm:"default:1"`                // 1=enabled, 0=disabled
	Priority                 int            `json:"priority" gorm:"default:0"`              // higher = preferred
	Weight                   int            `json:"weight" gorm:"default:1"`                // load balancing weight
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
	err := DB.Order("id ASC").Find(&providers).Error
	return providers, err
}

func CreateProvider(p *Provider) error {
	return DB.Create(p).Error
}

func UpdateProvider(p *Provider) error {
	return DB.Save(p).Error
}

func DeleteProvider(id int) error {
	return DB.Delete(&Provider{}, id).Error
}

func ProviderHasActiveRuntimeSessions(id int) (bool, error) {
	var sandboxCount, browserCount int64
	if err := DB.Model(&SandboxSession{}).Where("provider_id = ? AND status = ?", id, SandboxSessionActive).Count(&sandboxCount).Error; err != nil {
		return false, err
	}
	if err := DB.Model(&BrowserSession{}).Where("provider_id = ? AND status = ?", id, BrowserSessionActive).Count(&browserCount).Error; err != nil {
		return false, err
	}
	return sandboxCount+browserCount > 0, nil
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
	case ProviderTypeTavily:
		return "https://api.tavily.com"
	case ProviderTypeExa:
		return "https://api.exa.ai"
	case ProviderTypeSearXNG:
		// SearXNG is self-hosted, so there is no meaningful public default.
		return p.BaseURL
	case ProviderTypeBrowserbase:
		return "https://api.browserbase.com"
	case ProviderTypeE2B:
		return "https://api.e2b.app"
	case ProviderTypeCFSandbox, ProviderTypeBoxLite:
		// Cloudflare Sandbox is reached through the official deployed bridge,
		// while BoxLite is reached through a remotely deployed REST server.
		// Neither has a safe account-independent endpoint.
		return p.BaseURL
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
	case ProviderTypeTavily:
		return "Tavily"
	case ProviderTypeExa:
		return "Exa"
	case ProviderTypeSearXNG:
		return "SearXNG"
	case ProviderTypeBrowserbase:
		return "Browserbase"
	case ProviderTypeE2B:
		return "E2B"
	case ProviderTypeCFSandbox:
		return "Cloudflare Sandbox"
	case ProviderTypeBoxLite:
		return "BoxLite Server"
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
