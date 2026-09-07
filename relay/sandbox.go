package relay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

const DefaultSandboxRoute = "sandbox-default"

type SandboxCreateRequest struct {
	Model string `json:"model,omitempty"`
	// Route is a short-lived compatibility alias for clients built against
	// the separate runtime configuration API.
	Route          string         `json:"route,omitempty"`
	TimeoutSeconds *int           `json:"timeout_seconds,omitempty"`
	Params         map[string]any `json:"params,omitempty"`
}

type SandboxFileRequest struct {
	Path     string `json:"path"`
	Content  string `json:"content,omitempty"`
	Encoding string `json:"encoding,omitempty"`
}

type SandboxListFilesRequest struct {
	Path string `json:"path,omitempty"`
}

type SandboxProcessRequest struct {
	Action    string `json:"action"`
	ProcessID string `json:"process_id"`
	Signal    int    `json:"signal,omitempty"`
	LogPath   string `json:"log_path,omitempty"`
}

type SandboxExposePortRequest struct {
	Port   int            `json:"port"`
	Params map[string]any `json:"params,omitempty"`
}

func CreateSandbox(c *gin.Context) {
	start := time.Now()
	var req SandboxCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		req.Model = strings.TrimSpace(req.Route)
	}
	if req.Model == "" {
		req.Model = DefaultSandboxRoute
	}
	timeout := 900
	if req.TimeoutSeconds != nil {
		timeout = *req.TimeoutSeconds
	}
	if timeout < 60 || timeout > 21600 {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("timeout_seconds must be between 60 and 21600"), "invalid_request_error")
		return
	}
	if !modelAllowed(c, req.Model) {
		rejectModelAccess(c, req.Model)
		return
	}
	route, err := resolveServiceModelRoute(req.Model, model.ServiceTypeSandbox, model.ModelTypeSandbox)
	if err == nil && routeType(route) != model.ModelTypeSandbox {
		err = fmt.Errorf("model %s is not a sandbox", req.Model)
	}
	if err != nil || len(route.Members) == 0 {
		sandboxError(c, http.StatusNotFound, fmt.Errorf("no available sandbox service for route: %s", req.Model), "invalid_request_error")
		return
	}

	requestID := ensureRequestID(c)
	attempts := make([]string, 0)
	for _, member := range orderedModelMembers(route.Members) {
		atomic := member.ProviderModel
		provider := atomic.Provider
		adapter, ok := GetSandboxProvider(&provider)
		if !ok {
			attempts = append(attempts, provider.Name+": unsupported sandbox provider")
			continue
		}
		spec, pricing, selling, variant, prepareErr := prepareSandboxCreate(&req, &atomic, route, timeout)
		if prepareErr != nil {
			attempts = append(attempts, provider.Name+": "+prepareErr.Error())
			continue
		}
		upstream, createErr := adapter.Create(c.Request.Context(), &provider, &SandboxCreateSpec{
			RuntimeRef: spec.RuntimeRef, TimeoutSeconds: timeout, Params: spec.Params,
		})
		if createErr != nil {
			attempts = append(attempts, provider.Name+": "+createErr.Error())
			continue
		}
		id, idErr := model.NewGenerationTaskID("sbx")
		if idErr != nil {
			_ = adapter.Close(context.Background(), &provider, upstream.ID, upstream.Secret)
			sandboxError(c, http.StatusInternalServerError, idErr, "server_error")
			return
		}
		expiresAt := upstream.ExpiresAt
		if expiresAt.IsZero() {
			expiresAt = time.Now().Add(time.Duration(timeout) * time.Second)
		}
		workspace := upstream.Workspace
		if workspace == "" {
			workspace = "/workspace"
		}
		apiKeyID, _ := c.Get("token_id")
		apiKeyName, _ := c.Get("token_name")
		serviceID := atomicServiceID(&atomic)
		providerID, providerModelID := provider.ID, atomic.ID
		if serviceID > 0 {
			providerID, providerModelID = 0, 0
		}
		session := &model.SandboxSession{
			ID: id, UserID: c.GetInt("user_id"), ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
			RouteName: req.Model, ProviderModelID: providerModelID, ProviderModelName: atomic.Name,
			ProviderID: providerID, ProviderName: provider.Name, UpstreamModel: variant.UpstreamModel,
			ServiceID: serviceID, ServiceName: provider.Name,
			Workspace: workspace, UpstreamSessionID: upstream.ID, UpstreamSecret: upstream.Secret,
			Status: model.SandboxSessionActive, ExpiresAt: expiresAt,
			MarkupBPS: route.MarkupBPS, UseMarkup: selling == nil,
		}
		session.CostPerRequest, session.CostPerSecond = runtimePriceSnapshot(pricing)
		session.PricePerRequest, session.PricePerSecond = runtimePriceSnapshot(selling)
		if err := model.CreateSandboxSession(session); err != nil {
			_ = adapter.Close(context.Background(), &provider, upstream.ID, upstream.Secret)
			sandboxError(c, http.StatusInternalServerError, fmt.Errorf("save sandbox session: %w", err), "server_error")
			return
		}
		log.Printf("relay: sandbox model=%s provider=%d(%s) priority=%d", req.Model, provider.ID, provider.Name, member.Priority)
		c.JSON(http.StatusCreated, sandboxSessionResponse(session, requestID, time.Since(start)))
		return
	}
	message := "all sandbox providers failed"
	if len(attempts) > 0 {
		message += ": " + strings.Join(attempts, "; ")
	}
	logSandboxFailure(req.Model, message, c, start)
	sandboxError(c, http.StatusBadGateway, errors.New(message), "upstream_error")
}

