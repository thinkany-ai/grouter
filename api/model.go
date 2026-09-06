package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// ProviderModelRequest configures one atomic model: a concrete provider model
// with its cost prices and optional request defaults.
// Routing (public name, load balancing, selling prices) lives on routes.
type ProviderModelRequest struct {
	ProviderID        int    `json:"provider_id" binding:"required"`
	Name              string `json:"name" binding:"required"` // required, globally unique
	DisplayName       string `json:"display_name"`            // optional human-friendly label
	UpstreamModel     string `json:"upstream_model" binding:"required"`
	EditUpstreamModel string `json:"edit_upstream_model"` // optional image-edit model id

	ModelType                    string `json:"model_type"` // "chat" (default), "image", "video", "audio", "music", "search", "fetch" or "browser"
	InputPriceMicroUSDPerM       int64  `json:"input_price_micro_usd_per_m"`
	OutputPriceMicroUSDPerM      int64  `json:"output_price_micro_usd_per_m"`
	CachedInputPriceMicroUSDPerM int64  `json:"cached_input_price_micro_usd_per_m"`
	ImagePriceMicroUSD           int64  `json:"image_price_micro_usd"`
	VideoPriceMicroUSD           int64  `json:"video_price_micro_usd"`
	VideoPriceMicroUSDPerSecond  int64  `json:"video_price_micro_usd_per_second"`
	AudioPriceMicroUSD           int64  `json:"audio_price_micro_usd"`
	AudioPriceMicroUSDPerSecond  int64  `json:"audio_price_micro_usd_per_second"`
	MusicPriceMicroUSD           int64  `json:"music_price_micro_usd"`
	MusicPriceMicroUSDPerSecond  int64  `json:"music_price_micro_usd_per_second"`
	BillingMode                  string `json:"billing_mode"`
	CreditPriceMicroUSDPerK      int64  `json:"credit_price_micro_usd_per_k"`
	PricingRules                 string `json:"pricing_rules"`
	UpstreamVariants             string `json:"upstream_variants"`
	ExtraParams                  string `json:"extra_params"`
	Status                       *int   `json:"status"`
}

func (r *ProviderModelRequest) normalizedModelType() (string, bool) {
	if r.ModelType == "" {
		return model.ModelTypeChat, true
	}
	return r.ModelType, model.IsValidModelType(r.ModelType)
}

func (r *ProviderModelRequest) normalizedBillingMode(modelType string) (string, bool) {
	mode := r.BillingMode
	if mode == "" {
		mode = model.BillingModeMedia
	}
	if !model.IsValidBillingMode(mode) {
		return mode, false
	}
	if mode != model.BillingModeMedia {
		switch modelType {
		case model.ModelTypeAudio, model.ModelTypeMusic, model.ModelTypeSearch, model.ModelTypeFetch:
		default:
			return mode, false
		}
	}
	return mode, true
}

func ListProviderModels(c *gin.Context) {
	models, err := model.GetAllProviderModels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": models})
}

