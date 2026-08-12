package relay

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/grouter/grouter/model"
)

// resolvedPricing is the immutable rule snapshot selected before an upstream
// request is sent. It follows the successful result into logging so failover
// can never accidentally bill with another provider model's rule.
type resolvedPricing struct {
	RuleName               string
	Params                 string
	Rates                  model.PricingRates
	MatchedCharges         int
	ParameterItems         int
	ParameterItemsMicroUSD int64
}

// resolvedModelRule is the one immutable request variant selected before an
// upstream call. Endpoint, model-owned params, and provider cost all come from
// the same match so routing and billing cannot drift apart.
type resolvedModelRule struct {
	UpstreamModel    string
	ConfiguredParams map[string]any
	ExplicitEndpoint bool
	Pricing          *resolvedPricing
}

func matchModelRule(atomic *model.ProviderModel, context map[string]any) ([]model.PricingRule, *model.PricingRule, error) {
	rules, err := model.ParsePricingRules(atomic.PricingRules)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid pricing rules for model %s: %w", atomic.Name, err)
	}
	if len(rules) == 0 {
		return nil, nil, nil
	}
	rule, ok := model.MatchPricingRule(rules, context)
	if !ok {
		encoded, _ := json.Marshal(context)
		return nil, nil, fmt.Errorf("no request variant rule matches model %s parameters %s", atomic.Name, encoded)
	}
	return rules, rule, nil
}

func resolvedPricingForRule(rules []model.PricingRule, rule *model.PricingRule, context map[string]any) *resolvedPricing {
	if rule == nil {
		return nil
	}
	matched := make(map[string]any, len(rule.When))
	for key := range rule.When {
		matched[key] = context[key]
	}
	for _, condition := range rule.Conditions {
		value, _ := model.LookupPricingParam(context, condition.Path)
		matched[condition.Path] = value
	}
	for _, charge := range rule.Charges {
		for _, condition := range charge.Conditions {
			value, _ := model.LookupPricingParam(context, condition.Path)
			matched[condition.Path] = value
		}
		if charge.ParameterPath != "" {
			value, _ := model.LookupPricingParam(context, charge.ParameterPath)
			matched[charge.ParameterPath] = value
		}
	}
	encoded, _ := json.Marshal(matched)
	name := rule.Name
	if name == "" {
		name = fmt.Sprintf("rule-%d", pricingRuleIndex(rules, rule)+1)
	}
	charges := rule.ResolveCharges(context)
	return &resolvedPricing{
		RuleName: name, Params: string(encoded), Rates: charges.Rates,
		MatchedCharges: charges.MatchedCharges, ParameterItems: charges.ParameterItems, ParameterItemsMicroUSD: charges.ParameterItemsMicroUSD,
	}
}

func requireMatchedCharge(atomic *model.ProviderModel, pricing *resolvedPricing, context map[string]any) error {
	if pricing == nil || pricing.MatchedCharges > 0 {
		return nil
	}
	encoded, _ := json.Marshal(context)
	return fmt.Errorf("request variant %s matched model %s, but no provider-cost charge matches parameters %s", pricing.RuleName, atomic.Name, encoded)
}

func resolveModelPricing(atomic *model.ProviderModel, context map[string]any) (*resolvedPricing, error) {
	rules, rule, err := matchModelRule(atomic, context)
	if err != nil {
		return nil, err
	}
	pricing := resolvedPricingForRule(rules, rule, context)
	if err := requireMatchedCharge(atomic, pricing, context); err != nil {
		return nil, err
	}
	return pricing, nil
}

