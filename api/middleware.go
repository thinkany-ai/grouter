package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/config"
	"github.com/grouter/grouter/model"
)

// AdminAuth validates the admin API key
func AdminAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := extractBearerToken(c)
		if key == "" || key != config.C.Admin.Key {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid admin key"})
			c.Abort()
			return
		}
		c.Next()
	}
}

// TokenAuth validates user API tokens for relay endpoints
func TokenAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		key := extractBearerToken(c)
		if key == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": map[string]string{
					"message": "missing API key",
					"type":    "invalid_request_error",
				},
			})
			c.Abort()
			return
		}

		token, err := model.ValidateToken(key)
		if err != nil || token == nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": map[string]string{
					"message": "invalid or expired API key",
					"type":    "invalid_request_error",
				},
			})
			c.Abort()
			return
		}

		c.Set("token_id", token.ID)
		c.Set("token_name", token.Name)
		c.Next()
	}
}

// CheckAuth verifies admin key without requiring middleware
func CheckAuth(c *gin.Context) {
	key := extractBearerToken(c)
	if key == "" || key != config.C.Admin.Key {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid admin key"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

func extractBearerToken(c *gin.Context) string {
	auth := c.GetHeader("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	return auth
}
