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
		if err != nil || token == nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": map[string]string{"message": "invalid or expired API key", "type": "invalid_request_error"}})
			c.Abort()
			return
		}
		c.Set("token_id", token.ID)
		c.Set("token_name", token.Name)
		c.Set("user_id", token.UserID)
		c.Next()
	}
}

func extractBearerToken(c *gin.Context) string {
	auth := c.GetHeader("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	return strings.TrimSpace(auth)
}
