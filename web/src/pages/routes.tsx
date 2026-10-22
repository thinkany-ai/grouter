import { useCallback, useEffect, useState } from "react"
import { Plus, Pencil, Trash2, X, Loader2, Copy, Check, TriangleAlert, FlaskConical, ArrowUpDown, ArrowUp, ArrowDown } from "lucide-react"
import { createRoute, deleteRoute, getModelHealth, listProviderModels, listRoutes, qualifiedModelName, setRouteStatus, testSavedProviderModel, updateRoute, type ModelHealth, type ModelRoute, type ProviderModel, type RouteRequest } from "@/lib/api"
import { MODEL_TYPE_OPTIONS, isMediaType, readMediaPrices } from "@/lib/pricing"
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
import { HoverTip } from "@/components/hover-tip"
import { PriceSummary } from "@/components/price-summary"
import { ConnectivityStatus, SelectionCheckbox } from "@/components/connectivity"
import { formatLatency, toggleInSet } from "@/lib/connectivity"
import { priceRanges, priceSortValue } from "@/lib/price-ranges"
import { PAGE_SIZE } from "@/lib/pagination"
import { SellingRuleEditor } from "@/components/selling-rule-editor"
import { SELLING_CHARGE_UNIT_OPTIONS, defaultSellingRule, newSellingCharge, sellingRulesFromJSON, sellingRulesToJSON, validateSellingRules, withCacheReadRow, type ChargeUnit, type SellingRuleRow } from "@/lib/selling-rules"

type MemberForm = { provider_model_id: string; priority: string; weight: string }
type BillingMode = "rules" | "markup"
type Form = { public_model: string; display_name: string; model_type: string; billing_mode: BillingMode; pricingRules: SellingRuleRow[]; markup: string; blockLoss: boolean; enabled: boolean; members: MemberForm[] }
const emptyForm: Form = { public_model: "", display_name: "", model_type: "chat", billing_mode: "markup", pricingRules: [defaultSellingRule("chat")], markup: "1", blockLoss: false, enabled: true, members: [] }

// Per-unit USD rates across every rule, folded with pick (max for costs, min
// for selling prices) so a single comparison covers all request variants.
type UnitRates = Partial<Record<ChargeUnit, number>>
const foldUnitRates = (rules: SellingRuleRow[], pick: (a: number, b: number) => number): UnitRates => {
  const rates: UnitRates = {}
  for (const rule of rules) for (const charge of rule.charges) {
    const value = Number(charge.price)
    if (!charge.price.trim() || !Number.isFinite(value)) continue
    const current = rates[charge.unit]
    rates[charge.unit] = current === undefined ? value : pick(current, value)
  }
  return rates
}

const atomicCostRates = (m: ProviderModel, modelType: string): UnitRates => {
  const rules = sellingRulesFromJSON(m.pricing_rules)
  if (rules.length) return foldUnitRates(rules, Math.max)
  const usd = (micro: number) => micro / 1_000_000
  const rates: UnitRates = { input_tokens: usd(m.input_price_micro_usd_per_m), output_tokens: usd(m.output_price_micro_usd_per_m) }
  if (modelType === "image") rates.output = usd(m.image_price_micro_usd)
  if (isMediaType(modelType)) {
    const [perFile, perSecond] = readMediaPrices(m, modelType)
    rates.output = usd(perFile)
    rates.second = usd(perSecond)
  }
  return rates
}

// costLabel summarizes a model's provider cost for the member picker: token
// models as "input / output /1M" plus cache reads, other units with their
// suffix. A unit priced differently across variants shows its min–max range.
const costLabel = (m: ProviderModel, modelType: string, t: (key: string) => string) => {
  const rules = sellingRulesFromJSON(m.pricing_rules)
  let lo: UnitRates, hi: UnitRates
  if (rules.length) {
    lo = foldUnitRates(rules, Math.min)
    hi = foldUnitRates(rules, Math.max)
  } else {
    // Legacy flat columns store 0 for "not set"
    lo = Object.fromEntries(Object.entries({ ...atomicCostRates(m, modelType), cached_input_tokens: m.cached_input_price_micro_usd_per_m / 1_000_000 }).filter(([, v]) => v)) as UnitRates
    hi = lo
  }
  const fmt = (unit: ChargeUnit) => lo[unit] === undefined ? undefined : lo[unit] === hi[unit] ? `$${lo[unit]}` : `$${lo[unit]}–$${hi[unit]}`
  const parts: string[] = []
  if (lo.input_tokens !== undefined || lo.output_tokens !== undefined) parts.push(`${fmt("input_tokens") ?? "–"} / ${fmt("output_tokens") ?? "–"} /1M`)
  if (lo.cached_input_tokens !== undefined) parts.push(`${t("cached")} ${fmt("cached_input_tokens")}`)
  for (const option of SELLING_CHARGE_UNIT_OPTIONS) {
    if (["input_tokens", "output_tokens", "cached_input_tokens"].includes(option.value) || lo[option.value] === undefined) continue
    parts.push(`${fmt(option.value)} ${t(option.suffix)}`)
  }
  return parts.join(" · ") || t("Not set")
}

