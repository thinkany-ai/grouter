import type { ChargeUnit, ConditionLogic, ConditionOperator } from "@/lib/selling-rules"

// PriceRuleRow is the shape shared by provider-cost rules (models) and
// caller selling rules (routes) as edited in the console.
export type PriceRuleRow = {
  name: string
  condition_logic: ConditionLogic
  conditions: { key: string; operator: ConditionOperator; value: string }[]
  upstream_model?: string
  charges: { unit: ChargeUnit; price: string; condition_logic: ConditionLogic; conditions: { key: string; operator: ConditionOperator; value: string }[] }[]
}

export type PriceRange = { min: number; max: number }

// priceRanges spans each billing unit's price across every rule and charge;
// blank (not configured) prices are skipped.
export const priceRanges = (rules: PriceRuleRow[]) => {
  const ranges = new Map<ChargeUnit, PriceRange>()
  for (const rule of rules) for (const c of rule.charges) {
    const value = Number(c.price)
    if (!c.price.trim() || !Number.isFinite(value)) continue
    const range = ranges.get(c.unit)
    ranges.set(c.unit, range ? { min: Math.min(range.min, value), max: Math.max(range.max, value) } : { min: value, max: value })
  }
  return ranges
}

// priceSortValue makes prices comparable within a model type: token prices
// by their cheapest input + output, others by their main unit (per output,
// then per second, then per request, then any other unit). typeOrder keeps
// types apart so per-token and per-second prices are never compared directly.
export const priceSortValue = (ranges: Map<ChargeUnit, PriceRange>, typeOrder: number): number | null => {
  const input = ranges.get("input_tokens"), output = ranges.get("output_tokens")
  let value: number | undefined
  if (input || output) value = (input?.min ?? 0) + (output?.min ?? 0)
  else value = (["output", "second", "request"] as ChargeUnit[]).map(unit => ranges.get(unit)?.min).find(v => v !== undefined) ?? ranges.values().next().value?.min
  return value === undefined ? null : typeOrder * 1e9 + value
}

type PublishedCondition = { path: string; operator?: string; value?: unknown }
type PublishedRule = {
  name?: string
  condition_logic?: string
  conditions?: PublishedCondition[]
  charges: { unit: string; rate_micro_usd: number; condition_logic?: string; conditions?: PublishedCondition[] }[]
}

// rowsFromPublishedRules converts the caller-facing pricing the API publishes
// (micro-USD rates) into rule rows, so customer pages summarize prices exactly
// like the admin pages do.
export const rowsFromPublishedRules = (rules: PublishedRule[]): PriceRuleRow[] => {
  const condition = (c: PublishedCondition) => ({
    key: c.path,
    operator: (c.operator ?? "equals") as ConditionOperator,
    value: c.value === undefined ? "" : typeof c.value === "string" ? c.value : JSON.stringify(c.value),
  })
  const logic = (value?: string): ConditionLogic => value === "any" || value === "or" ? "any" : "all"
  return rules.map(rule => ({
    name: rule.name ?? "",
    condition_logic: logic(rule.condition_logic),
    conditions: (rule.conditions ?? []).map(condition),
    charges: rule.charges.map(charge => ({
      unit: charge.unit as ChargeUnit,
      price: String(charge.rate_micro_usd / 1_000_000),
      condition_logic: logic(charge.condition_logic),
      conditions: (charge.conditions ?? []).map(condition),
    })),
  }))
}
