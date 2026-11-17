package relay

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/model"
)

// Inbound Anthropic Messages API support (POST /api/anthropic/v1/messages).
//
// Requests arrive in Anthropic's native format. When the selected upstream
// speaks the Anthropic protocol the raw body is passed through untouched
// (full fidelity: tools, thinking, cache_control all survive); for
// OpenAI-protocol upstreams the request and response are converted, which
// preserves text conversations but not tool use.

type anthropicInboundMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type anthropicInbound struct {
	Model         string                    `json:"model"`
	Stream        bool                      `json:"stream"`
	MaxTokens     *int                      `json:"max_tokens"`
	Temperature   *float64                  `json:"temperature"`
	TopP          *float64                  `json:"top_p"`
	StopSequences []string                  `json:"stop_sequences"`
	System        json.RawMessage           `json:"system"`
	Messages      []anthropicInboundMessage `json:"messages"`
}

func anthropicError(c *gin.Context, status int, errType, message string) {
	c.JSON(status, gin.H{"type": "error", "error": gin.H{"type": errType, "message": message}})
}

// AnthropicMessages relays an Anthropic Messages API request through the
// normal route/model resolution, failover and billing pipeline.
func AnthropicMessages(c *gin.Context) {
	start := time.Now()

	appName, appURL := appInfo(c)
	apiKeyID, _ := c.Get("token_id")
	apiKeyName, _ := c.Get("token_name")
	requestID := ensureRequestID(c)

	rawBody, err := io.ReadAll(c.Request.Body)
	if err != nil {
		anthropicError(c, http.StatusBadRequest, "invalid_request_error", "failed to read request body")
		return
	}
	var inbound anthropicInbound
	var rawMap map[string]any
	if err := json.Unmarshal(rawBody, &inbound); err != nil || json.Unmarshal(rawBody, &rawMap) != nil {
		anthropicError(c, http.StatusBadRequest, "invalid_request_error", "invalid request body")
		return
	}
	if inbound.Model == "" {
		anthropicError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	if !modelAllowed(c, inbound.Model) {
		anthropicError(c, http.StatusForbidden, "permission_error", "model is not available to your user group: "+inbound.Model)
		return
	}

	route, err := resolveRoute(c, inbound.Model)
	if err != nil || routeType(route) != model.ModelTypeChat || len(route.Members) == 0 {
		anthropicError(c, http.StatusNotFound, "not_found_error", "no available provider for model: "+inbound.Model)
		return
	}

	// The converted request drives fingerprinting, logging, and the
	// OpenAI-protocol fallback path
	converted := convertAnthropicInbound(&inbound)
	groups, memberByProvider := buildRouting(route.Members)
	fingerprint := sessionFingerprint(c.GetHeader("X-Session-Id"), toInt(apiKeyID), converted)

	anthropicVersion := c.GetHeader("anthropic-version")
	if anthropicVersion == "" {
		anthropicVersion = "2023-06-01"
	}

	var lastErr error
	plan := newRoutePlan(route)
	for _, tier := range plan.tiers() {
		for _, group := range groups {
			ordered := stickyOrder(group, fingerprint)
			for _, p := range ordered {
				if !plan.admit(tier, p.ID, memberByProvider[p.ID].ProviderModel.ID) {
					continue
				}
				member := memberByProvider[p.ID]
				atomic := member.ProviderModel
				baseConfig := parseExtraParams(atomic.ExtraParams)
				callerParams := converted.Params
				if rawParams, ok := rawMap["params"].(map[string]any); ok {
					callerParams = rawParams
				}
				probeReq := *converted
				probeReq.ExtraParams = mergeRequestParams(baseConfig, callerParams)
				probeReq.Params = nil
				context := chatPricingContext(&probeReq)
				for key, value := range rawMap {
					if _, alreadyEffective := context[key]; key != "model" && key != "params" && !alreadyEffective {
						context[key] = value
					}
				}
				variant, variantErr := resolveModelRule(&atomic, context, atomic.UpstreamModel, baseConfig)
				if variantErr != nil {
					lastErr = variantErr
					continue
				}
				upstreamModel := variant.UpstreamModel
				extras := variant.ConfiguredParams
				relayReq := *converted
				relayReq.Model = upstreamModel
				relayReq.ExtraParams = mergeRequestParams(extras, callerParams)
				relayReq.Params = nil
				pricing := variant.Pricing
				sellingContext := chatPricingContext(&relayReq)
				for key, value := range rawMap {
					if _, alreadyEffective := sellingContext[key]; key != "model" && key != "params" && !alreadyEffective {
						sellingContext[key] = value
					}
				}
				sellingPricing, sellingErr := resolveRoutePricing(route, sellingContext)
				if sellingErr != nil {
					lastErr = sellingErr
					continue
				}
				loses := chatLoses(&relayReq, &atomic, route, pricing, sellingPricing)
				if skip, blocked := plan.deferLoss(tier, p.ID, loses); skip {
					if blocked {
						lastErr = &blockedLossError{provider: p.Name}
					}
					continue
				}

				log.Printf("relay(anthropic): model=%s -> %s provider=%d(%s) api_type=%s priority=%d loss=%v",
					inbound.Model, upstreamModel, p.ID, p.Name, p.APIType, p.Priority, loses)

				isAnthropicUpstream := GetProviderAPIType(&p) == model.APITypeAnthropic

				if inbound.Stream {
					cw := &commitWriter{c: c}
					var usage *Usage
					var stopReason string
					streamErr := withRetry(func() (err error) {
						if isAnthropicUpstream {
							usage, stopReason, err = anthropicPassthroughStream(&p, rawMap, upstreamModel, extras, anthropicVersion, cw, cw.Flush)
							return err
						}
						adapter := &anthropicSSEAdapter{w: cw, flush: cw.Flush, model: inbound.Model}
						usage, err = GetProvider(&p).Stream(&p, &relayReq, adapter, func() {})
						if err == nil {
							adapter.finish(usage)
							stopReason = adapter.stopReason()
						}
						return err
					}, func() bool { return !cw.committed })
					recordMemberOutcome(atomic.ID, streamErr)

					if streamErr != nil {
						lastErr = streamErr
						log.Printf("relay(anthropic): provider=%d(%s) failed: %v (committed=%v)", p.ID, p.Name, streamErr, cw.committed)
						if !cw.committed {
							continue
						}
						go model.CreateCallLog(&model.CallLog{
							Model: inbound.Model, UpstreamModel: upstreamModel, CallType: model.ModelTypeChat,
							ProviderID: p.ID, ProviderModelID: atomic.ID, ProviderName: p.Name, AppName: appName, AppURL: appURL, Stream: true,
							RequestID: requestID, FirstTokenMs: cw.firstTokenMs(start),
							DurationMs: time.Since(start).Milliseconds(),
							Status:     "error", ErrorMessage: "stream interrupted: " + streamErr.Error(),
							ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
						})
						return
					}

					cw.Flush()
					logCall(callLogParams{
						req: *converted, upstreamModel: upstreamModel, provider: &p,
						apiKeyID: apiKeyID, apiKeyName: apiKeyName, appName: appName, appURL: appURL,
						requestID: requestID, firstTokenMs: cw.firstTokenMs(start),
						stream: true, usage: usage, finishReason: stopReason,
						start: start, atomic: &atomic, route: route, pricing: pricing, sellingPricing: sellingPricing,
						lossRouted: loses,
					})
					return
				}

				var respBody []byte
				var usage *Usage
				var stopReason string
				sendErr := withRetry(func() (err error) {
					if isAnthropicUpstream {
						respBody, usage, stopReason, err = anthropicPassthroughSend(&p, rawMap, upstreamModel, extras, anthropicVersion)
						return err
					}
					var resp *ChatResponse
					resp, err = GetProvider(&p).Send(&p, &relayReq)
					if err == nil {
						respBody, stopReason = openAIResponseToAnthropic(resp, inbound.Model)
						usage = resp.Usage
					}
					return err
				}, nil)
				recordMemberOutcome(atomic.ID, sendErr)
				if sendErr != nil {
					lastErr = sendErr
					log.Printf("relay(anthropic): provider=%d(%s) failed: %v, trying next", p.ID, p.Name, sendErr)
					continue
				}

				c.Data(http.StatusOK, "application/json", respBody)
				logCall(callLogParams{
					req: *converted, upstreamModel: upstreamModel, provider: &p,
					apiKeyID: apiKeyID, apiKeyName: apiKeyName, appName: appName, appURL: appURL,
					requestID: requestID,
					stream:    false, usage: usage, finishReason: stopReason,
					start: start, atomic: &atomic, route: route, pricing: pricing, sellingPricing: sellingPricing,
					lossRouted: loses,
				})
				return
			}
		}
	}

	errMsg := "all providers failed"
	if lastErr != nil {
		errMsg = "all providers failed, last error: " + lastErr.Error()
	}
	anthropicError(c, http.StatusBadGateway, "api_error", errMsg)
	go model.CreateCallLog(&model.CallLog{
		Model: inbound.Model, AppName: appName, AppURL: appURL, RequestID: requestID, Stream: inbound.Stream,
		DurationMs: time.Since(start).Milliseconds(),
		Status:     "error", ErrorMessage: errMsg,
		ApiKeyID: toInt(apiKeyID), ApiKeyName: toString(apiKeyName),
	})
}

// GetProviderAPIType resolves the wire protocol the provider adapter speaks.
func GetProviderAPIType(p *model.Provider) string {
	adapter := GetProvider(p)
	if wrapper, ok := adapter.(chatDelegator); ok {
		adapter = wrapper.chatAdapter()
	}
	if _, ok := adapter.(*AnthropicProvider); ok {
		return model.APITypeAnthropic
	}
	return model.APITypeOpenAI
}

// anthropicUpstreamRequest prepares the passthrough body: model swapped to
// the upstream id, extra params merged, stream flag forced.
func anthropicUpstreamRequest(p *model.Provider, rawMap map[string]any, upstreamModel string, extras map[string]any, version string, stream bool) (*http.Request, error) {
	payload := make(map[string]any, len(rawMap))
	for k, v := range rawMap {
		payload[k] = v
	}
	payload["model"] = upstreamModel
	payload["stream"] = stream
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	body = mergeExtraParams(body, extras)

	url := apiEndpointURL(p.DefaultBaseURL(), "/v1/messages")
	httpReq, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.Key)
	httpReq.Header.Set("anthropic-version", version)
	return httpReq, nil
}

