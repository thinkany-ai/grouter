package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/grouter/grouter/config"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const sessionDuration = 30 * 24 * time.Hour

var ErrInvalidCredentials = errors.New("invalid username or password")

type User struct {
	ID           int        `json:"id" gorm:"primaryKey;autoIncrement"`
	Name         string     `json:"name" gorm:"size:128;not null"`
	Username     string     `json:"username" gorm:"size:64;uniqueIndex;not null"`
	PasswordHash string     `json:"-" gorm:"size:128;not null"`
	TokenHash    string     `json:"-" gorm:"size:64;uniqueIndex;not null"` // legacy user-token identity
	TokenPreview string     `json:"-" gorm:"size:32;not null"`
	Status       int        `json:"status" gorm:"not null;default:1"`
	IsAdmin      bool       `json:"is_admin" gorm:"index;not null;default:false"`
	UserGroupID  *int       `json:"user_group_id" gorm:"index"`
	UserGroup    *UserGroup `json:"user_group,omitempty" gorm:"constraint:OnUpdate:CASCADE,OnDelete:SET NULL;"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`

	// Where the account came from: "console" (an administrator), "api" (the
	// management API) or "system" (the bootstrap administrator). Empty on
	// accounts created before this was recorded.
	CreatedVia        string `json:"created_via" gorm:"size:16"`
	CreatedByUserID   *int   `json:"created_by_user_id"`
	CreatedByApiKeyID *int   `json:"created_by_api_key_id"` // nil via the console or the static admin.token

	CreatedByUsername     string `json:"created_by_username,omitempty" gorm:"->;-:migration"`
	CreatedByApiKeyName   string `json:"created_by_api_key_name,omitempty" gorm:"->;-:migration"`
	WalletBalanceMicroUSD int64  `json:"wallet_balance_micro_usd" gorm:"->;-:migration"`
}

type UserSession struct {
	ID        int       `json:"id" gorm:"primaryKey;autoIncrement"`
	UserID    int       `json:"user_id" gorm:"index;not null"`
	TokenHash string    `json:"-" gorm:"size:64;uniqueIndex;not null"`
	ExpiresAt time.Time `json:"expires_at" gorm:"index;not null"`
	CreatedAt time.Time `json:"created_at"`
}

func (User) TableName() string        { return "users" }
func (UserSession) TableName() string { return "user_sessions" }

func normalizeUsername(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

func randomToken(prefix string, size int) (string, error) {
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func configuredAdminUsername() string {
	username := normalizeUsername(config.C.Admin.Username)
	if username == "" {
		return "admin"
	}
	return username
}

func buildUser(username, password string, isAdmin bool) (*User, error) {
	username = normalizeUsername(username)
	passwordHash, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	legacyToken, err := randomToken("gr-user-", 24)
	if err != nil {
		return nil, err
	}
	return &User{
		Name:         username,
		Username:     username,
		PasswordHash: passwordHash,
		TokenHash:    hashToken(legacyToken),
		TokenPreview: "",
		Status:       1,
		IsAdmin:      isAdmin,
	}, nil
}

func EnsureAdminUser() (*User, error) {
	adminUsername := configuredAdminUsername()
	var user User
	err := DB.Where("is_admin = ?", true).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		created, buildErr := buildUser(adminUsername, config.C.Admin.Key, true)
		if created != nil {
			created.CreatedVia = UserCreatedViaSystem
		}
		if buildErr != nil {
			return nil, buildErr
		}
		created.Name = "Administrator"
		if createErr := DB.Create(created).Error; createErr != nil {
			return nil, createErr
		}
		return created, nil
	}
	if err != nil {
		return nil, err
	}

	updates := map[string]any{}
	if user.Username != adminUsername {
		updates["username"] = adminUsername
	}
	if user.PasswordHash == "" {
		passwordHash, hashErr := hashPassword(config.C.Admin.Key)
		if hashErr != nil {
			return nil, hashErr
		}
		updates["password_hash"] = passwordHash
	}
	if len(updates) > 0 {
		if err := DB.Model(&user).Updates(updates).Error; err != nil {
			return nil, err
		}
		if username, ok := updates["username"].(string); ok {
			user.Username = username
		}
		if passwordHash, ok := updates["password_hash"].(string); ok {
			user.PasswordHash = passwordHash
		}
	}
	return &user, nil
}

func CreateUser(username, password string, userGroupID *int) (*User, error) {
	return CreateUserWithRole(username, password, userGroupID, false, UserOrigin{})
}

// Account origins recorded on users
const (
	UserCreatedViaConsole = "console"
	UserCreatedViaAPI     = "api"
	UserCreatedViaSystem  = "system"
)

// UserOrigin records who created an account and with which credential.
type UserOrigin struct {
	Via      string
	UserID   *int
	ApiKeyID *int
}

// CreateUserWithRole creates a user who may be an administrator. Only the
// console offers the role; the management API always creates regular users.
func CreateUserWithRole(username, password string, userGroupID *int, isAdmin bool, origin UserOrigin) (*User, error) {
	user, err := buildUser(username, password, isAdmin)
	if err != nil {
		return nil, err
	}
	user.CreatedVia, user.CreatedByUserID, user.CreatedByApiKeyID = origin.Via, origin.UserID, origin.ApiKeyID
	if userGroupID == nil {
		// Every user belongs to a group; unspecified means the default one
		defaultID, err := GetDefaultUserGroupID()
		if err != nil {
			return nil, err
		}
		if defaultID > 0 {
			userGroupID = &defaultID
		}
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if userGroupID != nil {
			var count int64
			if err := tx.Model(&UserGroup{}).Where("id = ?", *userGroupID).Count(&count).Error; err != nil {
				return err
			}
			if count == 0 {
				return gorm.ErrRecordNotFound
			}
			user.UserGroupID = userGroupID
		}
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		_, err := ensureWallet(tx, user.ID)
		return err
	})
	return user, err
}

