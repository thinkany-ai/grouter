package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type RouteMemberRequest struct {
	ProviderModelID int  `json:"provider_model_id" binding:"required"`
	Priority        int  `json:"priority"`
	Weight          int  `json:"weight"`
	Status          *int `json:"status"`
}

type RouteRequest struct {
	PublicModel                  string               `json:"public_model" binding:"required"`
	DisplayName                  string               `json:"display_name"`
	ModelType                    string               `json:"model_type"`
	InputPriceMicroUSDPerM       int64                `json:"input_price_micro_usd_per_m"`
	OutputPriceMicroUSDPerM      int64                `json:"output_price_micro_usd_per_m"`
	CachedInputPriceMicroUSDPerM int64                `json:"cached_input_price_micro_usd_per_m"`
	ImagePriceMicroUSD           int64                `json:"image_price_micro_usd"`
	Status                       *int                 `json:"status"`
	Members                      []RouteMemberRequest `json:"members"`
}

func (r *RouteRequest) normalizedModelType() (string, bool) {
	if r.ModelType == "" {
		return model.ModelTypeChat, true
	}
	return r.ModelType, model.IsValidModelType(r.ModelType)
}

func (r *RouteRequest) buildMembers() []model.ModelRouteMember {
	members := make([]model.ModelRouteMember, 0, len(r.Members))
	for _, m := range r.Members {
		status := 1
		if m.Status != nil {
			status = *m.Status
		}
		weight := m.Weight
		if weight <= 0 {
			weight = 1
		}
		members = append(members, model.ModelRouteMember{
			ProviderModelID: m.ProviderModelID, Priority: m.Priority, Weight: weight, Status: status,
		})
	}
	return members
}

func ListRoutes(c *gin.Context) {
	routes, err := model.GetAllModelRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": routes})
}

func GetRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	r, err := model.GetModelRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "route not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": r})
}

func CreateRoute(c *gin.Context) {
	var req RouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	modelType, ok := req.normalizedModelType()
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_type: " + req.ModelType})
		return
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	route := &model.ModelRoute{
		PublicModel:                  req.PublicModel,
		DisplayName:                  req.DisplayName,
		ModelType:                    modelType,
		InputPriceMicroUSDPerM:       req.InputPriceMicroUSDPerM,
		OutputPriceMicroUSDPerM:      req.OutputPriceMicroUSDPerM,
		CachedInputPriceMicroUSDPerM: req.CachedInputPriceMicroUSDPerM,
		ImagePriceMicroUSD:           req.ImagePriceMicroUSD,
		Status:                       status,
	}
	if err := model.SaveModelRoute(route, req.buildMembers()); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a route with this public model name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	route, _ = model.GetModelRouteByID(route.ID)
	c.JSON(http.StatusOK, gin.H{"data": route})
}

func UpdateRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	route, err := model.GetModelRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "route not found"})
		return
	}
	var req RouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	modelType, ok := req.normalizedModelType()
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid model_type: " + req.ModelType})
		return
	}
	route.PublicModel = req.PublicModel
	route.DisplayName = req.DisplayName
	route.ModelType = modelType
	route.InputPriceMicroUSDPerM = req.InputPriceMicroUSDPerM
	route.OutputPriceMicroUSDPerM = req.OutputPriceMicroUSDPerM
	route.CachedInputPriceMicroUSDPerM = req.CachedInputPriceMicroUSDPerM
	route.ImagePriceMicroUSD = req.ImagePriceMicroUSD
	if req.Status != nil {
		route.Status = *req.Status
	}
	route.Members = nil
	if err := model.SaveModelRoute(route, req.buildMembers()); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a route with this public model name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	route, _ = model.GetModelRouteByID(id)
	c.JSON(http.StatusOK, gin.H{"data": route})
}

func DeleteRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteModelRoute(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}

// validateExtraParams ensures extra_params is either empty or a JSON object
func validateExtraParams(raw string) bool {
	if raw == "" {
		return true
	}
	var m map[string]any
	return json.Unmarshal([]byte(raw), &m) == nil
}
