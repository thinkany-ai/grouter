package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"github.com/grouter/grouter/relay"
)

// ProviderModelRequest configures one atomic model: a concrete provider model
// with its cost prices and optional request defaults.
// Routing (public name, load balancing, selling prices) lives on routes.
type ProviderModelRequest struct {
	ProviderID        int    `json:"provider_id" binding:"required"`
	Name              string `json:"name" binding:"required"` // required, globally unique
	DisplayName       string `json:"display_name"`            // optional human-friendly label
	UpstreamModel     string `json:"upstream_model"`
	EditUpstreamModel string `json:"edit_upstream_model"` // optional image-edit model id

	ModelType                    string `json:"model_type"` // includes provider-backed tools and stateful runtimes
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
	InputModalities              string `json:"input_modalities"`
	ContextLength                int64  `json:"context_length"`
	MaxOutputTokens              int64  `json:"max_output_tokens"`
	Status                       *int   `json:"status"`
}

// normalizedSpecs validates the advertised model specs.
func (r *ProviderModelRequest) normalizedSpecs() (string, error) {
	if r.ContextLength < 0 || r.MaxOutputTokens < 0 {
		return "", fmt.Errorf("context_length and max_output_tokens must not be negative")
	}
	if r.ContextLength > 0 && r.MaxOutputTokens > r.ContextLength {
		return "", fmt.Errorf("max_output_tokens cannot exceed context_length")
	}
	return model.NormalizeInputModalities(r.InputModalities)
}

func (r *ProviderModelRequest) normalizedModelType() (string, bool) {
	if r.ModelType == "" {
		return model.ModelTypeChat, true
	}
	return r.ModelType, model.IsGenerationModelType(r.ModelType)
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
		case model.ModelTypeAudio, model.ModelTypeMusic:
		default:
			return mode, false
		}
	}
	return mode, true
}

func upstreamModelRequired(modelType string) bool { return model.IsGenerationModelType(modelType) }
func providerSupportsModelType(providerType int, modelType string) bool {
	return model.IsModelProviderType(providerType) && model.IsGenerationModelType(modelType)
}

func validateProviderModelBinding(providerID int, modelType, upstreamModel string) error {
	provider, err := model.GetProviderByID(providerID)
	if err != nil {
		return fmt.Errorf("provider not found")
	}
	if !providerSupportsModelType(provider.Type, modelType) {
		return fmt.Errorf("provider %s does not support %s models", model.ProviderTypeName(provider.Type), modelType)
	}
	if upstreamModelRequired(modelType) && strings.TrimSpace(upstreamModel) == "" {
		return fmt.Errorf("upstream_model is required for %s models", modelType)
	}
	return nil
}

func ListProviderModels(c *gin.Context) {
	models, err := model.GetAllProviderModels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	filtered := make([]model.ProviderModel, 0, len(models))
	for _, item := range models {
		if model.IsGenerationModelType(item.ModelType) && model.IsModelProviderType(item.Provider.Type) {
			filtered = append(filtered, item)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": filtered})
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
	if err := validateProviderModelBinding(req.ProviderID, modelType, req.UpstreamModel); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
	inputModalities, err := req.normalizedSpecs()
	if err != nil {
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
		InputModalities:              inputModalities,
		ContextLength:                req.ContextLength,
		MaxOutputTokens:              req.MaxOutputTokens,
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
	if err := validateProviderModelBinding(req.ProviderID, modelType, req.UpstreamModel); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
	inputModalities, err := req.normalizedSpecs()
	if err != nil {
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
	m.InputModalities, m.ContextLength, m.MaxOutputTokens = inputModalities, req.ContextLength, req.MaxOutputTokens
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

// SetProviderModelStatus enables or disables a model from the list switch
// without resubmitting its whole configuration.
func SetProviderModelStatus(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	var req struct {
		Status *int `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (*req.Status != 0 && *req.Status != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be 0 or 1"})
		return
	}
	if _, err := model.GetProviderModelByID(id); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "model not found"})
		return
	}
	if err := model.SetProviderModelStatus(id, *req.Status); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "updated"})
}

// modelHealthWindow is how far back route-editor latency figures look.
const modelHealthWindow = time.Hour

// ModelHealth reports, per atomic model id, recent median latencies from the
// call logs and the live circuit-breaker state, so operators can order route
// members by cost and speed and see which are cooling down.
func ModelHealth(c *gin.Context) {
	stats, err := model.GetModelLatencyStats(time.Now().Add(-modelHealthWindow))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	type entry struct {
		model.ModelLatencyStats
		Breaker *relay.MemberHealth `json:"breaker,omitempty"`
	}
	out := map[int]*entry{}
	for _, s := range stats {
		out[s.ProviderModelID] = &entry{ModelLatencyStats: s}
	}
	for id, h := range relay.MemberHealthSnapshot() {
		h := h
		if out[id] == nil {
			out[id] = &entry{ModelLatencyStats: model.ModelLatencyStats{ProviderModelID: id}}
		}
		out[id].Breaker = &h
	}
	c.JSON(http.StatusOK, gin.H{"data": out, "window_seconds": int(modelHealthWindow.Seconds())})
}

// isDuplicateKeyErr reports whether err is a Postgres unique-constraint violation.
func isDuplicateKeyErr(err error) bool {
	return strings.Contains(err.Error(), "duplicate key value violates unique constraint")
}
