package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

type E2BSandboxProvider struct{}

type e2bSessionSecret struct {
	AccessToken  string `json:"access_token,omitempty"`
	TrafficToken string `json:"traffic_token,omitempty"`
	EnvdBaseURL  string `json:"envd_base_url,omitempty"`
	Domain       string `json:"domain,omitempty"`
}

type e2bSandboxResponse struct {
	SandboxID          string `json:"sandboxID"`
	TemplateID         string `json:"templateID"`
	State              string `json:"state"`
	EndAt              string `json:"endAt"`
	EnvdAccessToken    string `json:"envdAccessToken"`
	TrafficAccessToken string `json:"trafficAccessToken"`
}

func (E2BSandboxProvider) Create(ctx context.Context, provider *model.Provider, spec *SandboxCreateSpec) (*RemoteSandbox, error) {
	params := copyRequestParams(spec.Params)
	if params == nil {
		params = map[string]any{}
	}
	workspace := stringParam(params, "workspace", "/home/user")
	envdBase := stringParam(params, "envd_base_url", "https://sandbox.e2b.app")
	domain := stringParam(params, "domain", "e2b.app")
	delete(params, "workspace")
	delete(params, "envd_base_url")
	delete(params, "domain")
	template := strings.TrimSpace(spec.RuntimeRef)
	if template == "" {
		template = "base"
	}
	params["templateID"] = template
	params["timeout"] = spec.TimeoutSeconds
	params["secure"] = true

	var response e2bSandboxResponse
	if err := sandboxJSONRequest(ctx, http.MethodPost, apiEndpointURL(provider.DefaultBaseURL(), "/sandboxes"), params, func(request *http.Request) {
		request.Header.Set("X-API-Key", provider.Key)
	}, &response); err != nil {
		return nil, err
	}
	if response.SandboxID == "" {
		return nil, fmt.Errorf("E2B returned an empty sandbox id")
	}
	secret, _ := json.Marshal(e2bSessionSecret{AccessToken: response.EnvdAccessToken, TrafficToken: response.TrafficAccessToken, EnvdBaseURL: envdBase, Domain: domain})
	return &RemoteSandbox{
		ID: response.SandboxID, Status: activeSandboxStatus(response.State), Secret: string(secret), Workspace: workspace,
		ExpiresAt: parseProviderTime(response.EndAt, time.Now().Add(time.Duration(spec.TimeoutSeconds)*time.Second)),
	}, nil
}

func (E2BSandboxProvider) Get(ctx context.Context, provider *model.Provider, sandboxID, storedSecret string) (*RemoteSandbox, error) {
	var response e2bSandboxResponse
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/sandboxes/") + url.PathEscape(sandboxID)
	if err := sandboxJSONRequest(ctx, http.MethodGet, endpoint, nil, func(request *http.Request) {
		request.Header.Set("X-API-Key", provider.Key)
	}, &response); err != nil {
		return nil, err
	}
	secret := parseE2BSecret(storedSecret)
	if response.EnvdAccessToken != "" {
		secret.AccessToken = response.EnvdAccessToken
	}
	if response.TrafficAccessToken != "" {
		secret.TrafficToken = response.TrafficAccessToken
	}
	encoded, _ := json.Marshal(secret)
	return &RemoteSandbox{ID: sandboxID, Status: activeSandboxStatus(response.State), Secret: string(encoded), ExpiresAt: parseProviderTime(response.EndAt, time.Time{})}, nil
}

func (E2BSandboxProvider) Close(ctx context.Context, provider *model.Provider, sandboxID, _ string) error {
	endpoint := apiEndpointURL(provider.DefaultBaseURL(), "/sandboxes/") + url.PathEscape(sandboxID)
	return sandboxNoContentRequest(ctx, http.MethodDelete, endpoint, nil, func(request *http.Request) {
		request.Header.Set("X-API-Key", provider.Key)
	})
}

