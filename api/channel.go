package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

func ListChannels(c *gin.Context) {
	channels, err := model.GetAllChannels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	safe := make([]model.SafeChannel, len(channels))
	for i, ch := range channels {
		safe[i] = ch.Safe()
	}
	c.JSON(http.StatusOK, gin.H{"data": safe})
}

func GetChannel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	ch, err := model.GetChannelByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "channel not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ch.Safe()})
}

type CreateChannelRequest struct {
	Name     string   `json:"name" binding:"required"`
	Type     int      `json:"type" binding:"required"`
	APIType  string   `json:"api_type"`
	Key      string   `json:"key" binding:"required"`
	BaseURL  string   `json:"base_url"`
	Models   []string `json:"models" binding:"required"`
	Priority int      `json:"priority"`
	Weight   int      `json:"weight"`
}

func CreateChannel(c *gin.Context) {
	var req CreateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	apiType := req.APIType
	if apiType == "" {
		apiType = model.APITypeOpenAI
	}

	ch := &model.Channel{
		Name:     req.Name,
		Type:     req.Type,
		APIType:  apiType,
		Key:      req.Key,
		BaseURL:  req.BaseURL,
		Models:   req.Models,
		Priority: req.Priority,
		Weight:   req.Weight,
	}
	if err := model.CreateChannel(ch); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ch.Safe()})
}

type UpdateChannelRequest struct {
	Name     *string  `json:"name"`
	Type     *int     `json:"type"`
	APIType  *string  `json:"api_type"`
	Key      *string  `json:"key"`
	BaseURL  *string  `json:"base_url"`
	Models   []string `json:"models"`
	Status   *int     `json:"status"`
	Priority *int     `json:"priority"`
	Weight   *int     `json:"weight"`
}

func UpdateChannel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	ch, err := model.GetChannelByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "channel not found"})
		return
	}

	var req UpdateChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.Name != nil {
		ch.Name = *req.Name
	}
	if req.Type != nil {
		ch.Type = *req.Type
	}
	if req.APIType != nil {
		ch.APIType = *req.APIType
	}
	if req.Key != nil {
		ch.Key = *req.Key
	}
	if req.BaseURL != nil {
		ch.BaseURL = *req.BaseURL
	}
	if req.Models != nil {
		ch.Models = req.Models
	}
	if req.Status != nil {
		ch.Status = *req.Status
	}
	if req.Priority != nil {
		ch.Priority = *req.Priority
	}
	if req.Weight != nil {
		ch.Weight = *req.Weight
	}

	if err := model.UpdateChannel(ch); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": ch.Safe()})
}

func DeleteChannel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid id"})
		return
	}
	if err := model.DeleteChannel(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "deleted"})
}