// resolveRoutePricing selects the caller-facing selling-price rule against
// the same effective request that will be sent to the chosen provider. An
// empty route rule set preserves the legacy flat-price / cost-markup modes.
func resolveRoutePricing(route *model.ModelRoute, context map[string]any) (*resolvedPricing, error) {
	if route == nil || route.InheritPrices {
		return nil, nil
	}
	rules, err := model.ParseRoutePricingRules(route.PricingRules)
	if err != nil {
		return nil, fmt.Errorf("invalid selling-price rules for route %s: %w", route.PublicModel, err)
	}
	if len(rules) == 0 {
		return nil, nil
	}
	rule, ok := model.MatchPricingRule(rules, context)
	if !ok {
		encoded, _ := json.Marshal(context)
		return nil, fmt.Errorf("no selling-price rule matches route %s parameters %s", route.PublicModel, encoded)
	}
	pricing := resolvedPricingForRule(rules, rule, context)
	if pricing.MatchedCharges == 0 {
		encoded, _ := json.Marshal(context)
		return nil, fmt.Errorf("selling-price rule %s matched route %s, but no charge matches parameters %s", pricing.RuleName, route.PublicModel, encoded)
	}
	return pricing, nil
}

func modelRulesSelectEndpoints(atomic *model.ProviderModel) bool {
	rules, err := model.ParsePricingRules(atomic.PricingRules)
	if err != nil {
		// Let resolveModelRule surface the configuration error instead of an
		// older video-mode mapping failing first and hiding the real cause.
		return strings.TrimSpace(atomic.PricingRules) != ""
	}
	for i := range rules {
		if strings.TrimSpace(rules[i].UpstreamModel) != "" {
			return true
		}
	}
	return false
}

// resolveModelRule selects a rule and returns the endpoint and configured
// params it owns. fallbackEndpoint/fallbackParams preserve legacy model/edit
// routing when a saved cost-only rule has no endpoint yet.
func resolveModelRule(atomic *model.ProviderModel, context map[string]any, fallbackEndpoint string, fallbackParams map[string]any) (*resolvedModelRule, error) {
	rules, rule, err := matchModelRule(atomic, context)
	if err != nil {
		return nil, err
	}
	pricing := resolvedPricingForRule(rules, rule, context)
	if err := requireMatchedCharge(atomic, pricing, context); err != nil {
		return nil, err
	}
	resolved := &resolvedModelRule{
		UpstreamModel:    fallbackEndpoint,
		ConfiguredParams: fallbackParams,
		Pricing:          pricing,
	}
	if rule == nil {
		return resolved, nil
	}
	if endpoint := strings.TrimSpace(rule.UpstreamModel); endpoint != "" {
		resolved.UpstreamModel = endpoint
		resolved.ExplicitEndpoint = true
		// A new explicit endpoint starts from model-wide params, not an older
		// mode-specific compatibility mapping that happens to have matched too.
		resolved.ConfiguredParams = parseExtraParams(atomic.ExtraParams)
	}
	resolved.ConfiguredParams = mergeRequestParams(resolved.ConfiguredParams, rule.Params)
	return resolved, nil
}

func pricingRuleIndex(rules []model.PricingRule, matched *model.PricingRule) int {
	for i := range rules {
		if &rules[i] == matched {
			return i
		}
	}
	return 0
}

