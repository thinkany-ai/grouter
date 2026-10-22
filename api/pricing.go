package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/grouter/grouter/capability"
	"github.com/grouter/grouter/model"
)

// availableModel is one model the signed-in user can call, with the selling
// price they are charged. Pricing is normalized into ordered rules so routes
// with selling-price rules, flat route prices, and cost-plus-markup routes
// all render the same way.
type availableModel struct {
	Name         string        `json:"name"`
	DisplayName  string        `json:"display_name,omitempty"`
	Type         string        `json:"type"`
	Capabilities []string      `json:"capabilities"`
	Pricing      []pricingRule `json:"pricing"`
}

type pricingRule struct {
	Name           string                   `json:"name,omitempty"`
	ConditionLogic string                   `json:"condition_logic,omitempty"`
	Conditions     []model.PricingCondition `json:"conditions,omitempty"`
	Charges        []pricingCharge          `json:"charges"`
}

type pricingCharge struct {
	Unit           string                   `json:"unit"`
	RateMicroUSD   int64                    `json:"rate_micro_usd"`
	ConditionLogic string                   `json:"condition_logic,omitempty"`
	Conditions     []model.PricingCondition `json:"conditions,omitempty"`
	ParameterPath  string                   `json:"parameter_path,omitempty"`
	IncludedUnits  int                      `json:"included_units,omitempty"`
}

// ListAvailableModels mirrors the /v1/models listing (enabled routes with a
// usable member shadow same-named models) and attaches each model's price
// after route and user-group markups.
func ListAvailableModels(c *gin.Context) {
	routes, err := model.GetAllModelRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	groupMarkup := int64(c.GetInt("user_group_markup_bps"))
	if groupMarkup <= 0 {
		groupMarkup = model.DefaultMarkupBPS
	}

	result := make([]availableModel, 0)
	seen := map[string]bool{}
	add := func(name, displayName, modelType string, rules []pricingRule) {
		if modelType == "" {
			modelType = model.ModelTypeChat
		}
		if name == "" || seen[name] || !model.IsGenerationModelType(modelType) || !requestAllowsModel(c, name) {
			return
		}
		seen[name] = true
		result = append(result, availableModel{
			Name: name, DisplayName: displayName, Type: modelType,
			Capabilities: capability.IDsForModelType(modelType),
			Pricing:      scalePricing(rules, groupMarkup),
		})
	}

	for i := range routes {
		r := &routes[i]
		if r.Status != 1 || !model.IsGenerationModelType(r.ModelType) {
			continue
		}
		member := firstUsableMember(r)
		if member == nil {
			// Same as /v1/models: the route still shadows same-named models
			seen[r.PublicModel] = true
			continue
		}
		add(r.PublicModel, r.DisplayName, r.ModelType, routePricing(r, member))
	}
	// Only routes are callable through API keys, so only routes are listed
	c.JSON(http.StatusOK, gin.H{"data": result})
}

func firstUsableMember(r *model.ModelRoute) *model.ProviderModel {
	for i := range r.Members {
		member := &r.Members[i]
		if member.Status == 1 && member.ProviderModel.Status == 1 && member.ProviderModel.Provider.Status == 1 {
			return &member.ProviderModel
		}
	}
	return nil
}

// routePricing follows the relay's billing precedence: selling-price rules,
// then non-zero flat route prices, then the served model's cost × markup.
func routePricing(r *model.ModelRoute, served *model.ProviderModel) []pricingRule {
	if rules, err := model.ParseRoutePricingRules(r.PricingRules); err == nil && len(rules) > 0 {
		return convertRules(rules)
	}
	modelType := r.ModelType
	if modelType == "" {
		modelType = model.ModelTypeChat
	}
	var flat []pricingCharge
	switch modelType {
	case model.ModelTypeChat:
		flat = charges("input_tokens", r.InputPriceMicroUSDPerM, "cached_input_tokens", r.CachedInputPriceMicroUSDPerM, "output_tokens", r.OutputPriceMicroUSDPerM)
	case model.ModelTypeImage:
		flat = charges("output", r.ImagePriceMicroUSD, "input_tokens", r.InputPriceMicroUSDPerM, "output_tokens", r.OutputPriceMicroUSDPerM)
	case model.ModelTypeVideo:
		flat = charges("output", r.VideoPriceMicroUSD, "second", r.VideoPriceMicroUSDPerSecond, "input_tokens", r.InputPriceMicroUSDPerM, "output_tokens", r.OutputPriceMicroUSDPerM)
	case model.ModelTypeAudio:
		flat = charges("output", r.AudioPriceMicroUSD, "second", r.AudioPriceMicroUSDPerSecond, "input_tokens", r.InputPriceMicroUSDPerM, "output_tokens", r.OutputPriceMicroUSDPerM)
	case model.ModelTypeMusic:
		flat = charges("output", r.MusicPriceMicroUSD, "second", r.MusicPriceMicroUSDPerSecond, "input_tokens", r.InputPriceMicroUSDPerM, "output_tokens", r.OutputPriceMicroUSDPerM)
	}
	if len(flat) > 0 {
		return []pricingRule{{Charges: flat}}
	}
	markup := int64(r.MarkupBPS)
	if markup <= 0 {
		markup = model.DefaultMarkupBPS
	}
	return scalePricing(modelPricing(served), markup)
}

