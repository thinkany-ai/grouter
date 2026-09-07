import { useCallback, useEffect, useState } from "react"
import { Plus, Pencil, Trash2, X, Loader2, Copy, Check } from "lucide-react"
import { createRoute, deleteRoute, listProviderModels, listRoutes, updateRoute, type ModelRoute, type ProviderModel, type RouteRequest } from "@/lib/api"
import { MODEL_TYPE_OPTIONS, isMediaType, mediaPriceLabel, microToUSD, readMediaPrices } from "@/lib/pricing"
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
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { PAGE_SIZE } from "@/lib/pagination"
import { SellingRuleEditor } from "@/components/selling-rule-editor"
import { defaultSellingRule, newSellingCharge, sellingRulesFromJSON, sellingRulesToJSON, validateSellingRules, type SellingRuleRow } from "@/lib/selling-rules"

type MemberForm = { provider_model_id: string; priority: string; weight: string }
type BillingMode = "rules" | "markup"
type Form = { public_model: string; display_name: string; model_type: string; billing_mode: BillingMode; pricingRules: SellingRuleRow[]; markup: string; enabled: boolean; members: MemberForm[] }
const emptyForm: Form = { public_model: "", display_name: "", model_type: "chat", billing_mode: "markup", pricingRules: [defaultSellingRule("chat")], markup: "1", enabled: true, members: [] }

