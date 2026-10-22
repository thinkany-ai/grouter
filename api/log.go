package api

import (
	"net/http"
	"strconv"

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
	logs, total, err := model.ListCallLogs(c.GetInt("user_id"), false, limit, offset)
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
