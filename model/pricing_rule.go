package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// PricingRates is the common set of provider-cost dimensions supported by
// every model family. Pointer fields distinguish an omitted dimension from an
// explicitly free one, which matters most for cached input tokens.
type PricingRates struct {
	PerRequestMicroUSD            *int64 `json:"per_request_micro_usd,omitempty"`
	PerOutputMicroUSD             *int64 `json:"per_output_micro_usd,omitempty"`
	PerSecondMicroUSD             *int64 `json:"per_second_micro_usd,omitempty"`
	InputTokensMicroUSDPerM       *int64 `json:"input_tokens_micro_usd_per_m,omitempty"`
	CachedInputTokensMicroUSDPerM *int64 `json:"cached_input_tokens_micro_usd_per_m,omitempty"`
	OutputTokensMicroUSDPerM      *int64 `json:"output_tokens_micro_usd_per_m,omitempty"`
	InputCharactersMicroUSDPerK   *int64 `json:"input_characters_micro_usd_per_k,omitempty"`
	ProviderCreditsMicroUSDPerK   *int64 `json:"provider_credits_micro_usd_per_k,omitempty"`
}

// PricingUsage is the normalized measured usage a matched rule prices.
type PricingUsage struct {
	Requests        int     `json:"requests"`
	Outputs         int     `json:"outputs"`
	Seconds         float64 `json:"seconds"`
	InputTokens     int     `json:"input_tokens"`
	CachedTokens    int     `json:"cached_input_tokens"`
	OutputTokens    int     `json:"output_tokens"`
	InputCharacters int     `json:"input_characters"`
	ProviderCredits int     `json:"provider_credits"`
}

// PricingCharge is one additive, optionally conditional cost component inside
// a request variant. Standard units are resolved into PricingRates. The
// parameter_items unit counts an array at ParameterPath after IncludedUnits.
type PricingCharge struct {
	Unit           string             `json:"unit"`
	RateMicroUSD   int64              `json:"rate_micro_usd"`
	ConditionLogic string             `json:"condition_logic,omitempty"`
	Conditions     []PricingCondition `json:"conditions,omitempty"`
	ParameterPath  string             `json:"parameter_path,omitempty"`
	IncludedUnits  int                `json:"included_units,omitempty"`
}

// PricingChargeResolution is the immutable result of evaluating all charge
// components against the effective request. ParameterItemsMicroUSD is already
// multiplied by the billable number of parameter-array items.
type PricingChargeResolution struct {
	Rates                  PricingRates
	MatchedCharges         int
	ParameterItems         int
	ParameterItemsMicroUSD int64
}

// PricingRule is one ordered request variant. ConditionLogic controls whether
// all or any of the legacy When equalities and typed Conditions must match. A
// rule with neither is an unconditional fallback and must be the final rule in
// a configured list.
type PricingRule struct {
	Name           string             `json:"name,omitempty"`
	When           map[string]any     `json:"when,omitempty"`
	ConditionLogic string             `json:"condition_logic,omitempty"`
	Conditions     []PricingCondition `json:"conditions,omitempty"`
	// UpstreamModel and Params turn the cost rule into a complete request
	// variant: the same match selects the concrete provider endpoint, supplies
	// variant defaults, and prices the call. They are optional so rules
	// saved before request variants existed keep the legacy model/edit routing.
	UpstreamModel string          `json:"upstream_model,omitempty"`
	Params        map[string]any  `json:"params,omitempty"`
	Rates         PricingRates    `json:"rates,omitempty"`
	Charges       []PricingCharge `json:"charges,omitempty"`

	// Legacy video-tier fields are accepted so configurations saved by the
	// first parameter-pricing implementation continue to work.
	LegacyPriceMicroUSD          *int64 `json:"price_micro_usd,omitempty"`
	LegacyPriceMicroUSDPerSecond *int64 `json:"price_micro_usd_per_second,omitempty"`
}

// PricingCondition is one typed request predicate. Path supports nested
// objects such as params.reference_image_urls. The legacy When object remains
// an equality shorthand and can coexist with these predicates.
type PricingCondition struct {
	Path     string `json:"path"`
	Operator string `json:"operator,omitempty"`
	Value    any    `json:"value,omitempty"`
}

