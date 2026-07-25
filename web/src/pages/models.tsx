import { useCallback, useEffect, useState } from "react"
import { Plus, Pencil, Trash2, X, FlaskConical, Loader2, CheckCircle2, XCircle, Copy, Check } from "lucide-react"
import { createProviderModel, deleteProviderModel, listProviderModels, listProviders, testProvider, updateProviderModel, type Provider, type ProviderModel, type ProviderModelRequest, type TestProviderResponse } from "@/lib/api"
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

type ParamRow = { key: string; value: string }
type Form = { provider_id: string; name: string; display_name: string; upstream_model: string; edit_upstream_model: string; model_type: string; input_price: string; output_price: string; cached_input_price: string; image_price: string; params: ParamRow[]; enabled: boolean }
const emptyForm: Form = { provider_id: "", name: "", display_name: "", upstream_model: "", edit_upstream_model: "", model_type: "chat", input_price: "0", output_price: "0", cached_input_price: "0", image_price: "0", params: [], enabled: true }
const usdToMicro = (value: string) => Math.round((Number(value) || 0) * 1_000_000)
const microToUSD = (value: number) => (value / 1_000_000).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 6 })

// extra_params JSON object <-> editable key/value rows. Values keep their
// JSON type: on save each value is parsed as JSON when possible ("0.2" ->
// number, "true" -> bool, '{"a":1}' -> object), otherwise kept as string.
const paramsToRows = (raw: string): ParamRow[] => {
  if (!raw) return []
  try {
    const obj = JSON.parse(raw)
    return Object.entries(obj).map(([key, v]) => ({ key, value: typeof v === "string" ? v : JSON.stringify(v) }))
  } catch { return [] }
}
const rowsToParams = (rows: ParamRow[]): string => {
  const entries = rows.filter(r => r.key.trim())
  if (!entries.length) return ""
  const obj: Record<string, unknown> = {}
  for (const r of entries) {
    try { obj[r.key.trim()] = JSON.parse(r.value) } catch { obj[r.key.trim()] = r.value }
  }
  return JSON.stringify(obj)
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
  const [testResult, setTestResult] = useState<TestProviderResponse | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<ProviderModel | null>(null)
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
    try { const [m, p] = await Promise.all([listProviderModels(), listProviders()]); setModels(m); setProviders(p) }
    catch (err) { toast({ title: t("Failed to load models"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setLoading(false) }
  }, [toast, t])
  useEffect(() => { load() }, [load])

  const startCreate = () => { setEditing(null); setForm({ ...emptyForm, provider_id: providers[0]?.id.toString() ?? "" }); setTestResult(null); setOpen(true) }
  const startEdit = (m: ProviderModel) => { setEditing(m); setForm({ provider_id: String(m.provider_id), name: m.name, display_name: m.display_name, upstream_model: m.upstream_model, edit_upstream_model: m.edit_upstream_model || "", model_type: m.model_type || "chat", input_price: String(m.input_price_micro_usd_per_m / 1_000_000), output_price: String(m.output_price_micro_usd_per_m / 1_000_000), cached_input_price: String(m.cached_input_price_micro_usd_per_m / 1_000_000), image_price: String(m.image_price_micro_usd / 1_000_000), params: paramsToRows(m.extra_params), enabled: m.status === 1 }); setTestResult(null); setOpen(true) }
  useEffect(() => { setTestResult(null) }, [form.provider_id, form.upstream_model, form.model_type])
  const payload = (): ProviderModelRequest => ({ provider_id: Number(form.provider_id), name: form.name.trim(), display_name: form.display_name.trim(), upstream_model: form.upstream_model.trim(), edit_upstream_model: form.edit_upstream_model.trim(), model_type: form.model_type, input_price_micro_usd_per_m: usdToMicro(form.input_price), output_price_micro_usd_per_m: usdToMicro(form.output_price), cached_input_price_micro_usd_per_m: usdToMicro(form.cached_input_price), image_price_micro_usd: usdToMicro(form.image_price), extra_params: rowsToParams(form.params), status: form.enabled ? 1 : 0 })
  const setParamAt = (i: number, patch: Partial<ParamRow>) => setForm(f => ({ ...f, params: f.params.map((p, idx) => idx === i ? { ...p, ...patch } : p) }))
  const addParam = () => setForm(f => ({ ...f, params: [...f.params, { key: "", value: "" }] }))
  const removeParamAt = (i: number) => setForm(f => ({ ...f, params: f.params.filter((_, idx) => idx !== i) }))
  const save = async () => {
    if (!form.name.trim() || !form.provider_id || !form.upstream_model.trim()) { toast({ title: t("Name, provider and provider model name are required"), variant: "destructive" }); return }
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
  const handleTest = async () => {
    const provider = providers.find(p => p.id === Number(form.provider_id))
    if (!provider || !form.upstream_model.trim()) { toast({ title: t("Select a provider and enter the provider model name first"), variant: "destructive" }); return }
    setTesting(true)
    setTestResult(null)
    try {
      const result = await testProvider({
        type: provider.type,
        api_type: provider.api_type,
        key: "",
        provider_id: provider.id,
        base_url: provider.base_url || undefined,
        models: [form.upstream_model.trim()],
        model_type: form.model_type,
      })
      setTestResult(result)
    } catch (err) {
      toast({ title: t("Test failed"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setTesting(false)
    }
  }

  const totalPages = Math.max(1, Math.ceil(models.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleModels = models.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Models")}</h1><p className="text-muted-foreground">{t("Atomic models with cost prices. An enabled model is directly callable by its name; a route with the same name takes precedence.")}</p></div>
      <div className="flex items-center gap-2">
        <RefreshButton loading={loading} onRefresh={load} />
        <Button onClick={startCreate} disabled={!providers.length}><Plus className="mr-2 h-4 w-4" />{t("Add Model")}</Button>
      </div>
    </div>
    <div className="data-panel">
      <Table><TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Price")} In / Out / 1M</TableHead><TableHead>{t("Provider")} / {t("Model")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={5} className="h-28 text-center text-muted-foreground">{t("Loading models…")}</TableCell></TableRow> : models.length === 0 ? <TableRow><TableCell colSpan={5} className="h-32 text-center text-muted-foreground">{t("No models yet. Add one to make it available to routes.")}</TableCell></TableRow> : visibleModels.map(m => <TableRow key={m.id}>
        <TableCell>
          <div className="flex items-center gap-2">
            <span className="font-mono text-sm font-semibold">{m.name}</span>
            <button type="button" onClick={() => copyName(m.name)} className="cursor-pointer text-muted-foreground transition-colors hover:text-foreground" title={t("Copy model name")} aria-label="Copy model name">
              {copiedName === m.name ? <Check className="h-3.5 w-3.5 text-emerald-600"/> : <Copy className="h-3.5 w-3.5"/>}
            </button>
            {m.model_type === "image" && <Badge variant="secondary">image</Badge>}
          </div>
          {m.display_name && m.display_name !== m.name && <div className="mt-0.5 text-xs text-muted-foreground">{m.display_name}</div>}
        </TableCell>
        {m.model_type === "image"
          ? <TableCell className="tabular-nums">${microToUSD(m.image_price_micro_usd)} / image</TableCell>
          : <TableCell className="tabular-nums">${microToUSD(m.input_price_micro_usd_per_m)} / ${microToUSD(m.output_price_micro_usd_per_m)}</TableCell>}
        <TableCell><span className="font-mono text-xs text-muted-foreground"><span className="font-medium not-italic text-foreground">{m.provider.name}</span>/{m.upstream_model}</span></TableCell>
        <TableCell><Badge variant={m.status === 1 ? "default" : "secondary"}>{m.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" aria-label="Edit model" onClick={() => startEdit(m)}><Pencil className="h-4 w-4"/></Button><Button variant="ghost" size="icon" aria-label="Delete model" onClick={() => setDeleteTarget(m)}><Trash2 className="h-4 w-4 text-muted-foreground"/></Button></div></TableCell>
      </TableRow>)}</TableBody></Table>
    </div>
    <DataPagination page={currentPage} total={models.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setOpen}><DialogContent className="sm:max-w-2xl"><DialogHeader><DialogTitle>{editing ? t("Edit model") : t("Add model")}</DialogTitle><DialogDescription>{t("Prices are provider cost in USD. Once enabled, the model is directly callable by this name; create a route only for load balancing or custom selling prices.")}</DialogDescription></DialogHeader>
      <div className="grid gap-5 py-2"><div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Name")}</Label><Input value={form.name} onChange={e => setForm(f => ({...f, name:e.target.value}))} placeholder="deepseek-v4-flash"/></div>
      <div className="grid gap-2"><Label>{t("Display name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={form.display_name} onChange={e => setForm(f => ({...f, display_name:e.target.value}))} placeholder="DeepSeek V4 Flash"/></div></div>
      <div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Provider")}</Label>
        <Select value={form.provider_id} onValueChange={v => setForm(f => ({...f, provider_id:String(v)}))} items={providers.map(p => ({ value: String(p.id), label: p.name }))}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>{providers.map(p => <SelectItem key={p.id} value={String(p.id)}>{p.name}</SelectItem>)}</SelectContent>
        </Select></div>
        <div className="grid gap-2"><Label>{t("Provider model name")}</Label><Input value={form.upstream_model} onChange={e => setForm(f => ({...f, upstream_model:e.target.value}))} placeholder="gpt-5.6-sol"/></div></div>
      <div className="grid gap-2"><Label>{t("Type")}</Label>
        <Select value={form.model_type} onValueChange={v => setForm(f => ({...f, model_type:String(v)}))} items={[{ value: "chat", label: t("Text generation") }, { value: "image", label: t("Image generation") }]}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem value="chat">{t("Text generation")}</SelectItem><SelectItem value="image">{t("Image generation")}</SelectItem></SelectContent>
        </Select></div>
      {form.model_type === "image" && <div className="grid gap-2">
        <Label>{t("Edit model name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label>
        <Input value={form.edit_upstream_model} onChange={e => setForm(f => ({...f, edit_upstream_model:e.target.value}))} placeholder="openai/gpt-image-2/edit"/>
        <p className="text-xs text-muted-foreground">{t("Upstream model used for image-to-image requests when the provider splits the modes (e.g. fal). Leave empty when the provider serves edits with the same model.")}</p>
      </div>}
      <div className="grid grid-cols-3 gap-4">
        {form.model_type === "image"
          ? <div className="col-span-3 grid gap-2"><Label>{t("Cost $ / image")}</Label><Input type="number" min="0" step="0.000001" value={form.image_price} onChange={e => setForm(f => ({...f, image_price:e.target.value}))}/></div>
          : <><div className="grid gap-2"><Label>{t("Cost input $ / 1M")}</Label><Input type="number" min="0" step="0.000001" value={form.input_price} onChange={e => setForm(f => ({...f, input_price:e.target.value}))}/></div><div className="grid gap-2"><Label>{t("Cost output $ / 1M")}</Label><Input type="number" min="0" step="0.000001" value={form.output_price} onChange={e => setForm(f => ({...f, output_price:e.target.value}))}/></div><div className="grid gap-2"><Label>{t("Cost cached input $ / 1M")}</Label><Input type="number" min="0" step="0.000001" value={form.cached_input_price} onChange={e => setForm(f => ({...f, cached_input_price:e.target.value}))}/></div></>}
      </div>
      {form.model_type !== "image" && <p className="-mt-3 text-xs text-muted-foreground">{t("Cached price 0 = cached tokens are billed at the full input price.")}</p>}
      <div className="grid gap-2">
        <div className="flex items-center justify-between"><Label>{t("Extra params")} <span className="font-normal text-muted-foreground">({t("merged into the upstream request")})</span></Label><Button variant="outline" size="sm" onClick={addParam}><Plus className="mr-1.5 h-3.5 w-3.5"/>{t("Add param")}</Button></div>
        {form.params.length === 0 && <p className="rounded-md border border-dashed px-3 py-3 text-center text-xs text-muted-foreground">{t("No extra params. Requests are forwarded as-is.")}</p>}
        {form.params.map((p, i) => <div key={i} className="grid grid-cols-[1fr_1.5fr_32px] items-end gap-2">
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Param key")}</span>}<Input value={p.key} onChange={e => setParamAt(i, { key: e.target.value })} placeholder="temperature" className="font-mono text-xs"/></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">{t("Param value")}</span>}<Input value={p.value} onChange={e => setParamAt(i, { value: e.target.value })} placeholder="0.2" className="font-mono text-xs"/></div>
          <Button variant="ghost" size="icon" aria-label="Remove param" onClick={() => removeParamAt(i)}><X className="h-4 w-4 text-muted-foreground"/></Button>
        </div>)}
      </div>
      <div className="flex items-center justify-between rounded-md border p-3"><div><Label>{t("Enabled")}</Label><p className="text-xs text-muted-foreground">{t("Enabled models are callable and can join routes.")}</p></div><Switch checked={form.enabled} onCheckedChange={v => setForm(f => ({...f, enabled:v}))}/></div>
      {testResult && testResult.results.map((r, i) => <div key={i} className="rounded-md border p-3 text-sm">
        <div className="flex items-center justify-between gap-3">
          <span className="min-w-0 break-all font-mono text-xs">{r.model}</span>
          {r.success
            ? <span className="flex shrink-0 items-center gap-1 text-green-600"><CheckCircle2 className="h-4 w-4"/>{t("Test passed")}</span>
            : <span className="flex shrink-0 items-center gap-1 text-red-500"><XCircle className="h-4 w-4"/>{t("Test failed")}</span>}
        </div>
        {!r.success && r.error && <div className="mt-2 whitespace-pre-wrap break-all rounded bg-red-50 px-2.5 py-2 font-mono text-xs leading-relaxed text-red-700">{r.error}</div>}
      </div>)}</div>
      <DialogFooter><Button variant="outline" onClick={handleTest} disabled={testing || saving || !form.provider_id || !form.upstream_model.trim()}>{testing ? <Loader2 className="mr-1.5 h-4 w-4 animate-spin"/> : <FlaskConical className="mr-1.5 h-4 w-4"/>}{t("Test")}</Button><Button onClick={save} disabled={saving}>{saving ? t("Saving…") : t("Save")}</Button></DialogFooter></DialogContent></Dialog>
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