func CreateProviderModel(c *gin.Context) {
	var req ProviderModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	modelType, ok := req.normalizedModelType()
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_type: " + req.ModelType})
		return
	}
	billingMode, ok := req.normalizedBillingMode(modelType)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid billing_mode for model type: " + req.BillingMode})
		return
	}
	if !validateExtraParams(req.ExtraParams) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "extra_params must be a JSON object"})
		return
	}
	if _, err := validatePricingRules(modelType, req.PricingRules); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := model.ParseUpstreamVariants(req.UpstreamVariants); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	m := &model.ProviderModel{
		ProviderID:                   req.ProviderID,
		Name:                         req.Name,
		DisplayName:                  req.DisplayName,
		UpstreamModel:                req.UpstreamModel,
		EditUpstreamModel:            req.EditUpstreamModel,
		ModelType:                    modelType,
		InputPriceMicroUSDPerM:       req.InputPriceMicroUSDPerM,
		OutputPriceMicroUSDPerM:      req.OutputPriceMicroUSDPerM,
		CachedInputPriceMicroUSDPerM: req.CachedInputPriceMicroUSDPerM,
		ImagePriceMicroUSD:           req.ImagePriceMicroUSD,
		VideoPriceMicroUSD:           req.VideoPriceMicroUSD,
		VideoPriceMicroUSDPerSecond:  req.VideoPriceMicroUSDPerSecond,
		AudioPriceMicroUSD:           req.AudioPriceMicroUSD,
		AudioPriceMicroUSDPerSecond:  req.AudioPriceMicroUSDPerSecond,
		MusicPriceMicroUSD:           req.MusicPriceMicroUSD,
		MusicPriceMicroUSDPerSecond:  req.MusicPriceMicroUSDPerSecond,
		BillingMode:                  billingMode,
		CreditPriceMicroUSDPerK:      req.CreditPriceMicroUSDPerK,
		PricingRules:                 req.PricingRules,
		UpstreamVariants:             req.UpstreamVariants,
		ExtraParams:                  req.ExtraParams,
		Status:                       status,
	}
	if err := model.CreateProviderModel(m); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a model with this name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	m, _ = model.GetProviderModelByID(m.ID)
	c.JSON(http.StatusOK, gin.H{"data": m})
}

func UpdateProviderModel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	m, err := model.GetProviderModelByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "model not found"})
		return
	}
	var req ProviderModelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	modelType, ok := req.normalizedModelType()
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_type: " + req.ModelType})
		return
	}
	billingMode, ok := req.normalizedBillingMode(modelType)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid billing_mode for model type: " + req.BillingMode})
		return
	}
	if !validateExtraParams(req.ExtraParams) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "extra_params must be a JSON object"})
		return
	}
	if _, err := validatePricingRules(modelType, req.PricingRules); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := model.ParseUpstreamVariants(req.UpstreamVariants); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	m.ProviderID, m.UpstreamModel = req.ProviderID, req.UpstreamModel
	m.EditUpstreamModel = req.EditUpstreamModel
	m.Name = req.Name
	m.DisplayName = req.DisplayName
	m.ModelType = modelType
	m.InputPriceMicroUSDPerM, m.OutputPriceMicroUSDPerM = req.InputPriceMicroUSDPerM, req.OutputPriceMicroUSDPerM
	m.CachedInputPriceMicroUSDPerM = req.CachedInputPriceMicroUSDPerM
	m.ImagePriceMicroUSD = req.ImagePriceMicroUSD
	m.VideoPriceMicroUSD = req.VideoPriceMicroUSD
	m.VideoPriceMicroUSDPerSecond = req.VideoPriceMicroUSDPerSecond
	m.AudioPriceMicroUSD = req.AudioPriceMicroUSD
	m.AudioPriceMicroUSDPerSecond = req.AudioPriceMicroUSDPerSecond
	m.MusicPriceMicroUSD = req.MusicPriceMicroUSD
	m.MusicPriceMicroUSDPerSecond = req.MusicPriceMicroUSDPerSecond
	m.BillingMode = billingMode
	m.CreditPriceMicroUSDPerK = req.CreditPriceMicroUSDPerK
	m.PricingRules = req.PricingRules
	m.UpstreamVariants = req.UpstreamVariants
	m.ExtraParams = req.ExtraParams
	if req.Status != nil {
		m.Status = *req.Status
	}
	if err := model.UpdateProviderModel(m); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a model with this name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	m, _ = model.GetProviderModelByID(id)
	c.JSON(http.StatusOK, gin.H{"data": m})
}

func DeleteProviderModel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteProviderModel(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}

// isDuplicateKeyErr reports whether err is a Postgres unique-constraint violation.
func isDuplicateKeyErr(err error) bool {
	return strings.Contains(err.Error(), "duplicate key value violates unique constraint")
}
