package relay

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/grouter/grouter/model"
)

func resetHealth() {
	healthMu.Lock()
	health = map[int]*memberHealth{}
	healthMu.Unlock()
}

func TestFailureClassification(t *testing.T) {
	cases := []struct {
		err              error
		transient, count bool
	}{
		{fmt.Errorf("upstream error (status 503): busy"), true, true},
		{fmt.Errorf("upstream error (status 429): slow down"), true, true},
		{&UpstreamError{Status: 502}, true, true},
		{fmt.Errorf("upstream error (status 401): bad key"), false, true},
		{&UpstreamError{Status: 404}, false, true},
		{fmt.Errorf("upstream error (status 400): bad request"), false, false},
		{&UpstreamError{Status: 422, Type: "content_policy_violation"}, false, false},
		{errors.New("no request variant rule matches"), false, false},
	}
	for _, c := range cases {
		if got := isTransient(c.err); got != c.transient {
			t.Errorf("isTransient(%v) = %v, want %v", c.err, got, c.transient)
		}
		if got := countsAgainstMember(c.err); got != c.count {
			t.Errorf("countsAgainstMember(%v) = %v, want %v", c.err, got, c.count)
		}
	}
}

func TestBreakerOpensAfterConsecutiveFailures(t *testing.T) {
	resetHealth()
	t.Cleanup(resetHealth)
	busy := fmt.Errorf("upstream error (status 503): busy")
	for i := 0; i < failureThreshold-1; i++ {
		recordMemberFailure(7, busy)
	}
	if breakerOpen(7) {
		t.Fatal("breaker opened before the threshold")
	}
	// Request errors neither count nor reset the streak
	recordMemberFailure(7, fmt.Errorf("upstream error (status 400): bad request"))
	recordMemberFailure(7, busy)
	if !breakerOpen(7) {
		t.Fatal("breaker should open at the threshold")
	}
	if snap := MemberHealthSnapshot()[7]; snap.OpenUntil == nil || snap.ConsecutiveFailures != failureThreshold {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	recordMemberSuccess(7)
	if breakerOpen(7) || len(MemberHealthSnapshot()) != 0 {
		t.Fatal("a success should close the breaker")
	}
}

func TestWithRetryRetriesTransientFailuresOnce(t *testing.T) {
	calls := 0
	err := withRetry(func() error {
		calls++
		if calls == 1 {
			return fmt.Errorf("upstream error (status 503): busy")
		}
		return nil
	}, nil)
	if err != nil || calls != 2 {
		t.Fatalf("err=%v calls=%d, want a successful second call", err, calls)
	}

	calls = 0
	_ = withRetry(func() error { calls++; return fmt.Errorf("upstream error (status 400): bad") }, nil)
	if calls != 1 {
		t.Fatalf("a request error must not be retried, got %d calls", calls)
	}

	calls = 0
	_ = withRetry(func() error { calls++; return fmt.Errorf("upstream error (status 503): busy") }, func() bool { return false })
	if calls != 1 {
		t.Fatalf("an unsafe retry (stream already started) must not happen, got %d calls", calls)
	}
}

func TestImageRoutingTriesTrippedMembersLast(t *testing.T) {
	resetHealth()
	t.Cleanup(resetHealth)
	var hits []string
	upstream := func(name string) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits = append(hits, name)
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"created":1700000000,"data":[{"b64_json":"aaa"}]}`))
		}))
		t.Cleanup(server.Close)
		return server.URL
	}
	route := &model.ModelRoute{
		PublicModel: "img", ModelType: model.ModelTypeImage,
		Members: []model.ModelRouteMember{
			{Priority: 10, Weight: 1, ProviderModel: model.ProviderModel{ID: 1, UpstreamModel: "m",
				Provider: model.Provider{ID: 101, Name: "tripped", Type: model.ProviderTypeOpenAI, Key: "k", BaseURL: upstream("tripped")}}},
			{Priority: 0, Weight: 1, ProviderModel: model.ProviderModel{ID: 2, UpstreamModel: "m",
				Provider: model.Provider{ID: 102, Name: "healthy", Type: model.ProviderTypeOpenAI, Key: "k", BaseURL: upstream("healthy")}}},
		},
	}
	for i := 0; i < failureThreshold; i++ {
		recordMemberFailure(1, fmt.Errorf("upstream error (status 503): busy"))
	}

	_, p, _, err := generateThroughRoute(&ImageRequest{Model: "img", Prompt: "a cat"}, route)
	if err != nil || p.Name != "healthy" || strings.Join(hits, ",") != "healthy" {
		t.Fatalf("served by %v (err %v), hits %v; the tripped higher-priority member should wait", p, err, hits)
	}

	// With no healthy member left the tripped one is still the last resort
	route.Members = route.Members[:1]
	hits = nil
	if _, p, _, err = generateThroughRoute(&ImageRequest{Model: "img", Prompt: "a cat"}, route); err != nil || p.Name != "tripped" {
		t.Fatalf("served by %v (err %v), want the tripped member as a last resort", p, err)
	}
	if breakerOpen(1) {
		t.Fatal("the last-resort success should close the breaker")
	}
}
