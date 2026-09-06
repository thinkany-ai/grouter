package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type playgroundModel struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Source string `json:"source"`
}

func ListPlaygroundModels(c *gin.Context) {
	includeAll := c.GetBool("is_admin") && c.Query("all") == "true"
	routes, err := model.GetAllModelRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	models, err := model.GetAllProviderModels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	seen := map[string]bool{}
	result := make([]playgroundModel, 0)
	for _, route := range routes {
		if route.PublicModel != "" && !seen[route.PublicModel] && (includeAll || route.Status == 1 && requestAllowsModel(c, route.PublicModel)) {
			seen[route.PublicModel] = true
			result = append(result, playgroundModel{Name: route.PublicModel, Type: route.ModelType, Source: "route"})
		}
	}
	for _, item := range models {
		if item.Name != "" && !seen[item.Name] && (includeAll || item.Status == 1 && item.Provider.Status == 1 && requestAllowsModel(c, item.Name)) {
			seen[item.Name] = true
			result = append(result, playgroundModel{Name: item.Name, Type: item.ModelType, Source: "model"})
		}
	}
	// Runtime route names share the same user-group allow-list namespace, but
	// they are not model playground targets. Include them only for the admin
	// selector used to configure group access.
	if includeAll {
		runtimeRoutes, runtimeErr := model.GetAllRuntimeRoutes()
		if runtimeErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": runtimeErr.Error()})
			return
		}
		for _, route := range runtimeRoutes {
			if route.Name != "" && !seen[route.Name] {
				seen[route.Name] = true
				result = append(result, playgroundModel{Name: route.Name, Type: route.RuntimeType, Source: "runtime_route"})
			}
		}
		runtimeProfiles, runtimeErr := model.GetAllRuntimeProfiles()
		if runtimeErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": runtimeErr.Error()})
			return
		}
		for _, profile := range runtimeProfiles {
			if profile.Name != "" && !seen[profile.Name] {
				seen[profile.Name] = true
				result = append(result, playgroundModel{Name: profile.Name, Type: profile.RuntimeType, Source: "runtime_profile"})
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": result})
}
