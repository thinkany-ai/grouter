package relay

import (
	"github.com/grouter/grouter/model"
)

// priceQuote is one side (provider cost or caller selling price) of a
// request's price, resolved before any upstream call. markup marks a selling
// side billed as a multiple of the served cost instead of its own rates.
type priceQuote struct {
	rates  model.PricingRates
	fixed  int64 // parameter-item charges already multiplied out
	markup bool
}

func quoteFromPricing(p *resolvedPricing) priceQuote {
	return priceQuote{rates: p.Rates, fixed: p.ParameterItemsMicroUSD}
}

func ratePtr(v int64) *int64 { return &v }

// tokenQuote builds legacy flat per-1M token rates. A zero cached rate keeps
// the "charge full input price" fallback by staying unset.
func tokenQuote(in, cached, out int64) model.PricingRates {
	rates := model.PricingRates{InputTokensMicroUSDPerM: ratePtr(in), OutputTokensMicroUSDPerM: ratePtr(out)}
	if cached > 0 {
		rates.CachedInputTokensMicroUSDPerM = ratePtr(cached)
	}
	return rates
}

// routeTier is one pass of a routing loop. Members are tried healthy first,
// then those that would sell below cost, then those whose circuit breaker is
// open — so a member is only skipped outright when the route blocks loss
// routing, and a fully tripped route still gets a last attempt.
type routeTier int

const (
	tierHealthy routeTier = iota
	tierLoss
	tierTripped
)

// routePlan assigns each member to the pass that tries it. Priority groups
// and weighted order apply within every pass.
type routePlan struct {
	route    *model.ModelRoute
	deferred map[int]routeTier // provider id -> later pass
}

func newRoutePlan(route *model.ModelRoute) *routePlan {
	return &routePlan{route: route, deferred: make(map[int]routeTier)}
}

func (rp *routePlan) tiers() []routeTier {
	return []routeTier{tierHealthy, tierLoss, tierTripped}
}

// admit decides, before pricing, whether a member is tried in this pass.
// The first pass defers members whose breaker is open to the last pass.
func (rp *routePlan) admit(tier routeTier, providerID, modelID int) bool {
	if tier == tierHealthy {
		if breakerOpen(modelID) {
			rp.deferred[providerID] = tierTripped
			return false
		}
		return true
	}
	deferred, ok := rp.deferred[providerID]
	return ok && deferred == tier
}

// deferLoss decides, after pricing, what happens to a member that would sell
// below cost: skipped when the route blocks loss routing, otherwise moved
// from the first pass to the loss pass (a tripped member stays in its pass).
func (rp *routePlan) deferLoss(tier routeTier, providerID int, loses bool) (skip, blocked bool) {
	if !loses {
		return false, false
	}
	if rp.route != nil && rp.route.BlockLossRouting {
		return true, true
	}
	if tier == tierHealthy {
		rp.deferred[providerID] = tierLoss
		return true, false
	}
	return false, false
}

// blockedLossError explains members that were never tried because the route
// forbids serving a request below cost.
type blockedLossError struct{ provider string }

func (e *blockedLossError) Error() string {
	return "provider " + e.provider + " skipped: its cost exceeds the selling price and the route blocks loss routing"
}

// sellsAtLoss reports whether serving a request through one member would cost
// more than the caller pays. Quantities known before the call (requests,
// outputs, seconds, input characters) are priced in full; token and provider
// credit counts are only known afterwards, so those rates are compared unit by
// unit and any dimension priced above its selling rate counts as a loss.
func sellsAtLoss(cost, selling priceQuote, usage model.PricingUsage, route *model.ModelRoute) bool {
	if selling.markup {
		return routeMarkupBPS(route) < 10000
	}
	known := usage
	known.InputTokens, known.CachedTokens, known.OutputTokens, known.ProviderCredits = 0, 0, 0, 0
	if cost.rates.AmountMicroUSD(known)+cost.fixed > selling.rates.AmountMicroUSD(known)+selling.fixed {
		return true
	}
	c, s := cost.rates, selling.rates
	if priceValue(c.InputTokensMicroUSDPerM) > priceValue(s.InputTokensMicroUSDPerM) ||
		priceValue(c.OutputTokensMicroUSDPerM) > priceValue(s.OutputTokensMicroUSDPerM) ||
		cachedRate(c) > cachedRate(s) {
		return true
	}
	// Credit counts are provider-reported; compare only when both sides price them
	return c.ProviderCreditsMicroUSDPerK != nil && s.ProviderCreditsMicroUSDPerK != nil &&
		*c.ProviderCreditsMicroUSDPerK > *s.ProviderCreditsMicroUSDPerK
}

func cachedRate(r model.PricingRates) int64 {
	if r.CachedInputTokensMicroUSDPerM != nil {
		return *r.CachedInputTokensMicroUSDPerM
	}
	return priceValue(r.InputTokensMicroUSDPerM)
}