func (E2BSandboxProvider) Exec(ctx context.Context, provider *model.Provider, session *model.SandboxSession, spec *SandboxExecSpec) (*SandboxExecResult, error) {
	if spec.Background {
		suffix, err := model.NewGenerationTaskID("proc")
		if err != nil {
			return nil, err
		}
		command, logPath := sandboxBackgroundCommand(spec.Command, strings.TrimPrefix(suffix, "proc_"))
		copy := *spec
		copy.Command, copy.Background = command, false
		result, err := (E2BSandboxProvider{}).Exec(ctx, provider, session, &copy)
		if err != nil {
			return nil, err
		}
		pid := strings.TrimSpace(result.Stdout)
		if _, err := sandboxProcessID(pid); err != nil {
			return nil, fmt.Errorf("E2B did not return a background process id: %s", excerpt(result.Stdout, 200))
		}
		return &SandboxExecResult{ProcessID: pid, Running: true, ExitCode: 0, LogPath: logPath}, nil
	}

	secret := parseE2BSecret(session.UpstreamSecret)
	body := map[string]any{"process": map[string]any{
		"cmd": "sh", "args": []string{"-lc", spec.Command}, "envs": spec.Env, "cwd": nullableString(spec.Cwd),
	}, "stdin": false}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(spec.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	endpoint := apiEndpointURL(secret.EnvdBaseURL, "/process.Process/Start")
	request, err := http.NewRequestWithContext(execCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/connect+json")
	request.Header.Set("Connect-Protocol-Version", "1")
	request.Header.Set("Connect-Timeout-Ms", strconv.FormatInt(timeout.Milliseconds(), 10))
	e2bEnvdHeaders(request, session.UpstreamSessionID, secret.AccessToken)
	response, err := sandboxHTTPClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, sandboxUpstreamResponseError(response)
	}
	return parseE2BExecStream(response.Body)
}

func (E2BSandboxProvider) ReadFile(ctx context.Context, _ *model.Provider, session *model.SandboxSession, filename string) ([]byte, error) {
	secret := parseE2BSecret(session.UpstreamSecret)
	endpoint, _ := url.Parse(apiEndpointURL(secret.EnvdBaseURL, "/files"))
	query := endpoint.Query()
	query.Set("path", filename)
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	e2bEnvdHeaders(request, session.UpstreamSessionID, secret.AccessToken)
	return sandboxBytesRequest(request, maxSandboxFileBytes)
}

func (E2BSandboxProvider) WriteFile(ctx context.Context, _ *model.Provider, session *model.SandboxSession, filename string, content []byte) error {
	secret := parseE2BSecret(session.UpstreamSecret)
	endpoint, _ := url.Parse(apiEndpointURL(secret.EnvdBaseURL, "/files"))
	query := endpoint.Query()
	query.Set("path", filename)
	endpoint.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(content))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/octet-stream")
	e2bEnvdHeaders(request, session.UpstreamSessionID, secret.AccessToken)
	_, err = sandboxBytesRequest(request, 1<<20)
	return err
}

func (E2BSandboxProvider) ExposePort(_ context.Context, _ *model.Provider, session *model.SandboxSession, port int, _ map[string]any) (*SandboxPortResult, error) {
	secret := parseE2BSecret(session.UpstreamSecret)
	domain := secret.Domain
	if domain == "" {
		domain = "e2b.app"
	}
	result := &SandboxPortResult{Port: port, URL: fmt.Sprintf("https://%d-%s.%s", port, session.UpstreamSessionID, domain)}
	if secret.TrafficToken != "" {
		result.Meta = map[string]string{"authentication": "e2b-traffic-access-token header required"}
	}
	return result, nil
}

func parseE2BSecret(raw string) e2bSessionSecret {
	secret := e2bSessionSecret{EnvdBaseURL: "https://sandbox.e2b.app", Domain: "e2b.app"}
	_ = json.Unmarshal([]byte(raw), &secret)
	if secret.EnvdBaseURL == "" {
		secret.EnvdBaseURL = "https://sandbox.e2b.app"
	}
	return secret
}

func e2bEnvdHeaders(request *http.Request, sandboxID, accessToken string) {
	request.Header.Set("E2b-Sandbox-Id", sandboxID)
	request.Header.Set("E2b-Sandbox-Port", "49983")
	if accessToken != "" {
		request.Header.Set("X-Access-Token", accessToken)
	}
}

type e2bProcessEvent struct {
	Event struct {
		Data struct {
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
			PTY    string `json:"pty"`
		} `json:"data"`
		Start struct {
			PID int `json:"pid"`
		} `json:"start"`
		End struct {
			ExitCode int    `json:"exitCode"`
			Status   string `json:"status"`
			Error    string `json:"error"`
		} `json:"end"`
	} `json:"event"`
}

var e2bExitCodePattern = regexp.MustCompile(`exit status (-?\d+)`)

func parseE2BExecStream(reader io.Reader) (*SandboxExecResult, error) {
	result := &SandboxExecResult{}
	buffered := bufio.NewReader(reader)
	for {
		header := make([]byte, 5)
		if _, err := io.ReadFull(buffered, header); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			return nil, err
		}
		length := binary.BigEndian.Uint32(header[1:])
		if length > maxSandboxOutputBytes*2 {
			return nil, fmt.Errorf("E2B process event is too large")
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(buffered, payload); err != nil {
			return nil, err
		}
		if header[0]&0x02 != 0 {
			return nil, fmt.Errorf("E2B process stream returned an error: %s", excerpt(string(payload), 500))
		}
		var event e2bProcessEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return nil, fmt.Errorf("invalid E2B process event: %w", err)
		}
		if event.Event.Start.PID > 0 {
			result.ProcessID = strconv.Itoa(event.Event.Start.PID)
		}
		appendSandboxOutput(result, decodeBase64String(event.Event.Data.Stdout), false)
		appendSandboxOutput(result, decodeBase64String(event.Event.Data.Stderr), true)
		appendSandboxOutput(result, decodeBase64String(event.Event.Data.PTY), false)
		if event.Event.End.Status != "" || event.Event.End.Error != "" {
			result.ExitCode = event.Event.End.ExitCode
			if match := e2bExitCodePattern.FindStringSubmatch(event.Event.End.Status); len(match) == 2 {
				result.ExitCode, _ = strconv.Atoi(match[1])
			}
			if event.Event.End.Error != "" {
				appendSandboxOutput(result, event.Event.End.Error, true)
			}
		}
	}
	return result, nil
}

func decodeBase64String(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return value
	}
	return string(decoded)
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func stringParam(params map[string]any, key, fallback string) string {
	if value, ok := params[key].(string); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}
