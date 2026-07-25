package relay

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Upstream failures used to be flattened into a string ("upstream error
// (status 422): <the whole response body>"), which forced every client to
// scrape JSON back out of a message. These types keep the pieces separate all
// the way to the caller: which provider failed, the status it returned, the
// error type it named, and one human-readable sentence.

const maxUpstreamMessage = 512

// UpstreamError is one provider's refusal, parsed.
type UpstreamError struct {
	// Provider is the gateway provider that made the call (empty until the
	// routing loop attributes it).
	Provider string
	// Status is the upstream HTTP status, 0 when the request never got one.
	Status int
	// Type is the upstream's own error type when it reports one, e.g.
	// "content_policy_violation"; otherwise "upstream_error".
	Type string
	// Message is the sentence to show a human.
	Message string
	// Body is the raw upstream payload, kept for logs — never relayed.
	Body string
}

func (e *UpstreamError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("upstream error (status %d): %s", e.Status, e.Message)
	}
	return e.Message
}

// newUpstreamError parses the error shapes image providers actually return:
//
//	fal:    {"detail":[{"msg":"…","type":"…"}]} or {"detail":"…"}
//	OpenAI: {"error":{"message":"…","type":"…","code":"…"}}
//
// Anything unrecognized falls back to the (truncated) raw body, so no
// information is lost — it just isn't structured.
func newUpstreamError(status int, body []byte) *UpstreamError {
	err := &UpstreamError{
		Status:  status,
		Type:    "upstream_error",
		Message: truncateMessage(strings.TrimSpace(string(body))),
		Body:    string(body),
	}

	var payload struct {
		Detail json.RawMessage `json:"detail"`
		Error  *struct {
			Message string          `json:"message"`
			Type    string          `json:"type"`
			Code    json.RawMessage `json:"code"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return err
	}

	if payload.Error != nil && payload.Error.Message != "" {
		err.Message = truncateMessage(payload.Error.Message)
		if payload.Error.Type != "" {
			err.Type = payload.Error.Type
		} else if code := stringOrNumber(payload.Error.Code); code != "" {
			err.Type = code
		}
		return err
	}

	if len(payload.Detail) > 0 {
		if msg, kind := parseDetail(payload.Detail); msg != "" {
			err.Message = truncateMessage(msg)
			if kind != "" {
				err.Type = kind
			}
			return err
		}
	}

	if payload.Message != "" {
		err.Message = truncateMessage(payload.Message)
	}
	return err
}

// parseDetail handles FastAPI-style `detail`, which is either a string or a
// list of validation items carrying `msg`/`type`.
func parseDetail(raw json.RawMessage) (message, kind string) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, ""
	}

	var items []struct {
		Msg     string `json:"msg"`
		Message string `json:"message"`
		Type    string `json:"type"`
	}
	if json.Unmarshal(raw, &items) == nil && len(items) > 0 {
		first := items[0]
		if first.Msg != "" {
			return first.Msg, first.Type
		}
		return first.Message, first.Type
	}
	return "", ""
}

func stringOrNumber(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var number float64
	if json.Unmarshal(raw, &number) == nil {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}
	return ""
}

func truncateMessage(value string) string {
	if len(value) <= maxUpstreamMessage {
		return value
	}
	return value[:maxUpstreamMessage] + "…"
}

// RouteError is what a caller gets when every provider on a route failed. It
// keeps each attempt so the response can explain all of them, not just the
// last one.
type RouteError struct {
	Attempts []*UpstreamError
}

func (e *RouteError) Error() string {
	last := e.Last()
	if last == nil {
		return "all providers failed"
	}
	return "all providers failed, last error: " + last.Error()
}

func (e *RouteError) Last() *UpstreamError {
	if len(e.Attempts) == 0 {
		return nil
	}
	return e.Attempts[len(e.Attempts)-1]
}

// errorPayload renders an error as the object the API returns under "error".
// A structured upstream failure keeps its status code, type and provider; any
// other error degrades to the plain message it always was.
func errorPayload(err error, fallbackType string) map[string]any {
	if err == nil {
		return nil
	}

	switch typed := err.(type) {
	case *RouteError:
		last := typed.Last()
		if last == nil {
			break
		}
		payload := upstreamPayload(last)
		if len(typed.Attempts) > 1 {
			attempts := make([]map[string]any, 0, len(typed.Attempts))
			for _, attempt := range typed.Attempts {
				attempts = append(attempts, upstreamPayload(attempt))
			}
			payload["errors"] = attempts
		}
		return payload
	case *UpstreamError:
		return upstreamPayload(typed)
	}

	return map[string]any{"message": err.Error(), "type": fallbackType}
}

func upstreamPayload(err *UpstreamError) map[string]any {
	payload := map[string]any{"message": err.Message, "type": err.Type}
	if err.Status > 0 {
		payload["code"] = err.Status
	}
	if err.Provider != "" {
		payload["provider"] = err.Provider
	}
	return payload
}
