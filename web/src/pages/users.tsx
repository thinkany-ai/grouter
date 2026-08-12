import { useCallback, useEffect, useState } from "react"
import { Plus } from "lucide-react"

import { createUser, listUserGroups, listUsers, updateUserGroup, type User, type UserGroup } from "@/lib/api"
import { PAGE_SIZE } from "@/lib/pagination"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

function formatMoney(value: number): string {
  return `$${(value / 1_000_000).toFixed(2)}`
}

export default function UsersPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [users, setUsers] = useState<User[]>([])
  const [groups, setGroups] = useState<UserGroup[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [password, setPassword] = useState("")
  const [groupID, setGroupID] = useState("none")
  const [creating, setCreating] = useState(false)
  const [updatingUserID, setUpdatingUserID] = useState<number | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try { const [nextUsers, nextGroups] = await Promise.all([listUsers(), listUserGroups()]); setUsers(nextUsers); setGroups(nextGroups) }
    catch (err) { toast({ title: t("Failed to load users"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setLoading(false) }
  }, [toast, t])

  useEffect(() => {
    const timeout = window.setTimeout(() => { void load() }, 0)
    return () => window.clearTimeout(timeout)
  }, [load])

  async function handleCreate() {
    if (!name.trim() || password.length < 6) return
    setCreating(true)
    try {
      await createUser(name.trim(), password, groupID === "none" ? null : Number(groupID))
      setName("")
      setPassword("")
      setGroupID("none")
      setOpen(false)
      toast({ title: t("User created"), description: t("{name} can now sign in.", { name: name.trim() }) })
      await load()
    } catch (err) {
      toast({ title: t("Failed to create user"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally { setCreating(false) }
  }

  function setDialog(open: boolean) {
    setOpen(open)
    if (!open) { setName(""); setPassword(""); setGroupID("none") }
  }

  async function handleGroupChange(user: User, value: string) {
    const nextGroupID = value === "none" ? null : Number(value)
    setUpdatingUserID(user.id)
    try {
      const updated = await updateUserGroup(user.id, nextGroupID)
      setUsers((current) => current.map((item) => item.id === user.id ? { ...item, ...updated } : item))
      toast({ title: t("User group updated") })
      const previousID = user.user_group_id
      if (previousID !== nextGroupID) {
        setGroups((current) => current.map((group) => ({
          ...group,
          user_count: group.user_count + (group.id === nextGroupID ? 1 : 0) - (group.id === previousID ? 1 : 0),
        })))
      }
    } catch (err) {
      toast({ title: t("Failed to update user group"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally { setUpdatingUserID(null) }
  }

  const totalPages = Math.max(1, Math.ceil(users.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleUsers = users.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)
  const groupOptions = [
    { value: "none", label: t("Unrestricted") },
    ...groups.map((group) => ({ value: String(group.id), label: group.name })),
  ]

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Users")}</h1><p className="text-muted-foreground">{t("Create sign-in accounts and manage their wallet access.")}</p></div>
      <div className="flex items-center gap-2"><RefreshButton loading={loading} onRefresh={load} /><Button onClick={() => setOpen(true)}><Plus />{t("Add user")}</Button></div>
    </div>
    <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Username")}</TableHead><TableHead>{t("Role")}</TableHead><TableHead>{t("User Group")}</TableHead><TableHead>{t("Wallet")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead>{t("Created")}</TableHead></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading users…")}</TableCell></TableRow> : users.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{t("No users found.")}</TableCell></TableRow> : visibleUsers.map((user) => <TableRow key={user.id}>
        <TableCell className="font-medium">{user.username}</TableCell><TableCell><Badge variant={user.is_admin ? "outline" : "secondary"}>{user.is_admin ? t("Administrator") : t("User")}</Badge></TableCell>
        <TableCell><Select value={user.user_group_id ? String(user.user_group_id) : "none"} onValueChange={(value) => void handleGroupChange(user, String(value))} disabled={updatingUserID === user.id} items={groupOptions}><SelectTrigger className="w-44"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="none">{t("Unrestricted")}</SelectItem>{groups.map((group) => <SelectItem key={group.id} value={String(group.id)}>{group.name}</SelectItem>)}</SelectContent></Select></TableCell>
        <TableCell className="font-mono font-medium tabular-nums">{formatMoney(user.wallet_balance_micro_usd)}</TableCell>
        <TableCell><Badge variant={user.status === 1 ? "default" : "secondary"}>{user.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell>{new Date(user.created_at).toLocaleDateString()}</TableCell>
      </TableRow>)}</TableBody>
    </Table></div>
    <DataPagination page={currentPage} total={users.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setDialog}><DialogContent><DialogHeader><DialogTitle>{t("Create user")}</DialogTitle><DialogDescription>{t("Create a login account with its own API keys, logs, and wallet.")}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2"><div className="grid gap-2"><Label htmlFor="user-name">{t("Username")}</Label><Input id="user-name" value={name} onChange={(event) => setName(event.target.value)} placeholder="acme_team" autoComplete="off" autoFocus /></div><div className="grid gap-2"><Label htmlFor="user-password">{t("Login password")}</Label><Input id="user-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder={t("At least 6 characters")} autoComplete="new-password" /><p className="text-xs text-muted-foreground">{t("Use 6–72 characters.")}</p></div><div className="grid gap-2"><Label>{t("User Group")}</Label><Select value={groupID} onValueChange={(value) => setGroupID(String(value))} items={groupOptions}><SelectTrigger className="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="none">{t("Unrestricted")}</SelectItem>{groups.map((group) => <SelectItem key={group.id} value={String(group.id)}>{group.name}</SelectItem>)}</SelectContent></Select><p className="text-xs text-muted-foreground">{t("A group limits available models and applies its price multiplier.")}</p></div></div>
      <DialogFooter><Button variant="outline" onClick={() => setDialog(false)}>{t("Cancel")}</Button><Button onClick={handleCreate} disabled={creating || !name.trim() || password.length < 6}>{creating ? t("Creating…") : t("Create user")}</Button></DialogFooter>
    </DialogContent></Dialog>
  </div>
}
