import { useCallback, useEffect, useState } from "react"
import { Plus, Pencil, Trash2, X, FlaskConical, Loader2, CheckCircle2, XCircle } from "lucide-react"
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
type Form = { provider_id: string; name: string; display_name: string; upstream_model: string; model_type: string; input_price: string; output_price: string; cached_input_price: string; image_price: string; params: ParamRow[]; enabled: boolean }
const emptyForm: Form = { provider_id: "", name: "", display_name: "", upstream_model: "", model_type: "chat", input_price: "0", output_price: "0", cached_input_price: "0", image_price: "0", params: [], enabled: true }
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

  const load = useCallback(async () => {
    setLoading(true)
    try { const [m, p] = await Promise.all([listProviderModels(), listProviders()]); setModels(m); setProviders(p) }
    catch (err) { toast({ title: "Failed to load models", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" }) }
    finally { setLoading(false) }
  }, [toast])
  useEffect(() => { load() }, [load])

  const startCreate = () => { setEditing(null); setForm({ ...emptyForm, provider_id: providers[0]?.id.toString() ?? "" }); setTestResult(null); setOpen(true) }
  const startEdit = (m: ProviderModel) => { setEditing(m); setForm({ provider_id: String(m.provider_id), name: m.name, display_name: m.display_name, upstream_model: m.upstream_model, model_type: m.model_type || "chat", input_price: String(m.input_price_micro_usd_per_m / 1_000_000), output_price: String(m.output_price_micro_usd_per_m / 1_000_000), cached_input_price: String(m.cached_input_price_micro_usd_per_m / 1_000_000), image_price: String(m.image_price_micro_usd / 1_000_000), params: paramsToRows(m.extra_params), enabled: m.status === 1 }); setTestResult(null); setOpen(true) }
  useEffect(() => { setTestResult(null) }, [form.provider_id, form.upstream_model, form.model_type])
  const payload = (): ProviderModelRequest => ({ provider_id: Number(form.provider_id), name: form.name.trim(), display_name: form.display_name.trim(), upstream_model: form.upstream_model.trim(), model_type: form.model_type, input_price_micro_usd_per_m: usdToMicro(form.input_price), output_price_micro_usd_per_m: usdToMicro(form.output_price), cached_input_price_micro_usd_per_m: usdToMicro(form.cached_input_price), image_price_micro_usd: usdToMicro(form.image_price), extra_params: rowsToParams(form.params), status: form.enabled ? 1 : 0 })
  const setParamAt = (i: number, patch: Partial<ParamRow>) => setForm(f => ({ ...f, params: f.params.map((p, idx) => idx === i ? { ...p, ...patch } : p) }))
  const addParam = () => setForm(f => ({ ...f, params: [...f.params, { key: "", value: "" }] }))
  const removeParamAt = (i: number) => setForm(f => ({ ...f, params: f.params.filter((_, idx) => idx !== i) }))
  const save = async () => {
    if (!form.name.trim() || !form.provider_id || !form.upstream_model.trim()) { toast({ title: "Name, provider and upstream model are required", variant: "destructive" }); return }
    setSaving(true)
    try { if (editing) await updateProviderModel(editing.id, payload()); else await createProviderModel(payload()); setOpen(false); await load(); toast({ title: editing ? "Model updated" : "Model added" }) }
    catch (err) { toast({ title: "Failed to save model", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" }) }
    finally { setSaving(false) }
  }
  const confirmRemove = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try { await deleteProviderModel(deleteTarget.id); setDeleteTarget(null); await load() }
    catch (err) { toast({ title: "Failed to delete model", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" }) }
    finally { setDeleting(false) }
  }
  const handleTest = async () => {
    const provider = providers.find(p => p.id === Number(form.provider_id))
    if (!provider || !form.upstream_model.trim()) { toast({ title: "Select a provider and enter an upstream model first", variant: "destructive" }); return }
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
      toast({ title: "Test failed", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" })
    } finally {
      setTesting(false)
    }
  }

  const totalPages = Math.max(1, Math.ceil(models.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleModels = models.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Models")}</h1><p className="text-muted-foreground">{t("Internal upstream models and cost prices. Public API names are managed exclusively on the Routes page.")}</p></div>
      <div className="flex items-center gap-2">
        <RefreshButton loading={loading} onRefresh={load} />
        <Button onClick={startCreate} disabled={!providers.length}><Plus className="mr-2 h-4 w-4" />{t("Add Model")}</Button>
      </div>
    </div>
    <div className="data-panel">
      <Table><TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Provider")} / {t("Model")}</TableHead><TableHead>{t("Cost")} In / Out / 1M</TableHead><TableHead>{t("Status")}</TableHead><TableHead className="w-24" /></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={5} className="h-28 text-center text-muted-foreground">{t("Loading models…")}</TableCell></TableRow> : models.length === 0 ? <TableRow><TableCell colSpan={5} className="h-32 text-center text-muted-foreground">{t("No models yet. Add one to make it available to routes.")}</TableCell></TableRow> : visibleModels.map(m => <TableRow key={m.id}>
        <TableCell><div className="flex items-center gap-2"><span className="font-mono text-sm font-semibold">{m.name}</span>{m.model_type === "image" && <Badge variant="secondary">image</Badge>}</div></TableCell>
        <TableCell><span className="font-mono text-xs text-muted-foreground"><span className="font-medium not-italic text-foreground">{m.provider.name}</span>/{m.upstream_model}</span></TableCell>
        {m.model_type === "image"
          ? <TableCell className="tabular-nums">${microToUSD(m.image_price_micro_usd)} / image</TableCell>
          : <TableCell className="tabular-nums">${microToUSD(m.input_price_micro_usd_per_m)} / ${microToUSD(m.output_price_micro_usd_per_m)}</TableCell>}
        <TableCell><Badge variant={m.status === 1 ? "default" : "secondary"}>{m.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" aria-label="Edit model" onClick={() => startEdit(m)}><Pencil className="h-4 w-4"/></Button><Button variant="ghost" size="icon" aria-label="Delete model" onClick={() => setDeleteTarget(m)}><Trash2 className="h-4 w-4 text-muted-foreground"/></Button></div></TableCell>
      </TableRow>)}</TableBody></Table>
    </div>
    <DataPagination page={currentPage} total={models.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setOpen}><DialogContent className="sm:max-w-2xl"><DialogHeader><DialogTitle>{editing ? "Edit model" : "Add model"}</DialogTitle><DialogDescription>{editing ? "Prices are provider cost in USD. Public names and selling prices are configured on routes." : "Prices are provider cost in USD. A default single-model route is created when this name is not already in use."}</DialogDescription></DialogHeader>
      <div className="grid gap-5 py-2"><div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>Name</Label><Input value={form.name} onChange={e => setForm(f => ({...f, name:e.target.value}))} placeholder="deepseek-v4-flash"/></div>
      <div className="grid gap-2"><Label>Display name <span className="font-normal text-muted-foreground">(optional)</span></Label><Input value={form.display_name} onChange={e => setForm(f => ({...f, display_name:e.target.value}))} placeholder="DeepSeek V4 Flash"/></div></div>
      <div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>Provider</Label>
        <Select value={form.provider_id} onValueChange={v => setForm(f => ({...f, provider_id:String(v)}))} items={providers.map(p => ({ value: String(p.id), label: p.name }))}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent>{providers.map(p => <SelectItem key={p.id} value={String(p.id)}>{p.name}</SelectItem>)}</SelectContent>
        </Select></div>
        <div className="grid gap-2"><Label>Upstream model</Label><Input value={form.upstream_model} onChange={e => setForm(f => ({...f, upstream_model:e.target.value}))} placeholder="gpt-5.6-sol"/></div></div>
      <div className="grid gap-2"><Label>Type</Label>
        <Select value={form.model_type} onValueChange={v => setForm(f => ({...f, model_type:String(v)}))} items={[{ value: "chat", label: "Text generation" }, { value: "image", label: "Image generation" }]}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem value="chat">Text generation</SelectItem><SelectItem value="image">Image generation</SelectItem></SelectContent>
        </Select></div>
      <div className="grid grid-cols-2 gap-4">
        {form.model_type === "image"
          ? <div className="col-span-2 grid gap-2"><Label>Cost $ / image</Label><Input type="number" min="0" step="0.000001" value={form.image_price} onChange={e => setForm(f => ({...f, image_price:e.target.value}))}/></div>
          : <><div className="grid gap-2"><Label>Cost input $ / 1M</Label><Input type="number" min="0" step="0.000001" value={form.input_price} onChange={e => setForm(f => ({...f, input_price:e.target.value}))}/></div><div className="grid gap-2"><Label>Cost output $ / 1M</Label><Input type="number" min="0" step="0.000001" value={form.output_price} onChange={e => setForm(f => ({...f, output_price:e.target.value}))}/></div></>}
      </div>
      <div className="grid gap-2">
        <div className="flex items-center justify-between"><Label>Extra params <span className="font-normal text-muted-foreground">(merged into the upstream request)</span></Label><Button variant="outline" size="sm" onClick={addParam}><Plus className="mr-1.5 h-3.5 w-3.5"/>Add param</Button></div>
        {form.params.length === 0 && <p className="rounded-md border border-dashed px-3 py-3 text-center text-xs text-muted-foreground">No extra params. Requests are forwarded as-is.</p>}
        {form.params.map((p, i) => <div key={i} className="grid grid-cols-[1fr_1.5fr_32px] items-end gap-2">
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">Key</span>}<Input value={p.key} onChange={e => setParamAt(i, { key: e.target.value })} placeholder="temperature" className="font-mono text-xs"/></div>
          <div className="grid gap-1">{i === 0 && <span className="text-xs text-muted-foreground">Value</span>}<Input value={p.value} onChange={e => setParamAt(i, { value: e.target.value })} placeholder="0.2" className="font-mono text-xs"/></div>
          <Button variant="ghost" size="icon" aria-label="Remove param" onClick={() => removeParamAt(i)}><X className="h-4 w-4 text-muted-foreground"/></Button>
        </div>)}
      </div>
      <div className="flex items-center justify-between rounded-md border p-3"><div><Label>Enabled</Label><p className="text-xs text-muted-foreground">Available for use in routes.</p></div><Switch checked={form.enabled} onCheckedChange={v => setForm(f => ({...f, enabled:v}))}/></div>
      {testResult && testResult.results.map((r, i) => <div key={i} className="rounded-md border p-3 text-sm">
        <div className="flex items-center justify-between gap-3">
          <span className="min-w-0 break-all font-mono text-xs">{r.model}</span>
          {r.success
            ? <span className="flex shrink-0 items-center gap-1 text-green-600"><CheckCircle2 className="h-4 w-4"/>Pass</span>
            : <span className="flex shrink-0 items-center gap-1 text-red-500"><XCircle className="h-4 w-4"/>Fail</span>}
        </div>
        {!r.success && r.error && <div className="mt-2 whitespace-pre-wrap break-words rounded bg-red-50 px-2.5 py-2 font-mono text-xs leading-relaxed text-red-700">{r.error}</div>}
      </div>)}</div>
      <DialogFooter><Button variant="outline" onClick={handleTest} disabled={testing || saving || !form.provider_id || !form.upstream_model.trim()}>{testing ? <Loader2 className="mr-1.5 h-4 w-4 animate-spin"/> : <FlaskConical className="mr-1.5 h-4 w-4"/>}Test</Button><Button onClick={save} disabled={saving}>{saving ? "Saving…" : "Save"}</Button></DialogFooter></DialogContent></Dialog>
    <Dialog open={!!deleteTarget} onOpenChange={v => !v && setDeleteTarget(null)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Delete model</DialogTitle>
          <DialogDescription>
            Are you sure you want to delete "{deleteTarget?.display_name || deleteTarget?.name}" from {deleteTarget?.provider.name}? This action cannot be undone.
          </DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={() => setDeleteTarget(null)} disabled={deleting}>Cancel</Button>
          <Button variant="destructive" onClick={confirmRemove} disabled={deleting}>{deleting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}Delete</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
}