// A member may sell below cost when any unit it is charged on costs more than
// the cheapest selling rate for that unit. The router then keeps it as a
// last-resort fallback (or skips it when loss routing is blocked). The exact
// decision is made per request on the server; this is an editing hint.
// memberLossUnits lists the units on which a member may sell below cost, with
// the compared prices. Like the server, an unset cache-read price on either
// side falls back to that side's input price. A markup below 1x loses on
// every request and is reported as the unit "markup".
type LossUnit = { unit: ChargeUnit | "markup"; cost: number; sell: number }
const memberLossUnits = (m: ProviderModel | undefined, form: Form): LossUnit[] => {
  if (!m) return []
  if (form.billing_mode === "markup") return Number(form.markup) < 1 ? [{ unit: "markup", cost: 1, sell: Number(form.markup) }] : []
  const selling = foldUnitRates(form.pricingRules, Math.min)
  const cost = atomicCostRates(m, form.model_type)
  if (cost.cached_input_tokens === undefined && cost.input_tokens !== undefined) cost.cached_input_tokens = cost.input_tokens
  if (selling.cached_input_tokens === undefined && selling.input_tokens !== undefined) selling.cached_input_tokens = selling.input_tokens
  return (Object.entries(cost) as [ChargeUnit, number | undefined][]).flatMap(([unit, value]) => {
    const sell = selling[unit]
    return value !== undefined && value > 0 && sell !== undefined && value > sell ? [{ unit, cost: value, sell }] : []
  })
}

const routeUsesCostMarkup = (route: ModelRoute) => {
  if (route.model_type === "image") {
    return route.image_price_micro_usd === 0 && route.input_price_micro_usd_per_m === 0 && route.output_price_micro_usd_per_m === 0
  }
  if (isMediaType(route.model_type)) {
    const [perFile, perSecond] = readMediaPrices(route, route.model_type)
    return perFile === 0 && perSecond === 0 && route.input_price_micro_usd_per_m === 0 && route.output_price_micro_usd_per_m === 0
  }
  return route.input_price_micro_usd_per_m === 0 && route.cached_input_price_micro_usd_per_m === 0 && route.output_price_micro_usd_per_m === 0
}

const routeBillingMode = (route: ModelRoute): BillingMode => route.pricing_rules?.trim() || !routeUsesCostMarkup(route) ? "rules" : "markup"

// Old routes stored one flat selling-price group in dedicated columns. The
// editor presents it as the equivalent unconditional rule and the next save
// persists the unified rule shape. Omitted cached-token pricing intentionally
// keeps the legacy behavior of charging cached tokens at the full input rate.
const legacyFixedSellingRule = (route: ModelRoute): SellingRuleRow => {
  const price = (microUSD: number) => String(microUSD / 1_000_000)
  const charges = [] as SellingRuleRow["charges"]
  const add = (unit: Parameters<typeof newSellingCharge>[0], microUSD: number, includeZero = false) => {
    if (microUSD !== 0 || includeZero) charges.push(newSellingCharge(unit, price(microUSD)))
  }
  if (route.model_type === "chat" || !route.model_type) {
    add("input_tokens", route.input_price_micro_usd_per_m, true)
    add("output_tokens", route.output_price_micro_usd_per_m, true)
    if (route.cached_input_price_micro_usd_per_m > 0) add("cached_input_tokens", route.cached_input_price_micro_usd_per_m)
  } else if (route.model_type === "image") {
    add("output", route.image_price_micro_usd, true)
    add("input_tokens", route.input_price_micro_usd_per_m)
    add("output_tokens", route.output_price_micro_usd_per_m)
  } else if (isMediaType(route.model_type)) {
    const [perOutput, perSecond] = readMediaPrices(route, route.model_type)
    add("output", perOutput, true)
    add("second", perSecond, true)
    add("input_tokens", route.input_price_micro_usd_per_m)
    add("output_tokens", route.output_price_micro_usd_per_m)
  } else {
    add("request", 0, true)
  }
  return { name: "", condition_logic: "all", conditions: [], charges }
}

type SortKey = "name" | "price" | "status" | "connectivity"
type SortDirection = "asc" | "desc"

