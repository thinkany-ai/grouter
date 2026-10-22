package model

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/grouter/grouter/config"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrCreditConflict        = errors.New("idempotency key already used with different credit details")
	ErrInvalidCredit         = errors.New("invalid credit amount or balance overflow")
	ErrInsufficientBalance   = errors.New("wallet balance is insufficient")
	ErrRedemptionCodeInvalid = errors.New("redemption code is invalid")
	ErrRedemptionCodeUsed    = errors.New("redemption code has already been redeemed")
)

const (
	WalletTransactionRedemption    = "redemption"
	WalletTransactionUsage         = "usage"
	WalletTransactionAdminCredit   = "admin_credit"
	WalletTransactionFilterIncome  = "income"
	WalletTransactionFilterExpense = "expense"
)

type Wallet struct {
	ID              int       `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID          int       `json:"user_id" gorm:"uniqueIndex;not null"`
	LegacyApiKeyID  *int      `json:"-" gorm:"column:api_key_id"`
	BalanceMicroUSD int64     `json:"balance_micro_usd" gorm:"not null;default:0"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (Wallet) TableName() string { return "wallets" }

type WalletTransaction struct {
	CreditRequestKey     *string   `json:"-" gorm:"size:64;uniqueIndex"`
	ID                   int       `json:"id" gorm:"primaryKey;autoIncrement"`
	WalletID             int       `json:"wallet_id" gorm:"index;not null"`
	UserID               int       `json:"user_id" gorm:"index;not null"`
	ApiKeyID             int       `json:"api_key_id" gorm:"index;not null"`
	Type                 string    `json:"type" gorm:"size:32;index;not null"`
	AmountMicroUSD       int64     `json:"amount_micro_usd" gorm:"not null"`
	BalanceAfterMicroUSD int64     `json:"balance_after_micro_usd" gorm:"not null"`
	CallLogID            *int      `json:"call_log_id,omitempty" gorm:"uniqueIndex"`
	RedemptionCodeID     *int      `json:"redemption_code_id,omitempty" gorm:"uniqueIndex"`
	Note                 string    `json:"note" gorm:"size:255"`
	CreatedAt            time.Time `json:"created_at" gorm:"index"`
	// ApiKeyName is joined in for display; empty when the key was deleted
	ApiKeyName string `json:"api_key_name,omitempty" gorm:"->;-:migration"`
}

func (WalletTransaction) TableName() string { return "wallet_transactions" }

type RedemptionCode struct {
	ID                 int        `json:"id" gorm:"primaryKey;autoIncrement"`
	CodeHash           string     `json:"-" gorm:"size:64;uniqueIndex;not null"`
	CodeCiphertext     string     `json:"-" gorm:"type:text"`
	CodePreview        string     `json:"code_preview" gorm:"size:32;not null"`
	AmountMicroUSD     int64      `json:"amount_micro_usd" gorm:"not null"`
	Status             int        `json:"status" gorm:"not null;default:1"` // 1=available, 0=disabled
	RedeemedByApiKeyID *int       `json:"redeemed_by_api_key_id" gorm:"index"`
	RedeemedByUserID   *int       `json:"redeemed_by_user_id" gorm:"index"`
	RedeemedAt         *time.Time `json:"redeemed_at"`
	CreatedAt          time.Time  `json:"created_at"`

	// Code is decrypted only for unredeemed codes returned to administrators;
	// it is never persisted as plaintext.
	Code string `json:"code,omitempty" gorm:"-"`
}

func (RedemptionCode) TableName() string { return "redemption_codes" }

func normalizeRedemptionCode(code string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
}

func hashRedemptionCode(code string) string {
	sum := sha256.Sum256([]byte(normalizeRedemptionCode(code)))
	return hex.EncodeToString(sum[:])
}

func redemptionEncryptionSecret() string {
	if config.C.Security.EncryptionKey != "" {
		return config.C.Security.EncryptionKey
	}
	// Backward-compatible fallback for deployments that have not added the
	// security section yet. New installations receive a dedicated key.
	return config.C.Admin.Key
}

func encryptRedemptionCode(code string) (string, error) {
	return encryptValue(code, redemptionEncryptionSecret())
}

func decryptRedemptionCode(ciphertext string) (string, error) {
	return decryptValue(ciphertext, redemptionEncryptionSecret())
}

func encryptValue(plaintext, secret string) (string, error) {
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func decryptValue(encoded, secret string) (string, error) {
	sealed, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(sealed) < gcm.NonceSize() {
		return "", errors.New("redemption code ciphertext is too short")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func generateRedemptionCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	raw := strings.ToUpper(hex.EncodeToString(b))
	return "GR-" + raw[0:6] + "-" + raw[6:12] + "-" + raw[12:18] + "-" + raw[18:24], nil
}

func ensureWallet(tx *gorm.DB, userID int) (*Wallet, error) {
	wallet := &Wallet{UserID: userID}
	if err := tx.Where("user_id = ?", userID).FirstOrCreate(wallet).Error; err != nil {
		return nil, err
	}
	return wallet, nil
}

func GetWalletByUserID(userID int) (*Wallet, error) {
	return ensureWallet(DB, userID)
}

func ListWalletTransactions(userID int, filter string, limit, offset int) ([]WalletTransaction, int64, error) {
	var transactions []WalletTransaction
	query := DB.Model(&WalletTransaction{}).Where("wallet_transactions.user_id = ?", userID)
	switch filter {
	case WalletTransactionFilterIncome:
		query = query.Where("wallet_transactions.amount_micro_usd > 0")
	case WalletTransactionFilterExpense:
		query = query.Where("wallet_transactions.amount_micro_usd < 0")
	case WalletTransactionRedemption, WalletTransactionUsage, WalletTransactionAdminCredit:
		query = query.Where("wallet_transactions.type = ?", filter)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Select("wallet_transactions.*, apikeys.name AS api_key_name").
		Joins("LEFT JOIN apikeys ON apikeys.id = wallet_transactions.api_key_id").
		Order("wallet_transactions.id DESC").Limit(limit).Offset(offset).Find(&transactions).Error
	return transactions, total, err
}

func CreateRedemptionCode(amountMicroUSD int64) (*RedemptionCode, error) {
	code, err := generateRedemptionCode()
	if err != nil {
		return nil, err
	}
	ciphertext, err := encryptRedemptionCode(code)
	if err != nil {
		return nil, fmt.Errorf("encrypt redemption code: %w", err)
	}
	record := &RedemptionCode{
		CodeHash:       hashRedemptionCode(code),
		CodeCiphertext: ciphertext,
		CodePreview:    code[:9] + "••••••••••••",
		AmountMicroUSD: amountMicroUSD,
		Status:         1,
		Code:           code,
	}
	if err := DB.Create(record).Error; err != nil {
		return nil, err
	}
	return record, nil
}

func ListRedemptionCodes() ([]RedemptionCode, error) {
	var codes []RedemptionCode
	if err := DB.Order("id DESC").Find(&codes).Error; err != nil {
		return nil, err
	}
	for i := range codes {
		if codes[i].RedeemedAt != nil || codes[i].CodeCiphertext == "" {
			continue
		}
		code, err := decryptRedemptionCode(codes[i].CodeCiphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt redemption code %d: %w", codes[i].ID, err)
		}
		codes[i].Code = code
	}
	return codes, nil
}

func Redeem(userID int, rawCode string) (*Wallet, error) {
	var result Wallet
	err := DB.Transaction(func(tx *gorm.DB) error {
		var code RedemptionCode
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("code_hash = ?", hashRedemptionCode(rawCode)).First(&code).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrRedemptionCodeInvalid
			}
			return err
		}
		if code.Status != 1 {
			return ErrRedemptionCodeInvalid
		}
		if code.RedeemedAt != nil {
			return ErrRedemptionCodeUsed
		}

		wallet, err := ensureWallet(tx, userID)
		if err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(wallet, wallet.ID).Error; err != nil {
			return err
		}
		wallet.BalanceMicroUSD += code.AmountMicroUSD
		if err := tx.Save(wallet).Error; err != nil {
			return err
		}

		now := time.Now()
		code.RedeemedAt = &now
		code.RedeemedByUserID = &userID
		code.CodeCiphertext = ""
		if err := tx.Save(&code).Error; err != nil {
			return err
		}
		codeID := code.ID
		if err := tx.Create(&WalletTransaction{
			WalletID:             wallet.ID,
			UserID:               userID,
			Type:                 WalletTransactionRedemption,
			AmountMicroUSD:       code.AmountMicroUSD,
			BalanceAfterMicroUSD: wallet.BalanceMicroUSD,
			RedemptionCodeID:     &codeID,
		}).Error; err != nil {
			return err
		}
		result = *wallet
		return nil
	})
	return &result, err
}

func CreditWallet(userID int, amountMicroUSD int64, note string) (*Wallet, error) {
	return creditWallet(userID, amountMicroUSD, note, nil)
}

// CreditWalletOnce serializes credits against the wallet and records the request
// identity in the same PostgreSQL transaction as the balance and ledger entry.
func CreditWalletOnce(userID int, amountMicroUSD int64, note, requestKey string) (*Wallet, error) {
	if strings.TrimSpace(requestKey) == "" {
		return nil, ErrInvalidCredit
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", userID, requestKey)))
	key := hex.EncodeToString(sum[:])
	return creditWallet(userID, amountMicroUSD, note, &key)
}

func creditWallet(userID int, amountMicroUSD int64, note string, requestKey *string) (*Wallet, error) {
	if amountMicroUSD <= 0 {
		return nil, ErrInvalidCredit
	}
	note = strings.TrimSpace(note)
	var result Wallet
	err := DB.Transaction(func(tx *gorm.DB) error {
		wallet, err := ensureWallet(tx, userID)
		if err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(wallet, wallet.ID).Error; err != nil {
			return err
		}
		if requestKey != nil {
			var previous WalletTransaction
			err := tx.Where("credit_request_key = ?", *requestKey).First(&previous).Error
			if err == nil {
				if previous.AmountMicroUSD != amountMicroUSD || previous.Note != note {
					return ErrCreditConflict
				}
				result = *wallet
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if wallet.BalanceMicroUSD > math.MaxInt64-amountMicroUSD {
			return ErrInvalidCredit
		}
		wallet.BalanceMicroUSD += amountMicroUSD
		if err := tx.Save(wallet).Error; err != nil {
			return err
		}
		if err := tx.Create(&WalletTransaction{
			CreditRequestKey:     requestKey,
			WalletID:             wallet.ID,
			UserID:               userID,
			Type:                 WalletTransactionAdminCredit,
			AmountMicroUSD:       amountMicroUSD,
			BalanceAfterMicroUSD: wallet.BalanceMicroUSD,
			Note:                 strings.TrimSpace(note),
		}).Error; err != nil {
			return err
		}
		result = *wallet
		return nil
	})
	return &result, err
}
