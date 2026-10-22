package api

import (
	"encoding/json"
	"fmt"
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
	VideoPriceMicroUSD           int64                `json:"video_price_micro_usd"`
	VideoPriceMicroUSDPerSecond  int64                `json:"video_price_micro_usd_per_second"`
	AudioPriceMicroUSD           int64                `json:"audio_price_micro_usd"`
	AudioPriceMicroUSDPerSecond  int64                `json:"audio_price_micro_usd_per_second"`
	MusicPriceMicroUSD           int64                `json:"music_price_micro_usd"`
	MusicPriceMicroUSDPerSecond  int64                `json:"music_price_micro_usd_per_second"`
	PricingRules                 string               `json:"pricing_rules"`
	MarkupBPS                    int                  `json:"markup_bps"`
	BlockLossRouting             bool                 `json:"block_loss_routing"`
	Status                       *int                 `json:"status"`
	Members                      []RouteMemberRequest `json:"members"`
}

func (r *RouteRequest) normalizedModelType() (string, bool) {
	if r.ModelType == "" {
		return model.ModelTypeChat, true
	}
	return r.ModelType, model.IsGenerationModelType(r.ModelType)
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

func (r *RouteRequest) validateMembers(modelType string) error {
	seen := make(map[int]bool, len(r.Members))
	for _, member := range r.Members {
		if seen[member.ProviderModelID] {
			return fmt.Errorf("model %d appears more than once", member.ProviderModelID)
		}
		seen[member.ProviderModelID] = true
		atomic, err := model.GetProviderModelByID(member.ProviderModelID)
		if err != nil {
			return fmt.Errorf("model %d not found", member.ProviderModelID)
		}
		atomicType := atomic.ModelType
		if atomicType == "" {
			atomicType = model.ModelTypeChat
		}
		if atomicType != modelType {
			return fmt.Errorf("model %d has type %s, route requires %s", member.ProviderModelID, atomicType, modelType)
		}
	}
	return nil
}

func ListRoutes(c *gin.Context) {
	routes, err := model.GetAllModelRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	filtered := make([]model.ModelRoute, 0, len(routes))
	for _, route := range routes {
		if model.IsGenerationModelType(route.ModelType) {
			filtered = append(filtered, route)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": filtered})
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
	if err := req.validateMembers(modelType); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := model.ParseRoutePricingRules(req.PricingRules); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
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
		VideoPriceMicroUSD:           req.VideoPriceMicroUSD,
		VideoPriceMicroUSDPerSecond:  req.VideoPriceMicroUSDPerSecond,
		AudioPriceMicroUSD:           req.AudioPriceMicroUSD,
		AudioPriceMicroUSDPerSecond:  req.AudioPriceMicroUSDPerSecond,
		MusicPriceMicroUSD:           req.MusicPriceMicroUSD,
		MusicPriceMicroUSDPerSecond:  req.MusicPriceMicroUSDPerSecond,
		PricingRules:                 req.PricingRules,
		MarkupBPS:                    normalizedMarkupBPS(req.MarkupBPS),
		BlockLossRouting:             req.BlockLossRouting,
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
	if err := req.validateMembers(modelType); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := model.ParseRoutePricingRules(req.PricingRules); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	route.PublicModel = req.PublicModel
	route.DisplayName = req.DisplayName
	route.ModelType = modelType
	route.InputPriceMicroUSDPerM = req.InputPriceMicroUSDPerM
	route.OutputPriceMicroUSDPerM = req.OutputPriceMicroUSDPerM
	route.CachedInputPriceMicroUSDPerM = req.CachedInputPriceMicroUSDPerM
	route.ImagePriceMicroUSD = req.ImagePriceMicroUSD
	route.VideoPriceMicroUSD = req.VideoPriceMicroUSD
	route.VideoPriceMicroUSDPerSecond = req.VideoPriceMicroUSDPerSecond
	route.AudioPriceMicroUSD = req.AudioPriceMicroUSD
	route.AudioPriceMicroUSDPerSecond = req.AudioPriceMicroUSDPerSecond
	route.MusicPriceMicroUSD = req.MusicPriceMicroUSD
	route.MusicPriceMicroUSDPerSecond = req.MusicPriceMicroUSDPerSecond
	route.PricingRules = req.PricingRules
	route.MarkupBPS = normalizedMarkupBPS(req.MarkupBPS)
	route.BlockLossRouting = req.BlockLossRouting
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

// SetRouteStatus enables or disables a route from the list switch without
// resubmitting its members and prices.
func SetRouteStatus(c *gin.Context) {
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
	if _, err := model.GetModelRouteByID(id); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "route not found"})
		return
	}
	if err := model.SetModelRouteStatus(id, *req.Status); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "updated"})
}

func normalizedMarkupBPS(markup int) int {
	if markup <= 0 {
		return 10000
	}
	return markup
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

func validatePricingRules(_ string, raw string) ([]model.PricingRule, error) {
	return model.ParsePricingRules(raw)
}