// routeRules is the selling-rule view of a route: its saved rules, or its
// legacy flat prices as one equivalent rule. Markup routes have none.
const routeRules = (r: ModelRoute): SellingRuleRow[] => {
  if (routeBillingMode(r) === "markup") return []
  const saved = sellingRulesFromJSON(r.pricing_rules)
  return saved.length ? saved : [legacyFixedSellingRule(r)]
}

// Enabled members are the ones routing can actually use
const activeMembers = (r: ModelRoute) => (r.members || []).filter(m => m.status === 1)

// RouteHealth summarizes a route from its members' last connectivity tests
type RouteHealth = { total: number; tested: number; ok: number; fastest: number | null }
const routeHealth = (r: ModelRoute, modelsById: Map<number, ProviderModel>): RouteHealth => {
  const members = activeMembers(r).map(m => modelsById.get(m.provider_model_id) ?? m.provider_model)
  const tested = members.filter(m => m.last_test_at)
  const ok = tested.filter(m => m.last_test_ok)
  return { total: members.length, tested: tested.length, ok: ok.length, fastest: ok.length ? Math.min(...ok.map(m => m.last_test_latency_ms)) : null }
}

// RouteConnectivity shows how many enabled members passed their last test
// and the fastest passing latency; each member's result shows on hover.
function RouteConnectivity({ route, modelsById, testingIds }: { route: ModelRoute; modelsById: Map<number, ProviderModel>; testingIds: Set<number> }) {
  const { t } = useI18n()
  const members = activeMembers(route)
  if (members.some(m => testingIds.has(m.provider_model_id))) {
    return <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground"><Loader2 className="h-3.5 w-3.5 animate-spin" />{t("Testing…")}</span>
  }
  if (members.length === 0) return <span className="text-xs text-muted-foreground">{t("No enabled models")}</span>
  const health = routeHealth(route, modelsById)
  if (health.tested === 0) return <span className="text-xs text-muted-foreground">{t("Not tested")}</span>
  const tone = health.ok === health.total ? "emerald" : health.ok === 0 ? "red" : "amber"
  const color = { emerald: "text-emerald-700 dark:text-emerald-400", red: "text-destructive", amber: "text-amber-700 dark:text-amber-300" }[tone]
  const dot = { emerald: "bg-emerald-500", red: "bg-destructive", amber: "bg-amber-500" }[tone]
  return <HoverTip width={360} estimatedHeight={40 + members.length * 26}
    trigger={<span className={`inline-flex cursor-help items-center gap-1.5 text-xs font-medium ${color}`}>
      <span className={`h-2 w-2 rounded-full ${dot}`} />
      {health.ok}/{health.total}{health.fastest !== null && <span className="font-normal opacity-80">· {formatLatency(health.fastest)}</span>}
    </span>}>
    <div className="grid gap-1.5">
      {members.map(m => {
        const model = modelsById.get(m.provider_model_id) ?? m.provider_model
        return <div key={m.id} className="flex items-center justify-between gap-3">
          <span className="min-w-0 truncate font-mono text-xs">{qualifiedModelName(model)} <span className="text-muted-foreground">P{m.priority} W{m.weight}</span></span>
          <ConnectivityStatus result={model} testing={false} />
        </div>
      })}
    </div>
  </HoverTip>
}

// MemberStats shows what an operator needs to order route members by hand:
// the member's cost, its recent median latency, and whether its circuit
// breaker is open after repeated failures.
function MemberStats({ model: m, modelType, health }: { model: ProviderModel | undefined; modelType: string; health: ModelHealth | undefined }) {
  const { t } = useI18n()
  if (!m) return null
  const openUntil = health?.breaker?.open_until ? new Date(health.breaker.open_until) : null
  const parts = [costLabel(m, modelType, t)]
  if (health && health.requests > 0) {
    parts.push(t("p50 {value}", { value: formatLatency(Math.round(health.duration_p50_ms)) }))
    if (health.first_token_p50_ms > 0) parts.push(t("first token {value}", { value: formatLatency(Math.round(health.first_token_p50_ms)) }))
    parts.push(t("{count} calls in the last hour", { count: health.requests }))
  } else {
    parts.push(t("no calls in the last hour"))
  }
  return <p className="col-span-4 -mt-1 flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
    <span className="tabular-nums">{parts.join(" · ")}</span>
    {openUntil && openUntil > new Date() && <HoverTip width={340} trigger={<span className="inline-flex cursor-help items-center gap-1 font-medium text-destructive"><span className="h-1.5 w-1.5 rounded-full bg-destructive"/>{t("Circuit open until {time}", { time: openUntil.toLocaleTimeString() })}</span>}>
      <div className="text-[11px] text-muted-foreground">{t("{count} consecutive failures; tried only after every other model fails", { count: health?.breaker?.consecutive_failures ?? 0 })}</div>
      {health?.breaker?.last_error && <div className="mt-1.5 break-words text-[13px]">{health.breaker.last_error}</div>}
    </HoverTip>}
  </p>
}

