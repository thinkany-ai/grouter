package relay

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/grouter/grouter/model"
)

func TestCloudflareSandboxBridgeLifecycle(t *testing.T) {
	var wrote []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bridge-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandbox":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "cf-box"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandbox/cf-box/running":
			_ = json.NewEncoder(w).Encode(map[string]any{"running": true})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandbox/cf-box/exec":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: stdout\ndata: %s\n\nevent: exit\ndata: {\"exit_code\":0}\n\n", base64.StdEncoding.EncodeToString([]byte("ready\n")))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandbox/cf-box/file/workspace/app.txt":
			_, _ = w.Write([]byte("hello"))
		case r.Method == http.MethodPut && r.URL.Path == "/v1/sandbox/cf-box/file/workspace/app.txt":
			wrote, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sandbox/cf-box/tunnel/3000":
			_ = json.NewEncoder(w).Encode(map[string]any{"port": 3000, "url": "https://cf.example", "id": "tun-1"})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/sandbox/cf-box":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	providerConfig := &model.Provider{Type: model.ProviderTypeCFSandbox, Key: "bridge-secret", BaseURL: server.URL}
	provider := CloudflareSandboxProvider{}
	created, err := provider.Create(context.Background(), providerConfig, &SandboxCreateSpec{TimeoutSeconds: 60})
	if err != nil || created.ID != "cf-box" {
		t.Fatalf("create = %#v, %v", created, err)
	}
	session := &model.SandboxSession{UpstreamSessionID: created.ID, Workspace: "/workspace"}
	result, err := provider.Exec(context.Background(), providerConfig, session, &SandboxExecSpec{Command: "echo ready", TimeoutSeconds: 10})
	if err != nil || result.Stdout != "ready\n" || result.ExitCode != 0 {
		t.Fatalf("exec = %#v, %v", result, err)
	}
	content, err := provider.ReadFile(context.Background(), providerConfig, session, "/workspace/app.txt")
	if err != nil || string(content) != "hello" {
		t.Fatalf("read = %q, %v", content, err)
	}
	if err := provider.WriteFile(context.Background(), providerConfig, session, "/workspace/app.txt", []byte("changed")); err != nil || string(wrote) != "changed" {
		t.Fatalf("write = %q, %v", wrote, err)
	}
	tunnel, err := provider.ExposePort(context.Background(), providerConfig, session, 3000, nil)
	if err != nil || tunnel.URL != "https://cf.example" {
		t.Fatalf("tunnel = %#v, %v", tunnel, err)
	}
	if err := provider.Close(context.Background(), providerConfig, created.ID, ""); err != nil {
		t.Fatal(err)
	}
}

