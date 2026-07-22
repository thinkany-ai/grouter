import { useState, useEffect } from "react"
import {
  type ApiKey,
  listApiKeys,
  createApiKey,
  updateApiKey,
  deleteApiKey,
  listUsers,
  type User,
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

function formatDate(dateStr: string | null): string {
  if (!dateStr) return "Never"
  return new Date(dateStr).toLocaleDateString("en-US", {
    year: "numeric",
    month: "short",
    day: "numeric",
  })
}

function formatDateTime(dateStr: string): string {
  return new Date(dateStr).toLocaleDateString("en-US", {
    year: "numeric",
    month: "short",
    day: "numeric",
  })
}

function formatMoney(microUSD: number): string {
  return `$${(microUSD / 1_000_000).toFixed(2)}`
}

function formatRelativeTime(dateStr: string | null): string {
  if (!dateStr) return "Never"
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
  return "Just now"
}

function localDateTimeInputMin(): string {
  const now = new Date()
  const local = new Date(now.getTime() - now.getTimezoneOffset() * 60_000)
  return local.toISOString().slice(0, 16)
}

export default function TokensPage() {
  const { toast } = useToast()
  const { t } = useI18n()
  const { user } = useAuth()
  const [tokens, setTokens] = useState<ApiKey[]>([])
  const [users, setUsers] = useState<User[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)

  // Create dialog state
  const [createOpen, setCreateOpen] = useState(false)
  const [createName, setCreateName] = useState("")
  const [createLimit, setCreateLimit] = useState("")
  const [createExpiry, setCreateExpiry] = useState("")
  const [creating, setCreating] = useState(false)

  const [sortKey, setSortKey] = useState<SortKey>("last_used_at")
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
      const [data, nextUsers] = await Promise.all([listApiKeys(), user?.is_admin ? listUsers() : Promise.resolve([])])
      setTokens(data || [])
      setUsers(nextUsers)
    } catch (err) {
      toast({
        title: "Failed to load API keys",
        description: err instanceof Error ? err.message : "Unknown error",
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
      toast({ title: "Invalid spending limit", description: "Enter a positive amount or leave it blank for unlimited usage.", variant: "destructive" })
      return
    }
    setCreating(true)
    try {
      await createApiKey({
        name: createName.trim(),
        limit_micro_usd: Math.round(limitUSD * 1_000_000),
        expired_at: createExpiry ? new Date(createExpiry).toISOString() : null,
      })
      toast({ title: "API key created", description: "New API key has been created successfully." })
      setCreateOpen(false)
      setCreateName("")
      setCreateLimit("")
      setCreateExpiry("")
      await loadTokens()
    } catch (err) {
      toast({
        title: "Failed to create API key",
        description: err instanceof Error ? err.message : "Unknown error",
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
      toast({ title: "API key updated", description: "API key name has been updated." })
      setEditOpen(false)
      setEditToken(null)
      setEditName("")
      await loadTokens()
    } catch (err) {
      toast({
        title: "Failed to update API key",
        description: err instanceof Error ? err.message : "Unknown error",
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
      toast({ title: "API key deleted", description: "API key has been deleted." })
      setDeleteOpen(false)
      setDeleteTarget(null)
      await loadTokens()
    } catch (err) {
      toast({
        title: "Failed to delete API key",
        description: err instanceof Error ? err.message : "Unknown error",
        variant: "destructive",
      })
    } finally {
      setDeleting(false)
    }
  }

  async function handleToggleStatus(token: ApiKey) {
    const newStatus = token.status === 1 ? 0 : 1
    try {
      await updateApiKey(token.id, { status: newStatus })
      toast({
        title: "Status updated",
        description: `API key "${token.name}" is now ${newStatus === 1 ? "enabled" : "disabled"}.`,
      })
      await loadTokens()
    } catch (err) {
      toast({
        title: "Failed to update status",
        description: err instanceof Error ? err.message : "Unknown error",
        variant: "destructive",
      })
    }
  }

  async function handleCopyKey(key: string) {
    try {
      await navigator.clipboard.writeText(key)
      toast({ title: "Copied", description: "API key copied to clipboard." })
    } catch {
      toast({
        title: "Copy failed",
        description: "Unable to copy to clipboard.",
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

  const sortedTokens = [...tokens].sort((a, b) => {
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
            Create API Key
          </Button>
        </div>
      </div>

      <div className="data-panel">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("Name")}</TableHead>
              {user?.is_admin && <TableHead>{t("User")}</TableHead>}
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
                <TableCell colSpan={user?.is_admin ? 9 : 8} className="text-center py-8 text-muted-foreground">
                  Loading...
                </TableCell>
              </TableRow>
            ) : tokens.length === 0 ? (
              <TableRow>
                <TableCell colSpan={user?.is_admin ? 9 : 8} className="text-center py-8 text-muted-foreground">
                  No API keys found. Create one to get started.
                </TableCell>
              </TableRow>
            ) : (
              visibleTokens.map((token) => (
                <TableRow key={token.id}>
                  <TableCell className="font-medium">{token.name}</TableCell>
                  {user?.is_admin && <TableCell>{users.find((item) => item.id === token.user_id)?.name ?? `User #${token.user_id}`}</TableCell>}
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
                    <Badge
                      variant={token.status === 1 ? "default" : "secondary"}
                      className="cursor-pointer"
                      onClick={() => handleToggleStatus(token)}
                    >
                      {token.status === 1 ? "Enabled" : "Disabled"}
                    </Badge>
                  </TableCell>
                  <TableCell className="whitespace-nowrap font-mono text-sm tabular-nums">
                    {formatMoney(token.spent_micro_usd)} / {token.limit_micro_usd > 0 ? formatMoney(token.limit_micro_usd) : "Unlimited"}
                  </TableCell>
                  <TableCell>{formatDate(token.expired_at)}</TableCell>
                  <TableCell>{formatDateTime(token.created_at)}</TableCell>
                  <TableCell title={token.last_used_at ? new Date(token.last_used_at).toLocaleString() : undefined} className="whitespace-nowrap">
                    {formatRelativeTime(token.last_used_at)}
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
            <DialogTitle>Create API Key</DialogTitle>
            <DialogDescription>
              Create a key for {user?.username ?? "your account"}. The token will be generated automatically.
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-4">
            <div className="grid gap-2">
              <Label htmlFor="create-name">Name</Label>
              <Input
                id="create-name"
                placeholder="e.g. Production app"
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                autoFocus
                onKeyDown={(e) => {
                  if (e.key === "Enter") handleCreate()
                }}
              />
            </div>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <div className="grid gap-2">
                <Label htmlFor="create-limit">Spending limit (USD)</Label>
                <Input
                  id="create-limit"
                  type="number"
                  min="0"
                  step="0.01"
                  inputMode="decimal"
                  placeholder="Unlimited"
                  value={createLimit}
                  onChange={(e) => setCreateLimit(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">Leave blank for unlimited usage.</p>
              </div>
              <div className="grid gap-2">
                <Label htmlFor="create-expiry">Expires</Label>
                <Input
                  id="create-expiry"
                  type="datetime-local"
                  min={localDateTimeInputMin()}
                  value={createExpiry}
                  onChange={(e) => setCreateExpiry(e.target.value)}
                />
                <p className="text-xs text-muted-foreground">Leave blank to never expire.</p>
              </div>
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>
              Cancel
            </Button>
            <Button onClick={handleCreate} disabled={creating || !createName.trim()}>
              {creating ? "Creating..." : "Create"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Edit Dialog */}
      <Dialog open={editOpen} onOpenChange={setEditOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Edit API Key</DialogTitle>
            <DialogDescription>
              Update the token name.
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 py-4">
            <div className="grid gap-2">
              <Label htmlFor="edit-name">Name</Label>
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
              Cancel
            </Button>
            <Button onClick={handleEdit} disabled={editing || !editName.trim()}>
              {editing ? "Saving..." : "Save"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete API Key</DialogTitle>
            <DialogDescription>
              Are you sure you want to delete token "{deleteTarget?.name}"? This action cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteOpen(false)}>
              Cancel
            </Button>
            <Button variant="destructive" onClick={handleDelete} disabled={deleting}>
              {deleting ? "Deleting..." : "Delete"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
