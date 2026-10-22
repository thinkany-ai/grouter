import { useState, useEffect } from "react"
import {
  type ApiKey,
  type ApiKeyScope,
  listApiKeys,
  createApiKey,
  updateApiKey,
  deleteApiKey,
} from "@/lib/api"
import { useAuth } from "@/lib/auth"
import { useI18n } from "@/lib/i18n"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Table,
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from "@/components/ui/table"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogFooter,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog"
import { Badge } from "@/components/ui/badge"
import { Switch } from "@/components/ui/switch"
import { FilterTabs } from "@/components/filter-tabs"
import { toggleInSet } from "@/lib/connectivity"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { PAGE_SIZE } from "@/lib/pagination"
import { useToast } from "@/components/ui/toast"
import { ArrowDown, ArrowUp, ArrowUpDown, Plus, Copy, Pencil, Trash2 } from "lucide-react"

type SortKey = "last_used_at" | "created_at"
type SortDirection = "asc" | "desc"

function maskKey(key: string): string {
  if (key.length <= 8) return key
  return `${key.slice(0, 5)}...${key.slice(-3)}`
}

function formatDate(dateStr: string): string {
  return new Date(dateStr).toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
  })
}

function formatDateTime(dateStr: string): string {
  return new Date(dateStr).toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
  })
}

function formatMoney(microUSD: number): string {
  return `$${(microUSD / 1_000_000).toFixed(2)}`
}

function formatRelativeTime(dateStr: string, justNowLabel: string): string {
  const elapsedSeconds = (new Date(dateStr).getTime() - Date.now()) / 1000
  const units: Array<[Intl.RelativeTimeFormatUnit, number]> = [
    ["year", 31_536_000],
    ["month", 2_592_000],
    ["day", 86_400],
    ["hour", 3_600],
    ["minute", 60],
  ]
  for (const [unit, seconds] of units) {
    if (Math.abs(elapsedSeconds) >= seconds) {
      return new Intl.RelativeTimeFormat(undefined, { numeric: "auto" }).format(
        Math.round(elapsedSeconds / seconds),
        unit
      )
    }
  }
  return justNowLabel
}

function localDateTimeInputMin(): string {
  const now = new Date()
  const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000)
  return local.toISOString().slice(0, 16)
}

const SCOPE_LABELS: Record<ApiKeyScope, string> = { inference: "Model access", management: "Account management", admin: "User management" }