func prepareSandboxCreate(req *SandboxCreateRequest, atomic *model.ProviderModel, route *model.ModelRoute, timeout int) (*SandboxCreateSpec, *resolvedPricing, *resolvedPricing, *resolvedModelRule, error) {
	base := parseExtraParams(atomic.ExtraParams)
	params := mergeRequestParams(base, req.Params)
	context := sandboxCreatePricingContext(timeout, params)
	variant, err := resolveModelRule(atomic, context, atomic.UpstreamModel, base)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	params = mergeRequestParams(variant.ConfiguredParams, req.Params)
	context = sandboxCreatePricingContext(timeout, params)
	selling, err := resolveRoutePricing(route, context)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return &SandboxCreateSpec{RuntimeRef: variant.UpstreamModel, TimeoutSeconds: timeout, Params: params}, variant.Pricing, selling, variant, nil
}

func sandboxCreatePricingContext(timeout int, params map[string]any) map[string]any {
	context := copyRequestParams(params)
	if context == nil {
		context = map[string]any{}
	}
	context["operation"] = "create"
	context["timeout_seconds"] = float64(timeout)
	context["params"] = copyRequestParams(params)
	return context
}

// runtimePriceSnapshot extracts the dimensions that are settled when a
// stateful session closes. Parameter-array charges are fixed at creation and
// are folded into the request amount.
func runtimePriceSnapshot(pricing *resolvedPricing) (perRequest, perSecond int64) {
	if pricing == nil {
		return 0, 0
	}
	return priceValue(pricing.Rates.PerRequestMicroUSD) + pricing.ParameterItemsMicroUSD,
		priceValue(pricing.Rates.PerSecondMicroUSD)
}

func GetSandbox(c *gin.Context) {
	session, adapter, provider, ok := loadSandboxRuntime(c, false)
	if !ok {
		return
	}
	if session.Status == model.SandboxSessionActive && time.Now().After(session.ExpiresAt) {
		_ = closeAndBillSandbox(context.Background(), session, adapter, provider, model.SandboxSessionExpired)
		session.Status = model.SandboxSessionExpired
	} else if session.Status == model.SandboxSessionActive {
		remote, err := adapter.Get(c.Request.Context(), provider, session.UpstreamSessionID, session.UpstreamSecret)
		if err != nil {
			sandboxError(c, http.StatusBadGateway, err, "upstream_error")
			return
		}
		if remote.Status != model.SandboxSessionActive {
			status := remote.Status
			if status == "" {
				status = model.SandboxSessionClosed
			}
			_ = finalizeSandboxBilling(session, status)
			session.Status = status
		}
	}
	c.JSON(http.StatusOK, sandboxSessionResponse(session, ensureRequestID(c), 0))
}

