package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

// CloudflareSandboxProvider calls the official, remotely deployed Sandbox
// Bridge. It never imports the Workers SDK or starts a local container.
type CloudflareSandboxProvider struct{}

func (CloudflareSandboxProvider) Create(ctx context.Context, provider *model.Provider, spec *SandboxCreateSpec) (*RemoteSandbox, error) {
	if strings.TrimSpace(provider.DefaultBaseURL()) == "" {
		return nil, fmt.Errorf("Cloudflare Sandbox bridge base URL is required")
	}
	var response struct {
		ID string `json:"id"`
	}
	if err := sandboxJSONRequest(ctx, http.MethodPost, apiEndpointURL(provider.DefaultBaseURL(), "/v1/sandbox"), map[string]any{}, sandboxBearer(provider), &response); err != nil {
		return nil, err
	}
	if response.ID == "" {
		return nil, fmt.Errorf("Cloudflare Sandbox bridge returned an empty sandbox id")
	}
	return &RemoteSandbox{ID: response.ID, Status: model.SandboxSessionActive, Workspace: "/workspace", ExpiresAt: time.Now().Add(time.Duration(spec.TimeoutSeconds) * time.Second)}, nil
}

func (CloudflareSandboxProvider) Get(ctx context.Context, provider *model.Provider, sandboxID, _ string) (*RemoteSandbox, error) {
	var response struct {
		Running bool `json:"running"`
	}
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sandbox/") + url.PathEscape(sandboxID) + "/running"
	if err := sandboxJSONRequest(ctx, http.MethodGet, endpoint, nil, sandboxBearer(provider), &response); err != nil {
		return nil, err
	}
	status := model.SandboxSessionClosed
	if response.Running {
		status = model.SandboxSessionActive
	}
	return &RemoteSandbox{ID: sandboxID, Status: status, Workspace: "/workspace"}, nil
}

func (CloudflareSandboxProvider) Close(ctx context.Context, provider *model.Provider, sandboxID, _ string) error {
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sandbox/") + url.PathEscape(sandboxID)
	return sandboxNoContentRequest(ctx, http.MethodDelete, endpoint, nil, sandboxBearer(provider))
}

func (CloudflareSandboxProvider) Exec(ctx context.Context, provider *model.Provider, session *model.SandboxSession, spec *SandboxExecSpec) (*SandboxExecResult, error) {
	if spec.Background {
		suffix, err := model.NewGenerationTaskID("proc")
		if err != nil {
			return nil, err
		}
		command, logPath := sandboxBackgroundCommand(spec.Command, strings.TrimPrefix(suffix, "proc_"))
		copySpec := *spec
		copySpec.Command, copySpec.Background = command, false
		result, err := (CloudflareSandboxProvider{}).Exec(ctx, provider, session, &copySpec)
		if err != nil {
			return nil, err
		}
		pid := strings.TrimSpace(result.Stdout)
		if _, err := sandboxProcessID(pid); err != nil {
			return nil, fmt.Errorf("Cloudflare Sandbox did not return a background process id: %s", excerpt(result.Stdout, 200))
		}
		return &SandboxExecResult{ProcessID: pid, Running: true, ExitCode: 0, LogPath: logPath}, nil
	}
	command := sandboxCommandWithEnv(spec.Command, spec.Env)
	body := map[string]any{"argv": []string{"sh", "-lc", command}}
	if spec.Cwd != "" {
		body["cwd"] = spec.Cwd
	}
	if spec.TimeoutSeconds > 0 {
		body["timeout_ms"] = spec.TimeoutSeconds * 1000
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	execCtx := ctx
	var cancel context.CancelFunc
	if spec.TimeoutSeconds > 0 {
		execCtx, cancel = context.WithTimeout(ctx, time.Duration(spec.TimeoutSeconds+5)*time.Second)
		defer cancel()
	}
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sandbox/") + url.PathEscape(session.UpstreamSessionID) + "/exec"
	request, err := http.NewRequestWithContext(execCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	sandboxBearer(provider)(request)
	response, err := sandboxHTTPClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, sandboxUpstreamResponseError(response)
	}
	return parseSandboxSSE(response.Body)
}

func (CloudflareSandboxProvider) ReadFile(ctx context.Context, provider *model.Provider, session *model.SandboxSession, filename string) ([]byte, error) {
	endpoint := cloudflareFileEndpoint(provider, session.UpstreamSessionID, filename)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	sandboxBearer(provider)(request)
	return sandboxBytesRequest(request, maxSandboxFileBytes)
}

func (CloudflareSandboxProvider) WriteFile(ctx context.Context, provider *model.Provider, session *model.SandboxSession, filename string, content []byte) error {
	endpoint := cloudflareFileEndpoint(provider, session.UpstreamSessionID, filename)
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(content))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/octet-stream")
	sandboxBearer(provider)(request)
	_, err = sandboxBytesRequest(request, 1<<20)
	return err
}

func (CloudflareSandboxProvider) ExposePort(ctx context.Context, provider *model.Provider, session *model.SandboxSession, port int, params map[string]any) (*SandboxPortResult, error) {
	body := map[string]any{}
	if name, ok := params["name"].(string); ok && strings.TrimSpace(name) != "" {
		body["name"] = strings.TrimSpace(name)
	}
	var response struct {
		Port     int    `json:"port"`
		URL      string `json:"url"`
		Hostname string `json:"hostname"`
		ID       string `json:"id"`
	}
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/v1/sandbox/") + url.PathEscape(session.UpstreamSessionID) + "/tunnel/" + strconv.Itoa(port)
	if err := sandboxJSONRequest(ctx, http.MethodPost, endpoint, body, sandboxBearer(provider), &response); err != nil {
		return nil, err
	}
	return &SandboxPortResult{Port: port, URL: response.URL, Meta: map[string]string{"hostname": response.Hostname, "tunnel_id": response.ID}}, nil
}

func sandboxBearer(provider *model.Provider) func(*http.Request) {
	return func(request *http.Request) {
		if provider.Key != "" {
			request.Header.Set("Authorization", "Bearer "+provider.Key)
		}
	}
}

func cloudflareFileEndpoint(provider *model.Provider, sandboxID, filename string) string {
	parts := strings.Split(strings.TrimPrefix(filename, "/"), "/")
	for index := range parts {
		parts[index] = url.PathEscape(parts[index])
	}
	return apiEndpointURL(provider.DefaultBaseURL(), "/v1/sandbox/") + url.PathEscape(sandboxID) + "/file/" + strings.Join(parts, "/")
}

func sandboxCommandWithEnv(command string, env map[string]string) string {
	if len(env) == 0 {
		return command
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	prefix := make([]string, 0, len(keys))
	for _, key := range keys {
		if !validEnvironmentName(key) {
			continue
		}
		prefix = append(prefix, key+"="+shellQuote(env[key]))
	}
	if len(prefix) == 0 {
		return command
	}
	return "export " + strings.Join(prefix, " ") + "; " + command
}

func validEnvironmentName(value string) bool {
	if value == "" {
		return false
	}
	for index, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (index > 0 && r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}
