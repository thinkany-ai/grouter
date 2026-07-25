package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// ProviderModelRequest configures one atomic model: a concrete upstream
// model on a provider with its cost prices and optional extra params.
// Routing (public name, load balancing, selling prices) lives on routes.
type ProviderModelRequest struct {
	ProviderID              int    `json:"provider_id" binding:"required"`
	Name                    string `json:"name" binding:"required"` // required, globally unique
	DisplayName             string `json:"display_name"`            // optional human-friendly label
	UpstreamModel           string `json:"upstream_model" binding:"required"`
	EditUpstreamModel       string `json:"edit_upstream_model"` // optional image-edit model id

	ModelType               string `json:"model_type"` // "chat" (default) or "image"
	InputPriceMicroUSDPerM       int64  `json:"input_price_micro_usd_per_m"`
	OutputPriceMicroUSDPerM      int64  `json:"output_price_micro_usd_per_m"`
	CachedInputPriceMicroUSDPerM int64  `json:"cached_input_price_micro_usd_per_m"`
	ImagePriceMicroUSD           int64  `json:"image_price_micro_usd"`
	ExtraParams                  string `json:"extra_params"`
	Status                  *int   `json:"status"`
}

func (r *ProviderModelRequest) normalizedModelType() (string, bool) {
	if r.ModelType == "" {
		return model.ModelTypeChat, true
	}
	return r.ModelType, model.IsValidModelType(r.ModelType)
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
	if !validateExtraParams(req.ExtraParams) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "extra_params must be a JSON object"})
		return
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	m := &model.ProviderModel{ProviderID: req.ProviderID, Name: req.Name, DisplayName: req.DisplayName, UpstreamModel: req.UpstreamModel, EditUpstreamModel: req.EditUpstreamModel, ModelType: modelType, InputPriceMicroUSDPerM: req.InputPriceMicroUSDPerM, OutputPriceMicroUSDPerM: req.OutputPriceMicroUSDPerM, CachedInputPriceMicroUSDPerM: req.CachedInputPriceMicroUSDPerM, ImagePriceMicroUSD: req.ImagePriceMicroUSD, ExtraParams: req.ExtraParams, Status: status}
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
	if !validateExtraParams(req.ExtraParams) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "extra_params must be a JSON object"})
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
