package relay

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// ListServices returns the caller-visible service and service-route names
// without exposing endpoint addresses or credentials.
func ListServices(c *gin.Context) {
	requestedType := strings.TrimSpace(c.Query("type"))
	if requestedType != "" && !model.IsValidServiceType(requestedType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid service type"})
		return
	}
	routes, err := model.GetAllServiceRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	services, err := model.GetAllServices()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	data := make([]gin.H, 0, len(routes)+len(services))
	seen := make(map[string]bool)
	for _, route := range routes {
		if route.Status != 1 || (requestedType != "" && route.ServiceType != requestedType) {
			continue
		}
		usable := 0
		for _, member := range route.Members {
			if member.Status == 1 && member.Service.Status == 1 {
				usable++
			}
		}
		if usable == 0 {
			continue
		}
		seen[route.Name] = true
		data = append(data, gin.H{"id": route.Name, "object": "service", "service_type": route.ServiceType, "routed": true, "members": usable})
	}
	for _, service := range services {
		if service.Status != 1 || seen[service.Name] || (requestedType != "" && service.ServiceType != requestedType) {
			continue
		}
		data = append(data, gin.H{"id": service.Name, "object": "service", "service_type": service.ServiceType, "routed": false})
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}
