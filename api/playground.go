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
	seen := map[string]bool{}
	result := make([]playgroundModel, 0)
	for _, route := range routes {
		if model.IsGenerationModelType(route.ModelType) && route.PublicModel != "" && !seen[route.PublicModel] && (includeAll || route.Status == 1 && requestAllowsModel(c, route.PublicModel)) {
			seen[route.PublicModel] = true
			result = append(result, playgroundModel{Name: route.PublicModel, Type: route.ModelType, Source: "route"})
		}
	}
	// The playground shows what customers can call: routes only. Admin keys
	// may still call "provider/model" directly through the API to debug.
	c.JSON(http.StatusOK, gin.H{"data": result})
}
