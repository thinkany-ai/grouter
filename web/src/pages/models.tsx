import { useCallback, useEffect, useState } from "react"
import { Plus, Pencil, Trash2, X, FlaskConical, Loader2, CheckCircle2, XCircle, AlertTriangle, Copy, Check, ArrowUpDown, ArrowUp, ArrowDown, ChevronUp, ChevronDown, Waypoints } from "lucide-react"
import { createProviderModel, deleteProviderModel, listProviderModels, listProviders, qualifiedModelName, setProviderModelStatus, testProvider, testSavedProviderModel, updateProviderModel, type Provider, type ProviderModel, type ProviderModelRequest, type TestProviderResponse } from "@/lib/api"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"
import { DataPagination } from "@/components/data-list-controls"
import { ModelManagementHeader } from "@/components/model-management-header"
import { SearchableSelect } from "@/components/searchable-select"
import { ConnectivityStatus, SelectionCheckbox } from "@/components/connectivity"
import { PriceSummary } from "@/components/price-summary"
import { priceRanges, priceSortValue } from "@/lib/price-ranges"
import { formatLatency, toggleInSet } from "@/lib/connectivity"
import { blankCharge, withCacheReadRow } from "@/lib/selling-rules"
import { PAGE_SIZE } from "@/lib/pagination"
import { MODEL_TYPE_OPTIONS, mediaPricePayload, usdToMicro } from "@/lib/pricing"

type ParamRow = { key: string; value: string }
type ConditionOperator = "equals" | "not_equals" | "exists" | "not_exists" | "not_empty" | "in"
type ConditionLogic = "all" | "any"
type PricingConditionRow = { key: string; operator: ConditionOperator; value: string }
type ChargeUnit = "request" | "output" | "second" | "input_tokens" | "cached_input_tokens" | "output_tokens" | "input_characters" | "provider_credits" | "parameter_items"
type ChargeRow = { unit: ChargeUnit; price: string; condition_logic: ConditionLogic; conditions: PricingConditionRow[]; parameter_path: string; included_units: string }
type PricingRuleRow = { name: string; condition_logic: ConditionLogic; conditions: PricingConditionRow[]; upstream_model: string; params: ParamRow[]; charges: ChargeRow[] }
const FAL_PROVIDER_TYPE = 7
const ELEVENLABS_PROVIDER_TYPE = 14
const CHARGE_UNIT_OPTIONS: { value: ChargeUnit; label: string; suffix: string }[] = [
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
const CONDITION_OPERATOR_OPTIONS: { value: ConditionOperator; label: string }[] = [
  { value: "equals", label: "Equals" },
  { value: "not_equals", label: "Does not equal" },
  { value: "exists", label: "Exists" },
  { value: "not_exists", label: "Does not exist" },
  { value: "not_empty", label: "Is not empty" },
  { value: "in", label: "Is one of" },
]
const CONDITION_PATHS: Record<string, string[]> = {
  chat: ["stream", "has_tools", "temperature", "max_tokens", "params.variant"],
  image: ["image", "size", "quality", "style", "output_format", "params.variant"],
  video: ["first_image_url", "last_image_url", "reference_image_urls", "reference_audio_urls", "reference_video_urls", "resolution", "aspect_ratio", "duration", "quality", "generate_audio", "params.variant"],
  audio: ["audio", "voice", "duration", "response_format", "params.variant"],
  music: ["audio", "lyrics", "instrumental", "duration", "params.variant"],
}
type Form = { provider_id: string; name: string; display_name: string; model_type: string; pricingRules: PricingRuleRow[]; params: ParamRow[]; input_modalities: string[]; context_length: string; max_output_tokens: string; enabled: boolean }

const newCharge = (unit: ChargeUnit, price = ""): ChargeRow => ({ unit, price, condition_logic: "all", conditions: [], parameter_path: "", included_units: "0" })
const defaultCharges = (modelType: string): ChargeRow[] => {
  if (modelType === "chat") return [
    newCharge("input_tokens"), newCharge("output_tokens"), newCharge("cached_input_tokens"),
  ]
  if (modelType === "image") return [newCharge("output")]
  if (modelType === "video" || modelType === "audio" || modelType === "music") return [
    newCharge("output"), newCharge("second"),
  ]
  return [newCharge("request")]
}

const defaultRule = (modelType: string, upstreamModel = ""): PricingRuleRow => ({ name: "", condition_logic: "all", conditions: [], upstream_model: upstreamModel, params: [], charges: defaultCharges(modelType) })
const emptyForm: Form = { provider_id: "", name: "", display_name: "", model_type: "chat", pricingRules: [defaultRule("chat")], params: [], input_modalities: ["text"], context_length: "", max_output_tokens: "", enabled: true }

// Model specs are entered in thousands of tokens (1M context = 1000) and
// listed in short form ("1M", "384K").
const INPUT_MODALITIES = ["text", "image", "audio", "video"] as const
const parseKTokens = (raw: string): number | null => {
  if (!raw.trim()) return 0
  const value = Number(raw)
  return Number.isFinite(value) && value >= 0 ? Math.round(value * 1_000) : null
}
const formatTokenCount = (n: number) => !n ? "" : n % 1_000_000 === 0 ? `${n / 1_000_000}M` : n % 1_000 === 0 ? `${n / 1_000}K` : String(n)
const specFields = (m: ProviderModel) => ({
  input_modalities: m.input_modalities ? m.input_modalities.split(",") : [],
  context_length: m.context_length ? String(m.context_length / 1_000) : "",
  max_output_tokens: m.max_output_tokens ? String(m.max_output_tokens / 1_000) : "",
})
const specSummary = (m: ProviderModel, t: (key: string, vars?: Record<string, string | number>) => string) => [
  m.context_length ? t("{count} context", { count: formatTokenCount(m.context_length) }) : "",
  m.max_output_tokens ? t("{count} max output", { count: formatTokenCount(m.max_output_tokens) }) : "",
  m.input_modalities ? m.input_modalities.replaceAll(",", "/") : "",
].filter(Boolean)

const suggestKnownPricing = (form: Form, provider: Provider | undefined): Form => {
  if ((form.model_type !== "audio" && form.model_type !== "music") || form.pricingRules.length !== 1 || form.pricingRules[0].conditions.length > 0 || form.pricingRules[0].charges.some(c => Number(c.price) !== 0)) return form
  if (provider?.type === ELEVENLABS_PROVIDER_TYPE) return { ...form, pricingRules: [{ ...form.pricingRules[0], charges: [newCharge("provider_credits", "0.1")] }] }
  const upstream = (form.pricingRules.find(rule => rule.conditions.length === 0) ?? form.pricingRules[0])?.upstream_model.trim().toLowerCase() ?? ""
  if (provider?.type === FAL_PROVIDER_TYPE && upstream.includes("fal-ai/elevenlabs/tts/")) {
    const price = upstream.includes("turbo") ? "0.05" : upstream.includes("eleven-v3") || upstream.includes("multilingual") ? "0.1" : "0"
    if (price !== "0") return { ...form, pricingRules: [{ ...form.pricingRules[0], charges: [newCharge("input_characters", price)] }] }
  }
  return form
}

// Persisted extra_params are presented as model defaults. Values keep their
// JSON type: on save each value is parsed as JSON when possible ("0.2" ->
// number, "true" -> bool, '{"a":1}' -> object), otherwise kept as string.
const paramsToRows = (raw: string): ParamRow[] => {
  if (!raw) return []
  try {
    const obj = JSON.parse(raw)
    return Object.entries(obj).map(([key, v]) => ({ key, value: typeof v === "string" ? v : JSON.stringify(v) }))
  } catch { return [] }
}
const objectToParamRows = (obj: Record<string, unknown> | undefined): ParamRow[] => Object.entries(obj ?? {}).map(([key, value]) => ({ key, value: typeof value === "string" ? value : JSON.stringify(value) }))
const rowsToParams = (rows: ParamRow[]): string => {
  const entries = rows.filter(r => r.key.trim())
  if (!entries.length) return ""
  const obj: Record<string, unknown> = {}
  for (const r of entries) {
    try { obj[r.key.trim()] = JSON.parse(r.value) } catch { obj[r.key.trim()] = r.value }
  }
  return JSON.stringify(obj)
}

const normalizeVideoMode = (mode: string) => {
  const normalized = mode.trim().toLowerCase().replaceAll("_", "-")
  if (normalized === "t2v") return "text-to-video"
  if (normalized === "i2v") return "image-to-video"
  if (normalized === "r2v" || normalized === "reference-video") return "reference-to-video"
  return normalized
}

type LegacyUpstreamVariant = { mode: string; upstream_model: string; params: ParamRow[] }
const parseLegacyUpstreamVariants = (raw: string | undefined): LegacyUpstreamVariant[] => {
  if (!raw) return []
  try {
    const variants = JSON.parse(raw) as Array<{ mode?: string; upstream_model?: string; params?: Record<string, unknown> }>
    if (!Array.isArray(variants)) return []
    return variants.filter(variant => variant.mode && variant.upstream_model).map(variant => ({
      mode: normalizeVideoMode(variant.mode ?? ""),
      upstream_model: variant.upstream_model ?? "",
      params: objectToParamRows(variant.params),
    }))
  } catch { return [] }
}

const mergeParamRows = (base: ParamRow[], override: ParamRow[]) => {
  const merged = new Map<string, ParamRow>()
  for (const row of [...base, ...override]) if (row.key.trim()) merged.set(row.key.trim(), { ...row, key: row.key.trim() })
  return [...merged.values()]
}

const configuredUpstream = (form: Form) => (form.pricingRules.find(rule => rule.conditions.length === 0) ?? form.pricingRules[0])?.upstream_model.trim() ?? ""

const parseTypedValue = (value: string): unknown => {
  try { return JSON.parse(value) } catch { return value }
}

const RATE_FIELDS: Partial<Record<ChargeUnit, string>> = {
  request: "per_request_micro_usd", output: "per_output_micro_usd", second: "per_second_micro_usd",
  input_tokens: "input_tokens_micro_usd_per_m", cached_input_tokens: "cached_input_tokens_micro_usd_per_m", output_tokens: "output_tokens_micro_usd_per_m",
  input_characters: "input_characters_micro_usd_per_k", provider_credits: "provider_credits_micro_usd_per_k",
}

const rulesFromLegacyModel = (m: ProviderModel): PricingRuleRow[] => {
  const charges: ChargeRow[] = []
  const add = (unit: ChargeUnit, micro: number, includeZero = false) => { if (micro !== 0 || includeZero) charges.push(newCharge(unit, String(micro / 1_000_000))) }
  if (m.model_type === "chat") {
    add("input_tokens", m.input_price_micro_usd_per_m, true); add("output_tokens", m.output_price_micro_usd_per_m, true); add("cached_input_tokens", m.cached_input_price_micro_usd_per_m)
  } else if (m.model_type === "image") {
    add("output", m.image_price_micro_usd, true); add("input_tokens", m.input_price_micro_usd_per_m); add("output_tokens", m.output_price_micro_usd_per_m)
  } else if (m.model_type === "audio" || m.model_type === "music") {
    if (m.billing_mode === "input_characters") add("input_characters", m.credit_price_micro_usd_per_k, true)
    else if (m.billing_mode === "provider_credits") add("provider_credits", m.credit_price_micro_usd_per_k, true)
    else {
      const perOutput = m.model_type === "audio" ? m.audio_price_micro_usd : m.music_price_micro_usd
      const perSecond = m.model_type === "audio" ? m.audio_price_micro_usd_per_second : m.music_price_micro_usd_per_second
      add("output", perOutput, true); add("second", perSecond, true)
    }
    add("input_tokens", m.input_price_micro_usd_per_m); add("output_tokens", m.output_price_micro_usd_per_m)
  } else if (m.model_type === "video") {
    add("output", m.video_price_micro_usd, true); add("second", m.video_price_micro_usd_per_second, true)
    add("input_tokens", m.input_price_micro_usd_per_m); add("output_tokens", m.output_price_micro_usd_per_m)
  } else {
    add("request", 0, true)
  }
  return [{ name: "", condition_logic: "all", conditions: [], upstream_model: "", params: [], charges: charges.length ? charges : defaultCharges(m.model_type) }]
}

type PersistedRule = {
  name?: string
  when?: Record<string, unknown>
  condition_logic?: ConditionLogic | "and" | "or"
  conditions?: Array<{ path?: string; operator?: ConditionOperator; value?: unknown }>
  upstream_model?: string
  params?: Record<string, unknown>
  rates?: Record<string, number>
  charges?: PersistedCharge[]
  price_micro_usd?: number
  price_micro_usd_per_second?: number
}
type PersistedCharge = {
  unit?: ChargeUnit
  rate_micro_usd?: number
  condition_logic?: ConditionLogic | "and" | "or"
  conditions?: Array<{ path?: string; operator?: ConditionOperator; value?: unknown }>
  parameter_path?: string
  included_units?: number
}

const conditionValue = (value: unknown) => typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value)
const VIDEO_PUBLIC_PATH_ALIASES: Record<string, string> = {
  input_reference: "first_image_url", image: "first_image_url", image_url: "first_image_url", "params.image_url": "first_image_url", first_frame: "first_image_url", "inputs.first_frame": "first_image_url",
  last_frame: "last_image_url", end_image_url: "last_image_url", "params.end_image_url": "last_image_url", tail_image_url: "last_image_url", "params.tail_image_url": "last_image_url", "inputs.last_frame": "last_image_url",
  "references.images": "reference_image_urls", reference_images: "reference_image_urls", "inputs.reference_images": "reference_image_urls", "params.reference_image_urls": "reference_image_urls",
  "references.audio": "reference_audio_urls", reference_audio: "reference_audio_urls", "inputs.reference_audio": "reference_audio_urls", "params.reference_audio_urls": "reference_audio_urls",
  "references.videos": "reference_video_urls", reference_videos: "reference_video_urls", "inputs.reference_videos": "reference_video_urls", "params.reference_video_urls": "reference_video_urls",
}
const publicRulePath = (modelType: string | undefined, path: string) => {
  const normalized = path.trim()
  if (normalized === "seconds" && (modelType === "video" || modelType === "audio" || modelType === "music")) return "duration"
  return modelType === "video" ? VIDEO_PUBLIC_PATH_ALIASES[normalized] ?? normalized : normalized
}
const sourcePathForType = (modelType: string) => modelType === "image" ? "image" : modelType === "video" ? "first_image_url" : modelType === "audio" || modelType === "music" ? "audio" : ""
const legacyVideoVariantConditions = (variant: LegacyUpstreamVariant, row: PricingRuleRow): PricingConditionRow[] => {
  const conditions = row.conditions.filter(condition => !(condition.key === "mode" && condition.operator === "equals"))
  if (variant.mode === "reference-to-video" && conditions.length === 0) return [
    { key: "reference_image_urls", operator: "not_empty", value: "" },
    { key: "reference_audio_urls", operator: "not_empty", value: "" },
    { key: "reference_video_urls", operator: "not_empty", value: "" },
  ]
  if (variant.mode === "reference-to-video") return [{ key: "mode", operator: "equals", value: variant.mode }, ...conditions]
  if (variant.mode === "image-to-video") return [{ key: "first_image_url", operator: "not_empty", value: "" }, ...conditions]
  if (variant.mode === "text-to-video") return conditions
  const alreadyHasMode = row.conditions.some(condition => condition.key === "mode" && condition.operator === "equals")
  return alreadyHasMode ? row.conditions : [{ key: "mode", operator: "equals", value: variant.mode }, ...row.conditions]
}

