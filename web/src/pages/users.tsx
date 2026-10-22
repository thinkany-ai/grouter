import { useCallback, useEffect, useState } from "react"
import { createUser, listUserGroups, listUsers, updateUserGroup, updateUserRole, type User, type UserGroup } from "@/lib/api"
import { useAuth } from "@/lib/auth"
import { PAGE_SIZE } from "@/lib/pagination"
import { DataPagination } from "@/components/data-list-controls"
import { UserManagementHeader } from "@/components/user-management-header"
import { FilterTabs } from "@/components/filter-tabs"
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

// UserOrigin shows how an account was created: by an administrator in the
// console, through the management API (with the user-management key, or the
// static admin.token), or by the system at first launch.
function UserOrigin({ user }: { user: User }) {
  const { t } = useI18n()
  if (!user.created_via) return <span className="text-muted-foreground">—</span>
  if (user.created_via === "system") return <span className="text-sm text-muted-foreground">{t("System")}</span>
  const via = user.created_via === "console" ? t("Console") : t("Management API")
  const who = user.created_via === "console"
    ? user.created_by_username || (user.created_by_user_id ? `#${user.created_by_user_id}` : "")
    : user.created_by_api_key_id ? user.created_by_api_key_name || `${t("API Key")} #${user.created_by_api_key_id}` : "admin.token"
  const title = user.created_via === "api" && user.created_by_username ? t("Key owner: {name}", { name: user.created_by_username }) : undefined
  return <div className="text-sm" title={title}>
    <div>{via}</div>
    {who && <div className={`text-xs text-muted-foreground ${user.created_via === "api" ? "font-mono" : ""}`}>{who}</div>}
  </div>
}

