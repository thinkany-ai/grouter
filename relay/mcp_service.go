package relay

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type MCPServiceCallRequest struct {
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// CallMCPService calls a tool on a directly configured MCP service or service
// route. Transport failures fail over to the next route member; a tool-level
// MCP error is returned as a valid result so the calling agent can react.
func CallMCPService(c *gin.Context) {
	name := strings.TrimSpace(c.Param("name"))
	var req MCPServiceCallRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "invalid request: " + err.Error(), "type": "invalid_request_error"}})
		return
	}
	req.Tool = strings.TrimSpace(req.Tool)
	if name == "" || req.Tool == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"message": "service and tool are required", "type": "invalid_request_error"}})
		return
	}
	route, err := resolveServiceModelRoute(name, model.ServiceTypeMCP, model.ServiceTypeMCP)
	if err != nil || len(route.Members) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{"message": "no available MCP service or route: " + name, "type": "invalid_request_error"}})
		return
	}

	attempts := make([]string, 0, len(route.Members))
	for _, member := range orderedModelMembers(route.Members) {
		serviceID := atomicServiceID(&member.ProviderModel)
		service, loadErr := model.GetServiceByID(serviceID)
		if loadErr != nil {
			attempts = append(attempts, member.ProviderModel.Name+": service no longer exists")
			continue
		}
		result, callErr := callRemoteMCP(c.Request.Context(), service, &req)
		if callErr != nil {
			attempts = append(attempts, service.Name+": "+callErr.Error())
			continue
		}
		c.JSON(http.StatusOK, result)
		return
	}
	c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"message": "all MCP services failed: " + strings.Join(attempts, "; "), "type": "upstream_error"}})
}

func callRemoteMCP(ctx context.Context, service *model.Service, req *MCPServiceCallRequest) (*mcp.CallToolResult, error) {
	endpoint, err := url.Parse(service.BaseURL)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" {
		return nil, fmt.Errorf("invalid MCP endpoint")
	}
	transport := http.RoundTripper(http.DefaultTransport)
	if service.Key != "" {
		transport = &bearerRoundTripper{base: transport, key: service.Key}
	}
	httpClient := &http.Client{Transport: transport, Timeout: 2 * time.Minute}
	client := mcp.NewClient(&mcp.Implementation{Name: "grouter", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: service.BaseURL, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: req.Tool, Arguments: req.Arguments})
	if err != nil {
		return nil, fmt.Errorf("call tool %s: %w", req.Tool, err)
	}
	return result, nil
}

type bearerRoundTripper struct {
	base http.RoundTripper
	key  string
}

func (t *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header = req.Header.Clone()
	clone.Header.Set("Authorization", "Bearer "+t.key)
	return t.base.RoundTrip(clone)
}