const legacyVideoVariantLogic = (variant: LegacyUpstreamVariant, row: PricingRuleRow): ConditionLogic => {
  const nonModeConditions = row.conditions.filter(condition => !(condition.key === "mode" && condition.operator === "equals"))
  return variant.mode === "reference-to-video" && nonModeConditions.length === 0 ? "any" : row.condition_logic
}

const legacyVideoVariantRank = (variant: LegacyUpstreamVariant) => {
  if (variant.mode === "reference-to-video") return 0
  if (variant.mode === "image-to-video") return 1
  if (variant.mode === "text-to-video") return 3
  return 2
}

const attachLegacyEndpoints = (rows: PricingRuleRow[], model?: ProviderModel): PricingRuleRow[] => {
  if (!model) return rows
  const videoVariants = model.model_type === "video" ? parseLegacyUpstreamVariants(model.upstream_variants).sort((a, b) => legacyVideoVariantRank(a) - legacyVideoVariantRank(b)) : []
  const attached = rows.flatMap<PricingRuleRow>(row => {
    if (row.upstream_model.trim()) return [row]
    if (videoVariants.length) {
      const modeCondition = row.conditions.find(condition => condition.key === "mode" && condition.operator === "equals")
      const variants = modeCondition ? videoVariants.filter(variant => variant.mode === normalizeVideoMode(modeCondition.value)) : videoVariants
      if (variants.length) return variants.map(variant => ({
        ...row,
        name: row.name || (variants.length > 1 ? variant.mode : ""),
        condition_logic: legacyVideoVariantLogic(variant, row),
        conditions: legacyVideoVariantConditions(variant, row),
        upstream_model: variant.upstream_model,
        params: mergeParamRows(variant.params, row.params),
      }))
    }
    const sourcePath = sourcePathForType(model.model_type)
    if (model.edit_upstream_model && sourcePath) {
      const sourceCondition = row.conditions.find(condition => condition.key === sourcePath)
      if (sourceCondition) {
        const usesSource = sourceCondition.operator === "exists" || sourceCondition.operator === "not_empty"
        return [{ ...row, upstream_model: usesSource ? model.edit_upstream_model : model.upstream_model }]
      }
      return [
        { ...row, conditions: [...row.conditions, { key: sourcePath, operator: "not_empty", value: "" }], upstream_model: model.edit_upstream_model },
        { ...row, upstream_model: model.upstream_model },
      ]
    }
    return [{ ...row, upstream_model: model.upstream_model }]
  })
  return [...attached.filter(row => row.conditions.length > 0), ...attached.filter(row => row.conditions.length === 0)]
}

