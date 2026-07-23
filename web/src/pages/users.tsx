import { useCallback, useEffect, useState } from "react"
import { Plus } from "lucide-react"

import { createUser, listUsers, type User } from "@/lib/api"
import { PAGE_SIZE } from "@/lib/pagination"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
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
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [open, setOpen] = useState(false)
  const [name, setName] = useState("")
  const [password, setPassword] = useState("")
  const [creating, setCreating] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try { setUsers(await listUsers()) }
    catch (err) { toast({ title: t("Failed to load users"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setLoading(false) }
  }, [toast, t])

  useEffect(() => { load() }, [load])

  async function handleCreate() {
    if (!name.trim() || password.length < 8) return
    setCreating(true)
    try {
      await createUser(name.trim(), password)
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
    if (!open) { setName(""); setPassword("") }
  }

  const totalPages = Math.max(1, Math.ceil(users.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleUsers = users.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Users")}</h1><p className="text-muted-foreground">{t("Create sign-in accounts and manage their wallet access.")}</p></div>
      <div className="flex items-center gap-2"><RefreshButton loading={loading} onRefresh={load} /><Button onClick={() => setOpen(true)}><Plus />{t("Add user")}</Button></div>
    </div>
    <div className="data-panel"><Table>
      <TableHeader><TableRow><TableHead>{t("Username")}</TableHead><TableHead>{t("Role")}</TableHead><TableHead>{t("Wallet")}</TableHead><TableHead>{t("Status")}</TableHead><TableHead>{t("Created")}</TableHead></TableRow></TableHeader>
      <TableBody>{loading ? <TableRow><TableCell colSpan={5} className="h-28 text-center text-muted-foreground">{t("Loading users…")}</TableCell></TableRow> : users.length === 0 ? <TableRow><TableCell colSpan={5} className="h-32 text-center text-muted-foreground">{t("No users found.")}</TableCell></TableRow> : visibleUsers.map((user) => <TableRow key={user.id}>
        <TableCell className="font-medium">{user.username}</TableCell><TableCell><Badge variant={user.is_admin ? "outline" : "secondary"}>{user.is_admin ? t("Administrator") : t("User")}</Badge></TableCell>
        <TableCell className="font-mono font-medium tabular-nums">{formatMoney(user.wallet_balance_micro_usd)}</TableCell>
        <TableCell><Badge variant={user.status === 1 ? "default" : "secondary"}>{user.status === 1 ? t("Enabled") : t("Disabled")}</Badge></TableCell>
        <TableCell>{new Date(user.created_at).toLocaleDateString()}</TableCell>
      </TableRow>)}</TableBody>
    </Table></div>
    <DataPagination page={currentPage} total={users.length} loading={loading} onPageChange={setPage} />
    <Dialog open={open} onOpenChange={setDialog}><DialogContent><DialogHeader><DialogTitle>{t("Create user")}</DialogTitle><DialogDescription>{t("Create a login account with its own API keys, logs, and wallet.")}</DialogDescription></DialogHeader>
      <div className="grid gap-4 py-2"><div className="grid gap-2"><Label htmlFor="user-name">{t("Username")}</Label><Input id="user-name" value={name} onChange={(event) => setName(event.target.value)} placeholder="acme_team" autoComplete="off" autoFocus /></div><div className="grid gap-2"><Label htmlFor="user-password">{t("Login password")}</Label><Input id="user-password" type="password" value={password} onChange={(event) => setPassword(event.target.value)} placeholder={t("At least 8 characters")} autoComplete="new-password" /><p className="text-xs text-muted-foreground">{t("Use 8–72 characters.")}</p></div></div>
      <DialogFooter><Button variant="outline" onClick={() => setDialog(false)}>{t("Cancel")}</Button><Button onClick={handleCreate} disabled={creating || !name.trim() || password.length < 8}>{creating ? t("Creating…") : t("Create user")}</Button></DialogFooter>
    </DialogContent></Dialog>
  </div>
}
