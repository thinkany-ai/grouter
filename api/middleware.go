package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func SessionAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractBearerToken(c)
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			c.Abort()
			return
		}
		user, err := model.AuthenticateSession(token)
		if err != nil || user == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "session is invalid or expired"})
			c.Abort()
			return
		}
		c.Set("session_token", token)
		c.Set("user_id", user.ID)
		c.Set("user_name", user.Name)
		c.Set("is_admin", user.IsAdmin)
		c.Set("current_user", user)
		if err := setUserAccessPolicy(c, user.ID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load user access policy"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// AccountAuth admits a browser session or a management-scope API key, for the
// account API that users may script: their API keys, wallet and logs.
func AccountAuth() gin.HandlerFunc {
	session := SessionAuth()
	return func(c *gin.Context) {
		token := extractBearerToken(c)
		if token == "" || strings.HasPrefix(token, "gr-session-") {
			session(c)
			return
		}
		apiKey, err := model.AuthenticateManagementApiKey(token)
		if errors.Is(err, model.ErrApiKeyScope) {
			c.JSON(http.StatusForbidden, gin.H{"error": "this endpoint requires a management API key"})
			c.Abort()
			return
		}
		if err != nil || apiKey == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired API key"})
			c.Abort()
			return
		}
		// is_admin stays false: a management key acts only on its own account
		c.Set("token_id", apiKey.ID)
		c.Set("user_id", apiKey.UserID)
		c.Next()
	}
}

func AdminOnly() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !c.GetBool("is_admin") {
			c.JSON(http.StatusForbidden, gin.H{"error": "administrator access required"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// TokenAuth validates API keys for the relay endpoints. Keys arrive as
// "Authorization: Bearer" (OpenAI clients) or "x-api-key" (Anthropic clients).
func TokenAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := extractBearerToken(c)
		if key == "" {
			key = strings.TrimSpace(c.GetHeader("x-api-key"))
		}
		if key == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": map[string]string{"message": "missing API key", "type": "invalid_request_error"}})
			c.Abort()
			return
		}
		token, err := model.ValidateApiKey(key)
		if errors.Is(err, model.ErrApiKeyLimitExceeded) {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": map[string]string{"message": "API key spending limit exceeded", "type": "insufficient_quota"}})
			c.Abort()
			return
		}
		if errors.Is(err, model.ErrInsufficientBalance) {
			c.JSON(http.StatusPaymentRequired, gin.H{"error": map[string]string{"message": "wallet balance is insufficient", "type": "insufficient_balance"}})
			c.Abort()
			return
		}
		if errors.Is(err, model.ErrApiKeyScope) {
			c.JSON(http.StatusForbidden, gin.H{"error": map[string]string{"message": "management API keys cannot call model endpoints", "type": "permission_error"}})
			c.Abort()
			return
		}
		if err != nil || token == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": map[string]string{"message": "invalid or expired API key", "type": "invalid_request_error"}})
			c.Abort()
			return
		}
		c.Set("token_id", token.ID)
		c.Set("token_name", token.Name)
		c.Set("user_id", token.UserID)
		if err := setUserAccessPolicy(c, token.UserID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": map[string]string{"message": "failed to load user access policy", "type": "server_error"}})
			c.Abort()
			return
		}
		c.Next()
	}
}

func setUserAccessPolicy(c *gin.Context, userID int) error {
	policy, err := model.GetUserAccessPolicy(userID)
	if err != nil {
		return err
	}
	c.Set("direct_model_access", policy.IsAdmin)
	c.Set("model_access_restricted", policy.Restricted)
	c.Set("allowed_models", policy.AllowedModels)
	c.Set("user_group_id", policy.UserGroupID)
	c.Set("user_group_name", policy.UserGroupName)
	c.Set("user_group_markup_bps", policy.MarkupBPS)
	return nil
}

func requestAllowsModel(c *gin.Context, name string) bool {
	if !c.GetBool("model_access_restricted") {
		return true
	}
	allowed, ok := c.Get("allowed_models")
	if !ok {
		return false
	}
	models, ok := allowed.(map[string]bool)
	return ok && model.AllowListPermits(models, name)
}

func extractBearerToken(c *gin.Context) string {
	auth := c.GetHeader("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return strings.TrimSpace(auth)
}
