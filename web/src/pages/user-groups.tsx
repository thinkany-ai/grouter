import { useCallback, useEffect, useMemo, useState } from "react"
import { Check, Pencil, Plus, Search, Trash2 } from "lucide-react"

import {
  createUserGroup,
  deleteUserGroup,
  listPlaygroundModels,
  listUserGroups,
  updateUserGroupDefinition,
  type PlaygroundModel,
  type UserGroup,
} from "@/lib/api"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"
import { PAGE_SIZE } from "@/lib/pagination"
import { MODEL_TYPE_OPTIONS } from "@/lib/pricing"
import { cn } from "@/lib/utils"

type GroupForm = { name: string; multiplier: string; modelNames: string[] }
const emptyForm: GroupForm = { name: "", multiplier: "1", modelNames: [] }

function multiplierLabel(markupBPS: number) {
  return `${Number((markupBPS / 10_000).toFixed(4))}×`
}

export default function UserGroupsPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [groups, setGroups] = useState<UserGroup[]>([])
  const [models, setModels] = useState<PlaygroundModel[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState(false)
  const [editing, setEditing] = useState<UserGroup | null>(null)
  const [form, setForm] = useState<GroupForm>(emptyForm)
  const [search, setSearch] = useState("")
  const [saving, setSaving] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<UserGroup | null>(null)
  const [deleting, setDeleting] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [nextGroups, nextModels] = await Promise.all([listUserGroups(), listPlaygroundModels(true)])
      setGroups(nextGroups)
      setModels(nextModels)
    } catch (err) {
      toast({ title: t("Failed to load user groups"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setLoading(false)
    }
  }, [t, toast])

  useEffect(() => {
    const timeout = window.setTimeout(() => { void load() }, 0)
    return () => window.clearTimeout(timeout)
  }, [load])

  const availableModels = useMemo(() => {
    const byName = new Map(models.map((item) => [item.name, item]))
    for (const name of form.modelNames) {
      if (!byName.has(name)) byName.set(name, { name, type: "", source: "model" })
    }
    return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name))
  }, [form.modelNames, models])

  const filteredModels = availableModels.filter((item) => item.name.toLowerCase().includes(search.trim().toLowerCase()))
  const modelTypeLabel = (type: string) => MODEL_TYPE_OPTIONS.find((item) => item.value === type)?.label ?? type

  function startCreate() {
    setEditing(null)
    setForm(emptyForm)
    setSearch("")
    setOpen(true)
  }

  function startEdit(group: UserGroup) {
    setEditing(group)
    setForm({ name: group.name, multiplier: String(group.markup_bps / 10_000), modelNames: group.models.map((item) => item.model_name) })
    setSearch("")
    setOpen(true)
  }

  function closeEditor() {
    setOpen(false)
    setEditing(null)
    setForm(emptyForm)
    setSearch("")
  }

  function toggleModel(name: string) {
    setForm((current) => ({
      ...current,
      modelNames: current.modelNames.includes(name)
        ? current.modelNames.filter((item) => item !== name)
        : [...current.modelNames, name],
    }))
  }

  async function save() {
    const multiplier = Number(form.multiplier)
    if (!form.name.trim() || !Number.isFinite(multiplier) || multiplier < 0.0001 || multiplier > 100) return
    setSaving(true)
    try {
      const request = {
        name: form.name.trim(),
        markup_bps: Math.round(multiplier * 10_000),
        model_names: form.modelNames,
      }
      if (editing) await updateUserGroupDefinition(editing.id, request)
      else await createUserGroup(request)
      toast({ title: editing ? t("User group updated") : t("User group created") })
      closeEditor()
      await load()
    } catch (err) {
      toast({ title: t("Failed to save user group"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setSaving(false)
    }
  }

  async function remove() {
    if (!deleteTarget || deleteTarget.user_count > 0) return
    setDeleting(true)
    try {
      await deleteUserGroup(deleteTarget.id)
      toast({ title: t("User group deleted") })
      setDeleteTarget(null)
      await load()
    } catch (err) {
      toast({ title: t("Failed to delete user group"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setDeleting(false)
    }
  }

  const multiplier = Number(form.multiplier)
  const valid = Boolean(form.name.trim()) && Number.isFinite(multiplier) && multiplier >= 0.0001 && multiplier <= 100
  const totalPages = Math.max(1, Math.ceil(groups.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleGroups = groups.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("User Groups")}</h1><p className="text-muted-foreground">{t("Control which models each user segment can call and apply a final selling-price multiplier.")}</p></div>
      <div className="flex items-center gap-2"><RefreshButton loading={loading} onRefresh={load} /><Button onClick={startCreate}><Plus />{t("Add user group")}</Button></div>
    </div>

    <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Allowed models")}</TableHead><TableHead>{t("Price multiplier")}</TableHead><TableHead>{t("Users")}</TableHead><TableHead>{t("Created")}</TableHead><TableHead className="text-right">{t("Actions")}</TableHead></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading user groups…")}</TableCell></TableRow> : groups.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{t("No user groups yet.")}</TableCell></TableRow> : visibleGroups.map((group) => {
        const names = group.models.map((item) => item.model_name)
        return <TableRow key={group.id}>
          <TableCell className="font-medium">{group.name}</TableCell>
          <TableCell><div className="flex max-w-xl flex-wrap gap-1.5">{names.length === 0 ? <Badge variant="outline" className="text-muted-foreground">{t("No models allowed")}</Badge> : <>{names.slice(0, 3).map((name) => <Badge key={name} variant="secondary" className="font-mono font-normal">{name}</Badge>)}{names.length > 3 && <Badge variant="outline">+{names.length - 3}</Badge>}</>}</div></TableCell>
          <TableCell><span className="font-mono font-semibold tabular-nums">{multiplierLabel(group.markup_bps)}</span></TableCell>
          <TableCell className="tabular-nums">{group.user_count}</TableCell>
          <TableCell>{new Date(group.created_at).toLocaleDateString()}</TableCell>
          <TableCell><div className="flex justify-end gap-1"><Button variant="ghost" size="icon" onClick={() => startEdit(group)} title={t("Edit user group")}><Pencil className="size-4" /></Button><Button variant="ghost" size="icon" disabled={group.user_count > 0} onClick={() => setDeleteTarget(group)} title={group.user_count > 0 ? t("Move users out of this group before deleting it.") : t("Delete user group")}><Trash2 className="size-4" /></Button></div></TableCell>
        </TableRow>
      })}</TableBody>
    </Table></div>
    <DataPagination page={currentPage} total={groups.length} loading={loading} onPageChange={setPage} />

    <Dialog open={open} onOpenChange={(next) => { if (!next) closeEditor(); else setOpen(true) }}><DialogContent className="max-w-2xl"><DialogHeader><DialogTitle>{editing ? t("Edit user group") : t("Create user group")}</DialogTitle><DialogDescription>{t("The multiplier is applied after route selling-price rules. Users in this group can call only the selected public model names.")}</DialogDescription></DialogHeader>
      <div className="grid gap-5">
        <div className="grid gap-4 sm:grid-cols-[1fr_180px]"><div className="grid gap-2"><Label htmlFor="group-name">{t("Group name")}</Label><Input id="group-name" value={form.name} onChange={(event) => setForm((current) => ({ ...current, name: event.target.value }))} placeholder={t("e.g. Standard")} autoFocus /></div><div className="grid gap-2"><Label htmlFor="group-multiplier">{t("Price multiplier")}</Label><div className="relative"><Input id="group-multiplier" type="number" min="0.0001" max="100" step="0.01" value={form.multiplier} onChange={(event) => setForm((current) => ({ ...current, multiplier: event.target.value }))} className="pr-8 font-mono" /><span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-sm text-muted-foreground">×</span></div></div></div>
        <div className="grid gap-2"><div className="flex items-end justify-between gap-3"><div><Label>{t("Allowed models")}</Label><p className="mt-1 text-xs text-muted-foreground">{t("No selection means users in this group cannot call any model.")}</p></div><span className="text-xs tabular-nums text-muted-foreground">{form.modelNames.length} {t("selected")}</span></div>
          <div className="rounded-xl border bg-muted/20 p-3"><div className="relative mb-3"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t("Search models…")} className="bg-background pl-9" /></div>
            <div className="grid max-h-72 gap-2 overflow-y-auto pr-1 sm:grid-cols-2">{filteredModels.length === 0 ? <div className="col-span-full py-8 text-center text-sm text-muted-foreground">{t("No matching models.")}</div> : filteredModels.map((item) => {
              const selected = form.modelNames.includes(item.name)
              return <button type="button" key={item.name} onClick={() => toggleModel(item.name)} className={cn("flex min-w-0 items-center gap-3 rounded-lg border bg-background px-3 py-2.5 text-left transition-colors hover:border-primary/40", selected && "border-primary/50 bg-primary/5")}><span className={cn("grid size-5 shrink-0 place-items-center rounded border", selected ? "border-primary bg-primary text-primary-foreground" : "border-input")}><Check className={cn("size-3.5", !selected && "opacity-0")} /></span><span className="min-w-0"><span className="block truncate font-mono text-sm">{item.name}</span>{item.type && <span className="block text-xs text-muted-foreground">{t(modelTypeLabel(item.type))}</span>}</span></button>
            })}</div>
          </div>
        </div>
      </div>
      <DialogFooter><Button variant="outline" onClick={closeEditor}>{t("Cancel")}</Button><Button disabled={!valid || saving} onClick={save}>{saving ? t("Saving…") : t("Save")}</Button></DialogFooter>
    </DialogContent></Dialog>

    <Dialog open={Boolean(deleteTarget)} onOpenChange={(next) => { if (!next) setDeleteTarget(null) }}><DialogContent><DialogHeader><DialogTitle>{t("Delete user group")}</DialogTitle><DialogDescription>{t('Delete user group "{name}"? This action cannot be undone.', { name: deleteTarget?.name ?? "" })}</DialogDescription></DialogHeader><DialogFooter><Button variant="outline" onClick={() => setDeleteTarget(null)}>{t("Cancel")}</Button><Button variant="destructive" disabled={deleting} onClick={remove}>{deleting ? t("Deleting…") : t("Delete")}</Button></DialogFooter></DialogContent></Dialog>
  </div>
}
