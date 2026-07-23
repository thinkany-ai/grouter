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