func anthropicPassthroughSend(p *model.Provider, rawMap map[string]any, upstreamModel string, extras map[string]any, version string) ([]byte, *Usage, string, error) {
	httpReq, err := anthropicUpstreamRequest(p, rawMap, upstreamModel, extras, version, false)
	if err != nil {
		return nil, nil, "", err
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, nil, "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, nil, "", fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	usage := anthropicUsageToOpenAI(parsed.Usage.InputTokens, parsed.Usage.OutputTokens,
		parsed.Usage.CacheReadInputTokens, parsed.Usage.CacheCreationInputTokens)
	return respBody, usage, parsed.StopReason, nil
}

// anthropicPassthroughStream forwards the upstream's Anthropic SSE stream
// verbatim while extracting usage and stop_reason for billing.
func anthropicPassthroughStream(p *model.Provider, rawMap map[string]any, upstreamModel string, extras map[string]any, version string, writer io.Writer, flusher func()) (*Usage, string, error) {
	httpReq, err := anthropicUpstreamRequest(p, rawMap, upstreamModel, extras, version, true)
	if err != nil {
		return nil, "", err
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, "", fmt.Errorf("upstream error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var inputTokens, outputTokens, cacheRead, cacheCreation int
	stopReason := ""
	done := false

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if _, err := fmt.Fprintf(writer, "%s\n", line); err != nil {
			return nil, "", err
		}
		if line == "" {
			flusher()
			if done {
				break
			}
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event) != nil {
			continue
		}
		switch event["type"] {
		case "message_start":
			if message, ok := event["message"].(map[string]any); ok {
				if usage, ok := message["usage"].(map[string]any); ok {
					if v, ok := usage["input_tokens"].(float64); ok {
						inputTokens = int(v)
					}
					if v, ok := usage["cache_read_input_tokens"].(float64); ok {
						cacheRead = int(v)
					}
					if v, ok := usage["cache_creation_input_tokens"].(float64); ok {
						cacheCreation = int(v)
					}
				}
			}
		case "message_delta":
			if usage, ok := event["usage"].(map[string]any); ok {
				if v, ok := usage["output_tokens"].(float64); ok {
					outputTokens = int(v)
				}
			}
			if delta, ok := event["delta"].(map[string]any); ok {
				if v, ok := delta["stop_reason"].(string); ok && v != "" {
					stopReason = v
				}
			}
		case "message_stop":
			done = true
		}
	}
	if err := scanner.Err(); err != nil && !done {
		return nil, "", err
	}
	flusher()
	return anthropicUsageToOpenAI(inputTokens, outputTokens, cacheRead, cacheCreation), stopReason, nil
}

// anthropicTextFromContent extracts plain text from an Anthropic content
// value: a string, or an array of blocks (text and nested tool_result text).
func anthropicTextFromContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type    string          `json:"type"`
		Text    string          `json:"text"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, block := range blocks {
		switch block.Type {
		case "text":
			b.WriteString(block.Text)
		case "tool_result":
			b.WriteString(anthropicTextFromContent(block.Content))
		}
	}
	return b.String()
}

// convertAnthropicInbound maps an Anthropic Messages request onto the
// internal OpenAI-shaped ChatRequest used by the relay pipeline.
func convertAnthropicInbound(a *anthropicInbound) *ChatRequest {
	req := &ChatRequest{
		Model:       a.Model,
		Stream:      a.Stream,
		MaxTokens:   a.MaxTokens,
		Temperature: a.Temperature,
		TopP:        a.TopP,
	}
	if len(a.StopSequences) > 0 {
		req.Stop = a.StopSequences
	}
	if system := anthropicTextFromContent(a.System); system != "" {
		req.Messages = append(req.Messages, ChatMessage{Role: "system", Content: system})
	}
	for _, m := range a.Messages {
		req.Messages = append(req.Messages, ChatMessage{Role: m.Role, Content: anthropicTextFromContent(m.Content)})
	}
	return req
}

// openAIResponseToAnthropic renders a normalized chat response in Anthropic
// Messages format, returning the body and the mapped stop_reason.
func openAIResponseToAnthropic(resp *ChatResponse, publicModel string) ([]byte, string) {
	content := ""
	finish := ""
	if len(resp.Choices) > 0 {
		if msg := resp.Choices[0].Message; msg != nil {
			if s, ok := msg.Content.(string); ok {
				content = s
			}
		}
		if resp.Choices[0].FinishReason != nil {
			finish = *resp.Choices[0].FinishReason
		}
	}
	stopReason := map[string]string{"stop": "end_turn", "length": "max_tokens", "tool_calls": "tool_use"}[finish]
	if stopReason == "" {
		stopReason = "end_turn"
	}

	usage := gin.H{"input_tokens": 0, "output_tokens": 0}
	if resp.Usage != nil {
		cached := resp.Usage.CachedPromptTokens()
		usage = gin.H{
			"input_tokens":                resp.Usage.PromptTokens - cached,
			"output_tokens":               resp.Usage.CompletionTokens,
			"cache_read_input_tokens":     cached,
			"cache_creation_input_tokens": 0,
		}
	}

	id := resp.ID
	if id == "" {
		id = fmt.Sprintf("msg_%d", time.Now().UnixNano())
	}
	body, _ := json.Marshal(gin.H{
		"id":            id,
		"type":          "message",
		"role":          "assistant",
		"model":         publicModel,
		"content":       []gin.H{{"type": "text", "text": content}},
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage":         usage,
	})
	return body, stopReason
}

// anthropicSSEAdapter rewrites the OpenAI-format SSE stream produced by the
// provider adapters into Anthropic Messages stream events on the fly.
type anthropicSSEAdapter struct {
	w            io.Writer
	flush        func()
	model        string
	buf          bytes.Buffer
	id           string
	opened       bool
	closed       bool
	finishReason string
}

func (a *anthropicSSEAdapter) emit(event string, payload any) {
	data, _ := json.Marshal(payload)
	fmt.Fprintf(a.w, "event: %s\ndata: %s\n\n", event, data)
	a.flush()
}

func (a *anthropicSSEAdapter) open() {
	if a.opened {
		return
	}
	a.opened = true
	a.id = fmt.Sprintf("msg_%d", time.Now().UnixNano())
	a.emit("message_start", gin.H{"type": "message_start", "message": gin.H{
		"id": a.id, "type": "message", "role": "assistant", "model": a.model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": gin.H{"input_tokens": 0, "output_tokens": 0},
	}})
	a.emit("content_block_start", gin.H{"type": "content_block_start", "index": 0, "content_block": gin.H{"type": "text", "text": ""}})
}

func (a *anthropicSSEAdapter) Write(p []byte) (int, error) {
	a.buf.Write(p)
	for {
		line, err := a.buf.ReadString('\n')
		if err != nil {
			// Keep the partial line for the next Write
			a.buf.WriteString(line)
			break
		}
		line = strings.TrimRight(line, "\r\n")
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			continue
		}
		var chunk ChatStreamChunk
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		for _, choice := range chunk.Choices {
			if choice.FinishReason != nil && *choice.FinishReason != "" {
				a.finishReason = *choice.FinishReason
			}
			if choice.Delta == nil {
				continue
			}
			text, _ := choice.Delta.Content.(string)
			if text == "" {
				continue
			}
			a.open()
			a.emit("content_block_delta", gin.H{"type": "content_block_delta", "index": 0, "delta": gin.H{"type": "text_delta", "text": text}})
		}
	}
	return len(p), nil
}

func (a *anthropicSSEAdapter) stopReason() string {
	stop := map[string]string{"stop": "end_turn", "length": "max_tokens", "tool_calls": "tool_use"}[a.finishReason]
	if stop == "" {
		stop = "end_turn"
	}
	return stop
}

// finish closes the Anthropic event stream with usage accounting.
func (a *anthropicSSEAdapter) finish(usage *Usage) {
	if a.closed {
		return
	}
	a.closed = true
	a.open()
	a.emit("content_block_stop", gin.H{"type": "content_block_stop", "index": 0})

	usagePayload := gin.H{"output_tokens": 0}
	if usage != nil {
		cached := usage.CachedPromptTokens()
		usagePayload = gin.H{
			"input_tokens":            usage.PromptTokens - cached,
			"output_tokens":           usage.CompletionTokens,
			"cache_read_input_tokens": cached,
		}
	}
	a.emit("message_delta", gin.H{"type": "message_delta", "delta": gin.H{"stop_reason": a.stopReason(), "stop_sequence": nil}, "usage": usagePayload})
	a.emit("message_stop", gin.H{"type": "message_stop"})
}
