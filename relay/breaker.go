package relay

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// Circuit breaking keeps a failing route member from costing every request a
// wasted round trip. Each atomic model (provider model id) tracks consecutive
// upstream failures in memory; after failureThreshold in a row it is "open"
// for a cooldown that doubles on each re-trip, up to maxCooldown. An open
// member is not removed from routing — it moves behind every healthy member,
// so it is still tried when nothing else works. When the cooldown ends the
// member is tried again in place; one success closes it fully.
const (
	failureThreshold = 3
	baseCooldown     = 30 * time.Second
	maxCooldown      = 5 * time.Minute
)

type memberHealth struct {
	consecutiveFailures int
	trips               int // consecutive times the breaker opened; sets the cooldown
	openUntil           time.Time
	lastError           string
	lastFailureAt       time.Time
}

var (
	healthMu sync.Mutex
	health   = map[int]*memberHealth{}
)

// breakerOpen reports whether a member is cooling down after repeated failures.
func breakerOpen(modelID int) bool {
	healthMu.Lock()
	defer healthMu.Unlock()
	h := health[modelID]
	return h != nil && time.Now().Before(h.openUntil)
}

// recordMemberSuccess closes a member's breaker and forgets its failures.
func recordMemberSuccess(modelID int) {
	healthMu.Lock()
	defer healthMu.Unlock()
	delete(health, modelID)
}

// RecordMemberSuccess lets a passing console connectivity test close a breaker.
func RecordMemberSuccess(modelID int) { recordMemberSuccess(modelID) }

// recordMemberFailure counts a failed upstream call against a member when the
// failure says something about the member rather than the request.
func recordMemberFailure(modelID int, err error) {
	if !countsAgainstMember(err) {
		return
	}
	healthMu.Lock()
	defer healthMu.Unlock()
	h := health[modelID]
	if h == nil {
		h = &memberHealth{}
		health[modelID] = h
	}
	now := time.Now()
	h.consecutiveFailures++
	h.lastError = truncateMessage(err.Error())
	h.lastFailureAt = now
	if h.consecutiveFailures >= failureThreshold && !now.Before(h.openUntil) {
		h.trips++
		cooldown := baseCooldown << (h.trips - 1)
		if cooldown <= 0 || cooldown > maxCooldown {
			cooldown = maxCooldown
		}
		h.openUntil = now.Add(cooldown)
	}
}

// MemberHealth is the breaker state of one atomic model, for the console.
type MemberHealth struct {
	ConsecutiveFailures int        `json:"consecutive_failures"`
	OpenUntil           *time.Time `json:"open_until,omitempty"`
	LastError           string     `json:"last_error,omitempty"`
	LastFailureAt       *time.Time `json:"last_failure_at,omitempty"`
}

// MemberHealthSnapshot returns every member with recent failures, keyed by
// provider model id. Members absent from the map are healthy.
func MemberHealthSnapshot() map[int]MemberHealth {
	healthMu.Lock()
	defer healthMu.Unlock()
	now := time.Now()
	out := make(map[int]MemberHealth, len(health))
	for id, h := range health {
		state := MemberHealth{ConsecutiveFailures: h.consecutiveFailures, LastError: h.lastError}
		if now.Before(h.openUntil) {
			until := h.openUntil
			state.OpenUntil = &until
		}
		if !h.lastFailureAt.IsZero() {
			at := h.lastFailureAt
			state.LastFailureAt = &at
		}
		out[id] = state
	}
	return out
}

var statusPattern = regexp.MustCompile(`status (\d{3})`)

// upstreamStatus extracts the HTTP status of a failed upstream call: from a
// parsed UpstreamError, or from the "upstream error (status N)" text the chat
// adapters produce. 0 means the call never got a response.
func upstreamStatus(err error) int {
	var upstream *UpstreamError
	if errors.As(err, &upstream) {
		return upstream.Status
	}
	if m := statusPattern.FindStringSubmatch(err.Error()); m != nil {
		status, _ := strconv.Atoi(m[1])
		return status
	}
	return 0
}

// isTransient reports failures worth retrying on the same member: no
// response at all (network error, timeout), timeouts, rate limits, and server
// errors.
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	switch status := upstreamStatus(err); {
	case status == 0:
		var netErr net.Error
		return errors.As(err, &netErr) || errors.Is(err, context.DeadlineExceeded) || isConnectionError(err)
	case status == 408, status == 425, status == 429, status >= 500:
		return true
	}
	return false
}

// countsAgainstMember reports failures that say the member itself is unwell:
// transient failures plus rejected credentials, exhausted balance, and a
// missing model. Request-specific refusals (400, 413, 422 such as invalid
// parameters or content policy) would fail on any member and do not count.
func countsAgainstMember(err error) bool {
	if isTransient(err) {
		return true
	}
	switch upstreamStatus(err) {
	case 401, 402, 403, 404:
		return true
	}
	return false
}

func isConnectionError(err error) bool {
	var opErr *net.OpError
	return errors.As(err, &opErr) || errors.Is(err, net.ErrClosed)
}

// retryDelay is the pause before retrying a member after a transient failure.
const retryDelay = 500 * time.Millisecond

// withRetry runs one upstream call against a member and, after a transient
// failure, retries it once — but only while safe reports nothing has reached
// the caller yet (a stream that has started cannot be replayed).
func withRetry(call func() error, safe func() bool) error {
	err := call()
	if err != nil && isTransient(err) && (safe == nil || safe()) {
		time.Sleep(retryDelay)
		err = call()
	}
	return err
}

// recordMemberOutcome feeds one finished upstream call into the breaker.
func recordMemberOutcome(modelID int, err error) {
	if err == nil {
		recordMemberSuccess(modelID)
	} else {
		recordMemberFailure(modelID, err)
	}
}
