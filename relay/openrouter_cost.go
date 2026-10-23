package relay

import (
	"encoding/json"
	"strings"

	"github.com/grouter/grouter/model"
)

// OpenRouter reports what each request actually cost in usage.cost (USD),
// which depends on the upstream provider its router picked. That beats the
// configured per-token price, so it is recorded as the call's provider cost.

// withOpenRouterUsage asks OpenRouter to include cost accounting in usage.
func withOpenRouterUsage(provider *model.Provider, body []byte) []byte {
	if provider.Type != model.ProviderTypeOpenRouter {
		return body
	}
	return mergeExtraParams(body, map[string]any{"usage": map[string]any{"include": true}})
}

type openRouterUsageCost struct {
	Cost        *float64 `json:"cost"`
	IsBYOK      bool     `json:"is_byok"`
	CostDetails *struct {
		UpstreamInferenceCost *float64 `json:"upstream_inference_cost"`
	} `json:"cost_details"`
}

// actualCostUSD is what the request cost the gateway: OpenRouter's charge,
// plus the provider's own bill when it ran on our key (BYOK), where
// OpenRouter's charge is only its fee.
func (u openRouterUsageCost) actualCostUSD() *float64 {
	if u.Cost == nil {
		return nil
	}
	cost := *u.Cost
	if u.IsBYOK && u.CostDetails != nil && u.CostDetails.UpstreamInferenceCost != nil {
		cost += *u.CostDetails.UpstreamInferenceCost
	}
	return &cost
}

// openRouterResponseCost reads the actual cost out of a chat completion body.
func openRouterResponseCost(body []byte) *float64 {
	var resp struct {
		Usage *openRouterUsageCost `json:"usage"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Usage == nil {
		return nil
	}
	return resp.Usage.actualCostUSD()
}

// stripOpenRouterStreamCost takes the cost out of an SSE "data: {...}" line
// before it is relayed: callers are billed at the gateway's selling price and
// must not see what the upstream charged. It returns the line to forward and
// the actual cost when the line carried one.
func stripOpenRouterStreamCost(line string) (string, *float64) {
	data := strings.TrimPrefix(line, "data: ")
	if !strings.Contains(data, `"cost`) {
		return line, nil
	}
	var chunk map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &chunk); err != nil || chunk["usage"] == nil {
		return line, nil
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(chunk["usage"], &usage); err != nil {
		return line, nil
	}
	var cost openRouterUsageCost
	_ = json.Unmarshal(chunk["usage"], &cost)
	delete(usage, "cost")
	delete(usage, "cost_details")
	delete(usage, "is_byok")
	strippedUsage, err := json.Marshal(usage)
	if err != nil {
		return line, nil
	}
	chunk["usage"] = strippedUsage
	stripped, err := json.Marshal(chunk)
	if err != nil {
		return line, nil
	}
	return "data: " + string(stripped), cost.actualCostUSD()
}