export default function UsersPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [users, setUsers] = useState<User[]>([])
  const [groups, setGroups] = useState<UserGroup[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [roleFilter, setRoleFilter] = useState<"all" | "admin" | "user">("all")
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [password, setPassword] = useState("")
  const [groupID, setGroupID] = useState("")
  const [role, setRole] = useState<"user" | "admin">("user")
  const { user: currentUser } = useAuth()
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
      await createUser(name.trim(), password, groupID ? Number(groupID) : null, role === "admin")
      setName("")
      setPassword("")
      setOpen(false)
      toast({ title: t("User created"), description: t("{name} can now sign in.", { name: name.trim() }) })
      await load()
    } catch (err) {
      toast({ title: t("Failed to create user"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally { setCreating(false) }
  }

  function setDialog(open: boolean) {
    setOpen(open)
    if (!open) { setName(""); setPassword(""); setGroupID("") }
  }

  async function handleGroupChange(user: User, value: string) {
    if (!value) return
    const nextGroupID = Number(value)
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

  async function handleRoleChange(user: User, value: string) {
    const isAdmin = value === "admin"
    if (isAdmin === user.is_admin) return
    setUpdatingUserID(user.id)
    try {
      const updated = await updateUserRole(user.id, isAdmin)
      setUsers((current) => current.map((item) => item.id === user.id ? { ...item, ...updated } : item))
      toast({ title: t("Role updated") })
    } catch (err) {
      toast({ title: t("Failed to update role"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setUpdatingUserID(null)
    }
  }

  const filteredUsers = roleFilter === "all" ? users : users.filter((user) => user.is_admin === (roleFilter === "admin"))
  const totalPages = Math.max(1, Math.ceil(filteredUsers.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleUsers = filteredUsers.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)
  const groupOptions = [
    ...groups.map((group) => ({ value: String(group.id), label: group.name })),
  ]

  return <div className="space-y-6">
    <UserManagementHeader page="users" loading={loading} onRefresh={load} onCreate={() => {
      // New users start in the default group; the admin can still change it
      setGroupID(String(groups.find((group) => group.is_default)?.id ?? ""))
      setRole("user")
      setOpen(true)
    }} />
    <FilterTabs value={roleFilter} onChange={(value) => { setRoleFilter(value); setPage(1) }} label="Role" options={[{ value: "all", label: "All" }, { value: "admin", label: "Administrator" }, { value: "user", label: "User" }]} />
    <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Username")}</TableHead><TableHead>{t("Role")}</TableHead><TableHead>{t("User Group")}</TableHead><TableHead>{t("Wallet")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead>{t("Created by")}</TableHead><TableHead>{t("Created")}</TableHead></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={7} className="h-28 text-center text-muted-foreground">{t("Loading users…")}</TableCell></TableRow> : filteredUsers.length === 0 ? <TableRow><TableCell colSpan={7} className="h-32 text-center text-muted-foreground">{t("No users found.")}</TableCell></TableRow> : visibleUsers.map((user) => <TableRow key={user.id}>
        <TableCell className="font-medium">{user.username}</TableCell><TableCell>{user.id === currentUser?.id
          // Changing your own role could lock you out of the console
          ? <Badge variant={user.is_admin ? "outline" : "secondary"} title={t("You cannot change your own role.")}>{user.is_admin ? t("Administrator") : t("User")}</Badge>
          : <Select value={user.is_admin ? "admin" : "user"} onValueChange={(value) => void handleRoleChange(user, String(value))} disabled={updatingUserID === user.id} items={[{ value: "user", label: t("User") }, { value: "admin", label: t("Administrator") }]}><SelectTrigger className="w-28"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="user">{t("User")}</SelectItem><SelectItem value="admin">{t("Administrator")}</SelectItem></SelectContent></Select>}</TableCell>
        <TableCell><Select value={user.user_group_id ? String(user.user_group_id) : ""} onValueChange={(value) => void handleGroupChange(user, String(value))} disabled={updatingUserID === user.id} items={groupOptions}><SelectTrigger className="w-44"><SelectValue /></SelectTrigger><SelectContent>{groups.map((group) => <SelectItem key={group.id} value={String(group.id)}>{group.name}</SelectItem>)}</SelectContent></Select></TableCell>
        <TableCell className="font-mono font-medium tabular-nums">{formatMoney(user.wallet_balance_micro_usd)}</TableCell>
        <TableCell><Badge variant={user.status === 1 ? "default" : "secondary"}>{user.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell><UserOrigin user={user} /></TableCell>
        <TableCell>{new Date(user.created_at).toLocaleDateString()}</TableCell>
      </TableRow>)}</TableBody>
    </Table></div>
    <DataPagination page={currentPage} total={filteredUsers.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setDialog}><DialogContent><DialogHeader><DialogTitle>{t("Create user")}</DialogTitle><DialogDescription>{t("Create a login account with its own API keys, logs, and wallet.")}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2"><div className="grid gap-2"><Label htmlFor="user-name">{t("Username")}</Label><Input id="user-name" value={name} onChange={(event) => setName(event.target.value)} placeholder="acme_team" autoComplete="off" autoFocus /></div><div className="grid gap-2"><Label htmlFor="user-password">{t("Login password")}</Label><Input id="user-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder={t("At least 6 characters")} autoComplete="new-password" /><p className="text-xs text-muted-foreground">{t("Use 6–72 characters.")}</p></div><div className="grid gap-2"><Label>{t("User Group")}</Label><Select value={groupID} onValueChange={(value) => setGroupID(String(value))} items={groupOptions}><SelectTrigger className="w-full"><SelectValue /></SelectTrigger><SelectContent>{groups.map((group) => <SelectItem key={group.id} value={String(group.id)}>{group.name}</SelectItem>)}</SelectContent></Select><p className="text-xs text-muted-foreground">{t("A group limits available models and applies its price multiplier.")}</p></div><div className="grid gap-2"><Label>{t("Role")}</Label><Select value={role} onValueChange={(value) => setRole(value === "admin" ? "admin" : "user")} items={[{ value: "user", label: t("User") }, { value: "admin", label: t("Administrator") }]}><SelectTrigger className="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="user">{t("User")}</SelectItem><SelectItem value="admin">{t("Administrator")}</SelectItem></SelectContent></Select><p className="text-xs text-muted-foreground">{role === "admin" ? t("Administrators manage providers, models, routes, users and billing, and can create user-management API keys.") : t("Users call models and manage their own keys, wallet and logs.")}</p></div></div>
      <DialogFooter><Button variant="outline" onClick={() => setDialog(false)}>{t("Cancel")}</Button><Button onClick={handleCreate} disabled={creating || !name.trim() || password.length < 6}>{creating ? t("Creating…") : t("Create user")}</Button></DialogFooter>
    </DialogContent></Dialog>
  </div>
}