const pricingRulesToRows = (raw: string | undefined, model?: ProviderModel): PricingRuleRow[] => {
  if (!raw) return attachLegacyEndpoints(model ? rulesFromLegacyModel(model) : [], model)
  try {
    const rules = JSON.parse(raw) as PersistedRule[]
    if (!Array.isArray(rules)) return []
    const rows = rules.map(rule => {
      const rates = { ...(rule.rates ?? {}) }
      if (rule.price_micro_usd !== undefined && rates.per_output_micro_usd === undefined) rates.per_output_micro_usd = rule.price_micro_usd
      if (rule.price_micro_usd_per_second !== undefined && rates.per_second_micro_usd === undefined) rates.per_second_micro_usd = rule.price_micro_usd_per_second
      const rateCharges = CHARGE_UNIT_OPTIONS.flatMap(option => {
        const field = RATE_FIELDS[option.value]
        return field && Object.hasOwn(rates, field) ? [newCharge(option.value, String((rates[field] ?? 0) / 1_000_000))] : []
      })
      const conditionalCharges = (rule.charges ?? []).map(charge => {
        const unit = CHARGE_UNIT_OPTIONS.some(option => option.value === charge.unit) ? charge.unit as ChargeUnit : "request"
        const conditions: PricingConditionRow[] = (charge.conditions ?? []).map(condition => ({ key: publicRulePath(model?.model_type, condition.path ?? ""), operator: condition.operator ?? "equals", value: conditionValue(condition.value) }))
        const conditionLogic: ConditionLogic = charge.condition_logic === "any" || charge.condition_logic === "or" ? "any" : "all"
        return { ...newCharge(unit, String((charge.rate_micro_usd ?? 0) / 1_000_000)), condition_logic: conditionLogic, conditions, parameter_path: publicRulePath(model?.model_type, charge.parameter_path ?? ""), included_units: String(charge.included_units ?? 0) }
      })
      const legacyConditions: PricingConditionRow[] = Object.entries(rule.when ?? {}).map(([key, value]) => ({ key: publicRulePath(model?.model_type, key), operator: "equals", value: conditionValue(value) }))
      const conditions: PricingConditionRow[] = (rule.conditions ?? []).map(condition => ({ key: publicRulePath(model?.model_type, condition.path ?? ""), operator: condition.operator ?? "equals", value: conditionValue(condition.value) }))
      const conditionLogic: ConditionLogic = rule.condition_logic === "any" || rule.condition_logic === "or" ? "any" : "all"
      return { name: rule.name ?? "", condition_logic: conditionLogic, conditions: [...legacyConditions, ...conditions], upstream_model: rule.upstream_model ?? "", params: objectToParamRows(rule.params), charges: [...rateCharges, ...conditionalCharges] }
    })
    return attachLegacyEndpoints(rows.length ? rows : model ? rulesFromLegacyModel(model) : [], model)
  } catch { return [] }
}

const conditionNeedsValue = (operator: ConditionOperator) => operator === "equals" || operator === "not_equals" || operator === "in"
const rowsToPricingRules = (rows: PricingRuleRow[], modelType?: string): string => {
  if (!rows.length) return ""
  return JSON.stringify(rows.map(row => ({
    ...(row.name.trim() ? { name: row.name.trim() } : {}),
    ...(row.conditions.length > 0 && row.condition_logic === "any" ? { condition_logic: "any" } : {}),
    conditions: row.conditions.filter(condition => condition.key.trim()).map(condition => ({
      path: publicRulePath(modelType, condition.key),
      operator: condition.operator,
      ...(conditionNeedsValue(condition.operator) ? { value: parseTypedValue(condition.value) } : {}),
    })),
    upstream_model: row.upstream_model.trim(),
    ...(row.params.some(param => param.key.trim()) ? { params: JSON.parse(rowsToParams(row.params)) as Record<string, unknown> } : {}),
    charges: row.charges.filter(charge => !blankCharge(charge)).map(charge => ({
      unit: charge.unit,
      rate_micro_usd: usdToMicro(charge.price),
      ...(charge.conditions.length > 0 && charge.condition_logic === "any" ? { condition_logic: "any" } : {}),
      ...(charge.conditions.length ? { conditions: charge.conditions.filter(condition => condition.key.trim()).map(condition => ({
        path: publicRulePath(modelType, condition.key),
        operator: condition.operator,
        ...(conditionNeedsValue(condition.operator) ? { value: parseTypedValue(condition.value) } : {}),
      })) } : {}),
      ...(charge.unit === "parameter_items" ? { parameter_path: publicRulePath(modelType, charge.parameter_path), included_units: Number.parseInt(charge.included_units || "0", 10) || 0 } : {}),
    })),
  })))
}

// editableRules loads a model's rules for the form, exposing a blank
// cache-read field on token-priced rules saved before it existed
const editableRules = (m: ProviderModel) => withCacheReadRow(pricingRulesToRows(m.pricing_rules, m), () => newCharge("cached_input_tokens"))

// costRanges spans each billing unit's cost across every variant rule.
const costRanges = (m: ProviderModel) => priceRanges(pricingRulesToRows(m.pricing_rules, m))

const costSortValue = (m: ProviderModel) => priceSortValue(costRanges(m), MODEL_TYPE_OPTIONS.findIndex(o => o.value === (m.model_type || "chat")))

// CostSummary shows a model's provider costs; variants appear on hover with
// their upstream endpoints.
function CostSummary({ model: m }: { model: ProviderModel }) {
  return <PriceSummary rules={pricingRulesToRows(m.pricing_rules, m)} modelType={m.model_type || "chat"} />
}

type SortKey = "name" | "type" | "cost" | "status" | "connectivity"
type SortDirection = "asc" | "desc"

// sortValue orders models ascending: by "provider/name", by type in tab
// order, cheapest first (unpriced last), enabled first, and fastest passing test first with failures after;
// null (never tested) always sorts last.
function sortValue(m: ProviderModel, key: SortKey): string | number | null {
  if (key === "name") return qualifiedModelName(m).toLowerCase()
  if (key === "type") return MODEL_TYPE_OPTIONS.findIndex(o => o.value === (m.model_type || "chat"))
  if (key === "status") return m.status === 1 ? 0 : 1
  if (key === "cost") return costSortValue(m)
  if (!m.last_test_at) return null
  return m.last_test_ok ? m.last_test_latency_ms : Number.MAX_SAFE_INTEGER
}

