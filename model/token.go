package model

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

type Token struct {
	ID        int        `json:"id" gorm:"primaryKey;autoIncrement"`
	Name      string     `json:"name" gorm:"size:128;not null"`
	Key       string     `json:"key" gorm:"size:128;uniqueIndex;not null"` // sk-xxx
	Status    int        `json:"status" gorm:"default:1"`                  // 1=enabled, 0=disabled
	ExpiredAt *time.Time `json:"expired_at"`                               // nil = never expires
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (Token) TableName() string {
	return "tokens"
}

func GenerateTokenKey() string {
	b := make([]byte, 24)
	rand.Read(b)
	return "sk-" + hex.EncodeToString(b)
}

func ValidateToken(key string) (*Token, error) {
	var token Token
	err := DB.Where("key = ? AND status = 1", key).First(&token).Error
	if err != nil {
		return nil, err
	}
	if token.ExpiredAt != nil && token.ExpiredAt.Before(time.Now()) {
		return nil, err
	}
	return &token, nil
}

func GetAllTokens() ([]Token, error) {
	var tokens []Token
	err := DB.Order("id ASC").Find(&tokens).Error
	return tokens, err
}

func GetTokenByID(id int) (*Token, error) {
	var token Token
	err := DB.First(&token, id).Error
	if err != nil {
		return nil, err
	}
	return &token, nil
}

func CreateToken(t *Token) error {
	if t.Key == "" {
		t.Key = GenerateTokenKey()
	}
	return DB.Create(t).Error
}

func UpdateToken(t *Token) error {
	return DB.Save(t).Error
}

func DeleteToken(id int) error {
	return DB.Delete(&Token{}, id).Error
}
