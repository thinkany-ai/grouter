import { useCallback, useEffect, useState } from "react"
import { Plus, Pencil, Trash2, X, Loader2, Copy, Check } from "lucide-react"
import { createRoute, deleteRoute, listProviderModels, listRoutes, updateRoute, type ModelRoute, type ProviderModel, type RouteRequest } from "@/lib/api"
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

type MemberForm = { provider_model_id: string; priority: string; weight: string }
type Form = { public_model: string; display_name: string; model_type: string; input_price: string; output_price: string; cached_input_price: string; image_price: string; enabled: boolean; members: MemberForm[] }
const emptyForm: Form = { public_model: "", display_name: "", model_type: "chat", input_price: "0", output_price: "0", cached_input_price: "0", image_price: "0", enabled: true, members: [] }
const usdToMicro = (value: string) => Math.round((Number(value) || 0) * 1_000_000)
const microToUSD = (value: number) => (value / 1_000_000).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 6 })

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

  const startCreate = () => { setEditing(null); setForm({ ...emptyForm, members: [] }); setOpen(true) }
  const startEdit = (r: ModelRoute) => {
    setEditing(r)
    setForm({
      public_model: r.public_model,
      display_name: r.display_name,
      model_type: r.model_type || "chat",
      input_price: String(r.input_price_micro_usd_per_m / 1_000_000),
      output_price: String(r.output_price_micro_usd_per_m / 1_000_000),
      cached_input_price: String(r.cached_input_price_micro_usd_per_m / 1_000_000),
      image_price: String(r.image_price_micro_usd / 1_000_000),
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

  const payload = (): RouteRequest => ({
    public_model: form.public_model.trim(),
    display_name: form.display_name.trim(),
    model_type: form.model_type,
    input_price_micro_usd_per_m: usdToMicro(form.input_price),
    output_price_micro_usd_per_m: usdToMicro(form.output_price),
    cached_input_price_micro_usd_per_m: usdToMicro(form.cached_input_price),
    image_price_micro_usd: usdToMicro(form.image_price),
    status: form.enabled ? 1 : 0,
    members: form.members.filter(m => m.provider_model_id).map(m => ({ provider_model_id: Number(m.provider_model_id), priority: Number(m.priority) || 0, weight: Math.max(1, Number(m.weight) || 1) })),
  })

  const save = async () => {
    if (!form.public_model.trim()) { toast({ title: t("Public model name is required"), variant: "destructive" }); return }
    if (payload().members.length === 0) { toast({ title: t("Add at least one model to the route"), variant: "destructive" }); return }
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
            {r.model_type === "image" && <Badge variant="secondary">image</Badge>}
          </div>
          {r.display_name && r.display_name !== r.public_model && <div className="mt-0.5 text-xs text-muted-foreground">{r.display_name}</div>}
        </TableCell>
        {r.model_type === "image"
          ? <TableCell className="tabular-nums">${microToUSD(r.image_price_micro_usd)} / image</TableCell>
          : <TableCell className="tabular-nums">${microToUSD(r.input_price_micro_usd_per_m)} / ${microToUSD(r.output_price_micro_usd_per_m)}</TableCell>}
        <TableCell><div className="flex flex-nowrap gap-1.5">{(r.members || []).map(m => <Badge key={m.id} variant="outline" className="font-mono text-[11px]" title={`priority ${m.priority} · weight ${m.weight}`}>{m.provider_model?.provider?.name ?? "?"} · P{m.priority} W{m.weight}</Badge>)}</div></TableCell>
        <TableCell><Badge variant={r.status === 1 ? "default" : "secondary"}>{r.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell><div className="flex justify-end"><Button variant="ghost" size="icon" aria-label="Edit route" onClick={() => startEdit(r)}><Pencil className="h-4 w-4"/></Button><Button variant="ghost" size="icon" aria-label="Delete route" onClick={() => setDeleteTarget(r)}><Trash2 className="h-4 w-4 text-muted-foreground"/></Button></div></TableCell>
      </TableRow>)}</TableBody></Table>
    </div>
    <DataPagination page={currentPage} total={routes.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setOpen}><DialogContent className="sm:max-w-2xl"><DialogHeader><DialogTitle>{editing ? t("Edit route") : t("Add route")}</DialogTitle><DialogDescription>{t("Prices are what callers are charged. Higher priority models are tried first; weight balances within a priority.")}</DialogDescription></DialogHeader>
      <div className="grid gap-5 py-2">
      <div className="grid grid-cols-2 gap-4"><div className="grid gap-2"><Label>{t("Name")}</Label><Input value={form.public_model} onChange={e => setForm(f => ({...f, public_model:e.target.value}))} placeholder="deepseek-v4"/></div><div className="grid gap-2"><Label>{t("Display name")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label><Input value={form.display_name} onChange={e => setForm(f => ({...f, display_name:e.target.value}))} placeholder="DeepSeek V4"/></div></div>
      <div className="grid gap-2"><Label>{t("Type")}</Label>
        <Select value={form.model_type} onValueChange={v => setForm(f => ({...f, model_type:String(v)}))} items={[{ value: "chat", label: t("Text generation") }, { value: "image", label: t("Image generation") }]}>
          <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem value="chat">{t("Text generation")}</SelectItem><SelectItem value="image">{t("Image generation")}</SelectItem></SelectContent>
        </Select></div>
      <div className="grid grid-cols-3 gap-4">
        {form.model_type === "image"
          ? <div className="col-span-3 grid gap-2"><Label>{t("Price $ / image")}</Label><Input type="number" min="0" step="0.000001" value={form.image_price} onChange={e => setForm(f => ({...f, image_price:e.target.value}))}/></div>
          : <><div className="grid gap-2"><Label>{t("Price input $ / 1M")}</Label><Input type="number" min="0" step="0.000001" value={form.input_price} onChange={e => setForm(f => ({...f, input_price:e.target.value}))}/></div><div className="grid gap-2"><Label>{t("Price output $ / 1M")}</Label><Input type="number" min="0" step="0.000001" value={form.output_price} onChange={e => setForm(f => ({...f, output_price:e.target.value}))}/></div><div className="grid gap-2"><Label>{t("Price cached input $ / 1M")}</Label><Input type="number" min="0" step="0.000001" value={form.cached_input_price} onChange={e => setForm(f => ({...f, cached_input_price:e.target.value}))}/></div></>}
      </div>
      <p className="-mt-3 text-xs text-muted-foreground">{t("With all prices at 0, callers are billed at the served model's prices.")} {form.model_type !== "image" && t("Cached price 0 = cached tokens are billed at the full input price.")}</p>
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
                  <div className="font-mono text-xs text-muted-foreground">{c.provider?.name ?? "?"}/{c.upstream_model}</div>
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