func chatLoses(req *ChatRequest, atomic *model.ProviderModel, route *model.ModelRoute, cost, selling *resolvedPricing) bool {
	costQuote := priceQuote{rates: tokenQuote(atomic.InputPriceMicroUSDPerM, atomic.CachedInputPriceMicroUSDPerM, atomic.OutputPriceMicroUSDPerM)}
	if cost != nil {
		costQuote = quoteFromPricing(cost)
	}
	var sellingQuote priceQuote
	switch {
	case selling != nil:
		sellingQuote = quoteFromPricing(selling)
	case chatRouteUsesModelPrices(route):
		sellingQuote.markup = true
	default:
		sellingQuote.rates = tokenQuote(chatSellingPrices(route, atomic))
	}
	usage := model.PricingUsage{Requests: 1, Outputs: 1, InputCharacters: pricingCharacters(req.Messages)}
	return sellsAtLoss(costQuote, sellingQuote, usage, route)
}

// requestedOutputs is the n a caller asked for; adapters default to one.
func requestedOutputs(n *int) int {
	if n != nil && *n > 0 {
		return *n
	}
	return 1
}

func imageLoses(req *ImageRequest, atomic *model.ProviderModel, route *model.ModelRoute, cost, selling *resolvedPricing) bool {
	costQuote := priceQuote{rates: tokenQuote(atomic.InputPriceMicroUSDPerM, 0, atomic.OutputPriceMicroUSDPerM)}
	costQuote.rates.PerOutputMicroUSD = ratePtr(atomic.ImagePriceMicroUSD)
	if cost != nil {
		costQuote = quoteFromPricing(cost)
	}
	var sellingQuote priceQuote
	switch {
	case selling != nil:
		sellingQuote = quoteFromPricing(selling)
	case imageRouteUsesModelPrices(route):
		sellingQuote.markup = true
	default:
		image, in, out := imageSellingPrices(route, atomic)
		sellingQuote.rates = tokenQuote(in, 0, out)
		sellingQuote.rates.PerOutputMicroUSD = ratePtr(image)
	}
	usage := model.PricingUsage{Requests: 1, Outputs: requestedOutputs(req.N), InputCharacters: pricingCharacters(req.Prompt)}
	return sellsAtLoss(costQuote, sellingQuote, usage, route)
}

func videoLoses(req *VideoRequest, atomic *model.ProviderModel, route *model.ModelRoute, cost, selling *resolvedPricing) bool {
	costQuote := priceQuote{rates: tokenQuote(atomic.InputPriceMicroUSDPerM, 0, atomic.OutputPriceMicroUSDPerM)}
	costQuote.rates.PerOutputMicroUSD = ratePtr(atomic.VideoPriceMicroUSD)
	costQuote.rates.PerSecondMicroUSD = ratePtr(atomic.VideoPriceMicroUSDPerSecond)
	if cost != nil {
		costQuote = quoteFromPricing(cost)
	}
	var sellingQuote priceQuote
	switch {
	case selling != nil:
		sellingQuote = quoteFromPricing(selling)
	case videoRouteUsesModelPrices(route):
		sellingQuote.markup = true
	default:
		video, perSecond, in, out := videoSellingPrices(route, atomic)
		sellingQuote.rates = tokenQuote(in, 0, out)
		sellingQuote.rates.PerOutputMicroUSD = ratePtr(video)
		sellingQuote.rates.PerSecondMicroUSD = ratePtr(perSecond)
	}
	usage := model.PricingUsage{Requests: 1, Outputs: 1, Seconds: req.BillingSeconds(), InputCharacters: pricingCharacters(req.Prompt)}
	return sellsAtLoss(costQuote, sellingQuote, usage, route)
}

func mediaLoses(kind *mediaKind, req *MediaRequest, p *model.Provider, atomic *model.ProviderModel, route *model.ModelRoute, cost, selling *resolvedPricing) bool {
	billingMode, perFile, perSecond, perK := mediaCostPrices(kind, p, atomic)
	costQuote := priceQuote{rates: tokenQuote(atomic.InputPriceMicroUSDPerM, 0, atomic.OutputPriceMicroUSDPerM)}
	costQuote.rates.PerOutputMicroUSD = ratePtr(perFile)
	costQuote.rates.PerSecondMicroUSD = ratePtr(perSecond)
	switch billingMode {
	case model.BillingModeInputCharacters:
		costQuote.rates.InputCharactersMicroUSDPerK = ratePtr(perK)
	case model.BillingModeProviderCredits:
		costQuote.rates.ProviderCreditsMicroUSDPerK = ratePtr(perK)
	}
	if cost != nil {
		costQuote = quoteFromPricing(cost)
	}
	var sellingQuote priceQuote
	switch {
	case selling != nil:
		sellingQuote = quoteFromPricing(selling)
	case mediaRouteUsesModelPrices(kind, route):
		sellingQuote.markup = true
	default:
		sellPerFile, sellPerSecond, in, out := mediaSellingPrices(kind, route, atomic)
		sellingQuote.rates = tokenQuote(in, 0, out)
		sellingQuote.rates.PerOutputMicroUSD = ratePtr(sellPerFile)
		sellingQuote.rates.PerSecondMicroUSD = ratePtr(sellPerSecond)
	}
	usage := model.PricingUsage{
		Requests: 1, Outputs: requestedOutputs(req.N), Seconds: req.BillingSeconds(),
		InputCharacters: mediaInputCharacters(kind, *req),
	}
	return sellsAtLoss(costQuote, sellingQuote, usage, route)
}
