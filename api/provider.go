package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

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

// ProviderTestOutcome is the console's in-dialog connectivity test, recorded
// on save so the provider list shows it without testing upstream again.
type ProviderTestOutcome struct {
	Success   bool   `json:"success"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error"`
}

func recordTestOutcome(p *model.Provider, outcome *ProviderTestOutcome) error {
	if outcome == nil {
		return nil
	}
	return model.RecordProviderTest(p, time.Now(), outcome.Success, outcome.LatencyMs, outcome.Error)
}

type CreateProviderRequest struct {
	Name                     string               `json:"name" binding:"required"`
	DisplayName              string               `json:"display_name"`
	Type                     int                  `json:"type" binding:"required"`
	APIType                  string               `json:"api_type"`
	Key                      string               `json:"key"`
	BaseURL                  string               `json:"base_url"`
	Models                   []string             `json:"models"`
	TestModel                string               `json:"test_model"`
	TestModelType            string               `json:"test_model_type"`
	Priority                 int                  `json:"priority"`
	Weight                   int                  `json:"weight"`
	OpenRouterOrder          []string             `json:"openrouter_order"`
	OpenRouterOnly           []string             `json:"openrouter_only"`
	OpenRouterIgnore         []string             `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool                `json:"openrouter_allow_fallbacks"`
	TestResult               *ProviderTestOutcome `json:"test_result"`
}

func CreateProvider(c *gin.Context) {
	var req CreateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !model.IsModelProviderType(req.Type) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported model provider type"})
		return
	}
	if strings.TrimSpace(req.Key) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}
	if err := model.ValidateProviderName(req.Name, 0); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	apiType := req.APIType
	if apiType == "" {
		apiType = model.APITypeOpenAI
	}

	p := &model.Provider{
		Name:                     strings.TrimSpace(req.Name),
		DisplayName:              req.DisplayName,
		Type:                     req.Type,
		APIType:                  apiType,
		Key:                      req.Key,
		BaseURL:                  req.BaseURL,
		Models:                   req.Models,
		TestModel:                strings.TrimSpace(req.TestModel),
		TestModelType:            req.TestModelType,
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
	if err := recordTestOutcome(p, req.TestResult); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p.Safe()})
}

type UpdateProviderRequest struct {
	Name        *string  `json:"name"`
	DisplayName *string  `json:"display_name"`
	Type        *int     `json:"type"`
	APIType     *string  `json:"api_type"`
	Key         *string  `json:"key"`
	BaseURL     *string  `json:"base_url"`
	Models      []string `json:"models"`
	TestModel   *string  `json:"test_model"`
	// LowBalanceThreshold is left alone when omitted and cleared by null
	LowBalanceThreshold      json.RawMessage      `json:"low_balance_threshold"`
	TestModelType            *string              `json:"test_model_type"`
	Status                   *int                 `json:"status"`
	Priority                 *int                 `json:"priority"`
	Weight                   *int                 `json:"weight"`
	OpenRouterOrder          []string             `json:"openrouter_order"`
	OpenRouterOnly           []string             `json:"openrouter_only"`
	OpenRouterIgnore         []string             `json:"openrouter_ignore"`
	OpenRouterAllowFallbacks *bool                `json:"openrouter_allow_fallbacks"`
	TestResult               *ProviderTestOutcome `json:"test_result"`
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
		// Renaming changes every "provider/model" id of this provider's models
		if err := model.ValidateProviderName(*req.Name, p.ID); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		p.Name = strings.TrimSpace(*req.Name)
	}
	if req.DisplayName != nil {
		p.DisplayName = *req.DisplayName
	}
	if req.Type != nil {
		p.Type = *req.Type
	}
	if !model.IsModelProviderType(p.Type) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported model provider type"})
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
	if req.TestModel != nil {
		p.TestModel = strings.TrimSpace(*req.TestModel)
	}
	if len(req.LowBalanceThreshold) > 0 {
		var threshold *float64
		if err := json.Unmarshal(req.LowBalanceThreshold, &threshold); err != nil || (threshold != nil && *threshold < 0) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "low_balance_threshold must be a non-negative number or null"})
			return
		}
		p.LowBalanceThreshold = threshold
	}
	if req.TestModelType != nil {
		p.TestModelType = *req.TestModelType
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
	if strings.TrimSpace(p.Key) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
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
	if err := recordTestOutcome(p, req.TestResult); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": p.Safe()})
}

func DeleteProvider(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteProvider(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}
