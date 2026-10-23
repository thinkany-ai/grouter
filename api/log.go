package api

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func ListLogs(c *gin.Context) {
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 {
		offset = 0
	}

	// Workspace views are always self-scoped, including for admins
	filter, err := logFilterFromQuery(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	logs, total, err := model.ListCallLogs(c.GetInt("user_id"), false, filter, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": logs, "total": total})
}

// GetLog returns one of the caller's own calls, e.g. the one behind a wallet
// charge. Like the list, it is self-scoped even for administrators.
func GetLog(c *gin.Context) { getUserLog(c, "id") }

// AdminGetUserLog is GetLog for the management API, where :id is the user.
func AdminGetUserLog(c *gin.Context) { getUserLog(c, "log_id") }

func getUserLog(c *gin.Context, param string) {
	id, err := strconv.Atoi(c.Param(param))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	entry, err := model.GetUserCallLog(c.GetInt("user_id"), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "log not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": entry})
}

// logFilterFromQuery reads ?model=, ?api_key_id=, ?app= and the RFC 3339
// time bounds ?since= (inclusive) and ?until= (exclusive).
func logFilterFromQuery(c *gin.Context) (model.CallLogFilter, error) {
	filter := model.CallLogFilter{Model: c.Query("model"), AppName: c.Query("app")}
	if raw := c.Query("api_key_id"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 {
			return filter, fmt.Errorf("invalid api_key_id")
		}
		filter.ApiKeyID = id
	}
	for name, target := range map[string]**time.Time{"since": &filter.Since, "until": &filter.Until} {
		if raw := c.Query(name); raw != "" {
			at, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return filter, fmt.Errorf("%s must be an RFC 3339 time", name)
			}
			*target = &at
		}
	}
	return filter, nil
}

// ListLogFacets returns the models, API keys and apps in the caller's logs,
// for the log filters.
func ListLogFacets(c *gin.Context) {
	facets, err := model.GetCallLogFacets(c.GetInt("user_id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": facets})
}