func (p *resolvedPricing) apply(entry *model.CallLog, usage model.PricingUsage, callType string) {
	if p == nil {
		return
	}
	entry.PricingRule = p.RuleName
	entry.PricingParams = p.Params
	ratesJSON, _ := json.Marshal(p.Rates)
	usageJSON, _ := json.Marshal(usage)
	if p.ParameterItems > 0 || p.ParameterItemsMicroUSD > 0 {
		var loggedRates map[string]any
		if json.Unmarshal(ratesJSON, &loggedRates) == nil {
			loggedRates["parameter_items_cost_micro_usd"] = p.ParameterItemsMicroUSD
			ratesJSON, _ = json.Marshal(loggedRates)
		}
		var loggedUsage map[string]any
		if json.Unmarshal(usageJSON, &loggedUsage) == nil {
			loggedUsage["parameter_items"] = p.ParameterItems
			usageJSON, _ = json.Marshal(loggedUsage)
		}
	}
	entry.PricingRates = string(ratesJSON)
	entry.PricingUsage = string(usageJSON)
	entry.CostMicroUSD = p.Rates.AmountMicroUSD(usage) + p.ParameterItemsMicroUSD

	// Keep the original typed log columns populated for existing dashboards
	// and API consumers while pricing_rates remains the complete source.
	entry.InputPriceMicroUSDPerM = priceValue(p.Rates.InputTokensMicroUSDPerM)
	entry.CachedInputPriceMicroUSDPerM = priceValue(p.Rates.CachedInputTokensMicroUSDPerM)
	entry.OutputPriceMicroUSDPerM = priceValue(p.Rates.OutputTokensMicroUSDPerM)
	switch callType {
	case model.ModelTypeImage:
		entry.ImagePriceMicroUSD = priceValue(p.Rates.PerOutputMicroUSD)
	case model.ModelTypeVideo:
		entry.VideoPriceMicroUSD = priceValue(p.Rates.PerOutputMicroUSD)
		entry.VideoPriceMicroUSDPerSecond = priceValue(p.Rates.PerSecondMicroUSD)
	case model.ModelTypeAudio:
		entry.AudioPriceMicroUSD = priceValue(p.Rates.PerOutputMicroUSD)
		entry.AudioPriceMicroUSDPerSecond = priceValue(p.Rates.PerSecondMicroUSD)
	case model.ModelTypeMusic:
		entry.MusicPriceMicroUSD = priceValue(p.Rates.PerOutputMicroUSD)
		entry.MusicPriceMicroUSDPerSecond = priceValue(p.Rates.PerSecondMicroUSD)
	}
	if p.Rates.ProviderCreditsMicroUSDPerK != nil {
		entry.BillingMode = model.BillingModeProviderCredits
		entry.Credits = usage.ProviderCredits
		entry.CreditPriceMicroUSDPerK = *p.Rates.ProviderCreditsMicroUSDPerK
	} else if p.Rates.InputCharactersMicroUSDPerK != nil {
		entry.BillingMode = model.BillingModeInputCharacters
		entry.Credits = usage.InputCharacters
		entry.CreditPriceMicroUSDPerK = *p.Rates.InputCharactersMicroUSDPerK
	}
}

// applySelling calculates the amount charged to the caller without touching
// the provider-cost snapshot recorded by apply. Keeping the two rule audits
// separate makes route margin explainable after the request has completed.
func (p *resolvedPricing) applySelling(entry *model.CallLog, usage model.PricingUsage) {
	if p == nil {
		return
	}
	entry.SellingPricingRule = p.RuleName
	entry.SellingPricingParams = p.Params
	ratesJSON, _ := json.Marshal(p.Rates)
	usageJSON, _ := json.Marshal(usage)
	if p.ParameterItems > 0 || p.ParameterItemsMicroUSD > 0 {
		var loggedRates map[string]any
		if json.Unmarshal(ratesJSON, &loggedRates) == nil {
			loggedRates["parameter_items_price_micro_usd"] = p.ParameterItemsMicroUSD
			ratesJSON, _ = json.Marshal(loggedRates)
		}
		var loggedUsage map[string]any
		if json.Unmarshal(usageJSON, &loggedUsage) == nil {
			loggedUsage["parameter_items"] = p.ParameterItems
			usageJSON, _ = json.Marshal(loggedUsage)
		}
	}
	entry.SellingPricingRates = string(ratesJSON)
	entry.SellingPricingUsage = string(usageJSON)
	entry.ChargedMicroUSD = p.Rates.AmountMicroUSD(usage) + p.ParameterItemsMicroUSD
}

func priceValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

// pricingCharacters counts user-provided text recursively without charging
// JSON syntax. It covers chat content arrays and provider-specific text params.
func pricingCharacters(value any) int {
	switch typed := value.(type) {
	case string:
		return utf8.RuneCountInString(typed)
	case []any:
		total := 0
		for _, item := range typed {
			total += pricingCharacters(item)
		}
		return total
	case map[string]any:
		total := 0
		for _, item := range typed {
			total += pricingCharacters(item)
		}
		return total
	case nil, bool, float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return 0
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			return 0
		}
		var normalized any
		if json.Unmarshal(raw, &normalized) != nil {
			return 0
		}
		if _, same := normalized.(string); same {
			return 0
		}
		return pricingCharacters(normalized)
	}
}