export default function ModelsPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [models, setModels] = useState<ProviderModel[]>([])
  const [providers, setProviders] = useState<Provider[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<ProviderModel | null>(null)
  const [form, setForm] = useState<Form>(emptyForm)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set())
  const [testingIds, setTestingIds] = useState<Set<number>>(new Set())
  const [togglingIds, setTogglingIds] = useState<Set<number>>(new Set())
  const [batchTesting, setBatchTesting] = useState(false)
  const [sortKey, setSortKey] = useState<SortKey | null>(null)
  const [sortDirection, setSortDirection] = useState<SortDirection>("asc")
  const [testResult, setTestResult] = useState<TestProviderResponse | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<ProviderModel | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [copiedName, setCopiedName] = useState<string | null>(null)
  const [typeFilter, setTypeFilter] = useState("all")
  const eligibleProviders = [...providers].sort((a, b) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" }))

  const copyName = async (name: string) => {
    try {
      await navigator.clipboard.writeText(name)
      setCopiedName(name)
      setTimeout(() => setCopiedName(c => (c === name ? null : c)), 1500)
    } catch {
      toast({ title: t("Copy failed"), variant: "destructive" })
    }
  }

  const load = useCallback(async () => {
    setLoading(true)
    try { const [m, p] = await Promise.all([listProviderModels(), listProviders()]); setModels(m); setProviders(p) }
    catch (err) { toast({ title: t("Failed to load models"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setLoading(false) }
  }, [toast, t])
  useEffect(() => { load() }, [load])

  const startCreate = () => {
    setEditing(null)
    setForm({ ...emptyForm, provider_id: providers[0]?.id.toString() ?? "", pricingRules: [defaultRule("chat")], params: [] })
    setTestResult(null)
    setOpen(true)
  }
  const startEdit = (m: ProviderModel) => {
    setEditing(m)
    setForm({ provider_id: String(m.provider_id), name: m.name, display_name: m.display_name, model_type: m.model_type || "chat", pricingRules: editableRules(m), params: paramsToRows(m.extra_params), ...specFields(m), enabled: m.status === 1 })
    setTestResult(null)
    setOpen(true)
  }
  const startDuplicate = (m: ProviderModel) => {
    const baseName = `${m.name}-copy`
    let name = baseName
    let suffix = 2
    while (models.some(model => model.provider_id === m.provider_id && model.name === name)) {
      name = `${baseName}-${suffix}`
      suffix++
    }
    setEditing(null)
    setForm({ provider_id: String(m.provider_id), name, display_name: m.display_name, model_type: m.model_type || "chat", pricingRules: editableRules(m), params: paramsToRows(m.extra_params), ...specFields(m), enabled: m.status === 1 })
    setTestResult(null)
    setOpen(true)
  }
  useEffect(() => { setTestResult(null) }, [form.provider_id, form.pricingRules, form.model_type])
  const payload = (): ProviderModelRequest => {
    const fallback = form.pricingRules.find(rule => rule.conditions.length === 0)
    const charge = (unit: ChargeUnit) => usdToMicro(fallback?.charges.find(item => item.unit === unit && item.conditions.length === 0)?.price ?? "0")
    const characterPrice = charge("input_characters")
    const creditPrice = charge("provider_credits")
    const billingMode = creditPrice !== 0 ? "provider_credits" : characterPrice !== 0 ? "input_characters" : "media"
    const legacyUpstream = configuredUpstream(form)
    const chat = form.model_type === "chat"
    return {
      provider_id: Number(form.provider_id), name: form.name.trim(), display_name: form.display_name.trim(), upstream_model: legacyUpstream, edit_upstream_model: "", model_type: form.model_type,
      billing_mode: billingMode,
      input_price_micro_usd_per_m: charge("input_tokens"), cached_input_price_micro_usd_per_m: charge("cached_input_tokens"), output_price_micro_usd_per_m: charge("output_tokens"),
      image_price_micro_usd: form.model_type === "image" ? charge("output") : 0,
      ...mediaPricePayload(form.model_type, charge("output"), charge("second"), editing ?? undefined),
      credit_price_micro_usd_per_k: creditPrice || characterPrice,
      pricing_rules: rowsToPricingRules(form.pricingRules, form.model_type), upstream_variants: "", extra_params: rowsToParams(form.params),
      input_modalities: chat ? form.input_modalities.join(",") : "", context_length: chat ? parseKTokens(form.context_length) ?? 0 : 0, max_output_tokens: chat ? parseKTokens(form.max_output_tokens) ?? 0 : 0,
      status: form.enabled ? 1 : 0,
    }
  }
  const setParamAt = (i: number, patch: Partial<ParamRow>) => setForm(f => ({ ...f, params: f.params.map((p, idx) => idx === i ? { ...p, ...patch } : p) }))
  const addParam = () => setForm(f => ({ ...f, params: [...f.params, { key: "", value: "" }] }))
  const removeParamAt = (i: number) => setForm(f => ({ ...f, params: f.params.filter((_, idx) => idx !== i) }))
  const addPricingRule = () => setForm(f => {
    const key = f.model_type === "video" ? "first_image_url" : f.model_type === "image" ? "image" : f.model_type === "audio" || f.model_type === "music" ? "audio" : f.model_type === "search" ? "mode" : f.model_type === "fetch" ? "format" : "params.variant"
    const rule: PricingRuleRow = { name: "", condition_logic: "all", conditions: [{ key, operator: "not_empty", value: "" }], upstream_model: configuredUpstream(f), params: [], charges: defaultCharges(f.model_type) }
    const fallbackIndex = f.pricingRules.findIndex(item => item.conditions.length === 0)
    const pricingRules = [...f.pricingRules]
    pricingRules.splice(fallbackIndex < 0 ? pricingRules.length : fallbackIndex, 0, rule)
    return { ...f, pricingRules }
  })
  const setPricingRuleAt = (i: number, patch: Partial<PricingRuleRow>) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => idx === i ? { ...r, ...patch } : r) }))
  const setRuleEndpoint = (i: number, upstreamModel: string) => setForm(f => suggestKnownPricing({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === i ? { ...rule, upstream_model: upstreamModel } : rule) }, providers.find(provider => provider.id === Number(f.provider_id))))
  const removePricingRuleAt = (i: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.filter((_, idx) => idx !== i) }))
  const duplicatePricingRule = (i: number) => setForm(f => {
    const source = f.pricingRules[i]
    if (!source) return f
    const copy: PricingRuleRow = {
      ...source,
      conditions: source.conditions.map(condition => ({ ...condition })),
      params: source.params.map(param => ({ ...param })),
      charges: source.charges.map(charge => ({
        ...charge,
        conditions: charge.conditions.map(condition => ({ ...condition })),
      })),
    }
    const pricingRules = [...f.pricingRules]
    pricingRules.splice(i + 1, 0, copy)
    return { ...f, pricingRules }
  })
  const movePricingRule = (from: number, to: number) => setForm(f => {
    if (to < 0 || to >= f.pricingRules.length) return f
    const pricingRules = [...f.pricingRules]
    const [rule] = pricingRules.splice(from, 1)
    pricingRules.splice(to, 0, rule)
    return { ...f, pricingRules }
  })
  const setPricingConditionAt = (ruleIndex: number, conditionIndex: number, patch: Partial<PricingConditionRow>) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => idx === ruleIndex ? { ...r, conditions: r.conditions.map((c, cIdx) => cIdx === conditionIndex ? { ...c, ...patch } : c) } : r) }))
  const addPricingCondition = (ruleIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => idx === ruleIndex ? { ...r, conditions: [...r.conditions, { key: "", operator: "equals", value: "" }] } : r) }))
  const removePricingCondition = (ruleIndex: number, conditionIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => {
    if (idx !== ruleIndex) return r
    const conditions = r.conditions.filter((_, cIdx) => cIdx !== conditionIndex)
    return { ...r, condition_logic: conditions.length ? r.condition_logic : "all", conditions }
  }) }))
  const setRuleParamAt = (ruleIndex: number, paramIndex: number, patch: Partial<ParamRow>) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === ruleIndex ? { ...rule, params: rule.params.map((param, pIndex) => pIndex === paramIndex ? { ...param, ...patch } : param) } : rule) }))
  const addRuleParam = (ruleIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === ruleIndex ? { ...rule, params: [...rule.params, { key: "", value: "" }] } : rule) }))
  const removeRuleParam = (ruleIndex: number, paramIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === ruleIndex ? { ...rule, params: rule.params.filter((_, pIndex) => pIndex !== paramIndex) } : rule) }))
  const setChargeAt = (ruleIndex: number, chargeIndex: number, patch: Partial<ChargeRow>) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => idx === ruleIndex ? { ...r, charges: r.charges.map((c, cIdx) => cIdx === chargeIndex ? { ...c, ...patch } : c) } : r) }))
  const setChargeUnit = (ruleIndex: number, chargeIndex: number, unit: ChargeUnit) => setChargeAt(ruleIndex, chargeIndex, {
    unit,
    ...(unit === "parameter_items" ? {} : { parameter_path: "", included_units: "0" }),
  })
  const addCharge = (ruleIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => {
    if (idx !== ruleIndex) return r
    const unit = CHARGE_UNIT_OPTIONS.find(option => !r.charges.some(charge => charge.unit === option.value))?.value ?? "request"
    return { ...r, charges: [...r.charges, newCharge(unit)] }
  }) }))
  const removeCharge = (ruleIndex: number, chargeIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((r, idx) => idx === ruleIndex ? { ...r, charges: r.charges.filter((_, cIdx) => cIdx !== chargeIndex) } : r) }))
  const addChargeCondition = (ruleIndex: number, chargeIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === ruleIndex ? { ...rule, charges: rule.charges.map((charge, cIndex) => cIndex === chargeIndex ? { ...charge, conditions: [...charge.conditions, { key: "", operator: "equals", value: "" }] } : charge) } : rule) }))
  const setChargeConditionAt = (ruleIndex: number, chargeIndex: number, conditionIndex: number, patch: Partial<PricingConditionRow>) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === ruleIndex ? { ...rule, charges: rule.charges.map((charge, cIndex) => cIndex === chargeIndex ? { ...charge, conditions: charge.conditions.map((condition, index) => index === conditionIndex ? { ...condition, ...patch } : condition) } : charge) } : rule) }))
  const removeChargeCondition = (ruleIndex: number, chargeIndex: number, conditionIndex: number) => setForm(f => ({ ...f, pricingRules: f.pricingRules.map((rule, index) => index === ruleIndex ? { ...rule, charges: rule.charges.map((charge, cIndex) => {
    if (cIndex !== chargeIndex) return charge
    const conditions = charge.conditions.filter((_, index) => index !== conditionIndex)
    return { ...charge, condition_logic: conditions.length ? charge.condition_logic : "all", conditions }
  }) } : rule) }))
  const save = async () => {
    if (!form.name.trim() || !form.provider_id || !configuredUpstream(form)) { toast({ title: t("Name, provider and upstream model are required for this type"), variant: "destructive" }); return }
    const invalidCondition = (condition: PricingConditionRow) => !condition.key.trim() || (conditionNeedsValue(condition.operator) && !condition.value.trim())
    if (!form.pricingRules.length || form.pricingRules.some(rule => !rule.upstream_model.trim() || !rule.charges.some(charge => !blankCharge(charge)) || rule.conditions.some(invalidCondition) || rule.charges.some(charge => charge.conditions.some(invalidCondition)))) { toast({ title: t("Every request variant needs an upstream model when required, at least one charge, and valid conditions"), variant: "destructive" }); return }
    if (form.pricingRules.some(rule => [...rule.conditions, ...rule.charges.flatMap(charge => charge.conditions)].some(condition => condition.operator === "in" && !Array.isArray(parseTypedValue(condition.value))))) { toast({ title: t("The is-one-of operator requires a JSON array value"), variant: "destructive" }); return }
    if (form.pricingRules.some(rule => rule.charges.some(charge => !blankCharge(charge) && (!Number.isFinite(Number(charge.price)) || Number(charge.price) < 0 || (charge.unit === "parameter_items" && (!charge.parameter_path.trim() || !Number.isInteger(Number(charge.included_units)) || Number(charge.included_units) < 0)))))) { toast({ title: t("Each charge needs a non-negative price; parameter array charges also need a path and non-negative free item count"), variant: "destructive" }); return }
    if (form.pricingRules.some(rule => {
      const keys = rule.params.map(param => param.key.trim()).filter(Boolean)
      return new Set(keys).size !== keys.length
    })) { toast({ title: t("A request variant cannot repeat the same override parameter"), variant: "destructive" }); return }
    if (form.model_type === "chat") {
      const contextLength = parseKTokens(form.context_length)
      const maxOutput = parseKTokens(form.max_output_tokens)
      if (contextLength === null || maxOutput === null) { toast({ title: t("Context length and max output must be non-negative numbers in K tokens"), variant: "destructive" }); return }
      if (contextLength > 0 && maxOutput > contextLength) { toast({ title: t("Max output cannot exceed the context length"), variant: "destructive" }); return }
    }
    const fallbackIndexes = form.pricingRules.map((rule, index) => rule.conditions.length === 0 ? index : -1).filter(index => index >= 0)
    if (fallbackIndexes.length > 1 || (fallbackIndexes.length === 1 && fallbackIndexes[0] !== form.pricingRules.length - 1)) { toast({ title: t("The default pricing rule must be the only conditionless rule and appear last"), variant: "destructive" }); return }
    setSaving(true)
    try { if (editing) await updateProviderModel(editing.id, payload()); else await createProviderModel(payload()); setOpen(false); await load(); toast({ title: editing ? t("Model updated") : t("Model added") }) }
    catch (err) { toast({ title: t("Failed to save model"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSaving(false) }
  }
  const confirmRemove = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try { await deleteProviderModel(deleteTarget.id); setDeleteTarget(null); await load() }
    catch (err) { toast({ title: t("Failed to delete model"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setDeleting(false) }
  }
  // Flip the switch immediately and roll back if the update fails
  const handleToggleStatus = async (m: ProviderModel) => {
    const status = m.status === 1 ? 0 : 1
    const setStatus = (value: number) => setModels(list => list.map(item => item.id === m.id ? { ...item, status: value } : item))
    setStatus(status)
    setTogglingIds(ids => toggleInSet(ids, m.id, true))
    try {
      await setProviderModelStatus(m.id, status)
      toast({ title: status === 1 ? t("Model enabled") : t("Model disabled") })
    } catch (err) {
      setStatus(m.status)
      toast({ title: t("Failed to update status"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setTogglingIds(ids => toggleInSet(ids, m.id, false))
    }
  }

  // runQuickTest tests one saved model and reports whether it passed. Batch
  // runs pass silent and summarize in a single toast instead.
  const runQuickTest = async (m: ProviderModel, silent = false): Promise<boolean> => {
    const name = qualifiedModelName(m)
    setTestingIds(ids => toggleInSet(ids, m.id, true))
    try {
      const { result, latency_ms, data } = await testSavedProviderModel(m.id)
      setModels(list => list.map(item => item.id === m.id ? { ...item, ...data } : item))
      if (!silent) {
        toast(result.success
          ? { title: t("{name} is reachable", { name }), description: `${formatLatency(latency_ms)}${result.warning ? ` · ${result.warning}` : ""}` }
          : { title: t("{name} test failed", { name }), description: result.error, variant: "destructive" })
      }
      return result.success
    } catch (err) {
      if (!silent) toast({ title: t("{name} test failed", { name }), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
      return false
    } finally {
      setTestingIds(ids => toggleInSet(ids, m.id, false))
    }
  }

  // Tests the selected models, or selects and tests the current page when
  // nothing is selected. All tests run in parallel.
  const handleBatchTest = async () => {
    let targets = models.filter(m => selectedIds.has(m.id))
    if (targets.length === 0) {
      targets = visibleModels
      setSelectedIds(new Set(targets.map(m => m.id)))
    }
    if (targets.length === 0) return
    setBatchTesting(true)
    try {
      const outcomes = await Promise.all(targets.map(m => runQuickTest(m, true)))
      const passed = outcomes.filter(Boolean).length
      const failed = outcomes.length - passed
      toast({ title: t("Batch test finished"), description: t("{passed} passed, {failed} failed", { passed, failed }), variant: failed > 0 && passed === 0 ? "destructive" : undefined })
    } finally {
      setBatchTesting(false)
    }
  }

  const handleTest = async () => {
    const provider = providers.find(p => p.id === Number(form.provider_id))
    const upstream = configuredUpstream(form)
    if (!provider || !upstream) { toast({ title: t("Select a provider and enter the upstream model when required"), variant: "destructive" }); return }
    setTesting(true)
    setTestResult(null)
    try {
      const result = await testProvider({
        type: provider.type,
        api_type: provider.api_type,
        key: "",
        provider_id: provider.id,
        base_url: provider.base_url || undefined,
        models: [upstream],
        model_type: form.model_type,
      })
      setTestResult(result)
    } catch (err) {
      toast({ title: t("Test failed"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setTesting(false)
    }
  }

  const types = MODEL_TYPE_OPTIONS.filter(option => models.some(m => (m.model_type || "chat") === option.value))
  const toggleSort = (key: SortKey) => {
    setPage(1)
    if (sortKey === key) {
      setSortDirection(current => current === "asc" ? "desc" : "asc")
    } else {
      setSortKey(key)
      setSortDirection("asc")
    }
  }
  const sortHeader = (key: SortKey, label: string) => <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort(key)}>
    {t(label)} {sortKey !== key ? <ArrowUpDown className="h-3.5 w-3.5 opacity-45"/> : sortDirection === "desc" ? <ArrowDown className="h-3.5 w-3.5"/> : <ArrowUp className="h-3.5 w-3.5"/>}
  </button>
  const filteredModels = typeFilter === "all" ? models : models.filter(m => (m.model_type || "chat") === typeFilter)
  const sortedModels = sortKey ? [...filteredModels].sort((a, b) => {
    const aValue = sortValue(a, sortKey)
    const bValue = sortValue(b, sortKey)
    if (aValue === null && bValue === null) return 0
    if (aValue === null) return 1
    if (bValue === null) return -1
    const result = typeof aValue === "string" ? aValue.localeCompare(bValue as string) : aValue - (bValue as number)
    return sortDirection === "asc" ? result : -result
  }) : filteredModels
  const totalPages = Math.max(1, Math.ceil(filteredModels.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleModels = sortedModels.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <ModelManagementHeader page="models" loading={loading} createDisabled={!providers.length} onRefresh={load} onCreate={startCreate} actions={
      <Button variant="outline" onClick={handleBatchTest} disabled={batchTesting || loading || filteredModels.length === 0}>
        {batchTesting ? <Loader2 className="mr-2 h-4 w-4 animate-spin"/> : <FlaskConical className="mr-2 h-4 w-4"/>}
        {selectedIds.size > 0 ? t("Batch test ({count})", { count: selectedIds.size }) : t("Batch test")}
      </Button>
    } />
    <div className="flex w-fit flex-wrap items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label={t("Type")}>
      {[{ value: "all", label: "All" }, ...types].map(option => <button key={option.value} type="button" role="tab" aria-selected={typeFilter === option.value} onClick={() => { setTypeFilter(option.value); setPage(1) }} className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${typeFilter === option.value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}>{t(option.label)}</button>)}
    </div>
    <div className="data-panel">
      <Table><TableHeader><TableRow>
        <TableHead className="w-10"><SelectionCheckbox
          checked={visibleModels.length > 0 && visibleModels.every(m => selectedIds.has(m.id))}
          indeterminate={visibleModels.some(m => selectedIds.has(m.id)) && !visibleModels.every(m => selectedIds.has(m.id))}
          onChange={on => setSelectedIds(ids => visibleModels.reduce((next, m) => toggleInSet(next, m.id, on), ids))}
          label={t("Select all on this page")}
        /></TableHead>
        <TableHead>{sortHeader("name", "Name")}</TableHead><TableHead>{sortHeader("type", "Type")}</TableHead><TableHead>{sortHeader("cost", "Cost price")}</TableHead><TableHead>{sortHeader("status", "Status")}</TableHead><TableHead>{sortHeader("connectivity", "Connectivity")}</TableHead><TableHead className="w-40" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={7} className="h-28 text-center text-muted-foreground">{t("Loading models…")}</TableCell></TableRow> : filteredModels.length === 0 ? <TableRow><TableCell colSpan={7} className="h-32 text-center text-muted-foreground">{t("No models yet. Add a model, then add it to a route to make it callable.")}</TableCell></TableRow> : visibleModels.map(m => <TableRow key={m.id} data-state={selectedIds.has(m.id) ? "selected" : undefined}>
        <TableCell className="w-10"><SelectionCheckbox checked={selectedIds.has(m.id)} onChange={on => setSelectedIds(ids => toggleInSet(ids, m.id, on))} label={t("Select {name}", { name: qualifiedModelName(m) })} /></TableCell>
        <TableCell>
          <div className="flex items-center gap-2">
            <span className="font-mono text-sm font-semibold"><span className="font-normal text-muted-foreground">{m.provider?.name ?? "?"}/</span>{m.name}</span>
            <button type="button" onClick={() => copyName(qualifiedModelName(m))} className="cursor-pointer text-muted-foreground transition-colors hover:text-foreground" title={t("Copy model name")} aria-label="Copy model name">
              {copiedName === qualifiedModelName(m) ? <Check className="h-3.5 w-3.5 text-emerald-600"/> : <Copy className="h-3.5 w-3.5"/>}
            </button>
          </div>
          {m.display_name && m.display_name !== m.name && <div className="mt-0.5 text-xs text-muted-foreground">{m.display_name}</div>}
          {specSummary(m, t).length > 0 && <div className="mt-0.5 text-xs text-muted-foreground">{specSummary(m, t).join(" · ")}</div>}
        </TableCell>
        <TableCell>
          <div className="text-sm">{t(MODEL_TYPE_OPTIONS.find(o => o.value === (m.model_type || "chat"))?.label ?? m.model_type)}</div>
          <div className="mt-0.5 text-xs text-muted-foreground">{m.provider?.display_name || m.provider?.name || "?"}</div>
        </TableCell>
        <TableCell><CostSummary model={m} /></TableCell>
        <TableCell><Switch checked={m.status === 1} disabled={togglingIds.has(m.id)} onCheckedChange={() => handleToggleStatus(m)} aria-label={m.status === 1 ? t("Enabled") : t("Disabled")} title={m.status === 1 ? t("Enabled") : t("Disabled")} /></TableCell>
        <TableCell><ConnectivityStatus result={m} testing={testingIds.has(m.id)} /></TableCell>
        <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" disabled={testingIds.has(m.id)} onClick={() => runQuickTest(m)} title={t("Test connectivity")} aria-label={t("Test connectivity")}>{testingIds.has(m.id) ? <Loader2 className="h-4 w-4 animate-spin"/> : <FlaskConical className="h-4 w-4"/>}</Button><Button variant="ghost" size="icon" aria-label={t("Duplicate model")} title={t("Duplicate model")} onClick={() => startDuplicate(m)}><Copy className="h-4 w-4 text-muted-foreground"/></Button><Button variant="ghost" size="icon" aria-label="Edit model" onClick={() => startEdit(m)}><Pencil className="h-4 w-4"/></Button><Button variant="ghost" size="icon" aria-label="Delete model" onClick={() => setDeleteTarget(m)}><Trash2 className="h-4 w-4 text-muted-foreground"/></Button></div></TableCell>
      </TableRow>)}</TableBody></Table>
    </div>
    <DataPagination page={currentPage} total={filteredModels.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setOpen}><DialogContent className="sm:max-w-6xl"><DialogHeader><DialogTitle>{editing ? t("Edit model") : t("Add model")}</DialogTitle><DialogDescription>{t("Each ordered rule matches a request, chooses the provider endpoint or template, and applies provider cost in USD.")}</DialogDescription></DialogHeader>
      <div className="grid gap-5 py-2"><div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Name")}</Label><Input value={form.name} onChange={e => setForm(f => ({...f, name:e.target.value}))} placeholder="deepseek-v4-flash"/></div>
      <div className="grid gap-2"><Label>{t("Display name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={form.display_name} onChange={e => setForm(f => ({...f, display_name:e.target.value}))} placeholder="DeepSeek V4 Flash"/></div></div>
      <div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Provider")}</Label>
        <SearchableSelect
          value={form.provider_id}
          onValueChange={v => setForm(f => {
            const provider = providers.find(p => p.id === Number(v))
            const upstream = configuredUpstream(f)
            return suggestKnownPricing({...f, provider_id:String(v), pricingRules: f.pricingRules.map(rule => rule.conditions.length === 0 ? {...rule, upstream_model: upstream} : rule)}, provider)
          })}
          options={eligibleProviders.map(p => ({ value: String(p.id), label: p.name, description: p.display_name && p.display_name !== p.name ? p.display_name : undefined }))}
          searchPlaceholder={t("Search providers…")}
          emptyLabel={t("No providers found")}
        /></div><div className="grid gap-2"><Label>{t("Type")}</Label>
        <Select value={form.model_type} onValueChange={v => setForm(f => {
          const modelType = String(v)
          const provider = providers.find(item => item.id === Number(f.provider_id)) ?? providers[0]
          const upstream = configuredUpstream(f)
          return suggestKnownPricing({...f, provider_id: provider ? String(provider.id) : "", model_type: modelType, pricingRules: [defaultRule(modelType, upstream)]}, provider)
        })} items={MODEL_TYPE_OPTIONS.map(o => ({ value: o.value, label: t(o.label) }))}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>{MODEL_TYPE_OPTIONS.map(o => <SelectItem key={o.value} value={o.value}>{t(o.label)}</SelectItem>)}</SelectContent>
        </Select></div></div>
      {form.model_type === "chat" && <div className="grid gap-3 rounded-md border p-3">
        <div><Label>{t("Model specs")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><p className="mt-0.5 text-xs text-muted-foreground">{t("Listed in /v1/models so callers know the limits. Leave blank when unknown.")}</p></div>
        <div className="grid grid-cols-[1fr_1fr_1.4fr] gap-4">
          <div className="grid gap-2"><span className="text-xs text-muted-foreground">{t("Context length")}</span><div className="relative"><Input type="number" min="0" step="any" value={form.context_length} onChange={e => setForm(f => ({...f, context_length: e.target.value}))} placeholder="1000" className="pr-20 tabular-nums"/><span className="pointer-events-none absolute inset-y-0 right-3 flex items-center text-xs text-muted-foreground">K tokens</span></div></div>
          <div className="grid gap-2"><span className="text-xs text-muted-foreground">{t("Max output")}</span><div className="relative"><Input type="number" min="0" step="any" value={form.max_output_tokens} onChange={e => setForm(f => ({...f, max_output_tokens: e.target.value}))} placeholder="384" className="pr-20 tabular-nums"/><span className="pointer-events-none absolute inset-y-0 right-3 flex items-center text-xs text-muted-foreground">K tokens</span></div></div>
          <div className="grid gap-2"><span className="text-xs text-muted-foreground">{t("Input modalities")}</span>
            <div className="flex h-9 items-center gap-1.5">{INPUT_MODALITIES.map(modality => {
              const on = form.input_modalities.includes(modality)
              return <button key={modality} type="button" aria-pressed={on} onClick={() => setForm(f => ({...f, input_modalities: on ? f.input_modalities.filter(item => item !== modality) : INPUT_MODALITIES.filter(item => item === modality || f.input_modalities.includes(item))}))} className={`rounded-md border px-3 py-1.5 text-xs font-medium transition-colors ${on ? "border-primary bg-primary text-primary-foreground" : "text-muted-foreground hover:text-foreground"}`}>{t(modality === "text" ? "Text" : modality === "image" ? "Image" : modality === "audio" ? "Audio" : "Video")}</button>
            })}</div>
          </div>
        </div>
      </div>}
      <div className="overflow-hidden rounded-xl border border-indigo-200/70 bg-indigo-50/25 dark:border-indigo-900/60 dark:bg-indigo-950/15">
        <div className="flex items-start justify-between gap-4 border-b border-indigo-200/60 px-4 py-3 dark:border-indigo-900/50">
          <div className="flex min-w-0 gap-2.5">
            <div className="mt-0.5 rounded-md bg-indigo-100 p-1.5 text-indigo-700 dark:bg-indigo-900/60 dark:text-indigo-300"><Waypoints className="h-4 w-4"/></div>
            <div><Label>{t("Request variant rules")}</Label><p className="mt-0.5 text-xs leading-5 text-muted-foreground">{t("Rules run from top to bottom. The first match owns the provider endpoint, variant defaults, and provider cost.")}</p></div>
          </div>
          <Button variant="outline" size="sm" onClick={addPricingRule} className="shrink-0 bg-background"><Plus className="mr-1.5 h-3.5 w-3.5"/>{t("Add rule")}</Button>
        </div>
        <div className="space-y-3 p-3">
          {form.pricingRules.length === 0 && <div className="rounded-lg border border-dashed border-indigo-200 bg-background/70 px-4 py-4 text-center dark:border-indigo-900"><p className="text-sm font-medium">{t("No request variant")}</p><p className="mt-1 text-xs text-muted-foreground">{t("Add a default rule to choose a provider model and define its cost.")}</p></div>}
          {form.pricingRules.map((rule, ruleIndex) => <div key={ruleIndex} className="rounded-lg border bg-background shadow-sm">
            <div className="flex items-center gap-2 border-b px-3 py-2.5">
              <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-indigo-100 font-mono text-[11px] font-semibold text-indigo-700 dark:bg-indigo-900/60 dark:text-indigo-300">{ruleIndex + 1}</span>
              <Input value={rule.name} onChange={e => setPricingRuleAt(ruleIndex, { name: e.target.value })} placeholder={t("Rule name, e.g. reference images")} className="h-8 border-0 bg-transparent px-1 text-sm font-medium shadow-none focus-visible:ring-0"/>
              <Button variant="ghost" size="icon" className="h-7 w-7 shrink-0" aria-label={t("Duplicate rule")} title={t("Duplicate rule")} onClick={() => duplicatePricingRule(ruleIndex)}><Copy className="h-3.5 w-3.5"/></Button>
              <div className="flex shrink-0 items-center">
                <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Move request variant up" disabled={ruleIndex === 0} onClick={() => movePricingRule(ruleIndex, ruleIndex - 1)}><ChevronUp className="h-3.5 w-3.5"/></Button>
                <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Move request variant down" disabled={ruleIndex === form.pricingRules.length - 1} onClick={() => movePricingRule(ruleIndex, ruleIndex + 1)}><ChevronDown className="h-3.5 w-3.5"/></Button>
              </div>
              <Button variant="ghost" size="icon" className="h-8 w-8 shrink-0" aria-label="Remove request variant" onClick={() => removePricingRuleAt(ruleIndex)}><Trash2 className="h-3.5 w-3.5 text-muted-foreground"/></Button>
            </div>
            <div className="grid gap-2.5 p-3 lg:grid-cols-[1fr_18px_.92fr_18px_1.3fr] lg:items-start">
              <div className="space-y-2 rounded-md border border-indigo-100 bg-indigo-50/35 p-2.5 dark:border-indigo-950 dark:bg-indigo-950/20">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px] font-semibold uppercase tracking-[0.16em] text-indigo-700 dark:text-indigo-300">{t("When request")}</span>
                  <div className="flex items-center gap-1.5">
                    {rule.conditions.length > 0 && <Select value={rule.condition_logic} onValueChange={value => setPricingRuleAt(ruleIndex, { condition_logic: String(value) as ConditionLogic })} items={[
                      { value: "all", label: t("All conditions (AND)") },
                      { value: "any", label: t("Any condition (OR)") },
                    ]}>
                      <SelectTrigger className="h-7 w-[138px] bg-background text-[11px]"><SelectValue /></SelectTrigger>
                      <SelectContent><SelectItem value="all">{t("All conditions (AND)")}</SelectItem><SelectItem value="any">{t("Any condition (OR)")}</SelectItem></SelectContent>
                    </Select>}
                    <Button variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={() => addPricingCondition(ruleIndex)}><Plus className="mr-1 h-3 w-3"/>{t("Condition")}</Button>
                  </div>
                </div>
                <p className="text-[10px] leading-4 text-muted-foreground">{t("Match public gateway request fields here; provider-specific caller inputs use params.* paths.")}</p>
                {rule.conditions.length === 0 && <div className="rounded-md border border-dashed border-indigo-200 bg-background/80 px-3 py-2"><Badge variant="secondary">{t("Default")}</Badge><span className="ml-2 text-xs text-muted-foreground">{t("Matches any request")}</span></div>}
                {rule.conditions.map((condition, conditionIndex) => <div key={conditionIndex}>
                  {conditionIndex > 0 && <div className="flex h-5 items-center justify-center"><span className="rounded-full border border-indigo-200 bg-indigo-50 px-2 py-0.5 font-mono text-[9px] font-bold tracking-[0.12em] text-indigo-600 dark:border-indigo-800 dark:bg-indigo-950 dark:text-indigo-300">{t(rule.condition_logic === "any" ? "OR" : "AND")}</span></div>}
                  <div className="rounded-md border bg-background p-1.5">
                    <div className="grid grid-cols-[minmax(0,1fr)_116px_28px] items-center gap-1.5">
                      <div><Input list={`condition-paths-${ruleIndex}-${conditionIndex}`} value={condition.key} onChange={e => setPricingConditionAt(ruleIndex, conditionIndex, { key: e.target.value })} placeholder="reference_image_urls" className="h-8 font-mono text-xs"/><datalist id={`condition-paths-${ruleIndex}-${conditionIndex}`}>{(CONDITION_PATHS[form.model_type] ?? []).map(path => <option key={path} value={path}/>)}</datalist></div>
                      <Select value={condition.operator} onValueChange={value => setPricingConditionAt(ruleIndex, conditionIndex, { operator: String(value) as ConditionOperator })} items={CONDITION_OPERATOR_OPTIONS.map(option => ({ value: option.value, label: t(option.label) }))}>
                        <SelectTrigger className="h-8 w-full text-xs"><SelectValue /></SelectTrigger>
                        <SelectContent>{CONDITION_OPERATOR_OPTIONS.map(option => <SelectItem key={option.value} value={option.value}>{t(option.label)}</SelectItem>)}</SelectContent>
                      </Select>
                      <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Remove condition" onClick={() => removePricingCondition(ruleIndex, conditionIndex)}><X className="h-3.5 w-3.5 text-muted-foreground"/></Button>
                    </div>
                    {conditionNeedsValue(condition.operator) && <Input value={condition.value} onChange={e => setPricingConditionAt(ruleIndex, conditionIndex, { value: e.target.value })} placeholder={condition.operator === "in" ? '["768p", "2K"]' : "2K"} className="mt-1.5 h-8 font-mono text-xs"/>}
                  </div>
                </div>)}
              </div>
              <div className="hidden pt-8 text-center font-mono text-sm font-semibold text-indigo-400 lg:block">→</div>
              <div className="space-y-2 rounded-md border border-violet-100 bg-violet-50/35 p-2.5 dark:border-violet-950 dark:bg-violet-950/20">
                <div className="flex items-center justify-between"><span className="text-[11px] font-semibold uppercase tracking-[0.16em] text-violet-700 dark:text-violet-300">{t("Call provider")}</span><Button variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={() => addRuleParam(ruleIndex)}><Plus className="mr-1 h-3 w-3"/>{t("Default param")}</Button></div>
                <div className="grid gap-1"><span className="text-[10px] font-medium text-muted-foreground">{t("Provider model")}</span><Input value={rule.upstream_model} onChange={e => setRuleEndpoint(ruleIndex, e.target.value)} placeholder="minimax/h3/image-to-video" className="h-8 font-mono text-xs"/></div>
                {rule.params.length === 0 && <p className="rounded-md border border-dashed border-violet-200 bg-background/70 px-2.5 py-2 text-[11px] leading-4 text-muted-foreground">{t("No default parameters for this variant.")}</p>}
                {rule.params.map((param, paramIndex) => <div key={paramIndex} className="grid grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)_28px] items-center gap-1.5">
                  <Input value={param.key} onChange={e => setRuleParamAt(ruleIndex, paramIndex, { key: e.target.value })} placeholder="duration" className="h-8 font-mono text-xs"/>
                  <Input value={param.value} onChange={e => setRuleParamAt(ruleIndex, paramIndex, { value: e.target.value })} placeholder="5" className="h-8 font-mono text-xs"/>
                  <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Remove default parameter" onClick={() => removeRuleParam(ruleIndex, paramIndex)}><X className="h-3.5 w-3.5 text-muted-foreground"/></Button>
                </div>)}
              </div>
              <div className="hidden pt-8 text-center font-mono text-sm font-semibold text-violet-400 lg:block">→</div>
              <div className="space-y-2 rounded-md border border-sky-100 bg-sky-50/35 p-2.5 dark:border-sky-950 dark:bg-sky-950/20">
                <div className="flex items-center justify-between"><span className="text-[11px] font-semibold uppercase tracking-[0.16em] text-sky-700 dark:text-sky-300">{t("Charge cost")}</span><Button variant="ghost" size="sm" className="h-6 px-2 text-xs" onClick={() => addCharge(ruleIndex)}><Plus className="mr-1 h-3 w-3"/>{t("Charge")}</Button></div>
                <p className="text-[10px] leading-4 text-muted-foreground">{t("Every matching charge is added to the provider cost. If none match, the request is rejected before calling the provider.")}</p>
                {rule.charges.length === 0 && <div className="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">{t("Add at least one billing unit.")}</div>}
                {rule.charges.map((charge, chargeIndex) => {
                  const option = CHARGE_UNIT_OPTIONS.find(item => item.value === charge.unit) ?? CHARGE_UNIT_OPTIONS[0]
                  return <div key={chargeIndex} className="overflow-hidden rounded-md border bg-background shadow-sm">
                    <div className="grid grid-cols-[1.15fr_1fr_28px] items-center gap-1.5 p-1.5">
                      <Select value={charge.unit} onValueChange={value => setChargeUnit(ruleIndex, chargeIndex, String(value) as ChargeUnit)} items={CHARGE_UNIT_OPTIONS.map(item => ({ value: item.value, label: t(item.label) }))}>
                        <SelectTrigger className="h-8 w-full text-xs"><SelectValue /></SelectTrigger>
                        <SelectContent>{CHARGE_UNIT_OPTIONS.map(item => <SelectItem key={item.value} value={item.value}>{t(item.label)}</SelectItem>)}</SelectContent>
                      </Select>
                      <div className="relative"><Input type="number" min="0" step="0.000001" value={charge.price} onChange={e => setChargeAt(ruleIndex, chargeIndex, { price: e.target.value })} placeholder={charge.unit === "cached_input_tokens" ? t("Same as input") : t("Not set")} className="h-8 pr-16 tabular-nums"/><span className="pointer-events-none absolute inset-y-0 right-2 flex items-center text-[9px] text-muted-foreground">{t(option.suffix)}</span></div>
                      <Button variant="ghost" size="icon" className="h-7 w-7" aria-label="Remove charge" onClick={() => removeCharge(ruleIndex, chargeIndex)}><X className="h-3.5 w-3.5 text-muted-foreground"/></Button>
                    </div>
                    {charge.unit === "parameter_items" && <div className="grid grid-cols-[minmax(0,1.7fr)_minmax(72px,.7fr)] gap-1.5 border-t border-sky-100 bg-sky-50/35 p-1.5 dark:border-sky-950 dark:bg-sky-950/20">
                      <div className="grid gap-1"><span className="text-[9px] font-medium text-muted-foreground">{t("Array parameter path")}</span><Input list={`charge-paths-${ruleIndex}-${chargeIndex}`} value={charge.parameter_path} onChange={e => setChargeAt(ruleIndex, chargeIndex, { parameter_path: e.target.value })} placeholder="reference_image_urls" className="h-8 font-mono text-[11px]"/><datalist id={`charge-paths-${ruleIndex}-${chargeIndex}`}>{(CONDITION_PATHS[form.model_type] ?? []).filter(path => path.startsWith("params.") || path.startsWith("reference_")).map(path => <option key={path} value={path}/>)}</datalist></div>
                      <div className="grid gap-1"><span className="text-[9px] font-medium text-muted-foreground">{t("Free items")}</span><Input type="number" min="0" step="1" value={charge.included_units} onChange={e => setChargeAt(ruleIndex, chargeIndex, { included_units: e.target.value })} className="h-8 tabular-nums"/></div>
                    </div>}
                    <div className="border-t border-sky-100 p-1.5 dark:border-sky-950">
                      <div className="flex items-center justify-between gap-1.5">
                        <span className="text-[9px] font-medium text-muted-foreground">{charge.conditions.length ? t("Applies when") : t("Always applies")}</span>
                        <div className="flex items-center gap-1">
                          {charge.conditions.length > 1 && <Select value={charge.condition_logic} onValueChange={value => setChargeAt(ruleIndex, chargeIndex, { condition_logic: String(value) as ConditionLogic })} items={[{ value: "all", label: t("All (AND)") }, { value: "any", label: t("Any (OR)") }]}>
                            <SelectTrigger className="h-6 w-[88px] text-[9px]"><SelectValue /></SelectTrigger>
                            <SelectContent><SelectItem value="all">{t("All (AND)")}</SelectItem><SelectItem value="any">{t("Any (OR)")}</SelectItem></SelectContent>
                          </Select>}
                          <Button variant="ghost" size="sm" className="h-6 px-1.5 text-[10px]" onClick={() => addChargeCondition(ruleIndex, chargeIndex)}><Plus className="mr-1 h-3 w-3"/>{t("Price condition")}</Button>
                        </div>
                      </div>
                      {charge.conditions.map((condition, conditionIndex) => <div key={conditionIndex} className="mt-1.5">
                        {conditionIndex > 0 && <div className="mb-1 text-center font-mono text-[8px] font-bold text-sky-600">{t(charge.condition_logic === "any" ? "OR" : "AND")}</div>}
                        <div className="grid grid-cols-[minmax(0,1fr)_104px_26px] items-center gap-1">
                          <Input list={`charge-condition-paths-${ruleIndex}-${chargeIndex}-${conditionIndex}`} value={condition.key} onChange={e => setChargeConditionAt(ruleIndex, chargeIndex, conditionIndex, { key: e.target.value })} placeholder="resolution" className="h-7 font-mono text-[10px]"/><datalist id={`charge-condition-paths-${ruleIndex}-${chargeIndex}-${conditionIndex}`}>{(CONDITION_PATHS[form.model_type] ?? []).map(path => <option key={path} value={path}/>)}</datalist>
                          <Select value={condition.operator} onValueChange={value => setChargeConditionAt(ruleIndex, chargeIndex, conditionIndex, { operator: String(value) as ConditionOperator })} items={CONDITION_OPERATOR_OPTIONS.map(item => ({ value: item.value, label: t(item.label) }))}>
                            <SelectTrigger className="h-7 text-[10px]"><SelectValue /></SelectTrigger>
                            <SelectContent>{CONDITION_OPERATOR_OPTIONS.map(item => <SelectItem key={item.value} value={item.value}>{t(item.label)}</SelectItem>)}</SelectContent>
                          </Select>
                          <Button variant="ghost" size="icon" className="h-6 w-6" aria-label="Remove price condition" onClick={() => removeChargeCondition(ruleIndex, chargeIndex, conditionIndex)}><X className="h-3 w-3 text-muted-foreground"/></Button>
                        </div>
                        {conditionNeedsValue(condition.operator) && <Input value={condition.value} onChange={e => setChargeConditionAt(ruleIndex, chargeIndex, conditionIndex, { value: e.target.value })} placeholder={condition.operator === "in" ? '["768p", "2K"]' : "2K"} className="mt-1 h-7 font-mono text-[10px]"/>}
                      </div>)}
                    </div>
                  </div>
                })}
              </div>
            </div>
          </div>)}
          {form.pricingRules.length > 0 && <div className="flex items-start gap-2 rounded-md bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-800 dark:bg-amber-950/30 dark:text-amber-300"><AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0"/><span>{form.pricingRules.some(rule => rule.conditions.length === 0) ? t("The final default variant handles requests that do not match an earlier rule.") : t("There is no default variant. Unmatched requests are rejected before reaching the provider.")}</span></div>}
          {form.pricingRules.some(rule => rule.charges.some(charge => charge.unit === "input_tokens")) && <p className="px-1 text-xs leading-5 text-muted-foreground">{t("If cached input tokens are omitted, they use the input-token rate. Add a cached-input charge of $0 only when cache hits are free.")}</p>}
        </div>
      </div>
      <div className="grid gap-2">
        <div className="flex items-center justify-between"><Label>{t("Default params")} <span className="font-normal text-muted-foreground">({t("used when the caller omits a field")})</span></Label><Button variant="outline" size="sm" onClick={addParam}><Plus className="mr-1.5 h-3.5 w-3.5"/>{t("Add param")}</Button></div>
        {form.params.length === 0 && <p className="rounded-md border border-dashed px-3 py-3 text-center text-xs text-muted-foreground">{t("No default params. Only caller parameters are sent.")}</p>}
        {form.params.map((p, i) => <div key={i} className="grid grid-cols-[1fr_1.5fr_32px] items-end gap-2">
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Param key")}</span>}<Input value={p.key} onChange={e => setParamAt(i, { key: e.target.value })} placeholder="temperature" className="font-mono text-xs"/></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Param value")}</span>}<Input value={p.value} onChange={e => setParamAt(i, { value: e.target.value })} placeholder="0.2" className="font-mono text-xs"/></div>
          <Button variant="ghost" size="icon" aria-label="Remove param" onClick={() => removeParamAt(i)}><X className="h-4 w-4 text-muted-foreground"/></Button>
        </div>)}
        <p className="text-xs text-muted-foreground">{t("Defaults fill only fields the caller omitted. Explicit caller values win before rule matching and forwarding.")}</p>
      </div>
      <div className="flex items-center justify-between rounded-md border p-3"><div><Label>{t("Enabled")}</Label><p className="text-xs text-muted-foreground">{t("Enabled models can serve routes; callers reach them only through routes.")}</p></div><Switch checked={form.enabled} onCheckedChange={v => setForm(f => ({...f, enabled:v}))}/></div>
      {testResult && testResult.results.map((r, i) => <div key={i} className="rounded-md border p-3 text-sm">
        <div className="flex items-center justify-between gap-3">
          <span className="min-w-0 break-all font-mono text-xs">{r.model}</span>
          {r.success
            ? r.warning
              ? <span className="flex shrink-0 items-center gap-1 text-amber-600"><AlertTriangle className="h-4 w-4"/>{t("Test passed")}</span>
              : <span className="flex shrink-0 items-center gap-1 text-green-600"><CheckCircle2 className="h-4 w-4"/>{t("Test passed")}</span>
            : <span className="flex shrink-0 items-center gap-1 text-red-500"><XCircle className="h-4 w-4"/>{t("Test failed")}</span>}
        </div>
        {!r.success && r.error && <div className="mt-2 whitespace-pre-wrap break-all rounded bg-red-50 px-2.5 py-2 font-mono text-xs leading-relaxed text-red-700">{r.error}</div>}
        {r.success && r.warning && <div className="mt-2 whitespace-pre-wrap break-all rounded bg-amber-50 px-2.5 py-2 font-mono text-xs leading-relaxed text-amber-700">{r.warning}</div>}
      </div>)}</div>
      <DialogFooter><Button variant="outline" onClick={handleTest} disabled={testing || saving || !form.provider_id || !configuredUpstream(form)}>{testing ? <Loader2 className="mr-1.5 h-4 w-4 animate-spin"/> : <FlaskConical className="mr-1.5 h-4 w-4"/>}{t("Test")}</Button><Button onClick={save} disabled={saving}>{saving ? t("Saving…") : t("Save")}</Button></DialogFooter></DialogContent></Dialog>
    <Dialog open={!!deleteTarget} onOpenChange={v => !v && setDeleteTarget(null)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Delete model")}</DialogTitle>
          <DialogDescription>
            {t('Are you sure you want to delete "{name}" from {provider}? This action cannot be undone.', { name: deleteTarget?.display_name || deleteTarget?.name || "", provider: deleteTarget?.provider.name ?? "" })}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => setDeleteTarget(null)} disabled={deleting}>{t("Cancel")}</Button>
          <Button variant="destructive" onClick={confirmRemove} disabled={deleting}>{deleting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}{t("Delete")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
}