const (
	ConditionEquals    = "equals"
	ConditionNotEquals = "not_equals"
	ConditionExists    = "exists"
	ConditionNotExists = "not_exists"
	ConditionNotEmpty  = "not_empty"
	ConditionIn        = "in"
	ConditionLogicAll  = "all"
	ConditionLogicAny  = "any"
	ChargePerRequest   = "request"
	ChargePerOutput    = "output"
	ChargePerSecond    = "second"
	ChargeInputTokens  = "input_tokens"
	ChargeCachedTokens = "cached_input_tokens"
	ChargeOutputTokens = "output_tokens"
	ChargeInputChars   = "input_characters"
	ChargeCredits      = "provider_credits"
	ChargeParamItems   = "parameter_items"
)

func normalizeConditionLogic(logic string) string {
	logic = strings.ToLower(strings.TrimSpace(logic))
	if logic == "" || logic == "and" {
		return ConditionLogicAll
	}
	if logic == "or" {
		return ConditionLogicAny
	}
	return logic
}

func normalizeConditionOperator(operator string) string {
	operator = strings.ToLower(strings.TrimSpace(operator))
	if operator == "" || operator == "eq" || operator == "=" {
		return ConditionEquals
	}
	return operator
}

func validConditionOperator(operator string) bool {
	switch operator {
	case ConditionEquals, ConditionNotEquals, ConditionExists, ConditionNotExists, ConditionNotEmpty, ConditionIn:
		return true
	}
	return false
}

func conditionNeedsValue(operator string) bool {
	return operator == ConditionEquals || operator == ConditionNotEquals || operator == ConditionIn
}

func microValue(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}

func (r PricingRates) configured() bool {
	return r.PerRequestMicroUSD != nil || r.PerOutputMicroUSD != nil || r.PerSecondMicroUSD != nil ||
		r.InputTokensMicroUSDPerM != nil || r.CachedInputTokensMicroUSDPerM != nil || r.OutputTokensMicroUSDPerM != nil ||
		r.InputCharactersMicroUSDPerK != nil || r.ProviderCreditsMicroUSDPerK != nil
}

func (r PricingRates) validate(ruleIndex int) error {
	if !r.configured() {
		return fmt.Errorf("pricing rule %d must contain at least one charge", ruleIndex+1)
	}
	values := []*int64{
		r.PerRequestMicroUSD, r.PerOutputMicroUSD, r.PerSecondMicroUSD,
		r.InputTokensMicroUSDPerM, r.CachedInputTokensMicroUSDPerM, r.OutputTokensMicroUSDPerM,
		r.InputCharactersMicroUSDPerK, r.ProviderCreditsMicroUSDPerK,
	}
	for _, value := range values {
		if value != nil && *value < 0 {
			return fmt.Errorf("pricing rule %d prices cannot be negative", ruleIndex+1)
		}
	}
	return nil
}

func validChargeUnit(unit string) bool {
	switch unit {
	case ChargePerRequest, ChargePerOutput, ChargePerSecond, ChargeInputTokens,
		ChargeCachedTokens, ChargeOutputTokens, ChargeInputChars, ChargeCredits, ChargeParamItems:
		return true
	}
	return false
}

