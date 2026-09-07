package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func ListProviders(c *gin.Context) {
	providers, err := model.GetAllProviders()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	safe := make([]model.SafeProvider, 0, len(providers))
	for i := range providers {
		if model.IsModelProviderType(providers[i].Type) {
			safe = append(safe, providers[i].Safe())
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": safe})
}

func GetProvider(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	p, err := model.GetProviderByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "provider not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p.Safe()})
}

type CreateProviderRequest struct {
	Name                     string   `json:"name" binding:"required"`
	DisplayName              string   `json:"display_name"`
	Type                     int      `json:"type" binding:"required"`
	APIType                  string   `json:"api_type"`
	Key                      string   `json:"key"`
	BaseURL                  string   `json:"base_url"`
	Models                   []string `json:"models"`
	Priority                 int      `json:"priority"`
	Weight                   int      `json:"weight"`
	OpenRouterOrder          []string `json:"openrouter_order"`
	OpenRouterOnly           []string `json:"openrouter_only"`
	OpenRouterIgnore         []string `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool    `json:"openrouter_allow_fallbacks"`
}

func CreateProvider(c *gin.Context) {
	var req CreateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !model.IsModelProviderType(req.Type) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "service endpoints must be configured in the Services tab"})
		return
	}
	if req.Type != model.ProviderTypeSearXNG && strings.TrimSpace(req.Key) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}
	if req.Type == model.ProviderTypeSearXNG && strings.TrimSpace(req.BaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_url is required for SearXNG"})
		return
	}
	if (req.Type == model.ProviderTypeCFSandbox || req.Type == model.ProviderTypeBoxLite) && strings.TrimSpace(req.BaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_url is required for this remote runtime provider"})
		return
	}

	apiType := req.APIType
	if apiType == "" {
		apiType = model.APITypeOpenAI
	}

	p := &model.Provider{
		Name:                     req.Name,
		DisplayName:              req.DisplayName,
		Type:                     req.Type,
		APIType:                  apiType,
		Key:                      req.Key,
		BaseURL:                  req.BaseURL,
		Models:                   req.Models,
		Priority:                 req.Priority,
		Weight:                   req.Weight,
		OpenRouterOrder:          req.OpenRouterOrder,
		OpenRouterOnly:           req.OpenRouterOnly,
		OpenRouterIgnore:         req.OpenRouterIgnore,
		OpenRouterAllowFallbacks: req.OpenRouterAllowFallbacks,
	}
	if err := model.CreateProvider(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if err := model.SyncLegacyProviderModels(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p.Safe()})
}

type UpdateProviderRequest struct {
	Name                     *string  `json:"name"`
	DisplayName              *string  `json:"display_name"`
	Type                     *int     `json:"type"`
	APIType                  *string  `json:"api_type"`
	Key                      *string  `json:"key"`
	BaseURL                  *string  `json:"base_url"`
	Models                   []string `json:"models"`
	Status                   *int     `json:"status"`
	Priority                 *int     `json:"priority"`
	Weight                   *int     `json:"weight"`
	OpenRouterOrder          []string `json:"openrouter_order"`
	OpenRouterOnly           []string `json:"openrouter_only"`
	OpenRouterIgnore         []string `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool    `json:"openrouter_allow_fallbacks"`
}

func UpdateProvider(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	p, err := model.GetProviderByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "provider not found"})
		return
	}

	var req UpdateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.Name != nil {
		p.Name = *req.Name
	}
	if req.DisplayName != nil {
		p.DisplayName = *req.DisplayName
	}
	if req.Type != nil {
		p.Type = *req.Type
	}
	if !model.IsModelProviderType(p.Type) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "service endpoints must be configured in the Services tab"})
		return
	}
	if req.APIType != nil {
		p.APIType = *req.APIType
	}
	if req.Key != nil {
		p.Key = *req.Key
	}
	if req.BaseURL != nil {
		p.BaseURL = *req.BaseURL
	}
	if req.Models != nil {
		p.Models = req.Models
	}
	if req.Status != nil {
		p.Status = *req.Status
	}
	if req.Priority != nil {
		p.Priority = *req.Priority
	}
	if req.Weight != nil {
		p.Weight = *req.Weight
	}
	if req.OpenRouterOrder != nil {
		p.OpenRouterOrder = req.OpenRouterOrder
	}
	if req.OpenRouterOnly != nil {
		p.OpenRouterOnly = req.OpenRouterOnly
	}
	if req.OpenRouterIgnore != nil {
		p.OpenRouterIgnore = req.OpenRouterIgnore
	}
	if req.OpenRouterAllowFallbacks != nil {
		p.OpenRouterAllowFallbacks = req.OpenRouterAllowFallbacks
	}
	if p.Type != model.ProviderTypeSearXNG && strings.TrimSpace(p.Key) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}
	if p.Type == model.ProviderTypeSearXNG && strings.TrimSpace(p.BaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_url is required for SearXNG"})
		return
	}
	if (p.Type == model.ProviderTypeCFSandbox || p.Type == model.ProviderTypeBoxLite) && strings.TrimSpace(p.BaseURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_url is required for this remote runtime provider"})
		return
	}

	if err := model.UpdateProvider(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if req.Models != nil {
		if err := model.SyncLegacyProviderModels(p); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": p.Safe()})
}

func DeleteProvider(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	active, err := model.ProviderHasActiveRuntimeSessions(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if active {
		c.JSON(http.StatusConflict, gin.H{"error": "provider has active sandbox or browser sessions"})
		return
	}
	if err := model.DeleteProvider(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}
