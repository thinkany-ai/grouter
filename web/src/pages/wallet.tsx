import { useCallback, useEffect, useState } from "react"
import { Plus, Ticket } from "lucide-react"

import { creditUser, getMyWallet, getUserWallet, listUsers, redeemWallet, type User, type Wallet, type WalletActivityFilter, type WalletTransaction } from "@/lib/api"
import { useAuth } from "@/lib/auth"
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

const moneyFormatter = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 6 })
const formatMoney = (value: number) => moneyFormatter.format(value / 1_000_000)
const transactionLabel = (type: WalletTransaction["type"]) => type === "usage" ? "API usage" : type === "redemption" ? "Redemption" : "Admin credit"

export default function WalletPage() {
  const { user: currentUser } = useAuth()
  const { t } = useI18n()
  const { toast } = useToast()
  const [users, setUsers] = useState<User[]>([])
  const [selectedUserID, setSelectedUserID] = useState("")
  const [wallet, setWallet] = useState<Wallet | null>(null)
  const [transactions, setTransactions] = useState<WalletTransaction[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [activityFilter, setActivityFilter] = useState<WalletActivityFilter>("all")
  const [loading, setLoading] = useState(true)
  const [creditOpen, setCreditOpen] = useState(false)
  const [redeemOpen, setRedeemOpen] = useState(false)
  const [amount, setAmount] = useState("")
  const [note, setNote] = useState("")
  const [code, setCode] = useState("")
  const [submitting, setSubmitting] = useState(false)

  const loadWallet = useCallback(async (userID: number, nextPage: number, filter: WalletActivityFilter) => {
    setLoading(true)
    try {
      const result = currentUser?.is_admin
        ? await getUserWallet(userID, PAGE_SIZE, (nextPage - 1) * PAGE_SIZE, filter)
        : await getMyWallet(PAGE_SIZE, (nextPage - 1) * PAGE_SIZE, filter)
      setWallet(result.data); setTransactions(result.transactions ?? []); setTotal(result.total ?? 0); setPage(nextPage)
    } catch (err) {
      toast({ title: "Failed to load wallet", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" })
    } finally { setLoading(false) }
  }, [currentUser?.is_admin, toast])

  useEffect(() => {
    if (!currentUser) return
    if (!currentUser.is_admin) {
      setUsers([currentUser]); setSelectedUserID(String(currentUser.id)); void loadWallet(currentUser.id, 1, "all"); return
    }
    listUsers().then((nextUsers) => {
      setUsers(nextUsers)
      const first = nextUsers[0]
      if (first) { setSelectedUserID(String(first.id)); void loadWallet(first.id, 1, "all") }
      else setLoading(false)
    }).catch((err) => { setLoading(false); toast({ title: "Failed to load users", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" }) })
  }, [currentUser, loadWallet, toast])

  const selectedUser = users.find((item) => String(item.id) === selectedUserID)
  const canRedeem = selectedUser?.id === currentUser?.id

  function selectUser(value: string) {
    setSelectedUserID(value)
    const selected = users.find((item) => String(item.id) === value)
    if (selected) { setActivityFilter("all"); void loadWallet(selected.id, 1, "all") }
  }

  async function handleCredit() {
    if (!selectedUser) return
    const dollars = Number(amount)
    if (!Number.isFinite(dollars) || dollars <= 0) { toast({ title: "Enter an amount greater than zero", variant: "destructive" }); return }
    setSubmitting(true)
    try {
      await creditUser(selectedUser.id, Math.round(dollars * 1_000_000), note.trim())
      setAmount(""); setNote(""); setCreditOpen(false)
      toast({ title: "Wallet credited", description: `${formatMoney(Math.round(dollars * 1_000_000))} was added to ${selectedUser.username}.` })
      await loadWallet(selectedUser.id, 1, activityFilter)
    } catch (err) { toast({ title: "Failed to add credit", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" }) }
    finally { setSubmitting(false) }
  }

  async function handleRedeem() {
    if (!currentUser || !code.trim()) return
    setSubmitting(true)
    try {
      await redeemWallet(code.trim())
      setCode(""); setRedeemOpen(false)
      toast({ title: "Code redeemed", description: "Credit was added to your wallet." })
      await loadWallet(currentUser.id, 1, activityFilter)
    } catch (err) { toast({ title: "Redemption failed", description: err instanceof Error ? err.message : "Unknown error", variant: "destructive" }) }
    finally { setSubmitting(false) }
  }

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4"><div><h1 className="text-2xl font-bold tracking-tight">{t("Wallet")}</h1><p className="text-muted-foreground">{t(currentUser?.is_admin ? "Track credits and API usage for each user." : "Track credits and API usage for your account.")}</p></div>
      <div className="flex items-center gap-2"><RefreshButton loading={loading} onRefresh={() => selectedUser && loadWallet(selectedUser.id, page, activityFilter)} />{canRedeem && <Button variant="outline" onClick={() => setRedeemOpen(true)}><Ticket />{t("Redeem code")}</Button>}{currentUser?.is_admin && <Button onClick={() => setCreditOpen(true)} disabled={!selectedUser}><Plus />Add credit</Button>}</div>
    </div>
    {currentUser?.is_admin ? (
      <div className="flex flex-col gap-3 rounded-xl border bg-card p-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex items-center gap-3"><Label htmlFor="wallet-user" className="whitespace-nowrap">User</Label><Select value={selectedUserID} onValueChange={(value) => selectUser(String(value))} items={users.map((item) => ({ value: String(item.id), label: item.username }))}><SelectTrigger id="wallet-user" className="w-64"><SelectValue placeholder="Select a user" /></SelectTrigger><SelectContent>{users.map((item) => <SelectItem key={item.id} value={String(item.id)}>{item.username}{item.is_admin ? " (Admin)" : ""}</SelectItem>)}</SelectContent></Select></div>
        <div className="text-right"><p className="text-xs text-muted-foreground">{t("Available balance")}</p><p className={`font-mono text-xl font-semibold tabular-nums ${wallet && wallet.balance_micro_usd <= 0 ? "text-destructive" : ""}`}>{wallet ? formatMoney(wallet.balance_micro_usd) : "—"}</p></div>
      </div>
    ) : (
      <div className="w-fit min-w-44 rounded-xl border bg-card px-5 py-4">
        <p className="text-xs text-muted-foreground">{t("Available balance")}</p>
        <p className={`mt-1 font-mono text-xl font-semibold tabular-nums ${wallet && wallet.balance_micro_usd <= 0 ? "text-destructive" : ""}`}>{wallet ? formatMoney(wallet.balance_micro_usd) : "—"}</p>
      </div>
    )}
    <div className="flex w-fit items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label="Wallet activity">
      {([['all', 'All'], ['income', 'Income'], ['expense', 'Expenses']] as const).map(([value, label]) => <button key={value} type="button" role="tab" aria-selected={activityFilter === value} onClick={() => { if (!selectedUser || value === activityFilter) return; setActivityFilter(value); void loadWallet(selectedUser.id, 1, value) }} className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${activityFilter === value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}>{t(label)}</button>)}
    </div>
    <div className="data-panel"><Table><TableHeader><TableRow><TableHead>{t("Date")}</TableHead><TableHead>{t("Type")}</TableHead><TableHead>{t("Amount")}</TableHead><TableHead>{t("Balance after")}</TableHead><TableHead>{t("API Key")}</TableHead><TableHead>{t("Reference / note")}</TableHead></TableRow></TableHeader><TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading wallet activity…")}</TableCell></TableRow> : transactions.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{activityFilter === "all" ? t("No wallet transactions yet.") : "—"}</TableCell></TableRow> : transactions.map((item) => { const income = item.amount_micro_usd > 0; return <TableRow key={item.id}><TableCell className="whitespace-nowrap">{new Date(item.created_at).toLocaleString()}</TableCell><TableCell><Badge variant={income ? "default" : "secondary"}>{t(transactionLabel(item.type))}</Badge></TableCell><TableCell className={`font-mono font-medium tabular-nums ${income ? "text-emerald-700" : ""}`}>{income ? "+" : "−"}{formatMoney(Math.abs(item.amount_micro_usd))}</TableCell><TableCell className="font-mono tabular-nums">{formatMoney(item.balance_after_micro_usd)}</TableCell><TableCell className="font-mono text-xs text-muted-foreground">{item.api_key_id ? `#${item.api_key_id}` : "—"}</TableCell><TableCell className="text-muted-foreground">{item.note || (item.redemption_code_id ? `${t("Redemption")} #${item.redemption_code_id}` : item.call_log_id ? `Call #${item.call_log_id}` : "—")}</TableCell></TableRow> })}</TableBody></Table></div>
    <DataPagination page={page} total={total} loading={loading} onPageChange={(next) => selectedUser && void loadWallet(selectedUser.id, next, activityFilter)} />
    <Dialog open={creditOpen} onOpenChange={setCreditOpen}><DialogContent><DialogHeader><DialogTitle>Add wallet credit</DialogTitle><DialogDescription>Add funds directly to {selectedUser?.username}. This adjustment is recorded in the ledger.</DialogDescription></DialogHeader><div className="grid gap-4 py-2"><div className="grid gap-2"><Label htmlFor="credit-amount">Amount (USD)</Label><Input id="credit-amount" type="number" min="0.01" step="0.01" placeholder="10.00" value={amount} onChange={(event) => setAmount(event.target.value)} autoFocus /></div><div className="grid gap-2"><Label htmlFor="credit-note">Note <span className="font-normal text-muted-foreground">(optional)</span></Label><Input id="credit-note" placeholder="Manual top-up" value={note} onChange={(event) => setNote(event.target.value)} /></div></div><DialogFooter><Button variant="outline" onClick={() => setCreditOpen(false)}>Cancel</Button><Button onClick={handleCredit} disabled={submitting || !amount}>{submitting ? "Adding…" : "Add credit"}</Button></DialogFooter></DialogContent></Dialog>
    <Dialog open={redeemOpen} onOpenChange={setRedeemOpen}><DialogContent><DialogHeader><DialogTitle>Redeem credit</DialogTitle><DialogDescription>Enter a one-time redemption code to add funds to your wallet.</DialogDescription></DialogHeader><div className="grid gap-2 py-2"><Label htmlFor="redeem-code">Redemption code</Label><Input id="redeem-code" className="font-mono uppercase" placeholder="GR-XXXXXX-XXXXXX-XXXXXX-XXXXXX" value={code} onChange={(event) => setCode(event.target.value)} autoFocus /></div><DialogFooter><Button variant="outline" onClick={() => setRedeemOpen(false)}>Cancel</Button><Button onClick={handleRedeem} disabled={submitting || !code.trim()}>{submitting ? "Redeeming…" : "Redeem code"}</Button></DialogFooter></DialogContent></Dialog>
  </div>
}