func validateConditionList(ruleIndex int, scope string, logic *string, conditions []PricingCondition) error {
	*logic = normalizeConditionLogic(*logic)
	if *logic != ConditionLogicAll && *logic != ConditionLogicAny {
		return fmt.Errorf("pricing rule %d %s has invalid condition_logic %q", ruleIndex+1, scope, *logic)
	}
	if len(conditions) == 0 && *logic == ConditionLogicAny {
		return fmt.Errorf("pricing rule %d %s cannot use condition_logic any without conditions", ruleIndex+1, scope)
	}
	for conditionIndex := range conditions {
		condition := &conditions[conditionIndex]
		condition.Path = strings.TrimSpace(condition.Path)
		condition.Operator = normalizeConditionOperator(condition.Operator)
		if condition.Path == "" {
			return fmt.Errorf("pricing rule %d %s condition %d must have a path", ruleIndex+1, scope, conditionIndex+1)
		}
		if !validConditionOperator(condition.Operator) {
			return fmt.Errorf("pricing rule %d %s condition %d has invalid operator %q", ruleIndex+1, scope, conditionIndex+1, condition.Operator)
		}
		if condition.Operator == ConditionIn {
			kind := reflect.Invalid
			if condition.Value != nil {
				kind = reflect.TypeOf(condition.Value).Kind()
			}
			if kind != reflect.Array && kind != reflect.Slice {
				return fmt.Errorf("pricing rule %d %s condition %d operator in requires an array value", ruleIndex+1, scope, conditionIndex+1)
			}
		}
		if conditionNeedsValue(condition.Operator) && condition.Value == nil && condition.Operator != ConditionIn {
			return fmt.Errorf("pricing rule %d %s condition %d requires a value", ruleIndex+1, scope, conditionIndex+1)
		}
	}
	return nil
}

func (c *PricingCharge) validate(ruleIndex, chargeIndex int) error {
	c.Unit = strings.ToLower(strings.TrimSpace(c.Unit))
	if !validChargeUnit(c.Unit) {
		return fmt.Errorf("pricing rule %d charge %d has invalid unit %q", ruleIndex+1, chargeIndex+1, c.Unit)
	}
	if c.RateMicroUSD < 0 {
		return fmt.Errorf("pricing rule %d charge %d rate cannot be negative", ruleIndex+1, chargeIndex+1)
	}
	if err := validateConditionList(ruleIndex, fmt.Sprintf("charge %d", chargeIndex+1), &c.ConditionLogic, c.Conditions); err != nil {
		return err
	}
	c.ParameterPath = strings.TrimSpace(c.ParameterPath)
	if c.Unit == ChargeParamItems {
		if c.ParameterPath == "" {
			return fmt.Errorf("pricing rule %d charge %d parameter_items requires parameter_path", ruleIndex+1, chargeIndex+1)
		}
		if c.IncludedUnits < 0 {
			return fmt.Errorf("pricing rule %d charge %d included_units cannot be negative", ruleIndex+1, chargeIndex+1)
		}
	} else if c.ParameterPath != "" || c.IncludedUnits != 0 {
		return fmt.Errorf("pricing rule %d charge %d parameter_path and included_units require unit parameter_items", ruleIndex+1, chargeIndex+1)
	}
	return nil
}

// AmountMicroUSD applies every configured rate in a rule to one normalized
// usage snapshot. Cached input falls back to the ordinary input-token rate
// only when no explicit cached-token rate was configured.
func (r PricingRates) AmountMicroUSD(usage PricingUsage) int64 {
	amount := int64(usage.Requests)*microValue(r.PerRequestMicroUSD) +
		int64(usage.Outputs)*microValue(r.PerOutputMicroUSD) +
		int64(usage.Seconds*float64(microValue(r.PerSecondMicroUSD)))

	cached := usage.CachedTokens
	if cached > usage.InputTokens {
		cached = usage.InputTokens
	}
	fresh := usage.InputTokens - cached
	inputRate := microValue(r.InputTokensMicroUSDPerM)
	cachedRate := inputRate
	if r.CachedInputTokensMicroUSDPerM != nil {
		cachedRate = *r.CachedInputTokensMicroUSDPerM
	}
	amount += (int64(fresh)*inputRate + int64(cached)*cachedRate + int64(usage.OutputTokens)*microValue(r.OutputTokensMicroUSDPerM)) / 1_000_000
	amount += (int64(usage.InputCharacters)*microValue(r.InputCharactersMicroUSDPerK) + 500) / 1000
	amount += (int64(usage.ProviderCredits)*microValue(r.ProviderCreditsMicroUSDPerK) + 500) / 1000
	return amount
}

