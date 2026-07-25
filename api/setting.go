package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"github.com/grouter/grouter/relay"
)

// storageSettingsResponse mirrors model.StorageConfig but never returns the
// secret; secret_access_key_set tells the UI whether one is stored.
type storageSettingsResponse struct {
	Endpoint           string `json:"endpoint"`
	Region             string `json:"region"`
	Bucket             string `json:"bucket"`
	AccessKeyID        string `json:"access_key_id"`
	SecretAccessKeySet bool   `json:"secret_access_key_set"`
	PublicBaseURL      string `json:"public_base_url"`
	PathPrefix         string `json:"path_prefix"`
	Enabled            bool   `json:"enabled"`
}

type storageSettingsRequest struct {
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"` // empty = keep the stored secret
	PublicBaseURL   string `json:"public_base_url"`
	PathPrefix      string `json:"path_prefix"`
}

func storageResponse(cfg *model.StorageConfig) storageSettingsResponse {
	return storageSettingsResponse{
		Endpoint:           cfg.Endpoint,
		Region:             cfg.Region,
		Bucket:             cfg.Bucket,
		AccessKeyID:        cfg.AccessKeyID,
		SecretAccessKeySet: cfg.SecretAccessKey != "",
		PublicBaseURL:      cfg.PublicBaseURL,
		PathPrefix:         cfg.PathPrefix,
		Enabled:            cfg.Enabled(),
	}
}

func GetStorageSettings(c *gin.Context) {
	cfg, err := model.GetStorageConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": storageResponse(cfg)})
}

func UpdateStorageSettings(c *gin.Context) {
	var req storageSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	cfg := &model.StorageConfig{
		Endpoint:        req.Endpoint,
		Region:          req.Region,
		Bucket:          req.Bucket,
		AccessKeyID:     req.AccessKeyID,
		SecretAccessKey: req.SecretAccessKey,
		PublicBaseURL:   req.PublicBaseURL,
		PathPrefix:      req.PathPrefix,
	}
	if cfg.SecretAccessKey == "" {
		stored, err := model.GetStorageConfig()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		cfg.SecretAccessKey = stored.SecretAccessKey
	}
	if err := model.SaveStorageConfig(cfg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": storageResponse(cfg)})
}

// TestStorageSettings uploads a small text object with the stored config and
// returns the public URL it should be reachable at.
func TestStorageSettings(c *gin.Context) {
	cfg, err := model.GetStorageConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !cfg.Enabled() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "storage is not fully configured"})
		return
	}
	key := "connectivity-check.txt"
	if cfg.PathPrefix != "" {
		key = cfg.PathPrefix + "/" + key
	}
	body := fmt.Sprintf("grouter storage connectivity check at %s\n", time.Now().UTC().Format(time.RFC3339))
	if err := relay.StorageUpload(cfg, key, []byte(body), "text/plain"); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"url": cfg.PublicBaseURL + "/" + key}})
}