func TestE2BSandboxDirectAPIAndEnvd(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sandboxes":
			if r.Header.Get("X-API-Key") != "e2b-secret" {
				t.Errorf("api key = %q", r.Header.Get("X-API-Key"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sandboxID": "e2b-box", "envdAccessToken": "envd-secret", "trafficAccessToken": "traffic-secret"})
		case r.Method == http.MethodPost && r.URL.Path == "/process.Process/Start":
			if r.Header.Get("E2b-Sandbox-Id") != "e2b-box" || r.Header.Get("X-Access-Token") != "envd-secret" {
				t.Errorf("envd headers = %#v", r.Header)
			}
			writeConnectFrame(t, w, map[string]any{"event": map[string]any{"start": map[string]any{"pid": 42}}})
			writeConnectFrame(t, w, map[string]any{"event": map[string]any{"data": map[string]any{"stdout": base64.StdEncoding.EncodeToString([]byte("ok\n"))}}})
			writeConnectFrame(t, w, map[string]any{"event": map[string]any{"end": map[string]any{"status": "exit status 0", "exited": true}}})
		case r.Method == http.MethodGet && r.URL.Path == "/files":
			_, _ = w.Write([]byte("file"))
		case r.Method == http.MethodPost && r.URL.Path == "/files":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/sandboxes/e2b-box":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	providerConfig := &model.Provider{Type: model.ProviderTypeE2B, Key: "e2b-secret", BaseURL: server.URL}
	provider := E2BSandboxProvider{}
	created, err := provider.Create(context.Background(), providerConfig, &SandboxCreateSpec{RuntimeRef: "base", TimeoutSeconds: 60, Params: map[string]any{"envd_base_url": server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	session := &model.SandboxSession{UpstreamSessionID: created.ID, UpstreamSecret: created.Secret, Workspace: "/home/user"}
	result, err := provider.Exec(context.Background(), providerConfig, session, &SandboxExecSpec{Command: "printf ok", TimeoutSeconds: 10})
	if err != nil || result.ProcessID != "42" || result.Stdout != "ok\n" || result.ExitCode != 0 {
		t.Fatalf("exec = %#v, %v", result, err)
	}
	content, err := provider.ReadFile(context.Background(), providerConfig, session, "/home/user/a.txt")
	if err != nil || string(content) != "file" {
		t.Fatalf("read = %q, %v", content, err)
	}
	if err := provider.Close(context.Background(), providerConfig, created.ID, created.Secret); err != nil {
		t.Fatal(err)
	}
}

func TestBoxLiteRemoteRESTWebSocketAndTar(t *testing.T) {
	var uploaded []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer box-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/me":
			_ = json.NewEncoder(w).Encode(map[string]any{"sub": "agent", "principal_type": "service_account", "scopes": []string{"boxes:read", "boxes:write"}, "path_prefix": "team/dev"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/team/dev/boxes":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"box_id": "box-1", "status": "configured"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/team/dev/boxes/box-1/start":
			_ = json.NewEncoder(w).Encode(map[string]any{"box_id": "box-1", "status": "running"})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/team/dev/boxes/box-1/exec":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"execution_id": "exec-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/team/dev/boxes/box-1/executions/exec-1/attach":
			connection, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer connection.Close(websocket.StatusNormalClosure, "")
			_ = connection.Write(r.Context(), websocket.MessageBinary, append([]byte{0x01}, []byte("boxlite\n")...))
			_ = connection.Write(r.Context(), websocket.MessageText, []byte(`{"type":"exit","exit_code":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1/team/dev/boxes/box-1/files":
			w.Header().Set("Content-Type", "application/x-tar")
			archive := tar.NewWriter(w)
			_ = archive.WriteHeader(&tar.Header{Name: "app.txt", Mode: 0o644, Size: 5})
			_, _ = archive.Write([]byte("hello"))
			_ = archive.Close()
		case r.Method == http.MethodPut && r.URL.Path == "/v1/team/dev/boxes/box-1/files":
			raw, _ := io.ReadAll(r.Body)
			archive := tar.NewReader(bytes.NewReader(raw))
			_, _ = archive.Next()
			uploaded, _ = io.ReadAll(archive)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/team/dev/boxes/box-1/network/tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{"uri": "https://box.example"})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/team/dev/boxes/box-1":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	providerConfig := &model.Provider{Type: model.ProviderTypeBoxLite, Key: "box-secret", BaseURL: server.URL}
	provider := BoxLiteSandboxProvider{}
	created, err := provider.Create(context.Background(), providerConfig, &SandboxCreateSpec{RuntimeRef: "node:22", TimeoutSeconds: 60})
	if err != nil || !strings.Contains(created.Secret, "team/dev") {
		t.Fatalf("create = %#v, %v", created, err)
	}
	session := &model.SandboxSession{UpstreamSessionID: created.ID, UpstreamSecret: created.Secret, Workspace: "/workspace"}
	result, err := provider.Exec(context.Background(), providerConfig, session, &SandboxExecSpec{Command: "echo boxlite", TimeoutSeconds: 10})
	if err != nil || result.Stdout != "boxlite\n" {
		t.Fatalf("exec = %#v, %v", result, err)
	}
	content, err := provider.ReadFile(context.Background(), providerConfig, session, "/workspace/app.txt")
	if err != nil || string(content) != "hello" {
		t.Fatalf("read = %q, %v", content, err)
	}
	if err := provider.WriteFile(context.Background(), providerConfig, session, "/workspace/app.txt", []byte("changed")); err != nil || string(uploaded) != "changed" {
		t.Fatalf("write = %q, %v", uploaded, err)
	}
	tunnel, err := provider.ExposePort(context.Background(), providerConfig, session, 3000, nil)
	if err != nil || tunnel.URL != "https://box.example" {
		t.Fatalf("tunnel = %#v, %v", tunnel, err)
	}
	if err := provider.Close(context.Background(), providerConfig, created.ID, created.Secret); err != nil {
		t.Fatal(err)
	}
}

func writeConnectFrame(t *testing.T, writer io.Writer, value any) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	header := make([]byte, 5)
	binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
	if _, err := writer.Write(append(header, payload...)); err != nil {
		t.Fatal(err)
	}
}