// ParsePricingRules validates and decodes the persisted ordered rule list.
// Empty input means legacy flat pricing and returns no rules.
func ParsePricingRules(raw string) ([]PricingRule, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var rules []PricingRule
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&rules); err != nil {
		return nil, fmt.Errorf("pricing_rules must be a JSON array: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return nil, fmt.Errorf("pricing_rules must contain exactly one JSON array")
	}
	if len(rules) == 0 {
		return nil, nil
	}
	fallbackSeen := false
	for i := range rules {
		rules[i].UpstreamModel = strings.TrimSpace(rules[i].UpstreamModel)
		rules[i].ConditionLogic = normalizeConditionLogic(rules[i].ConditionLogic)
		if rules[i].ConditionLogic != ConditionLogicAll && rules[i].ConditionLogic != ConditionLogicAny {
			return nil, fmt.Errorf("pricing rule %d has invalid condition_logic %q", i+1, rules[i].ConditionLogic)
		}
		for key := range rules[i].When {
			if strings.TrimSpace(key) == "" {
				return nil, fmt.Errorf("pricing rule %d contains an empty parameter name", i+1)
			}
		}
		for key := range rules[i].Params {
			if strings.TrimSpace(key) == "" {
				return nil, fmt.Errorf("pricing rule %d contains an empty override parameter name", i+1)
			}
		}
		for conditionIndex := range rules[i].Conditions {
			condition := &rules[i].Conditions[conditionIndex]
			condition.Path = strings.TrimSpace(condition.Path)
			condition.Operator = normalizeConditionOperator(condition.Operator)
			if condition.Path == "" {
				return nil, fmt.Errorf("pricing rule %d condition %d must have a path", i+1, conditionIndex+1)
			}
			if !validConditionOperator(condition.Operator) {
				return nil, fmt.Errorf("pricing rule %d condition %d has invalid operator %q", i+1, conditionIndex+1, condition.Operator)
			}
			if condition.Operator == ConditionIn {
				kind := reflect.Invalid
				if condition.Value != nil {
					kind = reflect.TypeOf(condition.Value).Kind()
				}
				if kind != reflect.Array && kind != reflect.Slice {
					return nil, fmt.Errorf("pricing rule %d condition %d operator in requires an array value", i+1, conditionIndex+1)
				}
			}
			if conditionNeedsValue(condition.Operator) && condition.Value == nil && condition.Operator != ConditionIn {
				return nil, fmt.Errorf("pricing rule %d condition %d requires a value", i+1, conditionIndex+1)
			}
		}
		if len(rules[i].When) == 0 && len(rules[i].Conditions) == 0 {
			if rules[i].ConditionLogic == ConditionLogicAny {
				return nil, fmt.Errorf("unconditional pricing rule %d cannot use condition_logic any", i+1)
			}
			if i != len(rules)-1 {
				return nil, fmt.Errorf("unconditional pricing rule %d must be last", i+1)
			}
			if fallbackSeen {
				return nil, fmt.Errorf("pricing rules can contain only one unconditional fallback")
			}
			fallbackSeen = true
		}

		// Upgrade the original flat video-tier shape in memory.
		if !rules[i].Rates.configured() && (rules[i].LegacyPriceMicroUSD != nil || rules[i].LegacyPriceMicroUSDPerSecond != nil) {
			output, second := microValue(rules[i].LegacyPriceMicroUSD), microValue(rules[i].LegacyPriceMicroUSDPerSecond)
			rules[i].Rates.PerOutputMicroUSD = &output
			rules[i].Rates.PerSecondMicroUSD = &second
		}
		if rules[i].Rates.configured() {
			if err := rules[i].Rates.validate(i); err != nil {
				return nil, err
			}
		}
		for chargeIndex := range rules[i].Charges {
			if err := rules[i].Charges[chargeIndex].validate(i, chargeIndex); err != nil {
				return nil, err
			}
		}
		if !rules[i].Rates.configured() && len(rules[i].Charges) == 0 {
			return nil, fmt.Errorf("pricing rule %d must contain at least one charge", i+1)
		}
	}
	return rules, nil
}

// ParseRoutePricingRules validates the caller-facing subset of PricingRule.
// Routes may match public request fields and define additive selling-price
// charges, but they must never select a provider endpoint or inject request
// defaults; those responsibilities belong to the atomic provider model.
func ParseRoutePricingRules(raw string) ([]PricingRule, error) {
	rules, err := ParsePricingRules(raw)
	if err != nil {
		return nil, err
	}
	for i := range rules {
		if rules[i].UpstreamModel != "" {
			return nil, fmt.Errorf("route pricing rule %d cannot select an upstream_model", i+1)
		}
		if len(rules[i].Params) > 0 {
			return nil, fmt.Errorf("route pricing rule %d cannot define request params", i+1)
		}
	}
	return rules, nil
}

