package model

import (
	"log"

	"github.com/grouter/grouter/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB

func InitDB() {
	var err error
	DB, err = gorm.Open(postgres.Open(config.C.Database.DSN), &gorm.Config{})
	if err != nil {
		log.Fatalf("failed to connect database: %v", err)
	}
	// Backfill model_name on pre-existing installs before AutoMigrate
	// enforces NOT NULL and the unique index; idempotent
	DB.Exec(`ALTER TABLE provider_models ADD COLUMN IF NOT EXISTS model_name varchar(255)`)
	DB.Exec(`UPDATE provider_models SET model_name = COALESCE(NULLIF(name, ''), upstream_model) WHERE model_name IS NULL OR model_name = ''`)

	// Prepare the previous per-API-key wallet schema for user-owned wallets.
	// These statements are safe both before and after the migration.
	DB.Exec(`ALTER TABLE apikeys ADD COLUMN IF NOT EXISTS user_id bigint`)
	DB.Exec(`ALTER TABLE wallets ADD COLUMN IF NOT EXISTS user_id bigint`)
	DB.Exec(`ALTER TABLE wallets ALTER COLUMN api_key_id DROP NOT NULL`)
	DB.Exec(`ALTER TABLE wallet_transactions ADD COLUMN IF NOT EXISTS user_id bigint`)
	DB.Exec(`ALTER TABLE wallet_transactions ADD COLUMN IF NOT EXISTS note varchar(255)`)
	DB.Exec(`ALTER TABLE redemption_codes ADD COLUMN IF NOT EXISTS redeemed_by_user_id bigint`)
	DB.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS username varchar(64)`)
	DB.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash varchar(128)`)
	DB.Exec(`UPDATE users SET username = CASE WHEN is_admin THEN 'admin' ELSE 'user_' || id::text END WHERE username IS NULL OR username = ''`)
	DB.Exec(`UPDATE users SET password_hash = '' WHERE password_hash IS NULL`)

	if err := migrateModelNamespaces(); err != nil {
		log.Fatalf("failed to migrate model name indexes: %v", err)
	}

	if err = DB.AutoMigrate(&UserGroup{}, &UserGroupModel{}, &User{}, &UserSession{}); err != nil {
		log.Fatalf("failed to migrate users: %v", err)
	}
	adminUser, err := EnsureAdminUser()
	if err != nil {
		log.Fatalf("failed to initialize administrator user: %v", err)
	}
	if err := migrateWalletsToUsers(adminUser.ID); err != nil {
		log.Fatalf("failed to migrate wallets to users: %v", err)
	}

	hadBillingMode := DB.Migrator().HasColumn(&ProviderModel{}, "billing_mode")
	// Runtime profiles/routes were folded into provider_models/model_routes.
	// Keep the legacy session columns nullable while an existing installation
	// is migrated; new sessions only use provider_model_id.
	if DB.Migrator().HasTable("sandbox_sessions") && DB.Migrator().HasColumn("sandbox_sessions", "runtime_profile_id") {
		DB.Exec(`ALTER TABLE sandbox_sessions ALTER COLUMN runtime_profile_id DROP NOT NULL`)
	}
	err = DB.AutoMigrate(&Provider{}, &ProviderModel{}, &ApiKey{}, &CallLog{}, &Wallet{}, &RedemptionCode{}, &WalletTransaction{}, &ModelRoute{}, &ModelRouteMember{}, &Service{}, &ServiceRoute{}, &ServiceRouteMember{}, &Setting{}, &GenerationTask{}, &BrowserSession{}, &SandboxSession{})
	if err != nil {
		log.Fatalf("failed to migrate database: %v", err)
	}
	// Runtime profiles can produce several model rows for one provider. Ensure
	// the legacy public_model index has its partial form before importing them.
	if err := migrateProviderModelIndexes(); err != nil {
		log.Fatalf("failed to migrate provider model indexes: %v", err)
	}
	if err := migrateRuntimeConfigsToModels(); err != nil {
		log.Fatalf("failed to migrate runtime configurations into models: %v", err)
	}
	if !hadBillingMode {
		// Existing direct ElevenLabs rows obtain exact usage from the
		// character-cost response header.
		if err := DB.Exec(`
			UPDATE provider_models AS pm
			SET billing_mode = ?,
			    credit_price_micro_usd_per_k =
			      CASE WHEN pm.credit_price_micro_usd_per_k = 0 THEN 100000
			           ELSE pm.credit_price_micro_usd_per_k END,
			    audio_price_micro_usd = 0,
			    audio_price_micro_usd_per_second = 0
			FROM providers AS p
			WHERE pm.provider_id = p.id
			  AND p.type = ?
			  AND pm.model_type = ?
		`, BillingModeProviderCredits, ProviderTypeElevenLabs, ModelTypeAudio).Error; err != nil {
			log.Fatalf("failed to initialize ElevenLabs credit billing: %v", err)
		}
		// fal's Eleven v3 endpoint does not return usage, but its published
		// price is $0.10 per 1K input characters. Convert existing rows once;
		// operators can still select another billing mode afterwards.
		if err := DB.Exec(`
			UPDATE provider_models AS pm
			SET billing_mode = ?,
			    credit_price_micro_usd_per_k =
			      CASE WHEN pm.credit_price_micro_usd_per_k = 0 THEN 100000
			           ELSE pm.credit_price_micro_usd_per_k END,
			    audio_price_micro_usd = 0,
			    audio_price_micro_usd_per_second = 0
			FROM providers AS p
			WHERE pm.provider_id = p.id
			  AND p.type = ?
			  AND pm.model_type = ?
			  AND LOWER(pm.upstream_model) LIKE 'fal-ai/elevenlabs/tts/eleven-v3%'
		`, BillingModeInputCharacters, ProviderTypeFal, ModelTypeAudio).Error; err != nil {
			log.Fatalf("failed to initialize fal Eleven v3 character billing: %v", err)
		}
	}
	if err := FailStaleGenerationTasks(); err != nil {
		log.Printf("warning: failed to clean up stale generation tasks: %v", err)
	}
	if _, err := ensureWallet(DB, adminUser.ID); err != nil {
		log.Fatalf("failed to initialize administrator wallet: %v", err)
	}
	if err := migrateSecretEncryption(); err != nil {
		log.Fatalf("failed to encrypt stored secrets: %v", err)
	}
	if err := migrateLegacyProviderModels(); err != nil {
		log.Fatalf("failed to migrate legacy provider models: %v", err)
	}
	if err := migrateLegacyRoutes(); err != nil {
		log.Fatalf("failed to migrate legacy routes: %v", err)
	}
	if err := migrateLegacyServices(); err != nil {
		log.Fatalf("failed to migrate services: %v", err)
	}
	log.Println("database connected and migrated")
}

