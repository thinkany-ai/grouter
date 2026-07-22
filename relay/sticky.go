package relay

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"strings"

	"github.com/grouter/grouter/model"
)

// sessionFingerprint derives a stable identity for a conversation so routing
// can keep it on one provider (prefix caches are per provider). Priority:
// explicit X-Session-Id header > prompt_cache_key from the request body >
// api key + the conversation's opening messages, which stay constant across
// turns of the same conversation.
func sessionFingerprint(sessionID string, apiKeyID int, req *ChatRequest) string {
	if sessionID != "" {
		return "sid:" + sessionID
	}
	if req.PromptCacheKey != "" {
		return "pck:" + req.PromptCacheKey
	}

	// Use only parts that are identical on every turn of one conversation:
	// the first system message (if any) and the first user message.
	var b strings.Builder
	fmt.Fprintf(&b, "key:%d", apiKeyID)
	gotSystem, gotUser := false, false
	for _, m := range req.Messages {
		if (m.Role != "system" || gotSystem) && (m.Role != "user" || gotUser) {
			continue
		}
		text, ok := m.Content.(string)
		if !ok {
			if raw, err := json.Marshal(m.Content); err == nil {
				text = string(raw)
			}
		}
		if len(text) > 256 {
			text = text[:256]
		}
		b.WriteString("|")
		b.WriteString(m.Role)
		b.WriteString(":")
		b.WriteString(text)
		if m.Role == "system" {
			gotSystem = true
		} else {
			gotUser = true
		}
		if gotUser {
			break // system precedes user in practice; stop at the first user turn
		}
	}
	return b.String()
}

// mix64 is the murmur3/splitmix finalizer: full-avalanche bit mixing
func mix64(x uint64) uint64 {
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	x *= 0xc4ceb9fe1a85ec53
	x ^= x >> 33
	return x
}

// stickyOrder orders providers deterministically per fingerprint using
// weighted rendezvous hashing: the same fingerprint always yields the same
// order (so a conversation sticks to one provider and its fallback chain is
// stable), while across different fingerprints providers are picked
// proportionally to their weights. An empty fingerprint falls back to the
// random weighted shuffle.
func stickyOrder(providers []model.Provider, fingerprint string) []model.Provider {
	if fingerprint == "" {
		return weightedShuffle(providers)
	}
	if len(providers) <= 1 {
		return providers
	}

	type scored struct {
		p model.Provider
		s float64
	}
	items := make([]scored, 0, len(providers))
	for _, p := range providers {
		h := fnv.New64a()
		fmt.Fprintf(h, "%d|", p.ID)
		h.Write([]byte(fingerprint))
		// FNV alone avalanches poorly on short inputs; finalize with a
		// murmur3-style mixer before mapping to (0,1)
		u := (float64(mix64(h.Sum64())>>11) + 0.5) / float64(1<<53)
		w := float64(p.Weight)
		if w <= 0 {
			w = 1
		}
		items = append(items, scored{p, -math.Log(u) / w})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].s < items[j].s })

	out := make([]model.Provider, len(items))
	for i, it := range items {
		out[i] = it.p
	}
	return out
}