func ListUsers() ([]User, error) {
	var users []User
	err := DB.Model(&User{}).
		Select(`users.*,
			COALESCE((SELECT balance_micro_usd FROM wallets WHERE wallets.user_id = users.id LIMIT 1), 0) AS wallet_balance_micro_usd,
			COALESCE((SELECT creator.username FROM users AS creator WHERE creator.id = users.created_by_user_id), '') AS created_by_username,
			COALESCE((SELECT apikeys.name FROM apikeys WHERE apikeys.id = users.created_by_api_key_id), '') AS created_by_api_key_name`).
		Preload("UserGroup").
		Order("users.id DESC").
		Find(&users).Error
	return users, err
}

func GetUserByID(id int) (*User, error) {
	var user User
	if err := DB.Preload("UserGroup").First(&user, id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func AuthenticateUser(username, password string) (*User, error) {
	var user User
	if err := DB.Preload("UserGroup").Where("username = ? AND status = 1", normalizeUsername(username)).First(&user).Error; err != nil {
		return nil, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return &user, nil
}

func UpdateUserPassword(userID int, newPassword string) error {
	passwordHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	return DB.Model(&User{}).Where("id = ?", userID).Update("password_hash", passwordHash).Error
}

// DeleteOtherUserSessions revokes every session of the user except the one
// identified by keepToken, so a password change signs out other devices.
func DeleteOtherUserSessions(userID int, keepToken string) error {
	return DB.Where("user_id = ? AND token_hash <> ?", userID, hashToken(keepToken)).Delete(&UserSession{}).Error
}

func CreateUserSession(userID int) (string, error) {
	token, err := randomToken("gr-session-", 32)
	if err != nil {
		return "", err
	}
	session := UserSession{UserID: userID, TokenHash: hashToken(token), ExpiresAt: time.Now().Add(sessionDuration)}
	if err := DB.Create(&session).Error; err != nil {
		return "", err
	}
	return token, nil
}

func AuthenticateSession(token string) (*User, error) {
	var session UserSession
	if err := DB.Where("token_hash = ? AND expires_at > ?", hashToken(token), time.Now()).First(&session).Error; err != nil {
		return nil, err
	}
	var user User
	if err := DB.Preload("UserGroup").Where("id = ? AND status = 1", session.UserID).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func UpdateUserGroup(userID int, userGroupID *int) error {
	var user User
	if err := DB.First(&user, userID).Error; err != nil {
		return err
	}
	if userGroupID != nil {
		var count int64
		if err := DB.Model(&UserGroup{}).Where("id = ?", *userGroupID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return gorm.ErrRecordNotFound
		}
	}
	return DB.Model(&user).Update("user_group_id", userGroupID).Error
}

// ErrLastAdmin protects the install from losing its last administrator.
var ErrLastAdmin = errors.New("at least one active administrator must remain")

// SetUserAdmin grants or revokes the administrator role, refusing to demote
// the last active administrator.
func SetUserAdmin(userID int, isAdmin bool) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, userID).Error; err != nil {
			return err
		}
		if user.IsAdmin && !isAdmin {
			var admins int64
			if err := tx.Model(&User{}).Where("is_admin AND status = 1 AND id <> ?", userID).Count(&admins).Error; err != nil {
				return err
			}
			if admins == 0 {
				return ErrLastAdmin
			}
		}
		return tx.Model(&user).Update("is_admin", isAdmin).Error
	})
}

// SetUserStatus enables (1) or disables (0) a user. Disabling also ends the
// user's sign-in sessions; their API keys stop authenticating immediately.
func SetUserStatus(userID, status int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&User{}).Where("id = ?", userID).Update("status", status)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if status != 1 {
			return tx.Where("user_id = ?", userID).Delete(&UserSession{}).Error
		}
		return nil
	})
}

func DeleteUserSession(token string) error {
	return DB.Where("token_hash = ?", hashToken(token)).Delete(&UserSession{}).Error
}

func FindUsersByUsername(username string) ([]User, error) {
	users := []User{}
	err := DB.Where("username = ?", normalizeUsername(username)).Find(&users).Error
	return users, err
}
