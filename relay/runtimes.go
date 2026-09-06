package relay

import (
	"net/http"
	"sort"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

type publicRuntime struct {
	ID           string   `json:"id"`
	Object       string   `json:"object"`
	RuntimeType  string   `json:"runtime_type"`
	DisplayName  string   `json:"display_name,omitempty"`
	Capabilities []string `json:"capabilities"`
	Source       string   `json:"source"`
}

// ListRuntimes discovers public runtime routes without pretending that
// sandboxes and browsers are inference models.
func ListRuntimes(c *gin.Context) {
	routes, err := model.GetAllRuntimeRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": err.Error(), "type": "server_error"}})
		return
	}
	profiles, err := model.GetAllRuntimeProfiles()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": err.Error(), "type": "server_error"}})
		return
	}
	seen := make(map[string]bool)
	result := make([]publicRuntime, 0, len(routes)+len(profiles))
	for _, route := range routes {
		if route.Status != 1 || route.Name == "" || !modelAllowed(c, route.Name) || len(route.Members) == 0 {
			continue
		}
		capabilities := make(map[string]bool)
		for _, member := range route.Members {
			if member.Status != 1 || member.RuntimeProfile.Status != 1 || member.RuntimeProfile.Provider.Status != 1 {
				continue
			}
			for _, capability := range member.RuntimeProfile.Capabilities {
				capabilities[capability] = true
			}
		}
		if len(capabilities) == 0 {
			continue
		}
		seen[route.Name] = true
		result = append(result, publicRuntime{ID: route.Name, Object: "runtime", RuntimeType: route.RuntimeType, DisplayName: route.DisplayName, Capabilities: sortedRuntimeCapabilities(capabilities), Source: "route"})
	}
	for _, profile := range profiles {
		if profile.Status != 1 || profile.Provider.Status != 1 || profile.Name == "" || seen[profile.Name] || !modelAllowed(c, profile.Name) {
			continue
		}
		result = append(result, publicRuntime{ID: profile.Name, Object: "runtime", RuntimeType: profile.RuntimeType, DisplayName: profile.DisplayName, Capabilities: append([]string(nil), profile.Capabilities...), Source: "profile"})
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].RuntimeType != result[j].RuntimeType {
			return result[i].RuntimeType < result[j].RuntimeType
		}
		return result[i].ID < result[j].ID
	})
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": result})
}

func sortedRuntimeCapabilities(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