// MatchPricingRule returns the first rule whose predicates satisfy its
// condition logic. String values are compared case-insensitively because
// providers spell enums such as 2K/2k inconsistently; typed JSON values
// (numbers and booleans) retain exact equality.
func MatchPricingRule(rules []PricingRule, params map[string]any) (*PricingRule, bool) {
	for i := range rules {
		if matchPricingPredicates(rules[i].When, rules[i].Conditions, rules[i].ConditionLogic, params) {
			return &rules[i], true
		}
	}
	return nil, false
}

func matchPricingPredicates(when map[string]any, conditions []PricingCondition, conditionLogic string, params map[string]any) bool {
	predicateCount := len(when) + len(conditions)
	if predicateCount == 0 {
		return true
	}
	logic := normalizeConditionLogic(conditionLogic)
	matchedCount := 0
	for key, want := range when {
		if matchLegacyPricingCondition(key, want, params) {
			matchedCount++
		} else if logic == ConditionLogicAll {
			return false
		}
	}
	for _, condition := range conditions {
		if matchPricingCondition(condition, params) {
			matchedCount++
		} else if logic == ConditionLogicAll {
			return false
		}
	}
	return logic == ConditionLogicAny && matchedCount > 0 || logic == ConditionLogicAll && matchedCount == predicateCount
}

// ResolveCharges evaluates every additive charge in the already matched rule.
// Legacy Rates always apply; each new charge applies only when its own
// predicates match the effective request.
func (r PricingRule) ResolveCharges(params map[string]any) PricingChargeResolution {
	resolved := PricingChargeResolution{}
	if r.Rates.configured() {
		resolved.MatchedCharges++
		resolved.Rates.add(r.Rates)
	}
	for _, charge := range r.Charges {
		if !matchPricingPredicates(nil, charge.Conditions, charge.ConditionLogic, params) {
			continue
		}
		resolved.MatchedCharges++
		if charge.Unit == ChargeParamItems {
			count := pricingParameterItemCount(params, charge.ParameterPath) - charge.IncludedUnits
			if count > 0 {
				resolved.ParameterItems += count
				resolved.ParameterItemsMicroUSD += int64(count) * charge.RateMicroUSD
			}
			continue
		}
		resolved.Rates.addCharge(charge.Unit, charge.RateMicroUSD)
	}
	return resolved
}

func (r *PricingRates) add(other PricingRates) {
	if other.PerRequestMicroUSD != nil {
		r.addCharge(ChargePerRequest, *other.PerRequestMicroUSD)
	}
	if other.PerOutputMicroUSD != nil {
		r.addCharge(ChargePerOutput, *other.PerOutputMicroUSD)
	}
	if other.PerSecondMicroUSD != nil {
		r.addCharge(ChargePerSecond, *other.PerSecondMicroUSD)
	}
	if other.InputTokensMicroUSDPerM != nil {
		r.addCharge(ChargeInputTokens, *other.InputTokensMicroUSDPerM)
	}
	if other.CachedInputTokensMicroUSDPerM != nil {
		r.addCharge(ChargeCachedTokens, *other.CachedInputTokensMicroUSDPerM)
	}
	if other.OutputTokensMicroUSDPerM != nil {
		r.addCharge(ChargeOutputTokens, *other.OutputTokensMicroUSDPerM)
	}
	if other.InputCharactersMicroUSDPerK != nil {
		r.addCharge(ChargeInputChars, *other.InputCharactersMicroUSDPerK)
	}
	if other.ProviderCreditsMicroUSDPerK != nil {
		r.addCharge(ChargeCredits, *other.ProviderCreditsMicroUSDPerK)
	}
}

