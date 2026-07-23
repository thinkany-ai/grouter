package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/config"
)

func RuntimeMeta(c *gin.Context) {
	apiBaseURL := strings.TrimRight(strings.TrimSpace(config.C.Server.APIBaseURL), "/")
	if apiBaseURL != "" {
		c.JSON(http.StatusOK, gin.H{"api_base_url": apiBaseURL})
		return
	}

	baseURL := strings.TrimRight(strings.TrimSpace(config.C.Server.PublicURL), "/")
	if baseURL == "" {
		scheme := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0])
		if scheme == "" {
			scheme = "http"
			if c.Request.TLS != nil {
				scheme = "https"
			}
		}
		hostname := c.Request.Host
		if host, _, err := net.SplitHostPort(c.Request.Host); err == nil {
			hostname = host
		}
		baseURL = scheme + "://" + net.JoinHostPort(hostname, strconv.Itoa(config.C.Server.Port))
	}
	c.JSON(http.StatusOK, gin.H{"api_base_url": baseURL + "/api/v1"})
}
