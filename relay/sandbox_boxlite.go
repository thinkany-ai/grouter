package relay

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/grouter/grouter/model"
)

// BoxLiteSandboxProvider talks only to a remotely deployed BoxLite REST
// server. The embedded/local BoxLite SDK is deliberately not used.
type BoxLiteSandboxProvider struct{}

type boxLiteSecret struct {
	PathPrefix string `json:"path_prefix,omitempty"`
}

type boxLiteBox struct {
	ID        string `json:"box_id"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

func (BoxLiteSandboxProvider) Create(ctx context.Context, provider *model.Provider, spec *SandboxCreateSpec) (*RemoteSandbox, error) {
	base, err := boxLiteAPIBase(provider)
	if err != nil {
		return nil, err
	}
	var principal struct {
		PathPrefix *string `json:"path_prefix"`
	}
	if err := sandboxJSONRequest(ctx, http.MethodGet, base+"/me", nil, boxLiteBearer(provider), &principal); err != nil {
		return nil, fmt.Errorf("validate BoxLite server: %w", err)
	}
	prefix, err := cleanBoxLitePrefix(principal.PathPrefix)
	if err != nil {
		return nil, err
	}
	params := copyRequestParams(spec.Params)
	if params == nil {
		params = map[string]any{}
	}
	workspace := stringParam(params, "working_dir", "/workspace")
	if _, exists := params["image"]; !exists {
		image := strings.TrimSpace(spec.RuntimeRef)
		if image == "" {
			image = "alpine:latest"
		}
		params["image"] = image
	}
	params["working_dir"] = workspace
	if _, exists := params["auto_stop"]; !exists {
		params["auto_stop"] = spec.TimeoutSeconds
	}
	if _, exists := params["auto_delete"]; !exists {
		params["auto_delete"] = 300
	}
	var created boxLiteBox
	if err := sandboxJSONRequest(ctx, http.MethodPost, boxLiteScoped(base, prefix, "/boxes"), params, boxLiteBearer(provider), &created); err != nil {
		return nil, err
	}
	if created.ID == "" {
		return nil, fmt.Errorf("BoxLite returned an empty box id")
	}
	if err := sandboxJSONRequest(ctx, http.MethodPost, boxLiteBoxEndpoint(base, prefix, created.ID)+"/start", nil, boxLiteBearer(provider), &created); err != nil {
		_ = sandboxNoContentRequest(context.Background(), http.MethodDelete, boxLiteBoxEndpoint(base, prefix, created.ID)+"?force=true", nil, boxLiteBearer(provider))
		return nil, err
	}
	secret, _ := json.Marshal(boxLiteSecret{PathPrefix: prefix})
	return &RemoteSandbox{
		ID: created.ID, Status: activeSandboxStatus(created.Status), Secret: string(secret), Workspace: workspace,
		ExpiresAt: time.Now().Add(time.Duration(spec.TimeoutSeconds) * time.Second),
	}, nil
}

func (BoxLiteSandboxProvider) Get(ctx context.Context, provider *model.Provider, sandboxID, storedSecret string) (*RemoteSandbox, error) {
	base, err := boxLiteAPIBase(provider)
	if err != nil {
		return nil, err
	}
	secret := parseBoxLiteSecret(storedSecret)
	var box boxLiteBox
	if err := sandboxJSONRequest(ctx, http.MethodGet, boxLiteBoxEndpoint(base, secret.PathPrefix, sandboxID), nil, boxLiteBearer(provider), &box); err != nil {
		return nil, err
	}
	return &RemoteSandbox{ID: sandboxID, Status: activeSandboxStatus(box.Status), Secret: storedSecret}, nil
}

func (BoxLiteSandboxProvider) Close(ctx context.Context, provider *model.Provider, sandboxID, storedSecret string) error {
	base, err := boxLiteAPIBase(provider)
	if err != nil {
		return err
	}
	secret := parseBoxLiteSecret(storedSecret)
	return sandboxNoContentRequest(ctx, http.MethodDelete, boxLiteBoxEndpoint(base, secret.PathPrefix, sandboxID)+"?force=true", nil, boxLiteBearer(provider))
}

func (BoxLiteSandboxProvider) Exec(ctx context.Context, provider *model.Provider, session *model.SandboxSession, spec *SandboxExecSpec) (*SandboxExecResult, error) {
	if spec.Background {
		suffix, err := model.NewGenerationTaskID("proc")
		if err != nil {
			return nil, err
		}
		command, logPath := sandboxBackgroundCommand(spec.Command, strings.TrimPrefix(suffix, "proc_"))
		copySpec := *spec
		copySpec.Command, copySpec.Background = command, false
		result, err := (BoxLiteSandboxProvider{}).Exec(ctx, provider, session, &copySpec)
		if err != nil {
			return nil, err
		}
		pid := strings.TrimSpace(result.Stdout)
		if _, err := sandboxProcessID(pid); err != nil {
			return nil, fmt.Errorf("BoxLite did not return a background process id: %s", excerpt(result.Stdout, 200))
		}
		return &SandboxExecResult{ProcessID: pid, Running: true, ExitCode: 0, LogPath: logPath}, nil
	}
	base, err := boxLiteAPIBase(provider)
	if err != nil {
		return nil, err
	}
	secret := parseBoxLiteSecret(session.UpstreamSecret)
	body := map[string]any{"command": "sh", "args": []string{"-lc", spec.Command}, "tty": false}
	if len(spec.Env) > 0 {
		body["env"] = spec.Env
	}
	if spec.Cwd != "" {
		body["working_dir"] = spec.Cwd
	}
	if spec.TimeoutSeconds > 0 {
		body["timeout_seconds"] = spec.TimeoutSeconds
	}
	var started struct {
		ExecutionID string `json:"execution_id"`
	}
	boxEndpoint := boxLiteBoxEndpoint(base, secret.PathPrefix, session.UpstreamSessionID)
	if err := sandboxJSONRequest(ctx, http.MethodPost, boxEndpoint+"/exec", body, boxLiteBearer(provider), &started); err != nil {
		return nil, err
	}
	if started.ExecutionID == "" {
		return nil, fmt.Errorf("BoxLite returned an empty execution id")
	}
	return boxLiteAttachExec(ctx, provider, boxEndpoint, started.ExecutionID, spec.TimeoutSeconds)
}

func (BoxLiteSandboxProvider) ReadFile(ctx context.Context, provider *model.Provider, session *model.SandboxSession, filename string) ([]byte, error) {
	endpoint, err := boxLiteFilesEndpoint(provider, session, filename)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	boxLiteBearer(provider)(request)
	raw, err := sandboxBytesRequest(request, maxSandboxFileBytes+(1<<20))
	if err != nil {
		return nil, err
	}
	archive := tar.NewReader(bytes.NewReader(raw))
	for {
		header, nextErr := archive.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return nil, fmt.Errorf("invalid BoxLite file archive: %w", nextErr)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		content, readErr := io.ReadAll(io.LimitReader(archive, maxSandboxFileBytes+1))
		if readErr != nil {
			return nil, readErr
		}
		if len(content) > maxSandboxFileBytes {
			return nil, fmt.Errorf("sandbox file exceeds %d bytes", maxSandboxFileBytes)
		}
		return content, nil
	}
	return nil, fmt.Errorf("BoxLite file archive contained no regular file")
}

func (BoxLiteSandboxProvider) WriteFile(ctx context.Context, provider *model.Provider, session *model.SandboxSession, filename string, content []byte) error {
	if len(content) > maxSandboxFileBytes {
		return fmt.Errorf("sandbox file exceeds %d bytes", maxSandboxFileBytes)
	}
	destination := path.Dir(filename)
	endpoint, err := boxLiteFilesEndpoint(provider, session, destination)
	if err != nil {
		return err
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	header := &tar.Header{Name: path.Base(filename), Mode: 0o644, Size: int64(len(content)), ModTime: time.Now()}
	if err := writer.WriteHeader(header); err != nil {
		return err
	}
	if _, err := writer.Write(content); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(archive.Bytes()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-tar")
	boxLiteBearer(provider)(request)
	_, err = sandboxBytesRequest(request, 1<<20)
	return err
}

func (BoxLiteSandboxProvider) ExposePort(ctx context.Context, provider *model.Provider, session *model.SandboxSession, port int, _ map[string]any) (*SandboxPortResult, error) {
	base, err := boxLiteAPIBase(provider)
	if err != nil {
		return nil, err
	}
	secret := parseBoxLiteSecret(session.UpstreamSecret)
	endpoint, _ := url.Parse(boxLiteBoxEndpoint(base, secret.PathPrefix, session.UpstreamSessionID) + "/network/tunnel")
	query := endpoint.Query()
	query.Set("port", fmt.Sprintf("%d", port))
	endpoint.RawQuery = query.Encode()
	var response struct {
		URI string `json:"uri"`
	}
	if err := sandboxJSONRequest(ctx, http.MethodPost, endpoint.String(), nil, boxLiteBearer(provider), &response); err != nil {
		return nil, err
	}
	return &SandboxPortResult{Port: port, URL: response.URI}, nil
}

func boxLiteAttachExec(ctx context.Context, provider *model.Provider, boxEndpoint, executionID string, timeoutSeconds int) (*SandboxExecResult, error) {
	attachURL := strings.Replace(boxEndpoint, "https://", "wss://", 1)
	attachURL = strings.Replace(attachURL, "http://", "ws://", 1)
	attachURL += "/executions/" + url.PathEscape(executionID) + "/attach?stdin=0"
	headers := http.Header{}
	if provider.Key != "" {
		headers.Set("Authorization", "Bearer "+provider.Key)
	}
	streamCtx := ctx
	var cancel context.CancelFunc
	if timeoutSeconds > 0 {
		streamCtx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSeconds+5)*time.Second)
		defer cancel()
	}
	connection, response, err := websocket.Dial(streamCtx, attachURL, &websocket.DialOptions{HTTPHeader: headers})
	if err != nil {
		if response != nil {
			return nil, fmt.Errorf("BoxLite attach failed with HTTP %d: %w", response.StatusCode, err)
		}
		return nil, err
	}
	defer connection.Close(websocket.StatusNormalClosure, "")
	result := &SandboxExecResult{ProcessID: executionID}
	for {
		messageType, payload, readErr := connection.Read(streamCtx)
		if readErr != nil {
			if websocket.CloseStatus(readErr) == websocket.StatusNormalClosure {
				return result, nil
			}
			return nil, readErr
		}
		switch messageType {
		case websocket.MessageBinary:
			if len(payload) > 1 {
				appendSandboxOutput(result, string(payload[1:]), payload[0] == 0x02)
			}
		case websocket.MessageText:
			var control struct {
				Type     string `json:"type"`
				ExitCode int    `json:"exit_code"`
				Message  string `json:"message"`
			}
			if err := json.Unmarshal(payload, &control); err != nil {
				return nil, fmt.Errorf("invalid BoxLite control frame: %w", err)
			}
			if control.Type == "exit" {
				result.ExitCode = control.ExitCode
				return result, nil
			}
			if control.Type == "error" {
				return nil, fmt.Errorf("BoxLite execution failed: %s", control.Message)
			}
		}
	}
}

func boxLiteAPIBase(provider *model.Provider) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(provider.DefaultBaseURL()), "/")
	if base == "" {
		return "", fmt.Errorf("BoxLite server base URL is required")
	}
	if !strings.HasSuffix(base, "/v1") {
		base += "/v1"
	}
	return base, nil
}

func cleanBoxLitePrefix(value *string) (string, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return "", nil
	}
	prefix := strings.Trim(strings.TrimSpace(*value), "/")
	for _, segment := range strings.Split(prefix, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("BoxLite returned an invalid path_prefix")
		}
	}
	return prefix, nil
}

func parseBoxLiteSecret(raw string) boxLiteSecret {
	var secret boxLiteSecret
	_ = json.Unmarshal([]byte(raw), &secret)
	return secret
}

func boxLiteScoped(base, prefix, suffix string) string {
	if prefix == "" {
		return base + suffix
	}
	parts := strings.Split(prefix, "/")
	for index := range parts {
		parts[index] = url.PathEscape(parts[index])
	}
	return base + "/" + strings.Join(parts, "/") + suffix
}

func boxLiteBoxEndpoint(base, prefix, sandboxID string) string {
	return boxLiteScoped(base, prefix, "/boxes/") + url.PathEscape(sandboxID)
}

func boxLiteFilesEndpoint(provider *model.Provider, session *model.SandboxSession, filename string) (string, error) {
	base, err := boxLiteAPIBase(provider)
	if err != nil {
		return "", err
	}
	secret := parseBoxLiteSecret(session.UpstreamSecret)
	endpoint, _ := url.Parse(boxLiteBoxEndpoint(base, secret.PathPrefix, session.UpstreamSessionID) + "/files")
	query := endpoint.Query()
	query.Set("path", filename)
	endpoint.RawQuery = query.Encode()
	return endpoint.String(), nil
}

func boxLiteBearer(provider *model.Provider) func(*http.Request) {
	return func(request *http.Request) {
		if provider.Key != "" {
			request.Header.Set("Authorization", "Bearer "+provider.Key)
		}
	}
}