export default function TokensPage() {
  const { toast } = useToast()
  const { t } = useI18n()
  // Expiry is judged against page-load time; a reload refreshes it
  const [now] = useState(() => Date.now())
  const { user } = useAuth()
  const [tokens, setTokens] = useState<ApiKey[]>([])
  const [scopeFilter, setScopeFilter] = useState<"all" | ApiKeyScope>("all")
  const [togglingIds, setTogglingIds] = useState<Set<number>>(new Set())
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)

  // Create dialog state
  const [createOpen, setCreateOpen] = useState(false)
  const [createName, setCreateName] = useState("")
  const [createLimit, setCreateLimit] = useState("")
  const [createExpiry, setCreateExpiry] = useState("")
  const [createScope, setCreateScope] = useState<ApiKeyScope>("inference")
  const [creating, setCreating] = useState(false)

  const [sortKey, setSortKey] = useState<SortKey>("created_at")
  const [sortDirection, setSortDirection] = useState<SortDirection>("desc")

  // Edit dialog state
  const [editOpen, setEditOpen] = useState(false)
  const [editToken, setEditToken] = useState<ApiKey | null>(null)
  const [editName, setEditName] = useState("")
  const [editing, setEditing] = useState(false)

  // Delete dialog state
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<ApiKey | null>(null)
  const [deleting, setDeleting] = useState(false)

  async function loadTokens() {
    try {
      setLoading(true)
      const data = await listApiKeys()
      setTokens(data || [])
    } catch (err) {
      toast({
        title: t("Failed to load API keys"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    loadTokens()
  }, [user])

  async function handleCreate() {
    if (!createName.trim()) return
    const limitUSD = createLimit === "" ? 0 : Number(createLimit)
    if (!Number.isFinite(limitUSD) || limitUSD < 0) {
      toast({ title: t("Invalid spending limit"), description: t("Enter a positive amount or leave it blank for unlimited usage."), variant: "destructive" })
      return
    }
    setCreating(true)
    try {
      await createApiKey({
        name: createName.trim(),
        limit_micro_usd: createScope === "inference" ? Math.round(limitUSD * 1_000_000) : 0,
        expired_at: createExpiry ? new Date(createExpiry).toISOString() : null,
        scope: createScope,
      })
      toast({ title: t("API key created"), description: t("New API key has been created successfully.") })
      setCreateOpen(false)
      setCreateName("")
      setCreateLimit("")
      setCreateExpiry("")
      setCreateScope("inference")
      // Show the new key where it lands: first row of the newest-first view
      setSortKey("created_at")
      setSortDirection("desc")
      setPage(1)
      await loadTokens()
    } catch (err) {
      toast({
        title: t("Failed to create API key"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setCreating(false)
    }
  }

  async function handleEdit() {
    if (!editToken || !editName.trim()) return
    setEditing(true)
    try {
      await updateApiKey(editToken.id, { name: editName.trim() })
      toast({ title: t("API key updated"), description: t("API key name has been updated.") })
      setEditOpen(false)
      setEditToken(null)
      setEditName("")
      await loadTokens()
    } catch (err) {
      toast({
        title: t("Failed to update API key"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setEditing(false)
    }
  }

  async function handleDelete() {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      await deleteApiKey(deleteTarget.id)
      toast({ title: t("API key deleted"), description: t("API key has been deleted.") })
      setDeleteOpen(false)
      setDeleteTarget(null)
      await loadTokens()
    } catch (err) {
      toast({
        title: t("Failed to delete API key"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setDeleting(false)
    }
  }

  // Flip the switch immediately and roll back if the update fails, without
  // reloading the list
  async function handleToggleStatus(token: ApiKey) {
    const newStatus = token.status === 1 ? 0 : 1
    const setStatus = (status: number) => setTokens((list) => list.map((item) => item.id === token.id ? { ...item, status } : item))
    setStatus(newStatus)
    setTogglingIds((ids) => toggleInSet(ids, token.id, true))
    try {
      await updateApiKey(token.id, { status: newStatus })
      toast({
        title: t("Status updated"),
        description: newStatus === 1 ? t('API key "{name}" is now enabled.', { name: token.name }) : t('API key "{name}" is now disabled.', { name: token.name }),
      })
    } catch (err) {
      setStatus(token.status)
      toast({
        title: t("Failed to update status"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setTogglingIds((ids) => toggleInSet(ids, token.id, false))
    }
  }

  async function handleCopyKey(key: string) {
    try {
      await navigator.clipboard.writeText(key)
      toast({ title: t("Copied"), description: t("API key copied to clipboard.") })
    } catch {
      toast({
        title: t("Copy failed"),
        description: t("Unable to copy to clipboard."),
        variant: "destructive",
      })
    }
  }

  function openEditDialog(token: ApiKey) {
    setEditToken(token)
    setEditName(token.name)
    setEditOpen(true)
  }

  function openDeleteDialog(token: ApiKey) {
    setDeleteTarget(token)
    setDeleteOpen(true)
  }

  function toggleSort(key: SortKey) {
    setPage(1)
    if (sortKey === key) {
      setSortDirection((current) => current === "desc" ? "asc" : "desc")
    } else {
      setSortKey(key)
      setSortDirection("desc")
    }
  }

  function sortIcon(key: SortKey) {
    if (sortKey !== key) return <ArrowUpDown className="h-3.5 w-3.5 opacity-45" />
    return sortDirection === "desc"
      ? <ArrowDown className="h-3.5 w-3.5" />
      : <ArrowUp className="h-3.5 w-3.5" />
  }

  // Only key types the user actually has get a tab
  const scopeTabs = (["inference", "management", "admin"] as const).filter((scope) => tokens.some((token) => (token.scope || "inference") === scope))
  const filteredTokens = scopeFilter === "all" ? tokens : tokens.filter((token) => (token.scope || "inference") === scopeFilter)
  const sortedTokens = [...filteredTokens].sort((a, b) => {
    const aValue = a[sortKey] ? new Date(a[sortKey] as string).getTime() : null
    const bValue = b[sortKey] ? new Date(b[sortKey] as string).getTime() : null
    if (aValue === null && bValue === null) {
      return new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
    }
    if (aValue === null) return 1
    if (bValue === null) return -1
    const result = aValue - bValue
    return sortDirection === "asc" ? result : -result
  })
  const totalPages = Math.max(1, Math.ceil(sortedTokens.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleTokens = sortedTokens.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">{t("API Keys")}</h1>
          <p className="text-muted-foreground">
            {t("Manage API keys for accessing the router.")}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <RefreshButton loading={loading} onRefresh={loadTokens} />
          <Button onClick={() => setCreateOpen(true)}>
            <Plus className="mr-2 h-4 w-4" />
            {t("Create API Key")}
          </Button>
        </div>
      </div>

      {scopeTabs.length > 1 && <FilterTabs
        value={scopeFilter}
        onChange={(value) => { setScopeFilter(value); setPage(1) }}
        label="Key type"
        options={[{ value: "all", label: "All" }, ...scopeTabs.map((scope) => ({ value: scope, label: SCOPE_LABELS[scope] }))]}
      />}
      <div className="data-panel">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("Name")}</TableHead>
              <TableHead>{t("Key")}</TableHead>
              <TableHead>{t("Status")}</TableHead>
              <TableHead>{t("Usage")}</TableHead>
              <TableHead>{t("Expires")}</TableHead>
              <TableHead>
                <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort("created_at")}>
                  {t("Created")} {sortIcon("created_at")}
                </button>
              </TableHead>
              <TableHead>
                <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort("last_used_at")}>
                  {t("Last used")} {sortIcon("last_used_at")}
                </button>
              </TableHead>
              <TableHead className="text-right">{t("Actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell colSpan={8} className="text-center py-8 text-muted-foreground">
                  {t("Loading…")}
                </TableCell>
              </TableRow>
            ) : tokens.length === 0 ? (
              <TableRow>
                <TableCell colSpan={8} className="text-center py-8 text-muted-foreground">
                  {t("No API keys found. Create one to get started.")}
                </TableCell>
              </TableRow>
            ) : (
              visibleTokens.map((token) => (
                <TableRow key={token.id}>
                  <TableCell className="font-medium">
                    <div className="flex items-center gap-2">
                      {token.name}
                      {token.scope === "management" && <Badge variant="outline">{t("Account management")}</Badge>}
                      {token.scope === "admin" && <Badge variant="outline">{t("User management")}</Badge>}
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-2">
                      <code className="text-sm text-muted-foreground">
                        {maskKey(token.key)}
                      </code>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="h-7 w-7 p-0"
                        onClick={() => handleCopyKey(token.key)}
                      >
                        <Copy className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  </TableCell>
                  <TableCell>
                    {token.expired_at && new Date(token.expired_at).getTime() <= now
                      // Expiry overrides the switch: toggling cannot make the key usable again
                      ? <Badge variant="destructive" title={t("This API key has expired and can no longer authenticate requests.")}>{t("Expired")}</Badge>
                      : <Switch
                          checked={token.status === 1}
                          disabled={togglingIds.has(token.id)}
                          onCheckedChange={() => handleToggleStatus(token)}
                          aria-label={token.status === 1 ? t("Enabled") : t("Disabled")}
                          title={token.status === 1 ? t("Enabled") : t("Disabled")}
                        />}
                  </TableCell>
                  <TableCell className="whitespace-nowrap font-mono text-sm tabular-nums">
                    {formatMoney(token.spent_micro_usd)} / {token.limit_micro_usd > 0 ? formatMoney(token.limit_micro_usd) : t("Unlimited")}
                  </TableCell>
                  <TableCell>{token.expired_at ? formatDate(token.expired_at) : t("Never")}</TableCell>
                  <TableCell>{formatDateTime(token.created_at)}</TableCell>
                  <TableCell title={token.last_used_at ? new Date(token.last_used_at).toLocaleString() : undefined} className="whitespace-nowrap">
                    {token.last_used_at ? formatRelativeTime(token.last_used_at, t("Just now")) : t("Never")}
                  </TableCell>
                  <TableCell className="text-right">
                    <div className="flex items-center justify-end gap-1">
                      <Button
                        variant="ghost"
                        size="sm"
                        className="h-8 w-8 p-0"
                        onClick={() => openEditDialog(token)}
                      >
                        <Pencil className="h-4 w-4" />
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        className="h-8 w-8 p-0 text-destructive hover:text-destructive"
                        onClick={() => openDeleteDialog(token)}
                      >
                        <Trash2 className="h-4 w-4" />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>

      <DataPagination page={currentPage} total={sortedTokens.length} loading={loading} onPageChange={setPage} />

      {/* Create Dialog */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Create API Key")}</DialogTitle>
            <DialogDescription>
              {t("Create a key for {name}. The token will be generated automatically.", { name: user?.username ?? t("your account") })}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-4">
            <div className="grid gap-2">
              <Label htmlFor="create-name">{t("Name")}</Label>
              <Input
                id="create-name"
                placeholder={t("e.g. Production app")}
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                autoFocus
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleCreate()
                }}
              />
            </div>
            <div className="grid gap-2">
              <Label>{t("Key type")}</Label>
              <div className="flex w-fit items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label={t("Key type")}>
                {([["inference", "Model access"], ["management", "Account management"], ...(user?.is_admin ? [["admin", "User management"]] as const : [])] as const).map(([value, label]) => (
                  <button
                    key={value}
                    type="button"
                    role="tab"
                    aria-selected={createScope === value}
                    onClick={() => setCreateScope(value)}
                    className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${createScope === value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}
                  >
                    {t(label)}
                  </button>
                ))}
              </div>
              <p className="text-xs text-muted-foreground">
                {createScope === "inference"
                  ? t("Calls the model endpoints under /api/v1. It cannot manage your account.")
                  : createScope === "management"
                  ? t("Manages your API keys, wallet and request logs through the account API. It cannot call models.")
                  : t("Manages every user through /api/admin: create users, issue their keys, credit wallets, read usage. Keep it on your servers only; it stops working if you lose the administrator role.")}
              </p>
            </div>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              {createScope === "inference" && <div className="grid gap-2">
                <Label htmlFor="create-limit">{t("Spending limit (USD)")}</Label>
                <Input
                  id="create-limit"
                  type="number"
                  min="0"
                  step="0.01"
                  inputMode="decimal"
                  placeholder={t("Unlimited")}
                  value={createLimit}
                  onChange={(e) => setCreateLimit(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">{t("Leave blank for unlimited usage.")}</p>
              </div>}
              <div className="grid gap-2">
                <Label htmlFor="create-expiry">{t("Expires")}</Label>
                <Input
                  id="create-expiry"
                  type="datetime-local"
                  min={localDateTimeInputMin()}
                  value={createExpiry}
                  onChange={(e) => setCreateExpiry(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">{t("Leave blank to never expire.")}</p>
              </div>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>
              {t("Cancel")}
            </Button>
            <Button onClick={handleCreate} disabled={creating || !createName.trim()}>
              {creating ? t("Creating…") : t("Create")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Edit Dialog */}
      <Dialog open={editOpen} onOpenChange={setEditOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Edit API Key")}</DialogTitle>
            <DialogDescription>
              {t("Update the token name.")}
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-4">
            <div className="grid gap-2">
              <Label htmlFor="edit-name">{t("Name")}</Label>
              <Input
                id="edit-name"
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleEdit()
                }}
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setEditOpen(false)}>
              {t("Cancel")}
            </Button>
            <Button onClick={handleEdit} disabled={editing || !editName.trim()}>
              {editing ? t("Saving…") : t("Save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Delete API Key")}</DialogTitle>
            <DialogDescription>
              {t('Are you sure you want to delete "{name}"? This action cannot be undone.', { name: deleteTarget?.name ?? "" })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteOpen(false)}>
              {t("Cancel")}
            </Button>
            <Button variant="destructive" onClick={handleDelete} disabled={deleting}>
              {deleting ? t("Deleting…") : t("Delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