func ExecSandbox(c *gin.Context) {
	start := time.Now()
	session, adapter, provider, ok := loadSandboxRuntime(c, true)
	if !ok {
		return
	}
	var req SandboxExecSpec
	if err := c.ShouldBindJSON(&req); err != nil {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	req.Command = strings.TrimSpace(req.Command)
	if req.Command == "" || len(req.Command) > 100_000 {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("command is required and must not exceed 100000 characters"), "invalid_request_error")
		return
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 120
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 3600 {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("timeout_seconds must be between 1 and 3600"), "invalid_request_error")
		return
	}
	if req.Cwd == "" {
		req.Cwd = session.Workspace
	} else if req.Cwd, _ = normalizeSandboxPath(session, req.Cwd); req.Cwd == "" {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("invalid cwd"), "invalid_request_error")
		return
	}
	result, err := adapter.Exec(c.Request.Context(), provider, session, &req)
	if err != nil {
		logSandboxOperation(session, "exec", c, start, err)
		sandboxError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	logSandboxOperation(session, "exec", c, start, nil)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "result": result})
}

func ReadSandboxFile(c *gin.Context) {
	start := time.Now()
	session, adapter, provider, ok := loadSandboxRuntime(c, true)
	if !ok {
		return
	}
	filename, err := normalizeSandboxPath(session, c.Query("path"))
	if err != nil {
		sandboxError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	content, err := adapter.ReadFile(c.Request.Context(), provider, session, filename)
	if err != nil {
		logSandboxOperation(session, "read_file", c, start, err)
		sandboxError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	encoding := strings.ToLower(strings.TrimSpace(c.Query("encoding")))
	if encoding == "" {
		encoding = "utf8"
	}
	value := string(content)
	if encoding == "base64" {
		value = base64.StdEncoding.EncodeToString(content)
	} else if encoding != "utf8" {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("encoding must be utf8 or base64"), "invalid_request_error")
		return
	}
	logSandboxOperation(session, "read_file", c, start, nil)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "path": filename, "encoding": encoding, "size_bytes": len(content), "content": value})
}

func WriteSandboxFile(c *gin.Context) {
	start := time.Now()
	session, adapter, provider, ok := loadSandboxRuntime(c, true)
	if !ok {
		return
	}
	var req SandboxFileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	filename, err := normalizeSandboxPath(session, req.Path)
	if err != nil {
		sandboxError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	content := []byte(req.Content)
	encoding := strings.ToLower(strings.TrimSpace(req.Encoding))
	if encoding == "base64" {
		content, err = base64.StdEncoding.DecodeString(req.Content)
		if err != nil {
			sandboxError(c, http.StatusBadRequest, fmt.Errorf("content is not valid base64"), "invalid_request_error")
			return
		}
	} else if encoding != "" && encoding != "utf8" {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("encoding must be utf8 or base64"), "invalid_request_error")
		return
	}
	if len(content) > maxSandboxFileBytes {
		sandboxError(c, http.StatusRequestEntityTooLarge, fmt.Errorf("file exceeds %d bytes", maxSandboxFileBytes), "invalid_request_error")
		return
	}
	if err := adapter.WriteFile(c.Request.Context(), provider, session, filename, content); err != nil {
		logSandboxOperation(session, "write_file", c, start, err)
		sandboxError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	logSandboxOperation(session, "write_file", c, start, nil)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "path": filename, "size_bytes": len(content)})
}