export default function RoutesPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [routes, setRoutes] = useState<ModelRoute[]>([])
  const [atomicModels, setAtomicModels] = useState<ProviderModel[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<ModelRoute | null>(null)
  const [form, setForm] = useState<Form>(emptyForm)
  const [saving, setSaving] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<ModelRoute | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [copiedName, setCopiedName] = useState<string | null>(null)
  const [typeFilter, setTypeFilter] = useState("all")
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set())
  const [testingIds, setTestingIds] = useState<Set<number>>(new Set()) // member model ids under test
  const [togglingIds, setTogglingIds] = useState<Set<number>>(new Set())
  const [batchTesting, setBatchTesting] = useState(false)
  const [sortKey, setSortKey] = useState<SortKey | null>(null)
  const [sortDirection, setSortDirection] = useState<SortDirection>("asc")
  const [modelHealth, setModelHealth] = useState<Record<string, ModelHealth>>({})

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
    try { const [r, m] = await Promise.all([listRoutes(), listProviderModels()]); setRoutes(r); setAtomicModels(m) }
    catch (err) { toast({ title: t("Failed to load routes"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setLoading(false) }
  }, [toast, t])
  useEffect(() => { load() }, [load])
  // Latency and breaker state change with traffic, so refresh them whenever
  // the editor opens; a failure only hides the figures.
  useEffect(() => {
    if (!open) return
    getModelHealth().then(res => setModelHealth(res.data)).catch(() => setModelHealth({}))
  }, [open])

  // Model names are only unique per provider, so members show "provider/name"
  const atomicLabel = (m: ProviderModel) => qualifiedModelName(m)
  const candidates = (type: string) => atomicModels.filter(m => (m.model_type || "chat") === type && m.status === 1)

  const startCreate = () => { setEditing(null); setForm({ ...emptyForm, pricingRules: [defaultSellingRule("chat")], members: [] }); setOpen(true) }
  const startEdit = (r: ModelRoute) => {
    const billingMode = routeBillingMode(r)
    const savedRules = sellingRulesFromJSON(r.pricing_rules)
    setEditing(r)
    setForm({
      public_model: r.public_model,
      display_name: r.display_name,
      model_type: r.model_type || "chat",
      billing_mode: billingMode,
      pricingRules: withCacheReadRow(savedRules.length ? savedRules : billingMode === "rules" ? [legacyFixedSellingRule(r)] : [defaultSellingRule(r.model_type || "chat")], () => newSellingCharge("cached_input_tokens")),
      markup: String((r.markup_bps || 10000) / 10000),
      blockLoss: r.block_loss_routing,
      enabled: r.status === 1,
      members: (r.members || []).map(m => ({ provider_model_id: String(m.provider_model_id), priority: String(m.priority), weight: String(m.weight) })),
    })
    setOpen(true)
  }

  const setMemberAt = (i: number, patch: Partial<MemberForm>) => setForm(f => ({ ...f, members: f.members.map((m, idx) => idx === i ? { ...m, ...patch } : m) }))
  const addMember = () => {
    const available = candidates(form.model_type).find(c => !form.members.some(m => m.provider_model_id === String(c.id)))
    setForm(f => ({ ...f, members: [...f.members, { provider_model_id: available ? String(available.id) : "", priority: "0", weight: "1" }] }))
  }
  const removeMemberAt = (i: number) => setForm(f => ({ ...f, members: f.members.filter((_, idx) => idx !== i) }))

  const payload = (): RouteRequest => {
    return {
      public_model: form.public_model.trim(),
      display_name: form.display_name.trim(),
      model_type: form.model_type,
      input_price_micro_usd_per_m: 0,
      output_price_micro_usd_per_m: 0,
      cached_input_price_micro_usd_per_m: 0,
      image_price_micro_usd: 0,
      video_price_micro_usd: 0,
      video_price_micro_usd_per_second: 0,
      audio_price_micro_usd: 0,
      audio_price_micro_usd_per_second: 0,
      music_price_micro_usd: 0,
      music_price_micro_usd_per_second: 0,
      pricing_rules: form.billing_mode === "rules" ? sellingRulesToJSON(form.pricingRules) : "",
      markup_bps: Math.max(1, Math.round((Number(form.markup) || 1) * 10000)),
      block_loss_routing: form.blockLoss,
      status: form.enabled ? 1 : 0,
      members: form.members.filter(m => m.provider_model_id).map(m => ({ provider_model_id: Number(m.provider_model_id), priority: Number(m.priority) || 0, weight: Math.max(1, Number(m.weight) || 1) })),
    }
  }

  const save = async () => {
    if (!form.public_model.trim()) { toast({ title: t("Public model name is required"), variant: "destructive" }); return }
    if (payload().members.length === 0) { toast({ title: t("Add at least one model to the route"), variant: "destructive" }); return }
    if (new Set(payload().members.map(m => m.provider_model_id)).size !== payload().members.length) { toast({ title: t("Each model can only be added to a route once"), variant: "destructive" }); return }
    if (form.billing_mode === "rules") {
      const validationError = validateSellingRules(form.pricingRules)
      if (validationError) { toast({ title: t(validationError), variant: "destructive" }); return }
    }
    setSaving(true)
    try { if (editing) await updateRoute(editing.id, payload()); else await createRoute(payload()); setOpen(false); await load(); toast({ title: editing ? t("Route updated") : t("Route added") }) }
    catch (err) { toast({ title: t("Failed to save route"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSaving(false) }
  }
  const confirmRemove = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try { await deleteRoute(deleteTarget.id); setDeleteTarget(null); await load() }
    catch (err) { toast({ title: t("Failed to delete route"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setDeleting(false) }
  }

  // Flip the switch immediately and roll back if the update fails
  const handleToggleStatus = async (r: ModelRoute) => {
    const status = r.status === 1 ? 0 : 1
    const setStatus = (value: number) => setRoutes(list => list.map(item => item.id === r.id ? { ...item, status: value } : item))
    setStatus(status)
    setTogglingIds(ids => toggleInSet(ids, r.id, true))
    try {
      await setRouteStatus(r.id, status)
      toast({ title: status === 1 ? t("Route enabled") : t("Route disabled") })
    } catch (err) {
      setStatus(r.status)
      toast({ title: t("Failed to update status"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setTogglingIds(ids => toggleInSet(ids, r.id, false))
    }
  }

  // testRoutes tests every enabled member of the given routes in parallel,
  // each model once even when several routes share it. Results are stored
  // on the models, so the models page shows them too.
  const testRoutes = async (targets: ModelRoute[]) => {
    const modelIds = [...new Set(targets.flatMap(r => activeMembers(r).map(m => m.provider_model_id)))]
    setTestingIds(ids => modelIds.reduce((next, id) => toggleInSet(next, id, true), ids))
    await Promise.all(modelIds.map(async id => {
      try {
        const { data } = await testSavedProviderModel(id)
        setAtomicModels(list => list.map(m => m.id === id ? { ...m, ...data } : m))
      } catch {
        // The failure is recorded on the model; a request error leaves it untested
      } finally {
        setTestingIds(ids => toggleInSet(ids, id, false))
      }
    }))
  }

  const runRouteTest = async (r: ModelRoute) => {
    if (activeMembers(r).length === 0) { toast({ title: t("{name} has no enabled models", { name: r.public_model }), variant: "destructive" }); return }
    await testRoutes([r])
  }

  // Tests the selected routes, or selects and tests the current page when
  // nothing is selected.
  const handleBatchTest = async () => {
    let targets = routes.filter(r => selectedIds.has(r.id))
    if (targets.length === 0) {
      targets = visibleRoutes
      setSelectedIds(new Set(targets.map(r => r.id)))
    }
    if (targets.length === 0) return
    setBatchTesting(true)
    try {
      await testRoutes(targets)
      toast({ title: t("Batch test finished"), description: t("Tested {count} routes; hover a result for each model", { count: targets.length }) })
    } finally {
      setBatchTesting(false)
    }
  }

  const modelsById = new Map(atomicModels.map(m => [m.id, m]))
  // sortValue orders routes ascending: by name, cheapest first (markup routes
  // last), enabled first, and healthiest first (share of passing members,
  // then fastest); never-tested routes always sort last.
  const sortValue = (r: ModelRoute, key: SortKey): string | number | null => {
    if (key === "name") return r.public_model.toLowerCase()
    if (key === "price") return priceSortValue(priceRanges(routeRules(r)), MODEL_TYPE_OPTIONS.findIndex(o => o.value === (r.model_type || "chat")))
    if (key === "status") return r.status === 1 ? 0 : 1
    const health = routeHealth(r, modelsById)
    if (health.tested === 0) return null
    return (1 - health.ok / health.total) * 1e9 + (health.fastest ?? 1e8)
  }
  const toggleSort = (key: SortKey) => {
    setPage(1)
    if (sortKey === key) setSortDirection(current => current === "asc" ? "desc" : "asc")
    else { setSortKey(key); setSortDirection("asc") }
  }
  const sortHeader = (key: SortKey, label: string) => <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort(key)}>
    {t(label)} {sortKey !== key ? <ArrowUpDown className="h-3.5 w-3.5 opacity-45"/> : sortDirection === "desc" ? <ArrowDown className="h-3.5 w-3.5"/> : <ArrowUp className="h-3.5 w-3.5"/>}
  </button>

  const types = MODEL_TYPE_OPTIONS.filter(option => routes.some(r => (r.model_type || "chat") === option.value))
  const filteredRoutes = typeFilter === "all" ? routes : routes.filter(r => (r.model_type || "chat") === typeFilter)
  const sortedRoutes = sortKey ? [...filteredRoutes].sort((a, b) => {
    const aValue = sortValue(a, sortKey)
    const bValue = sortValue(b, sortKey)
    if (aValue === null && bValue === null) return 0
    if (aValue === null) return 1
    if (bValue === null) return -1
    const result = typeof aValue === "string" ? aValue.localeCompare(bValue as string) : aValue - (bValue as number)
    return sortDirection === "asc" ? result : -result
  }) : filteredRoutes
  const totalPages = Math.max(1, Math.ceil(filteredRoutes.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleRoutes = sortedRoutes.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <ModelManagementHeader page="routes" loading={loading} createDisabled={!atomicModels.length} onRefresh={load} onCreate={startCreate} actions={
      <Button variant="outline" onClick={handleBatchTest} disabled={batchTesting || loading || filteredRoutes.length === 0}>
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
          checked={visibleRoutes.length > 0 && visibleRoutes.every(r => selectedIds.has(r.id))}
          indeterminate={visibleRoutes.some(r => selectedIds.has(r.id)) && !visibleRoutes.every(r => selectedIds.has(r.id))}
          onChange={on => setSelectedIds(ids => visibleRoutes.reduce((next, r) => toggleInSet(next, r.id, on), ids))}
          label={t("Select all on this page")}
        /></TableHead>
        <TableHead>{sortHeader("name", "Name")}</TableHead><TableHead>{sortHeader("price", "Price")}</TableHead><TableHead>{sortHeader("status", "Status")}</TableHead><TableHead>{sortHeader("connectivity", "Connectivity")}</TableHead><TableHead className="w-32" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading routes…")}</TableCell></TableRow> : routes.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{t("No routes yet. Add one to expose a public model.")}</TableCell></TableRow> : visibleRoutes.map(r => <TableRow key={r.id} data-state={selectedIds.has(r.id) ? "selected" : undefined}>
        <TableCell className="w-10"><SelectionCheckbox checked={selectedIds.has(r.id)} onChange={on => setSelectedIds(ids => toggleInSet(ids, r.id, on))} label={t("Select {name}", { name: r.public_model })} /></TableCell>
        <TableCell>
          <div className="flex items-center gap-2">
            <span className="font-mono text-sm font-semibold">{r.public_model}</span>
            <button type="button" onClick={() => copyName(r.public_model)} className="cursor-pointer text-muted-foreground transition-colors hover:text-foreground" title={t("Copy model name")} aria-label="Copy model name">
              {copiedName === r.public_model ? <Check className="h-3.5 w-3.5 text-emerald-600"/> : <Copy className="h-3.5 w-3.5"/>}
            </button>
            {r.model_type && r.model_type !== "chat" && <Badge variant="secondary">{r.model_type}</Badge>}
          </div>
          <div className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
            {r.display_name && r.display_name !== r.public_model && <span>{r.display_name}</span>}
            {r.display_name && r.display_name !== r.public_model && <span>·</span>}
            <HoverTip width={320} estimatedHeight={40 + (r.members?.length ?? 0) * 24}
              trigger={<span className="cursor-help underline decoration-dotted underline-offset-2 hover:text-foreground">{t("{count} models", { count: r.members?.length ?? 0 })}</span>}>
              <div className="grid gap-1 text-[13px]">
                {(r.members || []).map(m => <div key={m.id} className="flex items-center justify-between gap-3">
                  <span className={`min-w-0 truncate font-mono text-xs ${m.status === 1 ? "" : "text-muted-foreground line-through"}`}>{qualifiedModelName(m.provider_model)}</span>
                  <span className="shrink-0 font-mono text-[11px] text-muted-foreground">P{m.priority} W{m.weight}</span>
                </div>)}
                {!r.members?.length && <span className="text-xs text-muted-foreground">{t("No models yet. Add atomic models to serve this route.")}</span>}
              </div>
            </HoverTip>
          </div>
        </TableCell>
        <TableCell>{routeBillingMode(r) === "markup"
          ? <span className="tabular-nums">{t("Cost price")} × {Number(((r.markup_bps || 10000) / 10000).toFixed(4))}</span>
          : <PriceSummary rules={routeRules(r)} modelType={r.model_type || "chat"} />}</TableCell>
        <TableCell><Switch checked={r.status === 1} disabled={togglingIds.has(r.id)} onCheckedChange={() => handleToggleStatus(r)} aria-label={r.status === 1 ? t("Enabled") : t("Disabled")} title={r.status === 1 ? t("Enabled") : t("Disabled")} /></TableCell>
        <TableCell><RouteConnectivity route={r} modelsById={modelsById} testingIds={testingIds} /></TableCell>
        <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" disabled={activeMembers(r).some(m => testingIds.has(m.provider_model_id))} onClick={() => runRouteTest(r)} title={t("Test connectivity")} aria-label={t("Test connectivity")}>{activeMembers(r).some(m => testingIds.has(m.provider_model_id)) ? <Loader2 className="h-4 w-4 animate-spin"/> : <FlaskConical className="h-4 w-4"/>}</Button><Button variant="ghost" size="icon" aria-label="Edit route" onClick={() => startEdit(r)}><Pencil className="h-4 w-4"/></Button><Button variant="ghost" size="icon" aria-label="Delete route" onClick={() => setDeleteTarget(r)}><Trash2 className="h-4 w-4 text-muted-foreground"/></Button></div></TableCell>
      </TableRow>)}</TableBody></Table>
    </div>
    <DataPagination page={currentPage} total={filteredRoutes.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setOpen}><DialogContent className="sm:max-w-6xl"><DialogHeader><DialogTitle>{editing ? t("Edit route") : t("Add route")}</DialogTitle><DialogDescription>{t("Configure routing members and the price charged to callers. Provider costs remain on each atomic model.")}</DialogDescription></DialogHeader>
      <div className="grid gap-5 py-2">
      <div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Name")}</Label><Input value={form.public_model} onChange={e => setForm(f => ({...f, public_model:e.target.value}))} placeholder="deepseek-v4"/></div><div className="grid gap-2"><Label>{t("Display name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={form.display_name} onChange={e => setForm(f => ({...f, display_name:e.target.value}))} placeholder="DeepSeek V4"/></div></div>
      <div className="grid gap-2"><Label>{t("Type")}</Label>
        <Select value={form.model_type} onValueChange={v => setForm(f => {
          const modelType = String(v)
          return {...f, model_type: modelType, members: modelType === f.model_type ? f.members : [], pricingRules: f.billing_mode === "rules" ? [defaultSellingRule(modelType)] : f.pricingRules}
        })} items={MODEL_TYPE_OPTIONS.map(o => ({ value: o.value, label: t(o.label) }))}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>{MODEL_TYPE_OPTIONS.map(o => <SelectItem key={o.value} value={o.value}>{t(o.label)}</SelectItem>)}</SelectContent>
        </Select></div>
      <div className="grid gap-2"><Label>{t("Caller pricing mode")}</Label>
        <Select value={form.billing_mode} onValueChange={v => setForm(f => {
          const billingMode = String(v) as BillingMode
          return { ...f, billing_mode: billingMode, pricingRules: billingMode === "rules" && f.pricingRules.length === 0 ? [defaultSellingRule(f.model_type)] : f.pricingRules }
        })} items={[
          { value: "rules", label: t("Selling price rules") },
          { value: "markup", label: t("Provider cost markup") },
        ]}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem value="rules">{t("Selling price rules")}</SelectItem><SelectItem value="markup">{t("Provider cost markup")}</SelectItem></SelectContent>
        </Select>
        <p className="text-xs text-muted-foreground">{form.billing_mode === "rules" ? t("Use an unconditional rule for one fixed price, or add conditions for tiered prices. Unmatched requests are rejected before work begins.") : t("Charge the actual cost of the provider that succeeds, multiplied by this value.")}</p>
      </div>
      {form.billing_mode === "rules" && <SellingRuleEditor modelType={form.model_type} rules={form.pricingRules} onChange={pricingRules => setForm(f => ({ ...f, pricingRules }))} />}
      {form.billing_mode === "markup" && <div className="grid gap-2 rounded-lg border bg-muted/20 p-4">
        <Label>{t("Markup multiplier")}</Label>
        <Input type="number" min="0.0001" step="0.01" value={form.markup} onChange={e => setForm(f => ({...f, markup:e.target.value}))}/>
        <p className="text-xs text-muted-foreground">{t("For example, 1.2 charges the provider cost plus 20%.")}</p>
      </div>}
      <div className="grid gap-2">
        <div className="flex items-center justify-between"><Label>{t("Models")}</Label><Button variant="outline" size="sm" onClick={addMember} disabled={!candidates(form.model_type).some(c => !form.members.some(m => m.provider_model_id === String(c.id)))}><Plus className="mr-1.5 h-3.5 w-3.5"/>{t("Add model")}</Button></div>
        {form.members.length === 0 && <p className="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">{t("No models yet. Add atomic models to serve this route.")}</p>}
        {form.members.map((m, i) => <div key={i} className="grid grid-cols-[1fr_90px_90px_32px] items-end gap-2">
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Model")}</span>}
            <SearchableSelect
              value={m.provider_model_id}
              onValueChange={v => setMemberAt(i, { provider_model_id: v })}
              options={candidates(form.model_type)
                // A model can be a member only once; hide those chosen in other rows
                .filter(c => String(c.id) === m.provider_model_id || !form.members.some(other => other.provider_model_id === String(c.id)))
                .map(c => ({ value: String(c.id), label: c.display_name || c.name, description: atomicLabel(c), selectedLabel: atomicLabel(c), meta: costLabel(c, form.model_type, t) }))
                .sort((a, b) => a.label.localeCompare(b.label, undefined, { sensitivity: "base" }) || a.description.localeCompare(b.description))}
              searchPlaceholder={t("Search models…")}
              emptyLabel={t("No models found")}
            /></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Priority")}</span>}<Input type="number" value={m.priority} onChange={e => setMemberAt(i, { priority: e.target.value })}/></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Weight")}</span>}<Input type="number" min="1" value={m.weight} onChange={e => setMemberAt(i, { weight: e.target.value })}/></div>
          <Button variant="ghost" size="icon" onClick={() => removeMemberAt(i)}><X className="h-4 w-4 text-muted-foreground"/></Button>
          <MemberStats model={atomicModels.find(c => String(c.id) === m.provider_model_id)} modelType={form.model_type} health={modelHealth[m.provider_model_id]} />
          {(() => {
            const losses = memberLossUnits(atomicModels.find(c => String(c.id) === m.provider_model_id), form)
            if (losses.length === 0) return null
            const detail = losses.map(l => l.unit === "markup"
              ? t("markup {value}× is below 1×", { value: l.sell })
              : t("{unit}: cost ${cost} > price ${sell}", { unit: t(SELLING_CHARGE_UNIT_OPTIONS.find(o => o.value === l.unit)?.label ?? l.unit), cost: l.cost, sell: l.sell })).join("; ")
            return <p className="col-span-4 -mt-1 flex items-start gap-1.5 text-xs text-amber-700 dark:text-amber-300"><TriangleAlert className="mt-px h-3.5 w-3.5 shrink-0"/><span>{detail}. {form.blockLoss ? t("Cost can exceed the selling price; requests that would lose money skip this model.") : t("Cost can exceed the selling price; requests that would lose money use this model only after all others fail.")}</span></p>
          })()}
        </div>)}
        <p className="text-xs text-muted-foreground">{t("Same priority = weighted load balancing; lower priority = fallback tier.")}</p>
      </div>
      <div className="flex items-center justify-between rounded-md border p-3"><div><Label>{t("Block loss-making routing")}</Label><p className="text-xs text-muted-foreground">{t("Models whose cost exceeds the selling price are always tried last. Turn this on to reject the request instead of serving it at a loss.")}</p></div><Switch checked={form.blockLoss} onCheckedChange={v => setForm(f => ({...f, blockLoss:v}))}/></div>
      <div className="flex items-center justify-between rounded-md border p-3"><div><Label>{t("Enabled")}</Label><p className="text-xs text-muted-foreground">{t("Available for routing and the models API.")}</p></div><Switch checked={form.enabled} onCheckedChange={v => setForm(f => ({...f, enabled:v}))}/></div></div>
      <DialogFooter><Button variant="outline" onClick={() => setOpen(false)}>{t("Cancel")}</Button><Button onClick={save} disabled={saving}>{saving ? t("Saving…") : t("Save route")}</Button></DialogFooter></DialogContent></Dialog>
    <Dialog open={!!deleteTarget} onOpenChange={v => !v && setDeleteTarget(null)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("Delete route")}</DialogTitle>
          <DialogDescription>
            {t('Are you sure you want to delete route "{name}"? This action cannot be undone.', { name: deleteTarget?.public_model ?? "" })}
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
