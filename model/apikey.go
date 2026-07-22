package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"gorm.io/gorm"
)

var (
	ErrApiKeyExpired       = errors.New("API key has expired")
	ErrApiKeyLimitExceeded = errors.New("API key spending limit exceeded")
)

type ApiKey struct {
	ID            int        `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID        int        `json:"user_id" gorm:"index;not null"`
	Name          string     `json:"name" gorm:"size:128;not null"`
	Key           string     `json:"key" gorm:"size:128;uniqueIndex;not null"` // sk-xxx
	Status        int        `json:"status" gorm:"default:1"`                  // 1=enabled, 0=disabled
	ExpiredAt     *time.Time `json:"expired_at"`                               // nil = never expires
	LimitMicroUSD int64      `json:"limit_micro_usd" gorm:"default:0"`         // 0 = unlimited
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	SpentMicroUSD         int64      `json:"spent_micro_usd" gorm:"->;-:migration"`
	LastUsedAt            *time.Time `json:"last_used_at" gorm:"->;-:migration"`
	WalletBalanceMicroUSD int64      `json:"wallet_balance_micro_usd" gorm:"->;-:migration"`
}

func (ApiKey) TableName() string {
	return "apikeys"
}

func GenerateApiKey() string {
	b := make([]byte, 24)
	rand.Read(b)
	return "sk-" + hex.EncodeToString(b)
}

func AuthenticateApiKey(key string) (*ApiKey, error) {
	var apiKey ApiKey
	err := DB.Where("key = ? AND status = 1", key).First(&apiKey).Error
	if err != nil {
		return nil, err
	}
	if apiKey.ExpiredAt != nil && apiKey.ExpiredAt.Before(time.Now()) {
		return nil, ErrApiKeyExpired
	}
	return &apiKey, nil
}

func ValidateApiKey(key string) (*ApiKey, error) {
	apiKey, err := AuthenticateApiKey(key)
	if err != nil {
		return nil, err
	}
	if apiKey.LimitMicroUSD > 0 {
		var spent int64
		if err := DB.Model(&CallLog{}).
			Where("api_key_id = ?", apiKey.ID).
			Select("COALESCE(SUM(charged_micro_usd), 0)").
			Scan(&spent).Error; err != nil {
			return nil, err
		}
		if spent >= apiKey.LimitMicroUSD {
			return nil, ErrApiKeyLimitExceeded
		}
	}
	wallet, err := GetWalletByUserID(apiKey.UserID)
	if err != nil {
		return nil, err
	}
	if wallet.BalanceMicroUSD <= 0 {
		return nil, ErrInsufficientBalance
	}
	return apiKey, nil
}

func GetApiKeys(userID int, isAdmin bool) ([]ApiKey, error) {
	var apiKeys []ApiKey
	query := DB.Model(&ApiKey{}).
		Select("apikeys.*, COALESCE(SUM(call_logs.charged_micro_usd), 0) AS spent_micro_usd, MAX(call_logs.created_at) AS last_used_at, COALESCE(MAX(wallets.balance_micro_usd), 0) AS wallet_balance_micro_usd").
		Joins("LEFT JOIN call_logs ON call_logs.api_key_id = apikeys.id").
		Joins("LEFT JOIN wallets ON wallets.user_id = apikeys.user_id")
	if !isAdmin {
		query = query.Where("apikeys.user_id = ?", userID)
	}
	err := query.
		Group("apikeys.id").
		Order("last_used_at DESC NULLS LAST, apikeys.created_at DESC").
		Scan(&apiKeys).Error
	return apiKeys, err
}

func GetAllApiKeys() ([]ApiKey, error) { return GetApiKeys(0, true) }

func GetApiKeyByID(id int) (*ApiKey, error) {
	var apiKey ApiKey
	err := DB.First(&apiKey, id).Error
	if err != nil {
		return nil, err
	}
	return &apiKey, nil
}

func CreateApiKey(a *ApiKey) error {
	if a.Key == "" {
		a.Key = GenerateApiKey()
	}
	if a.UserID == 0 {
		admin, err := EnsureAdminUser()
		if err != nil {
			return err
		}
		a.UserID = admin.ID
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(a).Error; err != nil {
			return err
		}
		_, err := ensureWallet(tx, a.UserID)
		return err
	})
}

func UpdateApiKey(a *ApiKey) error {
	return DB.Save(a).Error
}

func DeleteApiKey(id int) error {
	return DB.Delete(&ApiKey{}, id).Error
}