// modelPricing is an atomic model's provider cost: its request-variant rules,
// or the legacy flat columns for its type and billing mode.
func modelPricing(m *model.ProviderModel) []pricingRule {
	if rules, err := model.ParsePricingRules(m.PricingRules); err == nil && len(rules) > 0 {
		return convertRules(rules)
	}
	var flat []pricingCharge
	switch m.ModelType {
	case model.ModelTypeImage:
		flat = charges("output", m.ImagePriceMicroUSD, "input_tokens", m.InputPriceMicroUSDPerM, "output_tokens", m.OutputPriceMicroUSDPerM)
	case model.ModelTypeVideo:
		flat = charges("output", m.VideoPriceMicroUSD, "second", m.VideoPriceMicroUSDPerSecond, "input_tokens", m.InputPriceMicroUSDPerM, "output_tokens", m.OutputPriceMicroUSDPerM)
	case model.ModelTypeAudio, model.ModelTypeMusic:
		perFile, perSecond := m.AudioPriceMicroUSD, m.AudioPriceMicroUSDPerSecond
		if m.ModelType == model.ModelTypeMusic {
			perFile, perSecond = m.MusicPriceMicroUSD, m.MusicPriceMicroUSDPerSecond
		}
		switch m.BillingMode {
		case model.BillingModeInputCharacters, model.BillingModeProviderCredits:
			flat = charges(m.BillingMode, m.CreditPriceMicroUSDPerK, "input_tokens", m.InputPriceMicroUSDPerM, "output_tokens", m.OutputPriceMicroUSDPerM)
		default:
			flat = charges("output", perFile, "second", perSecond, "input_tokens", m.InputPriceMicroUSDPerM, "output_tokens", m.OutputPriceMicroUSDPerM)
		}
	default:
		flat = charges("input_tokens", m.InputPriceMicroUSDPerM, "cached_input_tokens", m.CachedInputPriceMicroUSDPerM, "output_tokens", m.OutputPriceMicroUSDPerM)
	}
	return []pricingRule{{Charges: flat}}
}

// charges builds flat charges from unit/rate pairs, skipping unset (zero)
// rates. An empty result means the model is free.
func charges(pairs ...any) []pricingCharge {
	out := []pricingCharge{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if rate := pairs[i+1].(int64); rate > 0 {
			out = append(out, pricingCharge{Unit: pairs[i].(string), RateMicroUSD: rate})
		}
	}
	return out
}

func convertRules(rules []model.PricingRule) []pricingRule {
	out := make([]pricingRule, 0, len(rules))
	for _, rule := range rules {
		converted := pricingRule{Name: rule.Name, ConditionLogic: rule.ConditionLogic, Charges: []pricingCharge{}}
		for key, value := range rule.When {
			converted.Conditions = append(converted.Conditions, model.PricingCondition{Path: key, Operator: model.ConditionEquals, Value: value})
		}
		converted.Conditions = append(converted.Conditions, rule.Conditions...)
		rates := rule.Rates
		for _, rate := range []struct {
			unit  string
			value *int64
		}{
			{"request", rates.PerRequestMicroUSD}, {"output", rates.PerOutputMicroUSD}, {"second", rates.PerSecondMicroUSD},
			{"input_tokens", rates.InputTokensMicroUSDPerM}, {"cached_input_tokens", rates.CachedInputTokensMicroUSDPerM},
			{"output_tokens", rates.OutputTokensMicroUSDPerM}, {"input_characters", rates.InputCharactersMicroUSDPerK},
			{"provider_credits", rates.ProviderCreditsMicroUSDPerK},
		} {
			if rate.value != nil {
				converted.Charges = append(converted.Charges, pricingCharge{Unit: rate.unit, RateMicroUSD: *rate.value})
			}
		}
		for _, charge := range rule.Charges {
			converted.Charges = append(converted.Charges, pricingCharge{
				Unit: charge.Unit, RateMicroUSD: charge.RateMicroUSD,
				ConditionLogic: charge.ConditionLogic, Conditions: charge.Conditions,
				ParameterPath: charge.ParameterPath, IncludedUnits: charge.IncludedUnits,
			})
		}
		out = append(out, converted)
	}
	return out
}

// scalePricing applies a basis-point multiplier to every charge rate.
func scalePricing(rules []pricingRule, markupBPS int64) []pricingRule {
	if markupBPS == model.DefaultMarkupBPS {
		return rules
	}
	out := make([]pricingRule, len(rules))
	for i, rule := range rules {
		scaled := rule
		scaled.Charges = make([]pricingCharge, len(rule.Charges))
		for j, charge := range rule.Charges {
			charge.RateMicroUSD = (charge.RateMicroUSD*markupBPS + 5000) / 10000
			scaled.Charges[j] = charge
		}
		out[i] = scaled
	}
	return out
}