func ListSandboxFiles(c *gin.Context) {
	start := time.Now()
	session, adapter, provider, ok := loadSandboxRuntime(c, true)
	if !ok {
		return
	}
	var req SandboxListFilesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	directory := req.Path
	if strings.TrimSpace(directory) == "" {
		directory = session.Workspace
	}
	directory, err := normalizeSandboxPath(session, directory)
	if err != nil {
		sandboxError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	command := "d=" + shellQuote(directory) + "; for p in \"$d\"/* \"$d\"/.[!.]*; do [ -e \"$p\" ] || continue; n=${p##*/}; if [ -d \"$p\" ]; then t=directory; s=0; else t=file; s=$(wc -c <\"$p\" 2>/dev/null || echo 0); fi; printf '%s\\t%s\\t%s\\n' \"$n\" \"$t\" \"$s\"; done"
	result, err := adapter.Exec(c.Request.Context(), provider, session, &SandboxExecSpec{Command: command, Cwd: directory, TimeoutSeconds: 30})
	if err != nil {
		logSandboxOperation(session, "list_files", c, start, err)
		sandboxError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	entries := parseSandboxFileList(directory, result.Stdout)
	logSandboxOperation(session, "list_files", c, start, nil)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "path": directory, "entries": entries})
}

func ManageSandboxProcess(c *gin.Context) {
	start := time.Now()
	session, adapter, provider, ok := loadSandboxRuntime(c, true)
	if !ok {
		return
	}
	var req SandboxProcessRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("invalid request: %w", err), "invalid_request_error")
		return
	}
	pid, err := sandboxProcessID(req.ProcessID)
	if err != nil {
		sandboxError(c, http.StatusBadRequest, err, "invalid_request_error")
		return
	}
	var command string
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "status":
		command = fmt.Sprintf("if kill -0 %d 2>/dev/null; then echo running; else echo exited; fi", pid)
	case "kill":
		signal := req.Signal
		if signal == 0 {
			signal = 15
		}
		if signal != 2 && signal != 9 && signal != 15 {
			sandboxError(c, http.StatusBadRequest, fmt.Errorf("signal must be 2, 9, or 15"), "invalid_request_error")
			return
		}
		command = fmt.Sprintf("kill -%d %d", signal, pid)
	case "logs":
		logPath, pathErr := normalizeSandboxPath(session, req.LogPath)
		if pathErr != nil || !strings.HasPrefix(logPath, "/tmp/grouter-process-") {
			sandboxError(c, http.StatusBadRequest, fmt.Errorf("a log_path returned by sandbox_exec is required"), "invalid_request_error")
			return
		}
		command = "tail -n 500 " + shellQuote(logPath)
	default:
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("action must be status, kill, or logs"), "invalid_request_error")
		return
	}
	result, err := adapter.Exec(c.Request.Context(), provider, session, &SandboxExecSpec{Command: command, Cwd: session.Workspace, TimeoutSeconds: 30})
	if err != nil {
		logSandboxOperation(session, "process", c, start, err)
		sandboxError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	logSandboxOperation(session, "process", c, start, nil)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "process_id": req.ProcessID, "action": strings.ToLower(req.Action), "result": result})
}

func ExposeSandboxPort(c *gin.Context) {
	start := time.Now()
	session, adapter, provider, ok := loadSandboxRuntime(c, true)
	if !ok {
		return
	}
	var req SandboxExposePortRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Port < 1 || req.Port > 65535 {
		sandboxError(c, http.StatusBadRequest, fmt.Errorf("port must be between 1 and 65535"), "invalid_request_error")
		return
	}
	result, err := adapter.ExposePort(c.Request.Context(), provider, session, req.Port, req.Params)
	if err != nil {
		logSandboxOperation(session, "expose_port", c, start, err)
		sandboxError(c, http.StatusBadGateway, err, "upstream_error")
		return
	}
	logSandboxOperation(session, "expose_port", c, start, nil)
	c.JSON(http.StatusOK, gin.H{"session_id": session.ID, "result": result})
}

func CloseSandbox(c *gin.Context) {
	session, adapter, provider, ok := loadSandboxRuntime(c, false)
	if !ok {
		return
	}
	if session.Status == model.SandboxSessionActive {
		if err := closeAndBillSandbox(c.Request.Context(), session, adapter, provider, model.SandboxSessionClosed); err != nil {
			sandboxError(c, http.StatusBadGateway, err, "upstream_error")
			return
		}
		session.Status = model.SandboxSessionClosed
	}
	c.JSON(http.StatusOK, sandboxSessionResponse(session, ensureRequestID(c), 0))
}

