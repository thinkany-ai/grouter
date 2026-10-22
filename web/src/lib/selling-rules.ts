import { usdToMicro } from "@/lib/pricing"

export type ConditionOperator = "equals" | "not_equals" | "exists" | "not_exists" | "not_empty" | "in"
export type ConditionLogic = "all" | "any"
export type SellingConditionRow = { key: string; operator: ConditionOperator; value: string }
export type ChargeUnit = "request" | "output" | "second" | "input_tokens" | "cached_input_tokens" | "output_tokens" | "input_characters" | "provider_credits" | "parameter_items"
export type SellingChargeRow = { unit: ChargeUnit; price: string; condition_logic: ConditionLogic; conditions: SellingConditionRow[]; parameter_path: string; included_units: string }
export type SellingRuleRow = { name: string; condition_logic: ConditionLogic; conditions: SellingConditionRow[]; charges: SellingChargeRow[] }

export const SELLING_CHARGE_UNIT_OPTIONS: { value: ChargeUnit; label: string; suffix: string }[] = [
  { value: "request", label: "Per request", suffix: "/ request" },
  { value: "output", label: "Per generated output", suffix: "/ output" },
  { value: "second", label: "Per output second", suffix: "/ second" },
  { value: "input_tokens", label: "Input tokens", suffix: "/ 1M tokens" },
  { value: "output_tokens", label: "Output tokens", suffix: "/ 1M tokens" },
  { value: "cached_input_tokens", label: "Cached input tokens", suffix: "/ 1M tokens" },
  { value: "input_characters", label: "Input characters", suffix: "/ 1K chars" },
  { value: "provider_credits", label: "Provider credits", suffix: "/ 1K credits" },
  { value: "parameter_items", label: "Parameter array items", suffix: "/ item" },
]

export const SELLING_CONDITION_OPERATOR_OPTIONS: { value: ConditionOperator; label: string }[] = [
  { value: "equals", label: "Equals" },
  { value: "not_equals", label: "Does not equal" },
  { value: "exists", label: "Exists" },
  { value: "not_exists", label: "Does not exist" },
  { value: "not_empty", label: "Is not empty" },
  { value: "in", label: "Is one of" },
]

export const SELLING_CONDITION_PATHS: Record<string, string[]> = {
  chat: ["stream", "has_tools", "temperature", "max_tokens", "params.variant"],
  image: ["image", "size", "quality", "style", "output_format", "params.variant"],
  video: ["first_image_url", "last_image_url", "reference_image_urls", "reference_audio_urls", "reference_video_urls", "resolution", "aspect_ratio", "duration", "quality", "generate_audio", "params.variant"],
  audio: ["audio", "voice", "duration", "response_format", "params.variant"],
  music: ["audio", "lyrics", "instrumental", "duration", "params.variant"],
}

const RATE_FIELDS: Partial<Record<ChargeUnit, string>> = {
  request: "per_request_micro_usd", output: "per_output_micro_usd", second: "per_second_micro_usd",
  input_tokens: "input_tokens_micro_usd_per_m", cached_input_tokens: "cached_input_tokens_micro_usd_per_m", output_tokens: "output_tokens_micro_usd_per_m",
  input_characters: "input_characters_micro_usd_per_k", provider_credits: "provider_credits_micro_usd_per_k",
}

export const newSellingCharge = (unit: ChargeUnit, price = ""): SellingChargeRow => ({ unit, price, condition_logic: "all", conditions: [], parameter_path: "", included_units: "0" })

// A blank price means "not configured": the charge is not saved, which is
// distinct from an explicit 0. A missing cache-read charge bills cache hits at
// the input rate; a missing charge of any other unit bills nothing for it.
export const blankCharge = (charge: { price: string }) => charge.price.trim() === ""

// withCacheReadRow gives each token-priced rule saved without a cache-read
// charge a blank one after its output charge, so editing exposes the field.
// Blank charges are not saved, so an untouched row changes nothing.
export const withCacheReadRow = <C extends { unit: string; conditions: unknown[] }, R extends { charges: C[] }>(rules: R[], blank: () => C): R[] =>
  rules.map(rule => {
    if (!rule.charges.some(c => c.unit === "input_tokens") || rule.charges.some(c => c.unit === "cached_input_tokens")) return rule
    const output = rule.charges.findIndex(c => c.unit === "output_tokens")
    const at = output >= 0 ? output + 1 : rule.charges.length
    return { ...rule, charges: [...rule.charges.slice(0, at), blank(), ...rule.charges.slice(at)] }
  })

export const defaultSellingCharges = (modelType: string): SellingChargeRow[] => {
  if (modelType === "chat") return [newSellingCharge("input_tokens"), newSellingCharge("output_tokens"), newSellingCharge("cached_input_tokens")]
  if (modelType === "image") return [newSellingCharge("output")]
  if (modelType === "video" || modelType === "audio" || modelType === "music") return [newSellingCharge("output"), newSellingCharge("second")]
  return [newSellingCharge("request")]
}

export const defaultSellingRule = (modelType: string): SellingRuleRow => ({ name: "", condition_logic: "all", conditions: [], charges: defaultSellingCharges(modelType) })

type PersistedCondition = { path?: string; operator?: ConditionOperator; value?: unknown }
type PersistedCharge = { unit?: ChargeUnit; rate_micro_usd?: number; condition_logic?: ConditionLogic | "and" | "or"; conditions?: PersistedCondition[]; parameter_path?: string; included_units?: number }
type PersistedRule = {
  name?: string
  when?: Record<string, unknown>
  condition_logic?: ConditionLogic | "and" | "or"
  conditions?: PersistedCondition[]
  rates?: Record<string, number>
  charges?: PersistedCharge[]
  price_micro_usd?: number
  price_micro_usd_per_second?: number
}

