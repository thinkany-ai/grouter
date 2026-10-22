package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

var (
	ErrApiKeyExists        = errors.New("API key already exists")
	ErrApiKeyExpired       = errors.New("API key has expired")
	ErrApiKeyLimitExceeded = errors.New("API key spending limit exceeded")
	ErrApiKeyScope         = errors.New("API key scope does not allow this endpoint")
)

// API key scopes: inference keys call the /api/v1 model endpoints, management
// keys call the account API (keys, wallet, logs), and admin keys call the
// server-to-server user management API (/api/admin). None can do another's
// job, so a leaked inference key cannot mint keys or redeem codes. Admin keys
// belong to administrators only and stop working if the owner loses that role.
const (
	ApiKeyScopeInference  = "inference"
	ApiKeyScopeManagement = "management"
	ApiKeyScopeAdmin      = "admin"
)

func IsValidApiKeyScope(scope string) bool {
	return scope == ApiKeyScopeInference || scope == ApiKeyScopeManagement || scope == ApiKeyScopeAdmin
}

type ApiKey struct {
	ID            int        `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID        int        `json:"user_id" gorm:"index;not null"`
	Name          string     `json:"name" gorm:"size:128;not null"`
	Key           string     `json:"key" gorm:"size:256;uniqueIndex;not null"` // sk-xxx, encrypted at rest when security.encryption_key is set
	KeyHash       string     `json:"-" gorm:"size:64;index"`                   // SHA-256 of the plaintext key, used for lookups
	Status        int        `json:"status" gorm:"default:1"`                  // 1=enabled, 0=disabled
	ExpiredAt     *time.Time `json:"expired_at"`                               // nil = never expires
	LimitMicroUSD int64      `json:"limit_micro_usd" gorm:"default:0"`         // 0 = unlimited
	Scope         string     `json:"scope" gorm:"size:16;not null;default:inference"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`

	SpentMicroUSD         int64      `json:"spent_micro_usd" gorm:"->;-:migration"`
	LastUsedAt            *time.Time `json:"last_used_at" gorm:"->;-:migration"`
	WalletBalanceMicroUSD int64      `json:"wallet_balance_micro_usd" gorm:"->;-:migration"`

	plainKey string `gorm:"-"` // holds the plaintext across save hooks
}

func (ApiKey) TableName() string {
	return "apikeys"
}

func GenerateApiKey() string {
	b := make([]byte, 24)
	rand.Read(b)
	return "sk-" + hex.EncodeToString(b)
}

func (a *ApiKey) BeforeSave(tx *gorm.DB) error {
	if a.Key != "" && !isEncryptedSecret(a.Key) {
		a.KeyHash = HashApiKey(a.Key)
	}
	a.plainKey = a.Key
	stored, err := encryptSecret(a.Key)
	if err != nil {
		return err
	}
	a.Key = stored
	return nil
}

// AfterSave restores the plaintext key so callers (e.g. the create-key API
// response the user copies from) never see the ciphertext.
func (a *ApiKey) AfterSave(tx *gorm.DB) error {
	if a.plainKey != "" {
		a.Key = a.plainKey
		a.plainKey = ""
	}
	return nil
}

func (a *ApiKey) AfterFind(tx *gorm.DB) error {
	plain, err := decryptSecret(a.Key)
	if err != nil {
		return fmt.Errorf("apikey %d (%s): %w", a.ID, a.Name, err)
	}
	a.Key = plain
	return nil
}

func AuthenticateApiKey(key string) (*ApiKey, error) {
	var apiKey ApiKey
	err := DB.Where("(key = ? OR key_hash = ?) AND status = 1", key, HashApiKey(key)).First(&apiKey).Error
	if err != nil {
		return nil, err
	}
	if apiKey.ExpiredAt != nil && apiKey.ExpiredAt.Before(time.Now()) {
		return nil, ErrApiKeyExpired
	}
	// A disabled user's keys stop working along with their sign-in
	var active int64
	if err := DB.Model(&User{}).Where("id = ? AND status = 1", apiKey.UserID).Count(&active).Error; err != nil {
		return nil, err
	}
	if active == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &apiKey, nil
}

// AuthenticateManagementApiKey resolves a key for the account API; it skips
// the spending checks because managing an account must work at zero balance.
func AuthenticateManagementApiKey(key string) (*ApiKey, error) {
	apiKey, err := AuthenticateApiKey(key)
	if err != nil {
		return nil, err
	}
	if apiKey.Scope != ApiKeyScopeManagement {
		return nil, ErrApiKeyScope
	}
	return apiKey, nil
}

// AuthenticateAdminApiKey resolves a key for the user management API: an
// admin-scope key whose owner is still an active administrator.
func AuthenticateAdminApiKey(key string) (*ApiKey, error) {
	apiKey, err := AuthenticateApiKey(key)
	if err != nil {
		return nil, err
	}
	if apiKey.Scope != ApiKeyScopeAdmin {
		return nil, ErrApiKeyScope
	}
	var admins int64
	if err := DB.Model(&User{}).Where("id = ? AND is_admin", apiKey.UserID).Count(&admins).Error; err != nil {
		return nil, err
	}
	if admins == 0 {
		return nil, ErrApiKeyScope
	}
	return apiKey, nil
}

func ValidateApiKey(key string) (*ApiKey, error) {
	apiKey, err := AuthenticateApiKey(key)
	if err != nil {
		return nil, err
	}
	if apiKey.Scope == ApiKeyScopeManagement || apiKey.Scope == ApiKeyScopeAdmin {
		return nil, ErrApiKeyScope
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
	if err != nil {
		return nil, err
	}
	// Scan bypasses the AfterFind hook, so decrypt explicitly
	for i := range apiKeys {
		plain, err := decryptSecret(apiKeys[i].Key)
		if err != nil {
			return nil, fmt.Errorf("apikey %d (%s): %w", apiKeys[i].ID, apiKeys[i].Name, err)
		}
		apiKeys[i].Key = plain
	}
	return apiKeys, nil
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
		// Encryption uses random nonces, so ciphertext uniqueness alone cannot
		// prevent importing the same plaintext key for two different users.
		hash := HashApiKey(a.Key)
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", hash).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&ApiKey{}).Where("key_hash = ? OR key = ?", hash, a.Key).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrApiKeyExists
		}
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

// UpdateApiKeySettings leaves the encrypted key and owner untouched.
func UpdateApiKeySettings(id, userID int, updates map[string]any) error {
	return DB.Model(&ApiKey{}).Where("id = ? AND user_id = ?", id, userID).Updates(updates).Error
}