func chatPricingContext(req *ChatRequest) map[string]any {
	params := make(map[string]any, len(req.ExtraParams)+8)
	if req.Temperature != nil {
		params["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		params["top_p"] = *req.TopP
	}
	if req.MaxTokens != nil {
		params["max_tokens"] = float64(*req.MaxTokens)
	}
	if req.Stop != nil {
		params["stop"] = req.Stop
	}
	if req.PromptCacheKey != "" {
		params["prompt_cache_key"] = req.PromptCacheKey
	}
	if req.ParallelToolCalls != nil {
		params["parallel_tool_calls"] = *req.ParallelToolCalls
	}
	applyParamDefaults(params, req.ExtraParams)
	params["params"] = copyRequestParams(req.ExtraParams)
	params["mode"] = "chat"
	params["stream"] = req.Stream
	params["has_tools"] = len(req.Tools) > 0
	if len(req.Tools) > 0 {
		var tools any
		if json.Unmarshal(req.Tools, &tools) == nil {
			params["tools"] = tools
		}
	}
	return params
}

func imagePricingContext(req *ImageRequest) map[string]any {
	params := make(map[string]any, len(req.ExtraParams)+10)
	if req.N != nil {
		params["n"] = float64(*req.N)
	}
	if req.Size != "" {
		params["size"] = req.Size
	}
	if req.Quality != "" {
		params["quality"] = req.Quality
	}
	if req.Style != "" {
		params["style"] = req.Style
	}
	if req.OutputFormat != "" {
		params["output_format"] = req.OutputFormat
	}
	if req.Background != "" {
		params["background"] = req.Background
	}
	if req.ResponseFormat != "" {
		params["response_format"] = req.ResponseFormat
	}
	if req.OutputCompression != nil {
		params["output_compression"] = float64(*req.OutputCompression)
	}
	if req.Moderation != "" {
		params["moderation"] = req.Moderation
	}
	if req.PartialImages != nil {
		params["partial_images"] = float64(*req.PartialImages)
	}
	applyParamDefaults(params, req.ExtraParams)
	params["params"] = copyRequestParams(req.ExtraParams)
	params["prompt"] = req.Prompt
	if len(req.ImageList) > 0 {
		params["image"] = append([]string(nil), req.ImageList...)
	}
	params["mode"] = "text-to-image"
	if len(req.ImageList) > 0 {
		params["mode"] = "image-to-image"
	}
	return params
}

func mediaPricingContext(kind *mediaKind, req *MediaRequest) map[string]any {
	params := make(map[string]any, len(req.ExtraParams)+10)
	if req.N != nil {
		params["n"] = float64(*req.N)
	}
	if req.Voice != "" {
		params["voice"] = req.Voice
	}
	if req.ResponseFormat != "" {
		params["response_format"] = req.ResponseFormat
	}
	if req.Instrumental != nil {
		params["instrumental"] = *req.Instrumental
	}
	if req.Speed != nil {
		params["speed"] = *req.Speed
	}
	if req.Seed != nil {
		params["seed"] = float64(*req.Seed)
	}
	applyParamDefaults(params, req.ExtraParams)
	params["params"] = copyRequestParams(req.ExtraParams)
	params["prompt"] = req.Prompt
	if req.Lyrics != "" {
		params["lyrics"] = req.Lyrics
	}
	if req.Instructions != "" {
		params["instructions"] = req.Instructions
	}
	if len(req.AudioList) > 0 {
		params["audio"] = append([]string(nil), req.AudioList...)
	}
	params["has_lyrics"] = req.Lyrics != ""
	params["has_audio"] = len(req.AudioList) > 0
	params["mode"] = "text-to-" + kind.label
	if len(req.AudioList) > 0 {
		params["mode"] = "audio-to-" + kind.label
	}
	if seconds := req.BillingSeconds(); seconds > 0 {
		params["duration"] = seconds
		// Compatibility alias for saved request rules created before duration
		// became the canonical public field.
		params["seconds"] = seconds
	}
	return params
}
