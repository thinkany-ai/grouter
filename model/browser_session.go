package model

import (
	"time"

	"gorm.io/gorm"
)

const (
	BrowserSessionActive  = "active"
	BrowserSessionClosed  = "closed"
	BrowserSessionFailed  = "failed"
	BrowserSessionExpired = "expired"
)

// BrowserSession binds a caller-facing session id to one concrete cloud
// browser provider. Provider routing happens only when the session is created;
// every later operation stays on this row's provider and upstream session.
// Connection URLs are intentionally not persisted because they carry
// credentials and can be recovered from Browserbase using UpstreamSessionID.
type BrowserSession struct {
	ID                string     `json:"id" gorm:"primaryKey;size:64"`
	UserID            int        `json:"-" gorm:"index;not null"`
	ApiKeyID          int        `json:"-" gorm:"index;not null"`
	ApiKeyName        string     `json:"-" gorm:"size:128"`
	Model             string     `json:"model" gorm:"size:255;not null"`
	RouteName         string     `json:"-" gorm:"size:255"`
	ProviderModelID   int        `json:"-" gorm:"index;not null"`
	ProviderID        int        `json:"-" gorm:"index;not null"`
	ProviderName      string     `json:"provider" gorm:"size:128"`
	UpstreamSessionID string     `json:"-" gorm:"size:255;index;not null"`
	Status            string     `json:"status" gorm:"size:16;index;not null"`
	PageVersion       int        `json:"page_version" gorm:"not null;default:0"`
	CurrentURL        string     `json:"url,omitempty" gorm:"type:text"`
	CurrentTitle      string     `json:"title,omitempty" gorm:"type:text"`
	ExpiresAt         time.Time  `json:"expires_at" gorm:"index;not null"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ClosedAt          *time.Time `json:"closed_at,omitempty"`
}

func (BrowserSession) TableName() string { return "browser_sessions" }

func CreateBrowserSession(session *BrowserSession) error {
	return DB.Create(session).Error
}

func GetBrowserSessionForUser(id string, userID int) (*BrowserSession, error) {
	var session BrowserSession
	if err := DB.Where("id = ? AND user_id = ?", id, userID).First(&session).Error; err != nil {
		return nil, err
	}
	if session.Status == BrowserSessionActive && time.Now().After(session.ExpiresAt) {
		_ = DB.Model(&session).Update("status", BrowserSessionExpired).Error
		session.Status = BrowserSessionExpired
	}
	return &session, nil
}

func UpdateBrowserSessionPage(id string, userID, pageVersion int, url, title string) error {
	result := DB.Model(&BrowserSession{}).
		Where("id = ? AND user_id = ? AND status = ?", id, userID, BrowserSessionActive).
		Updates(map[string]any{"page_version": pageVersion, "current_url": url, "current_title": title})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func CloseBrowserSession(id string, userID int, status string) error {
	now := time.Now()
	result := DB.Model(&BrowserSession{}).
		Where("id = ? AND user_id = ? AND status = ?", id, userID, BrowserSessionActive).
		Updates(map[string]any{"status": status, "closed_at": &now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
