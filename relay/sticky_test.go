package relay

import (
	"fmt"
	"testing"

	"github.com/grouter/grouter/model"
)

func TestSessionFingerprintPriorityAndStability(t *testing.T) {
	req := &ChatRequest{Messages: []ChatMessage{
		{Role: "system", Content: "you are helpful"},
		{Role: "user", Content: "hello"},
	}}

	// explicit session id wins
	if got := sessionFingerprint("s1", 7, req); got != "sid:s1" {
		t.Errorf("session id priority: got %q", got)
	}
	// prompt_cache_key next
	req2 := &ChatRequest{PromptCacheKey: "conv-42", Messages: req.Messages}
	if got := sessionFingerprint("", 7, req2); got != "pck:conv-42" {
		t.Errorf("prompt_cache_key priority: got %q", got)
	}

	// prefix fingerprint is stable as the conversation grows
	turn1 := sessionFingerprint("", 7, req)
	longer := &ChatRequest{Messages: append(append([]ChatMessage{}, req.Messages...),
		ChatMessage{Role: "assistant", Content: "hi there"},
		ChatMessage{Role: "user", Content: "next question"},
	)}
	turn2 := sessionFingerprint("", 7, longer)
	if turn1 != turn2 {
		t.Errorf("fingerprint changed across turns: %q vs %q", turn1, turn2)
	}

	// different api keys / different conversations diverge
	if sessionFingerprint("", 8, req) == turn1 {
		t.Error("different api key should change fingerprint")
	}
	other := &ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "different opening"}}}
	if sessionFingerprint("", 7, other) == turn1 {
		t.Error("different opening should change fingerprint")
	}
}

func TestStickyOrderDeterministicAndWeighted(t *testing.T) {
	providers := []model.Provider{
		{ID: 1, Weight: 3},
		{ID: 2, Weight: 1},
	}

	// deterministic: same fingerprint, same order every time
	first := stickyOrder(providers, "conv-a")
	for i := 0; i < 20; i++ {
		again := stickyOrder(providers, "conv-a")
		if again[0].ID != first[0].ID || again[1].ID != first[1].ID {
			t.Fatalf("order not deterministic: %v vs %v", again, first)
		}
	}

	// weighted: across many conversations, first place follows weights ~3:1
	wins := map[int]int{}
	const n = 20000
	for i := 0; i < n; i++ {
		got := stickyOrder(providers, fmt.Sprintf("conv-%d", i))
		wins[got[0].ID]++
	}
	ratio := float64(wins[1]) / float64(wins[2])
	if ratio < 2.6 || ratio > 3.4 {
		t.Errorf("weight distribution off: wins=%v ratio=%.2f, want ~3.0", wins, ratio)
	}
}