const parseTypedValue = (value: string): unknown => {
  try { return JSON.parse(value) } catch { return value }
}
const conditionValue = (value: unknown) => typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value)
export const sellingConditionNeedsValue = (operator: ConditionOperator) => operator === "equals" || operator === "not_equals" || operator === "in"

export const sellingRulesFromJSON = (raw: string | undefined): SellingRuleRow[] => {
  if (!raw?.trim()) return []
  try {
    const rules = JSON.parse(raw) as PersistedRule[]
    if (!Array.isArray(rules)) return []
    return rules.map(rule => {
      const rates = { ...(rule.rates ?? {}) }
      if (rule.price_micro_usd !== undefined && rates.per_output_micro_usd === undefined) rates.per_output_micro_usd = rule.price_micro_usd
      if (rule.price_micro_usd_per_second !== undefined && rates.per_second_micro_usd === undefined) rates.per_second_micro_usd = rule.price_micro_usd_per_second
      const rateCharges = SELLING_CHARGE_UNIT_OPTIONS.flatMap(option => {
        const field = RATE_FIELDS[option.value]
        return field && Object.hasOwn(rates, field) ? [newSellingCharge(option.value, String((rates[field] ?? 0) / 1_000_000))] : []
      })
      const charges = (rule.charges ?? []).map(charge => ({
        ...newSellingCharge(SELLING_CHARGE_UNIT_OPTIONS.some(option => option.value === charge.unit) ? charge.unit as ChargeUnit : "request", String((charge.rate_micro_usd ?? 0) / 1_000_000)),
        condition_logic: charge.condition_logic === "any" || charge.condition_logic === "or" ? "any" as const : "all" as const,
        conditions: (charge.conditions ?? []).map(condition => ({ key: condition.path ?? "", operator: condition.operator ?? "equals", value: conditionValue(condition.value) })),
        parameter_path: charge.parameter_path ?? "",
        included_units: String(charge.included_units ?? 0),
      }))
      return {
        name: rule.name ?? "",
        condition_logic: rule.condition_logic === "any" || rule.condition_logic === "or" ? "any" as const : "all" as const,
        conditions: [
          ...Object.entries(rule.when ?? {}).map(([key, value]) => ({ key, operator: "equals" as const, value: conditionValue(value) })),
          ...(rule.conditions ?? []).map(condition => ({ key: condition.path ?? "", operator: condition.operator ?? "equals", value: conditionValue(condition.value) })),
        ],
        charges: [...rateCharges, ...charges],
      }
    })
  } catch { return [] }
}

export const sellingRulesToJSON = (rows: SellingRuleRow[]): string => {
  if (!rows.length) return ""
  return JSON.stringify(rows.map(row => ({
    ...(row.name.trim() ? { name: row.name.trim() } : {}),
    ...(row.conditions.length > 0 && row.condition_logic === "any" ? { condition_logic: "any" } : {}),
    conditions: row.conditions.filter(condition => condition.key.trim()).map(condition => ({
      path: condition.key.trim(),
      operator: condition.operator,
      ...(sellingConditionNeedsValue(condition.operator) ? { value: parseTypedValue(condition.value) } : {}),
    })),
    charges: row.charges.filter(charge => !blankCharge(charge)).map(charge => ({
      unit: charge.unit,
      rate_micro_usd: usdToMicro(charge.price),
      ...(charge.conditions.length > 0 && charge.condition_logic === "any" ? { condition_logic: "any" } : {}),
      ...(charge.conditions.length ? { conditions: charge.conditions.filter(condition => condition.key.trim()).map(condition => ({
        path: condition.key.trim(),
        operator: condition.operator,
        ...(sellingConditionNeedsValue(condition.operator) ? { value: parseTypedValue(condition.value) } : {}),
      })) } : {}),
      ...(charge.unit === "parameter_items" ? { parameter_path: charge.parameter_path.trim(), included_units: Number.parseInt(charge.included_units || "0", 10) || 0 } : {}),
    })),
  })))
}

export const validateSellingRules = (rules: SellingRuleRow[]): string | null => {
  const invalidCondition = (condition: SellingConditionRow) => !condition.key.trim() || (sellingConditionNeedsValue(condition.operator) && !condition.value.trim())
  if (!rules.length || rules.some(rule => !rule.charges.some(charge => !blankCharge(charge)) || rule.conditions.some(invalidCondition) || rule.charges.some(charge => charge.conditions.some(invalidCondition)))) return "Every selling-price rule needs at least one charge and valid conditions"
  if (rules.some(rule => [...rule.conditions, ...rule.charges.flatMap(charge => charge.conditions)].some(condition => condition.operator === "in" && !Array.isArray(parseTypedValue(condition.value))))) return "The is-one-of operator requires a JSON array value"
  if (rules.some(rule => rule.charges.some(charge => !blankCharge(charge) && (!Number.isFinite(Number(charge.price)) || Number(charge.price) < 0 || (charge.unit === "parameter_items" && (!charge.parameter_path.trim() || !Number.isInteger(Number(charge.included_units)) || Number(charge.included_units) < 0)))))) return "Each charge needs a non-negative price; parameter array charges also need a path and non-negative free item count"
  const fallbackIndexes = rules.map((rule, index) => rule.conditions.length === 0 ? index : -1).filter(index => index >= 0)
  if (fallbackIndexes.length > 1 || (fallbackIndexes.length === 1 && fallbackIndexes[0] !== rules.length - 1)) return "The default pricing rule must be the only conditionless rule and appear last"
  return null
}