func (r *PricingRates) addCharge(unit string, amount int64) {
	var target **int64
	switch unit {
	case ChargePerRequest:
		target = &r.PerRequestMicroUSD
	case ChargePerOutput:
		target = &r.PerOutputMicroUSD
	case ChargePerSecond:
		target = &r.PerSecondMicroUSD
	case ChargeInputTokens:
		target = &r.InputTokensMicroUSDPerM
	case ChargeCachedTokens:
		target = &r.CachedInputTokensMicroUSDPerM
	case ChargeOutputTokens:
		target = &r.OutputTokensMicroUSDPerM
	case ChargeInputChars:
		target = &r.InputCharactersMicroUSDPerK
	case ChargeCredits:
		target = &r.ProviderCreditsMicroUSDPerK
	default:
		return
	}
	combined := microValue(*target) + amount
	*target = &combined
}

func pricingParameterItemCount(params map[string]any, path string) int {
	value, ok := LookupPricingParam(params, path)
	if !ok || value == nil {
		return 0
	}
	reflected := reflect.ValueOf(value)
	for reflected.IsValid() && (reflected.Kind() == reflect.Interface || reflected.Kind() == reflect.Pointer) {
		if reflected.IsNil() {
			return 0
		}
		reflected = reflected.Elem()
	}
	if reflected.IsValid() && (reflected.Kind() == reflect.Array || reflected.Kind() == reflect.Slice) {
		return reflected.Len()
	}
	return 0
}

func matchLegacyPricingCondition(key string, want any, params map[string]any) bool {
	got, ok := params[key]
	if key == "mode" {
		if gotMode, isString := got.(string); isString {
			got = NormalizeGenerationMode(gotMode)
		}
		if wantMode, isString := want.(string); isString {
			want = NormalizeGenerationMode(wantMode)
		}
	}
	return ok && pricingValueEqual(got, want)
}

func matchPricingCondition(condition PricingCondition, params map[string]any) bool {
	got, exists := LookupPricingParam(params, condition.Path)
	operator := normalizeConditionOperator(condition.Operator)
	switch operator {
	case ConditionExists:
		return exists
	case ConditionNotExists:
		return !exists
	case ConditionNotEmpty:
		return exists && pricingValueNotEmpty(got)
	case ConditionEquals, ConditionNotEquals:
		if !exists {
			return false
		}
		want := condition.Value
		if condition.Path == "mode" {
			if gotMode, ok := got.(string); ok {
				got = NormalizeGenerationMode(gotMode)
			}
			if wantMode, ok := want.(string); ok {
				want = NormalizeGenerationMode(wantMode)
			}
		}
		equal := pricingValueEqual(got, want)
		if operator == ConditionNotEquals {
			return !equal
		}
		return equal
	case ConditionIn:
		if !exists || condition.Value == nil {
			return false
		}
		values := reflect.ValueOf(condition.Value)
		for i := 0; i < values.Len(); i++ {
			want := values.Index(i).Interface()
			candidate := got
			if condition.Path == "mode" {
				if gotMode, ok := candidate.(string); ok {
					candidate = NormalizeGenerationMode(gotMode)
				}
				if wantMode, ok := want.(string); ok {
					want = NormalizeGenerationMode(wantMode)
				}
			}
			if pricingValueEqual(candidate, want) {
				return true
			}
		}
	}
	return false
}

// LookupPricingParam resolves a direct key first, then a dotted path through
// nested JSON objects. Direct lookup lets providers keep literal dotted keys.
func LookupPricingParam(params map[string]any, path string) (any, bool) {
	if value, ok := params[path]; ok {
		return value, true
	}
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return nil, false
	}
	var current any = params
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func pricingValueNotEmpty(value any) bool {
	if value == nil {
		return false
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Array, reflect.Chan, reflect.Map, reflect.Slice, reflect.String:
		return reflected.Len() > 0
	case reflect.Interface, reflect.Pointer:
		return !reflected.IsNil() && pricingValueNotEmpty(reflected.Elem().Interface())
	}
	return true
}

func pricingValueEqual(got, want any) bool {
	gotString, gotIsString := got.(string)
	wantString, wantIsString := want.(string)
	if gotIsString && wantIsString {
		return strings.EqualFold(strings.TrimSpace(gotString), strings.TrimSpace(wantString))
	}
	return reflect.DeepEqual(got, want)
}
