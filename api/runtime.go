package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type runtimeProfileRequest struct {
	Name                   string   `json:"name" binding:"required"`
	DisplayName            string   `json:"display_name"`
	RuntimeType            string   `json:"runtime_type" binding:"required"`
	ProviderID             int      `json:"provider_id" binding:"required"`
	RuntimeRef             string   `json:"runtime_ref"`
	Capabilities           []string `json:"capabilities"`
	DefaultParams          string   `json:"default_params"`
	CostMicroUSDPerRequest int64    `json:"cost_micro_usd_per_request"`
	CostMicroUSDPerSecond  int64    `json:"cost_micro_usd_per_second"`
	Status                 *int     `json:"status"`
}

type runtimeRouteMemberRequest struct {
	RuntimeProfileID int `json:"runtime_profile_id" binding:"required"`
	Priority         int `json:"priority"`
	Weight           int `json:"weight"`
	Status           int `json:"status"`
}

type runtimeRouteRequest struct {
	Name                    string                      `json:"name" binding:"required"`
	DisplayName             string                      `json:"display_name"`
	RuntimeType             string                      `json:"runtime_type" binding:"required"`
	PriceMicroUSDPerRequest int64                       `json:"price_micro_usd_per_request"`
	PriceMicroUSDPerSecond  int64                       `json:"price_micro_usd_per_second"`
	MarkupBPS               int                         `json:"markup_bps"`
	UseMarkup               *bool                       `json:"use_markup"`
	Status                  *int                        `json:"status"`
	Members                 []runtimeRouteMemberRequest `json:"members"`
}

func ListRuntimeProfiles(c *gin.Context) {
	profiles, err := model.GetAllRuntimeProfiles()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": profiles})
}

func CreateRuntimeProfile(c *gin.Context) {
	var req runtimeProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	profile, err := buildRuntimeProfile(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := model.SaveRuntimeProfile(profile); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	created, _ := model.GetRuntimeProfileByID(profile.ID)
	c.JSON(http.StatusOK, gin.H{"data": created})
}

func UpdateRuntimeProfile(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	existing, err := model.GetRuntimeProfileByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "runtime profile not found"})
		return
	}
	var req runtimeProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	profile, err := buildRuntimeProfile(req, existing)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := model.SaveRuntimeProfile(profile); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	updated, _ := model.GetRuntimeProfileByID(profile.ID)
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func DeleteRuntimeProfile(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteRuntimeProfile(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}

func buildRuntimeProfile(req runtimeProfileRequest, existing *model.RuntimeProfile) (*model.RuntimeProfile, error) {
	if !model.IsValidRuntimeType(req.RuntimeType) {
		return nil, fmt.Errorf("invalid runtime_type %q", req.RuntimeType)
	}
	provider, err := model.GetProviderByID(req.ProviderID)
	if err != nil {
		return nil, fmt.Errorf("provider not found")
	}
	if !providerSupportsRuntime(provider.Type, req.RuntimeType) {
		return nil, fmt.Errorf("provider %s does not support %s runtimes", model.ProviderTypeName(provider.Type), req.RuntimeType)
	}
	defaultParams := strings.TrimSpace(req.DefaultParams)
	if defaultParams != "" {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(defaultParams), &parsed); err != nil {
			return nil, fmt.Errorf("default_params must be a JSON object: %w", err)
		}
	}
	profile := existing
	if profile == nil {
		profile = &model.RuntimeProfile{}
	}
	profile.Name = req.Name
	profile.DisplayName = req.DisplayName
	profile.RuntimeType = req.RuntimeType
	profile.ProviderID = req.ProviderID
	profile.RuntimeRef = req.RuntimeRef
	profile.Capabilities = req.Capabilities
	profile.DefaultParams = defaultParams
	profile.CostMicroUSDPerRequest = req.CostMicroUSDPerRequest
	profile.CostMicroUSDPerSecond = req.CostMicroUSDPerSecond
	if req.Status != nil {
		profile.Status = *req.Status
	} else if profile.ID == 0 {
		profile.Status = 1
	}
	return profile, profile.Validate()
}

func providerSupportsRuntime(providerType int, runtimeType string) bool {
	switch runtimeType {
	case model.RuntimeTypeSandbox:
		return providerType == model.ProviderTypeE2B || providerType == model.ProviderTypeCFSandbox || providerType == model.ProviderTypeBoxLite
	case model.RuntimeTypeBrowser:
		return providerType == model.ProviderTypeBrowserbase
	default:
		return false
	}
}

func ListRuntimeRoutes(c *gin.Context) {
	routes, err := model.GetAllRuntimeRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": routes})
}

func GetRuntimeRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	route, err := model.GetRuntimeRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "runtime route not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": route})
}

func CreateRuntimeRoute(c *gin.Context) { saveRuntimeRoute(c, nil) }

func UpdateRuntimeRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	route, err := model.GetRuntimeRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "runtime route not found"})
		return
	}
	saveRuntimeRoute(c, route)
}

func saveRuntimeRoute(c *gin.Context, route *model.RuntimeRoute) {
	var req runtimeRouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !model.IsValidRuntimeType(req.RuntimeType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid runtime_type"})
		return
	}
	if len(req.Members) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one runtime profile is required"})
		return
	}
	if route == nil {
		route = &model.RuntimeRoute{}
	}
	route.Name = req.Name
	route.DisplayName = req.DisplayName
	route.RuntimeType = req.RuntimeType
	route.PriceMicroUSDPerRequest = req.PriceMicroUSDPerRequest
	route.PriceMicroUSDPerSecond = req.PriceMicroUSDPerSecond
	route.MarkupBPS = req.MarkupBPS
	if req.UseMarkup != nil {
		route.UseMarkup = *req.UseMarkup
	} else if route.ID == 0 {
		route.UseMarkup = true
	}
	if req.Status != nil {
		route.Status = *req.Status
	} else if route.ID == 0 {
		route.Status = 1
	}
	members := make([]model.RuntimeRouteMember, 0, len(req.Members))
	for _, item := range req.Members {
		profile, err := model.GetRuntimeProfileByID(item.RuntimeProfileID)
		if err != nil || profile.RuntimeType != req.RuntimeType {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("runtime profile %d is missing or has the wrong type", item.RuntimeProfileID)})
			return
		}
		status := item.Status
		if status == 0 {
			status = 1
		}
		weight := item.Weight
		if weight <= 0 {
			weight = 1
		}
		members = append(members, model.RuntimeRouteMember{RuntimeProfileID: item.RuntimeProfileID, Priority: item.Priority, Weight: weight, Status: status})
	}
	if err := model.SaveRuntimeRoute(route, members); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	saved, _ := model.GetRuntimeRouteByID(route.ID)
	c.JSON(http.StatusOK, gin.H{"data": saved})
}

func DeleteRuntimeRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteRuntimeRoute(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}