const sellingRuleCount = (raw: string) => {
  try { const parsed = JSON.parse(raw); return Array.isArray(parsed) ? parsed.length : 0 } catch { return 0 }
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
    if (route.cached_input_price_micro_usd_per_m > 0) add("cached_input_tokens", route.cached_input_price_micro_usd_per_m)
    add("output_tokens", route.output_price_micro_usd_per_m, true)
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

  // Model names are unique per provider, so the name alone is usually enough;
  // the provider is appended only when two providers share the same name.
  const atomicLabel = (m: ProviderModel) => {
    const dup = atomicModels.filter(x => x.name === m.name).length > 1
    return dup ? `${m.name} (${m.provider?.name ?? "?"})` : m.name
  }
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
      pricingRules: savedRules.length ? savedRules : billingMode === "rules" ? [legacyFixedSellingRule(r)] : [defaultSellingRule(r.model_type || "chat")],
      markup: String((r.markup_bps || 10000) / 10000),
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
      status: form.enabled ? 1 : 0,
      members: form.members.filter(m => m.provider_model_id).map(m => ({ provider_model_id: Number(m.provider_model_id), priority: Number(m.priority) || 0, weight: Math.max(1, Number(m.weight) || 1) })),
    }
  }

  const save = async () => {
    if (!form.public_model.trim()) { toast({ title: t("Public model name is required"), variant: "destructive" }); return }
    if (payload().members.length === 0) { toast({ title: t("Add at least one model to the route"), variant: "destructive" }); return }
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

  const totalPages = Math.max(1, Math.ceil(routes.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleRoutes = routes.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Routes")}</h1><p className="text-muted-foreground">{t("Aggregate atomic models for load balancing, failover and selling prices. A route overrides the same-named model.")}</p></div>
      <div className="flex items-center gap-2">
        <RefreshButton loading={loading} onRefresh={load} />
        <Button onClick={startCreate} disabled={!atomicModels.length}><Plus className="mr-2 h-4 w-4" />{t("Add Route")}</Button>
      </div>
    </div>
    <div className="data-panel">
      <Table><TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Price")} In / Out / 1M</TableHead><TableHead>{t("Models")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={5} className="h-28 text-center text-muted-foreground">{t("Loading routes…")}</TableCell></TableRow> : routes.length === 0 ? <TableRow><TableCell colSpan={5} className="h-32 text-center text-muted-foreground">{t("No routes yet. Add one to expose a public model.")}</TableCell></TableRow> : visibleRoutes.map(r => <TableRow key={r.id}>
        <TableCell>
          <div className="flex items-center gap-2">
            <span className="font-mono text-sm font-semibold">{r.public_model}</span>
            <button type="button" onClick={() => copyName(r.public_model)} className="cursor-pointer text-muted-foreground transition-colors hover:text-foreground" title={t("Copy model name")} aria-label="Copy model name">
              {copiedName === r.public_model ? <Check className="h-3.5 w-3.5 text-emerald-600"/> : <Copy className="h-3.5 w-3.5"/>}
            </button>
            {r.model_type && r.model_type !== "chat" && <Badge variant="secondary">{r.model_type}</Badge>}
          </div>
          {r.display_name && r.display_name !== r.public_model && <div className="mt-0.5 text-xs text-muted-foreground">{r.display_name}</div>}
        </TableCell>
        {r.pricing_rules?.trim()
          ? <TableCell><span className="inline-flex items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-300">{t("{count} selling rules", { count: sellingRuleCount(r.pricing_rules) })}</span></TableCell>
          : routeUsesCostMarkup(r)
          ? <TableCell className="tabular-nums">{((r.markup_bps || 10000) / 10000).toFixed(2)}× {t("provider cost")}</TableCell>
          : r.model_type === "image"
          ? <TableCell className="tabular-nums">${microToUSD(r.image_price_micro_usd)} / image</TableCell>
          : isMediaType(r.model_type)
          ? <TableCell className="tabular-nums">{mediaPriceLabel(r, r.model_type)}</TableCell>
          : <TableCell className="tabular-nums">${microToUSD(r.input_price_micro_usd_per_m)} / ${microToUSD(r.output_price_micro_usd_per_m)}</TableCell>}
        <TableCell><div className="flex flex-nowrap gap-1.5">{(r.members || []).map(m => <Badge key={m.id} variant="outline" className="font-mono text-[11px]" title={`priority ${m.priority} · weight ${m.weight}`}>{m.provider_model?.provider?.name ?? "?"} · P{m.priority} W{m.weight}</Badge>)}</div></TableCell>
        <TableCell><Badge variant={r.status === 1 ? "default" : "secondary"}>{r.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" aria-label="Edit route" onClick={() => startEdit(r)}><Pencil className="h-4 w-4"/></Button><Button variant="ghost" size="icon" aria-label="Delete route" onClick={() => setDeleteTarget(r)}><Trash2 className="h-4 w-4 text-muted-foreground"/></Button></div></TableCell>
      </TableRow>)}</TableBody></Table>
    </div>
    <DataPagination page={currentPage} total={routes.length} loading={loading} onPageChange={setPage} />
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
        <div className="flex items-center justify-between"><Label>{t("Models")}</Label><Button variant="outline" size="sm" onClick={addMember} disabled={!candidates(form.model_type).length}><Plus className="mr-1.5 h-3.5 w-3.5"/>{t("Add model")}</Button></div>
        {form.members.length === 0 && <p className="rounded-md border border-dashed px-3 py-4 text-center text-xs text-muted-foreground">{t("No models yet. Add atomic models to serve this route.")}</p>}
        {form.members.map((m, i) => <div key={i} className="grid grid-cols-[1fr_90px_90px_32px] items-end gap-2">
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Model")}</span>}
            <Select value={m.provider_model_id} onValueChange={v => setMemberAt(i, { provider_model_id: String(v) })} items={candidates(form.model_type).map(c => ({ value: String(c.id), label: atomicLabel(c) }))}>
              <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
              <SelectContent>{candidates(form.model_type).map(c => <SelectItem key={c.id} value={String(c.id)}>
                <div className="min-w-0">
                  <div>{c.name}</div>
                  <div className="font-mono text-xs text-muted-foreground">{c.provider?.name ?? "?"}{c.upstream_model ? `/${c.upstream_model}` : ""}</div>
                </div>
              </SelectItem>)}</SelectContent>
            </Select></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Priority")}</span>}<Input type="number" value={m.priority} onChange={e => setMemberAt(i, { priority: e.target.value })}/></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Weight")}</span>}<Input type="number" min="1" value={m.weight} onChange={e => setMemberAt(i, { weight: e.target.value })}/></div>
          <Button variant="ghost" size="icon" onClick={() => removeMemberAt(i)}><X className="h-4 w-4 text-muted-foreground"/></Button>
        </div>)}
        <p className="text-xs text-muted-foreground">{t("Same priority = weighted load balancing; lower priority = fallback tier.")}</p>
      </div>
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
