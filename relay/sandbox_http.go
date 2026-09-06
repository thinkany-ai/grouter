package relay

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

var sandboxHTTPClient = &http.Client{
	Timeout:       10 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func sandboxJSONRequest(ctx context.Context, method, endpoint string, payload map[string]any, authenticate func(*http.Request), output any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if authenticate != nil {
		authenticate(request)
	}
	response, err := sandboxHTTPClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return sandboxUpstreamResponseError(response)
	}
	if output == nil || response.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxSandboxOutputBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxSandboxOutputBytes {
		return fmt.Errorf("sandbox provider response exceeds %d bytes", maxSandboxOutputBytes)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("invalid sandbox provider response: %w", err)
	}
	return nil
}

func sandboxNoContentRequest(ctx context.Context, method, endpoint string, payload map[string]any, authenticate func(*http.Request)) error {
	return sandboxJSONRequest(ctx, method, endpoint, payload, authenticate, nil)
}

func sandboxBytesRequest(request *http.Request, limit int64) ([]byte, error) {
	response, err := sandboxHTTPClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, sandboxUpstreamResponseError(response)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("sandbox response exceeds %d bytes", limit)
	}
	return raw, nil
}

func sandboxUpstreamResponseError(response *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if len(raw) == 0 {
		return fmt.Errorf("sandbox provider returned HTTP %d", response.StatusCode)
	}
	return newUpstreamError(response.StatusCode, raw)
}

func parseProviderTime(value string, fallback time.Time) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return fallback
	}
	return parsed
}

func activeSandboxStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "failed", "error":
		return modelSandboxFailed
	case "killed", "closed", "deleted", "stopped":
		return modelSandboxClosed
	case "expired", "timed_out", "timeout":
		return modelSandboxExpired
	default:
		return modelSandboxActive
	}
}

const (
	modelSandboxActive  = "active"
	modelSandboxClosed  = "closed"
	modelSandboxFailed  = "failed"
	modelSandboxExpired = "expired"
)

func appendSandboxOutput(result *SandboxExecResult, value string, stderr bool) {
	if value == "" {
		return
	}
	current := len(result.Stdout) + len(result.Stderr)
	remaining := maxSandboxOutputBytes - current
	if remaining <= 0 {
		result.Truncated = true
		return
	}
	if len(value) > remaining {
		value = value[:remaining]
		result.Truncated = true
	}
	if stderr {
		result.Stderr += value
	} else {
		result.Stdout += value
	}
}

func parseSandboxSSE(reader io.Reader) (*SandboxExecResult, error) {
	result := &SandboxExecResult{}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), maxSandboxOutputBytes+64<<10)
	event := ""
	data := make([]string, 0, 1)
	flush := func() error {
		if event == "" {
			data = data[:0]
			return nil
		}
		payload := strings.Join(data, "\n")
		switch event {
		case "stdout", "stderr":
			decoded, err := base64.StdEncoding.DecodeString(payload)
			if err != nil {
				return fmt.Errorf("invalid sandbox SSE output: %w", err)
			}
			appendSandboxOutput(result, string(decoded), event == "stderr")
		case "exit":
			var exit struct {
				ExitCode int `json:"exit_code"`
			}
			if err := json.Unmarshal([]byte(payload), &exit); err != nil {
				return err
			}
			result.ExitCode = exit.ExitCode
		case "error":
			var failure struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal([]byte(payload), &failure)
			if failure.Error == "" {
				failure.Error = payload
			}
			return fmt.Errorf("sandbox execution failed: %s", failure.Error)
		}
		event = ""
		data = data[:0]
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(line, "event:") {
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return result, nil
}
