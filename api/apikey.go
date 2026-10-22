package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func ListApiKeys(c *gin.Context) {
	// Workspace views are always self-scoped: admins see the same page as
	// everyone else, listing only their own keys
	apiKeys, err := model.GetApiKeys(c.GetInt("user_id"), false)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": apiKeys})
}

func GetApiKey(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	apiKey, err := model.GetApiKeyByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "API key not found"})
		return
	}
	if !c.GetBool("is_admin") && apiKey.UserID != c.GetInt("user_id") {
		c.JSON(http.StatusNotFound, gin.H{"error": "API key not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": apiKey})
}

type CreateApiKeyRequest struct {
	Name          string     `json:"name" binding:"required,max=128"`
	LimitMicroUSD int64      `json:"limit_micro_usd" binding:"gte=0"`
	ExpiredAt     *time.Time `json:"expired_at"`
	Scope         string     `json:"scope"` // inference (default) or management
}

func CreateApiKey(c *gin.Context) {
	var req CreateApiKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	if req.ExpiredAt != nil && !req.ExpiredAt.After(time.Now()) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expired_at must be in the future"})
		return
	}

	if req.Scope == "" {
		req.Scope = model.ApiKeyScopeInference
	}
	if !model.IsValidApiKeyScope(req.Scope) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "scope must be inference, management or admin"})
		return
	}
	if req.Scope == model.ApiKeyScopeAdmin {
		// Only administrators signed in to the console may mint admin keys; a
		// management key cannot escalate itself
		user, err := model.GetUserByID(c.GetInt("user_id"))
		if err != nil || !user.IsAdmin || c.GetString("session_token") == "" {
			c.JSON(http.StatusForbidden, gin.H{"error": "only administrators can create admin keys, from the console"})
			return
		}
	}

	apiKey := &model.ApiKey{
		Name:          req.Name,
		UserID:        c.GetInt("user_id"),
		Key:           model.GenerateApiKey(),
		LimitMicroUSD: req.LimitMicroUSD,
		ExpiredAt:     req.ExpiredAt,
		Scope:         req.Scope,
	}
	if err := model.CreateApiKey(apiKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": apiKey})
}

type UpdateApiKeyRequest struct {
	Name   *string `json:"name"`
	Status *int    `json:"status"`
}

func UpdateApiKey(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	apiKey, err := model.GetApiKeyByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "API key not found"})
		return
	}
	if !c.GetBool("is_admin") && apiKey.UserID != c.GetInt("user_id") {
		c.JSON(http.StatusNotFound, gin.H{"error": "API key not found"})
		return
	}

	var req UpdateApiKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.Name != nil {
		apiKey.Name = *req.Name
	}
	if req.Status != nil {
		apiKey.Status = *req.Status
	}

	if err := model.UpdateApiKey(apiKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": apiKey})
}

func DeleteApiKey(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	apiKey, err := model.GetApiKeyByID(id)
	if err != nil || (!c.GetBool("is_admin") && apiKey.UserID != c.GetInt("user_id")) {
		c.JSON(http.StatusNotFound, gin.H{"error": "API key not found"})
		return
	}
	if err := model.DeleteApiKey(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}
