package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/grouter/grouter/config"
)

// secretPrefix marks values that are encrypted at rest with the configured
// security.encryption_key. Values without the prefix are stored as plaintext
// (deployments that have not configured an encryption key).
const secretPrefix = "enc:v1:"

var errEncryptionKeyMissing = errors.New("stored secret is encrypted but security.encryption_key is not configured")

func secretEncryptionEnabled() bool {
	return config.C.Security.EncryptionKey != ""
}

func isEncryptedSecret(value string) bool {
	return strings.HasPrefix(value, secretPrefix)
}

// encryptSecret encrypts a plaintext secret for storage. It is a no-op when no
// encryption key is configured, or when the value is empty or already encrypted.
func encryptSecret(plain string) (string, error) {
	if plain == "" || !secretEncryptionEnabled() || isEncryptedSecret(plain) {
		return plain, nil
	}
	ciphertext, err := encryptValue(plain, config.C.Security.EncryptionKey)
	if err != nil {
		return "", err
	}
	return secretPrefix + ciphertext, nil
}

// decryptSecret returns the plaintext for a stored secret. Plaintext values
// (no prefix) pass through unchanged so unmigrated rows keep working.
func decryptSecret(stored string) (string, error) {
	if !isEncryptedSecret(stored) {
		return stored, nil
	}
	if !secretEncryptionEnabled() {
		return "", errEncryptionKeyMissing
	}
	plain, err := decryptValue(strings.TrimPrefix(stored, secretPrefix), config.C.Security.EncryptionKey)
	if err != nil {
		return "", fmt.Errorf("failed to decrypt stored secret (was security.encryption_key changed?): %w", err)
	}
	return plain, nil
}

// HashApiKey returns the deterministic lookup hash for a gateway API key.
// Keys are 24 random bytes, so an unsalted SHA-256 is not brute-forceable.
func HashApiKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// migrateSecretEncryption encrypts pre-existing plaintext provider keys and
// gateway API keys once an encryption key is configured, and backfills the
// API key lookup hashes. Idempotent; runs at startup.
func migrateSecretEncryption() error {
	if !secretEncryptionEnabled() {
		var encrypted int64
		DB.Model(&Provider{}).Where("key LIKE ?", secretPrefix+"%").Count(&encrypted)
		var encryptedKeys int64
		DB.Model(&ApiKey{}).Where("key LIKE ?", secretPrefix+"%").Count(&encryptedKeys)
		var encryptedServices int64
		DB.Model(&Service{}).Where("key LIKE ?", secretPrefix+"%").Count(&encryptedServices)
		if encrypted+encryptedKeys+encryptedServices > 0 {
			log.Printf("WARNING: %d stored secrets are encrypted but security.encryption_key is not configured; restore the original key or re-enter the affected provider/API/service keys", encrypted+encryptedKeys+encryptedServices)
		}
		return nil
	}

	type secretRow struct {
		ID      int
		Key     string
		KeyHash string
	}

	var providers []secretRow
	if err := DB.Raw(`SELECT id, key FROM providers WHERE key <> '' AND key NOT LIKE ?`, secretPrefix+"%").Scan(&providers).Error; err != nil {
		return err
	}
	for _, r := range providers {
		stored, err := encryptSecret(r.Key)
		if err != nil {
			return fmt.Errorf("failed to encrypt provider %d key: %w", r.ID, err)
		}
		if err := DB.Exec(`UPDATE providers SET key = ? WHERE id = ?`, stored, r.ID).Error; err != nil {
			return err
		}
	}
	if len(providers) > 0 {
		log.Printf("encrypted %d provider API keys at rest", len(providers))
	}

	var services []secretRow
	if err := DB.Raw(`SELECT id, key FROM services WHERE key <> '' AND key NOT LIKE ?`, secretPrefix+"%").Scan(&services).Error; err != nil {
		return err
	}
	for _, r := range services {
		stored, err := encryptSecret(r.Key)
		if err != nil {
			return fmt.Errorf("failed to encrypt service %d key: %w", r.ID, err)
		}
		if err := DB.Exec(`UPDATE services SET key = ? WHERE id = ?`, stored, r.ID).Error; err != nil {
			return err
		}
	}
	if len(services) > 0 {
		log.Printf("encrypted %d service API keys at rest", len(services))
	}

	var apiKeys []secretRow
	if err := DB.Raw(`SELECT id, key, COALESCE(key_hash, '') AS key_hash FROM apikeys WHERE key <> '' AND (key NOT LIKE ? OR COALESCE(key_hash, '') = '')`, secretPrefix+"%").Scan(&apiKeys).Error; err != nil {
		return err
	}
	migrated := 0
	for _, r := range apiKeys {
		plain, err := decryptSecret(r.Key)
		if err != nil {
			log.Printf("WARNING: cannot decrypt apikey %d to backfill its lookup hash: %v", r.ID, err)
			continue
		}
		stored, err := encryptSecret(plain)
		if err != nil {
			return fmt.Errorf("failed to encrypt apikey %d: %w", r.ID, err)
		}
		hash := HashApiKey(plain)
		if stored == r.Key && hash == r.KeyHash {
			continue
		}
		if err := DB.Exec(`UPDATE apikeys SET key = ?, key_hash = ? WHERE id = ?`, stored, hash, r.ID).Error; err != nil {
			return err
		}
		migrated++
	}
	if migrated > 0 {
		log.Printf("encrypted %d gateway API keys at rest", migrated)
	}
	return nil
}
