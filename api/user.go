package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"gorm.io/gorm"
)

var validUsername = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{1,63}$`)

func ListUsers(c *gin.Context) {
	users, err := model.ListUsers()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": users})
}

type CreateUserRequest struct {
	Username string `json:"username" binding:"required,min=2,max=64"`
	Password string `json:"password" binding:"required,min=6,max=72"`
	// UserGroupID is optional; without one the user joins the default group
	UserGroupID *int `json:"user_group_id"`
	// IsAdmin is honored only from the console; the management API always
	// creates regular users so an integration cannot mint administrators
	IsAdmin bool `json:"is_admin"`
}

func CreateUser(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !validUsername.MatchString(req.Username) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username must be 2-64 characters and use only letters, numbers, dot, underscore, or hyphen"})
		return
	}
	if req.IsAdmin && c.GetBool("admin_token") {
		c.JSON(http.StatusForbidden, gin.H{"error": "administrators can only be created from the console"})
		return
	}
	user, err := model.CreateUserWithRole(req.Username, req.Password, req.UserGroupID, req.IsAdmin, userOrigin(c))
	if err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "username is already in use"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "user group not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": user})
}

type UpdateUserGroupRequest struct {
	UserGroupID *int `json:"user_group_id"`
}

func UpdateUserGroup(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	var req UpdateUserGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.UserGroupID == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "user_group_id is required: every user belongs to a group"})
		return
	}
	if err := model.UpdateUserGroup(userID, req.UserGroupID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user or user group not found"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	user, err := model.GetUserByID(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": user})
}

type CreditUserRequest struct {
	AmountMicroUSD int64  `json:"amount_micro_usd" binding:"required,gt=0"`
	Note           string `json:"note" binding:"max=255"`
}

func CreditUser(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	if _, err := model.GetUserByID(userID); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}
	var req CreditUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var wallet *model.Wallet
	if c.GetBool("admin_token") {
		key := c.GetHeader("Idempotency-Key")
		if len(key) == 0 || len(key) > 128 || strings.TrimSpace(key) != key {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Idempotency-Key (1-128 characters) is required"})
			return
		}
		wallet, err = model.CreditWalletOnce(userID, req.AmountMicroUSD, req.Note, key)
	} else {
		wallet, err = model.CreditWallet(userID, req.AmountMicroUSD, req.Note)
	}
	if errors.Is(err, model.ErrCreditConflict) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if errors.Is(err, model.ErrInvalidCredit) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": wallet})
}

type UpdateUserRoleRequest struct {
	IsAdmin *bool `json:"is_admin" binding:"required"`
}

// UpdateUserRole grants or revokes the administrator role from the console.
// Administrators cannot change their own role, and the last one cannot be
// demoted, so the console can never be left without an administrator.
func UpdateUserRole(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}
	var req UpdateUserRoleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "is_admin is required"})
		return
	}
	if userID == c.GetInt("user_id") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "you cannot change your own role"})
		return
	}
	if err := model.SetUserAdmin(userID, *req.IsAdmin); err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		case errors.Is(err, model.ErrLastAdmin):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}
	user, err := model.GetUserByID(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": user})
}

// userOrigin describes the credential creating a user: an administrator's
// console session, an admin-scope API key (attributed to its owner), or the
// static admin.token.
func userOrigin(c *gin.Context) model.UserOrigin {
	if !c.GetBool("admin_token") {
		userID := c.GetInt("user_id")
		return model.UserOrigin{Via: model.UserCreatedViaConsole, UserID: &userID}
	}
	origin := model.UserOrigin{Via: model.UserCreatedViaAPI}
	if keyID := c.GetInt("admin_api_key_id"); keyID > 0 {
		origin.ApiKeyID = &keyID
		if key, err := model.GetApiKeyByID(keyID); err == nil {
			origin.UserID = &key.UserID
		}
	}
	return origin
}
