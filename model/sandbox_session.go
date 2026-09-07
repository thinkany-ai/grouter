package model

import (
	"fmt"
	"time"

	"gorm.io/gorm"
)

const (
	SandboxSessionActive  = "active"
	SandboxSessionClosed  = "closed"
	SandboxSessionFailed  = "failed"
	SandboxSessionExpired = "expired"
)

// SandboxSession pins a caller-visible session to one concrete cloud service.
// The upstream access secret is encrypted at rest and is never serialized.
type SandboxSession struct {
	ID                string     `json:"id" gorm:"primaryKey;size:64"`
	UserID            int        `json:"-" gorm:"index;not null"`
	ApiKeyID          int        `json:"-" gorm:"index;not null"`
	ApiKeyName        string     `json:"-" gorm:"size:128"`
	RouteName         string     `json:"model" gorm:"size:255;not null"`
	ServiceID         int        `json:"-" gorm:"index"`
	ServiceName       string     `json:"service" gorm:"size:255"`
	ProviderModelID   int        `json:"-" gorm:"index"`
	ProviderModelName string     `json:"provider_model" gorm:"size:255"`
	ProviderID        int        `json:"-" gorm:"index;not null"`
	ProviderName      string     `json:"provider" gorm:"size:128"`
	UpstreamModel     string     `json:"upstream_model,omitempty" gorm:"size:512"`
	Workspace         string     `json:"workspace" gorm:"size:512;not null"`
	UpstreamSessionID string     `json:"-" gorm:"size:255;index;not null"`
	UpstreamSecret    string     `json:"-" gorm:"type:text"`
	Status            string     `json:"status" gorm:"size:16;index;not null"`
	ExpiresAt         time.Time  `json:"expires_at" gorm:"index;not null"`
	CostPerRequest    int64      `json:"-" gorm:"not null;default:0"`
	CostPerSecond     int64      `json:"-" gorm:"not null;default:0"`
	PricePerRequest   int64      `json:"-" gorm:"not null;default:0"`
	PricePerSecond    int64      `json:"-" gorm:"not null;default:0"`
	MarkupBPS         int        `json:"-" gorm:"not null;default:10000"`
	UseMarkup         bool       `json:"-" gorm:"not null;default:false"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ClosedAt          *time.Time `json:"closed_at,omitempty"`
	BilledAt          *time.Time `json:"-"`

	plainSecret string `gorm:"-" json:"-"`
}

func (SandboxSession) TableName() string { return "sandbox_sessions" }

func (s *SandboxSession) BeforeSave(*gorm.DB) error {
	s.plainSecret = s.UpstreamSecret
	stored, err := encryptSecret(s.UpstreamSecret)
	if err != nil {
		return err
	}
	s.UpstreamSecret = stored
	return nil
}

func (s *SandboxSession) AfterSave(*gorm.DB) error {
	if s.plainSecret != "" {
		s.UpstreamSecret = s.plainSecret
		s.plainSecret = ""
	}
	return nil
}

func (s *SandboxSession) AfterFind(*gorm.DB) error {
	plain, err := decryptSecret(s.UpstreamSecret)
	if err != nil {
		return fmt.Errorf("sandbox session %s: %w", s.ID, err)
	}
	s.UpstreamSecret = plain
	return nil
}

func CreateSandboxSession(session *SandboxSession) error { return DB.Create(session).Error }

func GetSandboxSessionForUser(id string, userID int) (*SandboxSession, error) {
	var session SandboxSession
	if err := DB.Where("id = ? AND user_id = ?", id, userID).First(&session).Error; err != nil {
		return nil, err
	}
	return &session, nil
}

func ListExpiredSandboxSessions(limit int) ([]SandboxSession, error) {
	if limit <= 0 {
		limit = 100
	}
	var sessions []SandboxSession
	err := DB.Where("status = ? AND expires_at <= ?", SandboxSessionActive, time.Now()).Order("expires_at ASC").Limit(limit).Find(&sessions).Error
	return sessions, err
}

// FinalizeSandboxSession atomically closes and marks a session billed. The
// returned boolean is false when another request already finalized it.
func FinalizeSandboxSession(id string, status string) (bool, error) {
	now := time.Now()
	result := DB.Model(&SandboxSession{}).
		Where("id = ? AND billed_at IS NULL", id).
		Updates(map[string]any{"status": status, "closed_at": &now, "billed_at": &now})
	return result.RowsAffected > 0, result.Error
}

func FinalizeSandboxSessionWithLog(id string, status string, entry *CallLog) (bool, error) {
	claimed := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		result := tx.Model(&SandboxSession{}).
			Where("id = ? AND billed_at IS NULL", id).
			Updates(map[string]any{"status": status, "closed_at": &now, "billed_at": &now})
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		claimed = true
		return createCallLogTx(tx, entry)
	})
	return claimed, err
}
