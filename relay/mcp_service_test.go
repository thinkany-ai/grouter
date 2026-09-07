package relay

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/grouter/grouter/model"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestCallRemoteMCPForwardsBearerKeyAndArguments(t *testing.T) {
	type input struct {
		Message string `json:"message"`
	}
	type output struct {
		Echo string `json:"echo"`
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "upstream-test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo"}, func(_ context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, output, error) {
		return nil, output{Echo: in.Message}, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true})
	var authorized atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer service-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		authorized.Add(1)
		handler.ServeHTTP(w, r)
	}))
	defer upstream.Close()

	result, err := callRemoteMCP(context.Background(), &model.Service{BaseURL: upstream.URL, Key: "service-secret"}, &MCPServiceCallRequest{
		Tool: "echo", Arguments: map[string]any{"message": "hello"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatalf("tool returned an error: %#v", result)
	}
	if authorized.Load() < 2 {
		t.Fatalf("authorized request count = %d, want initialization and tool call", authorized.Load())
	}
}