func loadSandboxRuntime(c *gin.Context, requireActive bool) (*model.SandboxSession, SandboxProvider, *model.Provider, bool) {
	session, err := model.GetSandboxSessionForUser(strings.TrimSpace(c.Param("id")), c.GetInt("user_id"))
	if err != nil {
		sandboxError(c, http.StatusNotFound, fmt.Errorf("sandbox session not found"), "invalid_request_error")
		return nil, nil, nil, false
	}
	provider, err := sandboxSessionProvider(session)
	if err != nil {
		sandboxError(c, http.StatusInternalServerError, err, "server_error")
		return nil, nil, nil, false
	}
	adapter, ok := GetSandboxProvider(provider)
	if !ok {
		sandboxError(c, http.StatusBadGateway, fmt.Errorf("provider no longer supports sandbox sessions"), "upstream_error")
		return nil, nil, nil, false
	}
	if session.Status == model.SandboxSessionActive && time.Now().After(session.ExpiresAt) {
		_ = closeAndBillSandbox(context.Background(), session, adapter, provider, model.SandboxSessionExpired)
		session.Status = model.SandboxSessionExpired
	}
	if requireActive && session.Status != model.SandboxSessionActive {
		sandboxError(c, http.StatusConflict, fmt.Errorf("sandbox session is %s", session.Status), "invalid_request_error")
		return nil, nil, nil, false
	}
	return session, adapter, provider, true
}

func sandboxSessionProvider(session *model.SandboxSession) (*model.Provider, error) {
	if session.ServiceID > 0 {
		service, err := model.GetServiceByID(session.ServiceID)
		if err != nil {
			return nil, fmt.Errorf("sandbox service no longer exists")
		}
		provider := serviceProvider(service)
		return &provider, nil
	}
	provider, err := model.GetProviderByID(session.ProviderID)
	if err != nil {
		return nil, fmt.Errorf("sandbox provider no longer exists")
	}
	return provider, nil
}

func orderedModelMembers(members []model.ModelRouteMember) []model.ModelRouteMember {
	byPriority := make(map[int][]model.ModelRouteMember)
	priorities := make([]int, 0)
	seen := make(map[int]bool)
	for _, member := range members {
		byPriority[member.Priority] = append(byPriority[member.Priority], member)
		if !seen[member.Priority] {
			seen[member.Priority] = true
			priorities = append(priorities, member.Priority)
		}
	}
	for i := 0; i < len(priorities); i++ {
		for j := i + 1; j < len(priorities); j++ {
			if priorities[j] > priorities[i] {
				priorities[i], priorities[j] = priorities[j], priorities[i]
			}
		}
	}
	ordered := make([]model.ModelRouteMember, 0, len(members))
	for _, priority := range priorities {
		pool := append([]model.ModelRouteMember(nil), byPriority[priority]...)
		for len(pool) > 0 {
			total := 0
			for _, member := range pool {
				total += max(member.Weight, 1)
			}
			pick := rand.IntN(total)
			selected := 0
			for index, member := range pool {
				pick -= max(member.Weight, 1)
				if pick < 0 {
					selected = index
					break
				}
			}
			ordered = append(ordered, pool[selected])
			pool = append(pool[:selected], pool[selected+1:]...)
		}
	}
	return ordered
}

func parseSandboxFileList(directory, output string) []SandboxFileEntry {
	entries := make([]SandboxFileEntry, 0)
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) != 3 || parts[0] == "" {
			continue
		}
		size, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		entries = append(entries, SandboxFileEntry{Name: parts[0], Path: strings.TrimRight(directory, "/") + "/" + parts[0], Type: parts[1], Size: size})
	}
	return entries
}

func closeAndBillSandbox(ctx context.Context, session *model.SandboxSession, adapter SandboxProvider, provider *model.Provider, status string) error {
	if err := adapter.Close(ctx, provider, session.UpstreamSessionID, session.UpstreamSecret); err != nil {
		return err
	}
	return finalizeSandboxBilling(session, status)
}

