package model

import (
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

// Channel provider types
const (
	ChannelTypeOpenAI    = 1
	ChannelTypeAnthropic = 2
	ChannelTypeAzure     = 3
	ChannelTypeGemini    = 4
	ChannelTypeCustom    = 5
)

// API types (wire protocol)
const (
	APITypeOpenAI    = "openai"
	APITypeAnthropic = "anthropic"
)

type Channel struct {
	ID        int            `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string         `json:"name" gorm:"size:128;not null"`
	Type      int            `json:"type" gorm:"not null"`                // 1=OpenAI, 2=Anthropic, 3=Azure, 4=Gemini, 5=Custom
	APIType   string         `json:"api_type" gorm:"size:32;default:openai"` // "openai" or "anthropic"
	Key       string         `json:"key" gorm:"size:512;not null"`        // provider API key
	BaseURL   string         `json:"base_url" gorm:"size:512"`            // custom base URL
	Models    pq.StringArray `json:"models" gorm:"type:text[]"`           // "display_name:model_id" or "model_id"
	Status    int            `json:"status" gorm:"default:1"`             // 1=enabled, 0=disabled
	Priority  int            `json:"priority" gorm:"default:0"`           // higher = preferred
	Weight    int            `json:"weight" gorm:"default:1"`             // load balancing weight
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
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

// ModelIDs returns all model IDs for this channel
func (ch *Channel) ModelIDs() []string {
	ids := make([]string, 0, len(ch.Models))
	for _, m := range ch.Models {
		ids = append(ids, ExtractModelID(m))
	}
	return ids
}

// FindUpstreamModelID finds the upstream model_id for a given request model
func (ch *Channel) FindUpstreamModelID(requestModel string) string {
	for _, m := range ch.Models {
		id := ExtractModelID(m)
		name := ExtractModelName(m)
		if id == requestModel || name == requestModel {
			return id
		}
	}
	return requestModel
}

func GetEnabledChannelsForModel(modelID string) ([]Channel, error) {
	// We need to check if modelID matches any entry's model_id part
	// Since entries can be "name:id" or "id", we query all enabled channels
	// and filter in Go for accuracy
	var all []Channel
	err := DB.Where("status = 1").Order("priority DESC, weight DESC").Find(&all).Error
	if err != nil {
		return nil, err
	}

	var matched []Channel
	for _, ch := range all {
		for _, m := range ch.Models {
			id := ExtractModelID(m)
			name := ExtractModelName(m)
			if id == modelID || name == modelID {
				matched = append(matched, ch)
				break
			}
		}
	}
	return matched, nil
}

func GetChannelByID(id int) (*Channel, error) {
	var ch Channel
	err := DB.First(&ch, id).Error
	if err != nil {
		return nil, err
	}
	return &ch, nil
}

func GetAllChannels() ([]Channel, error) {
	var channels []Channel
	err := DB.Order("id ASC").Find(&channels).Error
	return channels, err
}

func CreateChannel(ch *Channel) error {
	return DB.Create(ch).Error
}

func UpdateChannel(ch *Channel) error {
	return DB.Save(ch).Error
}

func DeleteChannel(id int) error {
	return DB.Delete(&Channel{}, id).Error
}

func (ch *Channel) DefaultBaseURL() string {
	if ch.BaseURL != "" {
		return ch.BaseURL
	}
	switch ch.Type {
	case ChannelTypeOpenAI:
		return "https://api.openai.com"
	case ChannelTypeAnthropic:
		return "https://api.anthropic.com"
	case ChannelTypeAzure:
		return ch.BaseURL // Azure always needs explicit base URL
	case ChannelTypeGemini:
		return "https://generativelanguage.googleapis.com"
	default:
		return ch.BaseURL
	}
}

// SafeChannel returns channel info without exposing the API key
type SafeChannel struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	Type      int            `json:"type"`
	APIType   string         `json:"api_type"`
	BaseURL   string         `json:"base_url"`
	Models    pq.StringArray `json:"models"`
	Status    int            `json:"status"`
	Priority  int            `json:"priority"`
	Weight    int            `json:"weight"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

func (ch *Channel) Safe() SafeChannel {
	return SafeChannel{
		ID:        ch.ID,
		Name:      ch.Name,
		Type:      ch.Type,
		APIType:   ch.APIType,
		BaseURL:   ch.BaseURL,
		Models:    ch.Models,
		Status:    ch.Status,
		Priority:  ch.Priority,
		Weight:    ch.Weight,
		CreatedAt: ch.CreatedAt,
		UpdatedAt: ch.UpdatedAt,
	}
}

func ChannelTypeName(t int) string {
	switch t {
	case ChannelTypeOpenAI:
		return "OpenAI"
	case ChannelTypeAnthropic:
		return "Anthropic"
	case ChannelTypeAzure:
		return "Azure OpenAI"
	case ChannelTypeGemini:
		return "Google Gemini"
	case ChannelTypeCustom:
		return "Custom"
	default:
		return "Unknown"
	}
}

func (Channel) TableName() string {
	return "channels"
}

func (ch *Channel) BeforeCreate(tx *gorm.DB) error {
	if ch.Weight == 0 {
		ch.Weight = 1
	}
	if ch.Status == 0 {
		ch.Status = 1
	}
	if ch.APIType == "" {
		ch.APIType = APITypeOpenAI
	}
	return nil
}
