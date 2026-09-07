package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type ServiceRequest struct {
	Name        string  `json:"name" binding:"required"`
	ServiceType string  `json:"service_type" binding:"required"`
	Adapter     string  `json:"adapter" binding:"required"`
	BaseURL     string  `json:"base_url"`
	Key         *string `json:"key"`
	Status      *int    `json:"status"`
}

func ListServices(c *gin.Context) {
	services, err := model.GetAllServices()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	result := make([]model.SafeService, len(services))
	for index := range services {
		result[index] = services[index].Safe()
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func GetService(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	service, err := model.GetServiceByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "service not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": service.Safe()})
}

func CreateService(c *gin.Context) {
	var req ServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	service, err := serviceFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := model.SaveService(service); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a service with this name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": service.Safe()})
}

func UpdateService(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	existing, err := model.GetServiceByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "service not found"})
		return
	}
	var req ServiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	service, err := serviceFromRequest(req, existing)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := model.SaveService(service); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a service with this name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": service.Safe()})
}

func serviceFromRequest(req ServiceRequest, existing *model.Service) (*model.Service, error) {
	service := existing
	if service == nil {
		service = &model.Service{Status: 1}
	}
	service.Name = req.Name
	service.ServiceType = req.ServiceType
	service.Adapter = req.Adapter
	service.BaseURL = req.BaseURL
	if strings.TrimSpace(service.BaseURL) == "" {
		service.BaseURL = model.DefaultServiceBaseURL(req.Adapter)
	}
	if req.Key != nil {
		service.Key = *req.Key
	}
	if req.Status != nil {
		service.Status = *req.Status
	}
	if !validateExtraParams(service.DefaultParams) {
		return nil, fmt.Errorf("default_params must be a JSON object")
	}
	if err := service.Validate(); err != nil {
		return nil, err
	}
	return service, nil
}

func DeleteService(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteService(id); err != nil {
		if strings.Contains(err.Error(), "active sandbox or browser sessions") {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}

type ServiceRouteMemberRequest struct {
	ServiceID int  `json:"service_id" binding:"required"`
	Priority  int  `json:"priority"`
	Weight    int  `json:"weight"`
	Status    *int `json:"status"`
}

type ServiceRouteRequest struct {
	Name        string                      `json:"name" binding:"required"`
	ServiceType string                      `json:"service_type" binding:"required"`
	Status      *int                        `json:"status"`
	Members     []ServiceRouteMemberRequest `json:"members" binding:"required"`
}

func ListServiceRoutes(c *gin.Context) {
	routes, err := model.GetAllServiceRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": routes})
}

func GetServiceRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	route, err := model.GetServiceRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "service route not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": route})
}

func CreateServiceRoute(c *gin.Context) { saveServiceRoute(c, nil) }

func UpdateServiceRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	route, err := model.GetServiceRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "service route not found"})
		return
	}
	saveServiceRoute(c, route)
}

func saveServiceRoute(c *gin.Context, route *model.ServiceRoute) {
	var req ServiceRouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !model.IsValidServiceType(req.ServiceType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid service_type"})
		return
	}
	if len(req.Members) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one service is required"})
		return
	}
	if route == nil {
		route = &model.ServiceRoute{Status: 1}
	}
	route.Name = req.Name
	route.ServiceType = req.ServiceType
	if req.Status != nil {
		route.Status = *req.Status
	}

	seen := make(map[int]bool, len(req.Members))
	members := make([]model.ServiceRouteMember, 0, len(req.Members))
	for _, item := range req.Members {
		if seen[item.ServiceID] {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("service %d appears more than once", item.ServiceID)})
			return
		}
		seen[item.ServiceID] = true
		service, err := model.GetServiceByID(item.ServiceID)
		if err != nil || service.ServiceType != req.ServiceType {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("service %d is missing or has the wrong type", item.ServiceID)})
			return
		}
		status := 1
		if item.Status != nil {
			status = *item.Status
		}
		weight := item.Weight
		if weight <= 0 {
			weight = 1
		}
		members = append(members, model.ServiceRouteMember{
			ServiceID: item.ServiceID, Priority: item.Priority, Weight: weight, Status: status,
		})
	}
	if err := model.SaveServiceRoute(route, members); err != nil {
		if isDuplicateKeyErr(err) {
			c.JSON(http.StatusConflict, gin.H{"error": "a service route with this name already exists"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	saved, _ := model.GetServiceRouteByID(route.ID)
	c.JSON(http.StatusOK, gin.H{"data": saved})
}

func DeleteServiceRoute(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteServiceRoute(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}
