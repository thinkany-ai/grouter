package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/config"
	"github.com/grouter/grouter/model"
	"gorm.io/gorm"
)

// AdminTokenAuth is deliberately restricted to the management API. It admits
// the configured admin.token, or an admin-scope API key owned by an active
// administrator — which, unlike the token, can be named, rotated and revoked
// from the console. Neither a login password nor another key scope is accepted.
func AdminTokenAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid admin token"})
			return
		}
		if expected := config.C.Admin.Token; expected != "" {
			gotHash, wantHash := sha256.Sum256([]byte(parts[1])), sha256.Sum256([]byte(expected))
			if subtle.ConstantTimeCompare(gotHash[:], wantHash[:]) == 1 {
				c.Set("admin_token", true)
				c.Next()
				return
			}
		}
		if model.DB == nil {
			// No database to look keys up in: only the configured token works
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid admin token"})
			return
		}
		apiKey, err := model.AuthenticateAdminApiKey(parts[1])
		if err != nil || apiKey == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid admin token"})
			return
		}
		c.Set("admin_token", true)
		c.Set("admin_api_key_id", apiKey.ID)
		c.Next()
	}
}

// Scope reused account handlers to an existing target user, never an implicit
// administrator or a user_id supplied in the request body.
func AdminUserScope() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
			return
		}
		_, err = model.GetUserByID(id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		if err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to load user"})
			return
		}
		c.Set("user_id", id)
		c.Next()
	}
}

var validAdminAPIKey = regexp.MustCompile(`^sk[-_][A-Za-z0-9_-]{32,128}$`)

type AdminCreateApiKeyRequest struct {
	Name          string     `json:"name" binding:"required,max=128"`
	Key           string     `json:"key"`
	LimitMicroUSD int64      `json:"limit_micro_usd" binding:"gte=0"`
	ExpiredAt     *time.Time `json:"expired_at"`
	Scope         string     `json:"scope"` // inference (default) or management
}

func AdminCreateApiKey(c *gin.Context) {
	var req AdminCreateApiKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid API key parameters"})
		return
	}
	if strings.TrimSpace(req.Name) == "" || (req.Key != "" && !validAdminAPIKey.MatchString(req.Key)) || (req.ExpiredAt != nil && !req.ExpiredAt.After(time.Now())) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name, key format, or expiration is invalid"})
		return
	}
	if req.Scope == "" {
		req.Scope = model.ApiKeyScopeInference
	}
	if !model.IsValidApiKeyScope(req.Scope) || req.Scope == model.ApiKeyScopeAdmin {
		// Admin keys are minted only by administrators in the console, never
		// through the API they unlock
		c.JSON(http.StatusBadRequest, gin.H{"error": "scope must be inference or management"})
		return
	}
	key := &model.ApiKey{UserID: c.GetInt("user_id"), Name: strings.TrimSpace(req.Name), Key: req.Key, LimitMicroUSD: req.LimitMicroUSD, ExpiredAt: req.ExpiredAt, Scope: req.Scope}
	if err := model.CreateApiKey(key); err != nil {
		// Database errors may contain the supplied secret; never return them.
		if errors.Is(err, model.ErrApiKeyExists) || isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "API key already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create API key"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": key})
}

func adminTargetKey(c *gin.Context) *model.ApiKey {
	id, err := strconv.Atoi(c.Param("key_id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid API key id"})
		return nil
	}
	key, err := model.GetApiKeyByID(id)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && key.UserID != c.GetInt("user_id")) {
		c.JSON(http.StatusNotFound, gin.H{"error": "API key not found"})
		return nil
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load API key"})
		return nil
	}
	return key
}

type AdminUpdateApiKeyRequest struct {
	Name            *string    `json:"name" binding:"omitempty,min=1,max=128"`
	Status          *int       `json:"status" binding:"omitempty,oneof=0 1"`
	LimitMicroUSD   *int64     `json:"limit_micro_usd" binding:"omitempty,gte=0"`
	ExpiredAt       *time.Time `json:"expired_at"`
	ClearExpiration bool       `json:"clear_expiration"`
}