func finalizeSandboxBilling(session *model.SandboxSession, status string) error {
	seconds := int64(time.Since(session.CreatedAt).Seconds())
	if seconds < 1 {
		seconds = 1
	}
	cost := session.CostPerRequest + seconds*session.CostPerSecond
	charged := session.PricePerRequest + seconds*session.PricePerSecond
	if session.UseMarkup {
		markup := int64(session.MarkupBPS)
		if markup <= 0 {
			markup = model.DefaultMarkupBPS
		}
		charged = (cost*markup + 5000) / 10000
	}
	usage, _ := json.Marshal(map[string]any{"requests": 1, "runtime_seconds": seconds})
	rates, _ := json.Marshal(map[string]any{"per_request": session.CostPerRequest, "per_second": session.CostPerSecond})
	sellingRates, _ := json.Marshal(map[string]any{"per_request": session.PricePerRequest, "per_second": session.PricePerSecond})
	entry := &model.CallLog{
		Model: session.RouteName, RouteName: session.RouteName, UpstreamModel: session.UpstreamModel,
		ProviderID: session.ProviderID, ProviderName: session.ProviderName,
		ApiKeyID: session.ApiKeyID, ApiKeyName: session.ApiKeyName, CallType: model.ModelTypeSandbox,
		PricingRates: string(rates), PricingUsage: string(usage), SellingPricingRates: string(sellingRates), SellingPricingUsage: string(usage),
		MarkupBPS: session.MarkupBPS, CostMicroUSD: cost, ChargedMicroUSD: charged,
		DurationMs: seconds * 1000, Status: "success", FinishReason: status,
	}
	_, err := model.FinalizeSandboxSessionWithLog(session.ID, status, entry)
	return err
}

func sandboxSessionResponse(session *model.SandboxSession, requestID string, duration time.Duration) gin.H {
	return gin.H{
		"id": session.ID, "object": "sandbox.session", "model": session.RouteName, "provider_model": session.ProviderModelName,
		"provider": session.ProviderName, "status": session.Status, "workspace": session.Workspace,
		"expires_at": session.ExpiresAt, "created_at": session.CreatedAt, "request_id": requestID,
		"duration_ms": duration.Milliseconds(),
	}
}

func logSandboxOperation(session *model.SandboxSession, operation string, c *gin.Context, start time.Time, operationErr error) {
	status, message := "success", ""
	if operationErr != nil {
		status, message = "error", truncateMessage(operationErr.Error())
	}
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	appName, appURL := appInfo(c)
	go model.CreateCallLog(&model.CallLog{
		Model: session.RouteName, RouteName: session.RouteName, UpstreamModel: operation,
		ProviderID: session.ProviderID, ProviderName: session.ProviderName,
		ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName), AppName: appName, AppURL: appURL,
		RequestID: ensureRequestID(c), CallType: model.ModelTypeSandbox, DurationMs: time.Since(start).Milliseconds(),
		Status: status, ErrorMessage: message,
	})
}

func logSandboxFailure(route, message string, c *gin.Context, start time.Time) {
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	appName, appURL := appInfo(c)
	go model.CreateCallLog(&model.CallLog{
		Model: route, RouteName: route, CallType: model.ModelTypeSandbox,
		ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName), AppName: appName, AppURL: appURL,
		RequestID: ensureRequestID(c), DurationMs: time.Since(start).Milliseconds(), Status: "error", ErrorMessage: truncateMessage(message),
	})
}

func sandboxError(c *gin.Context, status int, err error, errorType string) {
	c.JSON(status, gin.H{"error": gin.H{"message": err.Error(), "type": errorType}})
}

// StartSandboxSessionSweeper closes expired cloud sessions and finalizes their
// duration billing. It is started by the server process, never by tests or
// package initialization.
func StartSandboxSessionSweeper() {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			sessions, err := model.ListExpiredSandboxSessions(100)
			if err != nil {
				log.Printf("sandbox sweeper: list expired sessions: %v", err)
				continue
			}
			for index := range sessions {
				session := &sessions[index]
				provider, err := sandboxSessionProvider(session)
				if err != nil {
					continue
				}
				adapter, ok := GetSandboxProvider(provider)
				if !ok {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				err = closeAndBillSandbox(ctx, session, adapter, provider, model.SandboxSessionExpired)
				cancel()
				if err != nil {
					log.Printf("sandbox sweeper: close %s: %v", session.ID, err)
				}
			}
		}
	}()
}
