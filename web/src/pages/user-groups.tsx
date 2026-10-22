import { useCallback, useEffect, useMemo, useState } from "react"
import { Check, Pencil, Search, Trash2 } from "lucide-react"

import {
  createUserGroup,
  deleteUserGroup,
  listRoutes,
  listUserGroups,
  updateUserGroupDefinition,
  type ModelRoute,
  type UserGroup,
} from "@/lib/api"
import { HoverTip } from "@/components/hover-tip"
import { DataPagination } from "@/components/data-list-controls"
import { UserManagementHeader } from "@/components/user-management-header"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"
import { PAGE_SIZE } from "@/lib/pagination"
import { MODEL_TYPE_OPTIONS } from "@/lib/pricing"
import { cn } from "@/lib/utils"

type GroupForm = { name: string; multiplier: string; allowAll: boolean; isDefault: boolean; modelNames: string[] }
const emptyForm: GroupForm = { name: "", multiplier: "1", allowAll: false, isDefault: false, modelNames: [] }

function multiplierLabel(markupBPS: number) {
  return `${Number((markupBPS / 10_000).toFixed(4))}×`
}

export default function UserGroupsPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [groups, setGroups] = useState<UserGroup[]>([])
  // Groups grant routes: only routes are callable through API keys
  const [routes, setRoutes] = useState<ModelRoute[]>([])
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
      const [nextGroups, nextRoutes] = await Promise.all([listUserGroups(), listRoutes()])
      setGroups(nextGroups)
      setRoutes(nextRoutes)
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

  const typeOrder = (type: string) => MODEL_TYPE_OPTIONS.findIndex((item) => item.value === (type || "chat"))
  const modelTypeLabel = (type: string) => MODEL_TYPE_OPTIONS.find((item) => item.value === (type || "chat"))?.label ?? type
  // Routes ordered by type, then name; allow-list entries that no longer name
  // a route (deleted routes, atomic models from before route-only access) are
  // stale and dropped on save.
  const sortedRoutes = useMemo(() => [...routes].sort((a, b) => typeOrder(a.model_type) - typeOrder(b.model_type) || a.public_model.localeCompare(b.public_model)), [routes])
  const routeByName = useMemo(() => new Map(routes.map((route) => [route.public_model, route])), [routes])
  const staleNames = form.modelNames.filter((name) => !routeByName.has(name))
  const selectedNames = form.modelNames.filter((name) => routeByName.has(name))
  const query = search.trim().toLowerCase()
  const filteredRoutes = sortedRoutes.filter((route) => !query || `${route.public_model} ${route.display_name}`.toLowerCase().includes(query))
  const setFilteredSelected = (on: boolean) => setForm((current) => {
    const names = new Set(current.modelNames.filter((name) => routeByName.has(name)))
    for (const route of filteredRoutes) {
      if (on) names.add(route.public_model)
      else names.delete(route.public_model)
    }
    return { ...current, modelNames: [...names] }
  })

  function startCreate() {
    setEditing(null)
    setForm(emptyForm)
    setSearch("")
    setOpen(true)
  }

  function startEdit(group: UserGroup) {
    setEditing(group)
    setForm({ name: group.name, multiplier: String(group.markup_bps / 10_000), allowAll: group.allow_all_models, isDefault: group.is_default, modelNames: group.models.map((item) => item.model_name) })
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
        model_names: selectedNames,
        allow_all_models: form.allowAll,
        is_default: form.isDefault,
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
    <UserManagementHeader page="groups" loading={loading} onRefresh={load} onCreate={startCreate} />

    <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Name")}</TableHead><TableHead>{t("Allowed models")}</TableHead><TableHead>{t("Price multiplier")}</TableHead><TableHead>{t("Users")}</TableHead><TableHead>{t("Created")}</TableHead><TableHead className="text-right">{t("Actions")}</TableHead></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading user groups…")}</TableCell></TableRow> : groups.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{t("No user groups yet.")}</TableCell></TableRow> : visibleGroups.map((group) => {
        const granted = group.models.map((item) => routeByName.get(item.model_name)).filter((route): route is ModelRoute => Boolean(route))
          .sort((a, b) => typeOrder(a.model_type) - typeOrder(b.model_type) || a.public_model.localeCompare(b.public_model))
        const stale = group.models.length - granted.length
        return <TableRow key={group.id}>
          <TableCell className="font-medium"><span className="inline-flex items-center gap-2">{group.name}{group.is_default && <Badge variant="secondary" title={t("New users join this group by default")}>{t("Default")}</Badge>}</span></TableCell>
          <TableCell>{group.allow_all_models
            ? <span className="inline-flex flex-col"><Badge variant="secondary" className="w-fit">{t("All model routes")}</Badge><span className="mt-0.5 text-xs text-muted-foreground">{t("Includes routes added later")}</span></span>
            : granted.length === 0
            ? <Badge variant="outline" className="text-muted-foreground">{t("No models allowed")}</Badge>
            : <div className="flex items-center gap-2">
              <HoverTip width={360} estimatedHeight={40 + granted.length * 24} trigger={<span className="cursor-help text-sm underline decoration-dotted underline-offset-2">{t("{count} models", { count: granted.length })}</span>}>
                <div className="grid max-h-[60vh] gap-1 overflow-y-auto">
                  {granted.map((route) => <div key={route.id} className="flex items-center justify-between gap-3 text-[13px]">
                    <span className="min-w-0 truncate"><span className="font-mono">{route.public_model}</span>{route.display_name && route.display_name !== route.public_model && <span className="ml-1.5 text-muted-foreground">{route.display_name}</span>}</span>
                    <span className={cn("shrink-0 text-xs", route.status === 1 ? "text-muted-foreground" : "text-destructive")}>{route.status === 1 ? t(modelTypeLabel(route.model_type)) : t("Disabled")}</span>
                  </div>)}
                </div>
              </HoverTip>
              <span className="truncate text-xs text-muted-foreground">{[...new Set(granted.map((route) => t(modelTypeLabel(route.model_type))))].join(" · ")}</span>
            </div>}
            {!group.allow_all_models && stale > 0 && <div className="mt-0.5 text-xs text-amber-700 dark:text-amber-300">{t("{count} stale entries are removed on next save", { count: stale })}</div>}
          </TableCell>
          <TableCell><span className="font-mono font-semibold tabular-nums">{multiplierLabel(group.markup_bps)}</span></TableCell>
          <TableCell className="tabular-nums">{group.user_count}</TableCell>
          <TableCell>{new Date(group.created_at).toLocaleDateString()}</TableCell>
          <TableCell><div className="flex justify-end gap-1"><Button variant="ghost" size="icon" onClick={() => startEdit(group)} title={t("Edit user group")}><Pencil className="size-4" /></Button><Button variant="ghost" size="icon" disabled={group.user_count > 0 || group.is_default} onClick={() => setDeleteTarget(group)} title={group.user_count > 0 ? t("Move users out of this group before deleting it.") : group.is_default ? t("Choose another default group before deleting this one.") : t("Delete user group")}><Trash2 className="size-4" /></Button></div></TableCell>
        </TableRow>
      })}</TableBody>
    </Table></div>
    <DataPagination page={currentPage} total={groups.length} loading={loading} onPageChange={setPage} />

    <Dialog open={open} onOpenChange={(next) => { if (!next) closeEditor(); else setOpen(true) }}><DialogContent className="max-w-2xl"><DialogHeader><DialogTitle>{editing ? t("Edit user group") : t("Create user group")}</DialogTitle><DialogDescription>{t("The multiplier is applied after route selling-price rules. Users in this group can call only the selected public model names.")}</DialogDescription></DialogHeader>
      <div className="grid gap-5">
        <div className="grid gap-4 sm:grid-cols-[1fr_180px]"><div className="grid gap-2"><Label htmlFor="group-name">{t("Group name")}</Label><Input id="group-name" value={form.name} onChange={(event) => setForm((current) => ({ ...current, name: event.target.value }))} placeholder={t("e.g. Standard")} autoFocus /></div><div className="grid gap-2"><Label htmlFor="group-multiplier">{t("Price multiplier")}</Label><div className="relative"><Input id="group-multiplier" type="number" min="0.0001" max="100" step="0.01" value={form.multiplier} onChange={(event) => setForm((current) => ({ ...current, multiplier: event.target.value }))} className="pr-8 font-mono" /><span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-sm text-muted-foreground">×</span></div></div></div>
        <div className="flex items-center justify-between gap-4 rounded-lg border p-3"><div><Label>{t("Default group for new users")}</Label><p className="mt-1 text-xs text-muted-foreground">{editing?.is_default ? t("This is the default group. To change it, turn this on for another group.") : t("Users created without a group, including through the management API, join this group. Only one group can be the default.")}</p></div><Switch checked={form.isDefault} disabled={Boolean(editing?.is_default)} title={editing?.is_default ? t("Make another group the default to change it.") : undefined} onCheckedChange={(on) => setForm((current) => ({ ...current, isDefault: on }))} /></div>
        <div className="flex items-center justify-between gap-4 rounded-lg border p-3"><div><Label>{t("Allow all model routes")}</Label><p className="mt-1 text-xs text-muted-foreground">{t("Users in this group can call every enabled route, including routes added later.")}</p></div><Switch checked={form.allowAll} onCheckedChange={(on) => setForm((current) => ({ ...current, allowAll: on }))} /></div>
        {!form.allowAll && <div className="grid gap-2"><div className="flex items-end justify-between gap-3"><div><Label>{t("Allowed models")}</Label><p className="mt-1 text-xs text-muted-foreground">{t("No selection means users in this group cannot call any model.")}</p></div><span className="text-xs tabular-nums text-muted-foreground">{selectedNames.length} {t("selected")}</span></div>
          {staleNames.length > 0 && <p className="text-xs text-amber-700 dark:text-amber-300">{t("{count} entries no longer name a route and will be removed on save: {names}", { count: staleNames.length, names: staleNames.join(", ") })}</p>}
          <div className="rounded-xl border bg-muted/20 p-3"><div className="mb-3 flex items-center gap-2"><div className="relative flex-1"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={search} onChange={(event) => setSearch(event.target.value)} placeholder={t("Search models…")} className="bg-background pl-9" /></div><Button variant="outline" size="sm" onClick={() => setFilteredSelected(true)} disabled={filteredRoutes.length === 0}>{t("Select all")}</Button><Button variant="ghost" size="sm" onClick={() => setFilteredSelected(false)} disabled={filteredRoutes.length === 0}>{t("Clear")}</Button></div>
            <div className="grid max-h-72 gap-2 overflow-y-auto pr-1 sm:grid-cols-2">{filteredRoutes.length === 0 ? <div className="col-span-full py-8 text-center text-sm text-muted-foreground">{t("No matching models.")}</div> : filteredRoutes.map((route) => {
              const selected = form.modelNames.includes(route.public_model)
              return <button type="button" key={route.id} onClick={() => toggleModel(route.public_model)} className={cn("flex min-w-0 items-center gap-3 rounded-lg border bg-background px-3 py-2.5 text-left transition-colors hover:border-primary/40", selected && "border-primary/50 bg-primary/5")}>
                <span className={cn("grid size-5 shrink-0 place-items-center rounded border", selected ? "border-primary bg-primary text-primary-foreground" : "border-input")}><Check className={cn("size-3.5", !selected && "opacity-0")} /></span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{route.display_name || route.public_model}</span>
                  <span className="block truncate font-mono text-xs text-muted-foreground">{route.public_model}</span>
                </span>
                <span className={cn("shrink-0 text-xs", route.status === 1 ? "text-muted-foreground" : "text-destructive")}>{route.status === 1 ? t(modelTypeLabel(route.model_type)) : t("Disabled")}</span>
              </button>
            })}</div>
          </div>
        </div>}
      </div>
      <DialogFooter><Button variant="outline" onClick={closeEditor}>{t("Cancel")}</Button><Button disabled={!valid || saving} onClick={save}>{saving ? t("Saving…") : t("Save")}</Button></DialogFooter>
    </DialogContent></Dialog>

    <Dialog open={Boolean(deleteTarget)} onOpenChange={(next) => { if (!next) setDeleteTarget(null) }}><DialogContent><DialogHeader><DialogTitle>{t("Delete user group")}</DialogTitle><DialogDescription>{t('Delete user group "{name}"? This action cannot be undone.', { name: deleteTarget?.name ?? "" })}</DialogDescription></DialogHeader><DialogFooter><Button variant="outline" onClick={() => setDeleteTarget(null)}>{t("Cancel")}</Button><Button variant="destructive" disabled={deleting} onClick={remove}>{deleting ? t("Deleting…") : t("Delete")}</Button></DialogFooter></DialogContent></Dialog>
  </div>
}