func AdminUpdateApiKey(c *gin.Context) {
	key := adminTargetKey(c)
	if key == nil {
		return
	}
	var req AdminUpdateApiKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid API key parameters"})
		return
	}
	if (req.Name != nil && strings.TrimSpace(*req.Name) == "") || (req.ExpiredAt != nil && (!req.ExpiredAt.After(time.Now()) || req.ClearExpiration)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid name or expiration"})
		return
	}
	// Update only supplied fields, avoiding stale writes to other key settings.
	updates := map[string]any{}
	if req.Name != nil {
		updates["name"] = strings.TrimSpace(*req.Name)
	}
	if req.Status != nil {
		updates["status"] = *req.Status
	}
	if req.LimitMicroUSD != nil {
		updates["limit_micro_usd"] = *req.LimitMicroUSD
	}
	if req.ExpiredAt != nil {
		updates["expired_at"] = req.ExpiredAt
	}
	if req.ClearExpiration {
		updates["expired_at"] = nil
	}
	if err := model.UpdateApiKeySettings(key.ID, key.UserID, updates); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update API key"})
		return
	}
	key = adminTargetKey(c)
	if key != nil {
		c.JSON(http.StatusOK, gin.H{"data": key})
	}
}

func AdminDeleteApiKey(c *gin.Context) {
	key := adminTargetKey(c)
	if key == nil {
		return
	}
	if err := model.DeleteApiKey(key.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete API key"})
		return
	}
	c.Status(http.StatusNoContent)
}

// Exact lookup for provisioning retries; avoids enumerating all customer data.
func AdminListUsers(c *gin.Context) {
	username := c.Query("username")
	if username == "" {
		ListUsers(c)
		return
	}
	users, err := model.FindUsersByUsername(username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to find user"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": users})
}

// AdminUserPolicy loads the scoped user's group policy, so account handlers
// such as the model catalog answer exactly as they would for that user.
func AdminUserPolicy() gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := setUserAccessPolicy(c, c.GetInt("user_id")); err != nil {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "failed to load user access policy"})
			return
		}
		c.Next()
	}
}

func AdminGetUser(c *gin.Context) {
	user, err := model.GetUserByID(c.GetInt("user_id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": user})
}

type adminUpdateUserRequest struct {
	UserGroupID *int `json:"user_group_id"`
	Status      *int `json:"status"`
}

// AdminUpdateUser changes a user's group and/or status. Omitted fields are
// left unchanged; every user keeps a group, so a null group is not accepted.
func AdminUpdateUser(c *gin.Context) {
	var req adminUpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.UserGroupID == nil && req.Status == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "nothing to update: set user_group_id and/or status"})
		return
	}
	if req.Status != nil && *req.Status != 0 && *req.Status != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be 0 or 1"})
		return
	}
	userID := c.GetInt("user_id")
	if req.UserGroupID != nil {
		if err := model.UpdateUserGroup(userID, req.UserGroupID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "user group not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	if req.Status != nil {
		if err := model.SetUserStatus(userID, *req.Status); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	AdminGetUser(c)
}

// AdminGetUserUsage summarizes a user's charged usage per model over the last
// `days` days (default 30, at most 366).
func AdminGetUserUsage(c *gin.Context) {
	days, err := strconv.Atoi(c.DefaultQuery("days", "30"))
	if err != nil || days <= 0 {
		days = 30
	}
	if days > 366 {
		days = 366
	}
	since := time.Now().AddDate(0, 0, -days)
	usage, err := model.GetUserUsage(c.GetInt("user_id"), since)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var total model.ModelUsage
	for _, u := range usage {
		total.Requests += u.Requests
		total.Successes += u.Successes
		total.PromptTokens += u.PromptTokens
		total.CompletionTokens += u.CompletionTokens
		total.ChargedMicroUSD += u.ChargedMicroUSD
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"since":             since,
		"days":              days,
		"requests":          total.Requests,
		"successes":         total.Successes,
		"prompt_tokens":     total.PromptTokens,
		"completion_tokens": total.CompletionTokens,
		"charged_micro_usd": total.ChargedMicroUSD,
		"models":            usage,
	}})
}