func migrateWalletsToUsers(adminUserID int) error {
	if DB.Migrator().HasTable("apikeys") {
		if err := DB.Exec(`UPDATE apikeys SET user_id = ? WHERE user_id IS NULL OR user_id = 0`, adminUserID).Error; err != nil {
			return err
		}
	}
	if !DB.Migrator().HasTable("wallets") {
		return nil
	}

	type walletSummary struct {
		ID      int
		Balance int64
	}
	var summary walletSummary
	if err := DB.Raw(`SELECT COALESCE(MIN(id), 0) AS id, COALESCE(SUM(balance_micro_usd), 0) AS balance FROM wallets WHERE user_id IS NULL OR user_id = 0`).Scan(&summary).Error; err != nil {
		return err
	}
	if summary.ID == 0 {
		return nil
	}
	if err := DB.Exec(`UPDATE wallets SET user_id = ?, balance_micro_usd = ?, updated_at = NOW() WHERE id = ?`, adminUserID, summary.Balance, summary.ID).Error; err != nil {
		return err
	}
	if DB.Migrator().HasTable("wallet_transactions") {
		if err := DB.Exec(`UPDATE wallet_transactions SET wallet_id = ?, user_id = ? WHERE user_id IS NULL OR user_id = 0`, summary.ID, adminUserID).Error; err != nil {
			return err
		}
	}
	if DB.Migrator().HasTable("redemption_codes") {
		if err := DB.Exec(`UPDATE redemption_codes SET redeemed_by_user_id = ? WHERE redeemed_at IS NOT NULL AND redeemed_by_user_id IS NULL`, adminUserID).Error; err != nil {
			return err
		}
	}
	return DB.Exec(`DELETE FROM wallets WHERE (user_id IS NULL OR user_id = 0) AND id <> ?`, summary.ID).Error
}
