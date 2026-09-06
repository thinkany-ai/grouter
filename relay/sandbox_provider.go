package relay

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/grouter/grouter/model"
)

const (
	maxSandboxOutputBytes = 2 << 20
	maxSandboxFileBytes   = 16 << 20
)

type SandboxCreateSpec struct {
	RuntimeRef     string
	TimeoutSeconds int
	Params         map[string]any
}

type RemoteSandbox struct {
	ID        string
	Status    string
	Secret    string
	Workspace string
	ExpiresAt time.Time
}

type SandboxExecSpec struct {
	Command        string            `json:"command"`
	Cwd            string            `json:"cwd,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"`
	Background     bool              `json:"background,omitempty"`
}

type SandboxExecResult struct {
	ProcessID string `json:"process_id,omitempty"`
	Stdout    string `json:"stdout,omitempty"`
	Stderr    string `json:"stderr,omitempty"`
	ExitCode  int    `json:"exit_code"`
	Running   bool   `json:"running"`
	Truncated bool   `json:"truncated,omitempty"`
	LogPath   string `json:"log_path,omitempty"`
}

type SandboxFileEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size,omitempty"`
	Mode string `json:"mode,omitempty"`
}

type SandboxPortResult struct {
	Port int               `json:"port"`
	URL  string            `json:"url"`
	Meta map[string]string `json:"meta,omitempty"`
}

// SandboxProvider is the portable provider surface. All methods operate on a
// remote sandbox; gRouter never starts a local container or micro-VM.
type SandboxProvider interface {
	Create(context.Context, *model.Provider, *SandboxCreateSpec) (*RemoteSandbox, error)
	Get(context.Context, *model.Provider, string, string) (*RemoteSandbox, error)
	Close(context.Context, *model.Provider, string, string) error
	Exec(context.Context, *model.Provider, *model.SandboxSession, *SandboxExecSpec) (*SandboxExecResult, error)
	ReadFile(context.Context, *model.Provider, *model.SandboxSession, string) ([]byte, error)
	WriteFile(context.Context, *model.Provider, *model.SandboxSession, string, []byte) error
	ExposePort(context.Context, *model.Provider, *model.SandboxSession, int, map[string]any) (*SandboxPortResult, error)
}

func GetSandboxProvider(provider *model.Provider) (SandboxProvider, bool) {
	switch provider.Type {
	case model.ProviderTypeE2B:
		return &E2BSandboxProvider{}, true
	case model.ProviderTypeCFSandbox:
		return &CloudflareSandboxProvider{}, true
	case model.ProviderTypeBoxLite:
		return &BoxLiteSandboxProvider{}, true
	default:
		return nil, false
	}
}

func sandboxBackgroundCommand(command, processID string) (string, string) {
	logPath := "/tmp/grouter-process-" + processID + ".log"
	wrapped := "nohup sh -lc " + shellQuote(command) + " >" + shellQuote(logPath) + " 2>&1 </dev/null & echo $!"
	return wrapped, logPath
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func normalizeSandboxPath(session *model.SandboxSession, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("path is required")
	}
	if strings.IndexByte(value, 0) >= 0 {
		return "", fmt.Errorf("path contains a null byte")
	}
	if !strings.HasPrefix(value, "/") {
		value = path.Join(session.Workspace, value)
	}
	value = path.Clean(value)
	if value == "/" {
		return "", fmt.Errorf("root path is not allowed")
	}
	return value, nil
}

func sandboxProcessID(value string) (int, error) {
	pid, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || pid <= 0 {
		return 0, fmt.Errorf("invalid process_id")
	}
	return pid, nil
}
