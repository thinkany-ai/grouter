package model

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Setting is a server-side key/value store for instance-level configuration
// managed from the admin UI (as opposed to env.toml, which requires a restart).
type Setting struct {
	ID        int       `json:"id" gorm:"primaryKey;autoIncrement"`
	Key       string    `json:"key" gorm:"size:64;not null;uniqueIndex"`
	Value     string    `json:"value" gorm:"type:text;not null"`
	UpdatedAt time.Time `json:"updated_at"`
}

const (
	settingKeyStorage          = "storage"
	settingKeyDefaultUserGroup = "default_user_group_id"
)

// GetDefaultUserGroupID returns the group new users join when created
// without one; 0 means they stay ungrouped.
func GetDefaultUserGroupID() (int, error) {
	raw, err := getSetting(settingKeyDefaultUserGroup)
	if err != nil || raw == "" {
		return 0, err
	}
	id, err := strconv.Atoi(raw)
	if err != nil {
		return 0, nil
	}
	return id, nil
}

// SetDefaultUserGroupID makes a group the default for new users; 0 clears it.
func SetDefaultUserGroupID(id int) error {
	if id == 0 {
		return saveSetting(settingKeyDefaultUserGroup, "")
	}
	return saveSetting(settingKeyDefaultUserGroup, strconv.Itoa(id))
}

// StorageConfig is the S3-compatible object storage used to rehost generated
// images. A config is considered enabled when Endpoint and Bucket are set.
// SecretAccessKey is encrypted at rest when security.encryption_key is set.
type StorageConfig struct {
	Endpoint        string `json:"endpoint"`          // e.g. https://<account>.r2.cloudflarestorage.com
	Region          string `json:"region"`            // e.g. auto / us-east-1
	Bucket          string `json:"bucket"`            // bucket name
	AccessKeyID     string `json:"access_key_id"`     // S3 access key id
	SecretAccessKey string `json:"secret_access_key"` // S3 secret access key
	PublicBaseURL   string `json:"public_base_url"`   // public origin serving the bucket, e.g. https://img.example.com
	PathPrefix      string `json:"path_prefix"`       // optional key prefix, e.g. grouter
}

// Enabled reports whether the config is complete enough to rehost images.
func (s *StorageConfig) Enabled() bool {
	return s != nil && s.Endpoint != "" && s.Bucket != "" && s.AccessKeyID != "" && s.SecretAccessKey != "" && s.PublicBaseURL != ""
}

func getSetting(key string) (string, error) {
	var s Setting
	if err := DB.Where("key = ?", key).First(&s).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return s.Value, nil
}

func saveSetting(key, value string) error {
	res := DB.Model(&Setting{}).Where("key = ?", key).Update("value", value)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return DB.Create(&Setting{Key: key, Value: value}).Error
	}
	return nil
}

// GetStorageConfig returns the stored storage config with the secret
// decrypted, or an empty config when none has been saved yet.
func GetStorageConfig() (*StorageConfig, error) {
	raw, err := getSetting(settingKeyStorage)
	if err != nil {
		return nil, err
	}
	cfg := &StorageConfig{}
	if raw == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), cfg); err != nil {
		return nil, err
	}
	secret, err := decryptSecret(cfg.SecretAccessKey)
	if err != nil {
		return nil, err
	}
	cfg.SecretAccessKey = secret
	return cfg, nil
}

// SaveStorageConfig normalizes and persists the storage config, encrypting
// the secret at rest.
func SaveStorageConfig(cfg *StorageConfig) error {
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	cfg.PublicBaseURL = strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	cfg.PathPrefix = strings.Trim(strings.TrimSpace(cfg.PathPrefix), "/")
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)

	encrypted, err := encryptSecret(cfg.SecretAccessKey)
	if err != nil {
		return err
	}
	stored := *cfg
	stored.SecretAccessKey = encrypted
	raw, err := json.Marshal(&stored)
	if err != nil {
		return err
	}
	return saveSetting(settingKeyStorage, string(raw))
}
