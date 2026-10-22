import { useCallback, useEffect, useState } from "react"
import { Ticket } from "lucide-react"

import { Link } from "react-router"
import { getCallLog, getMyWallet, redeemWallet, type CallLog, type Wallet, type WalletActivityFilter, type WalletTransaction } from "@/lib/api"
import { useAuth } from "@/lib/auth"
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

const moneyFormatter = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 6 })
const formatMoney = (value: number) => moneyFormatter.format(value / 1_000_000)
const transactionLabel = (type: WalletTransaction["type"]) => type === "usage" ? "API usage" : type === "redemption" ? "Redemption" : "Admin credit"

// CallDetailDialog shows the call behind a wallet charge: what was called,
// how much it used and how long it took, and what was charged.
function CallDetailDialog({ callID, onClose }: { callID: number | null; onClose: () => void }) {
  const { t } = useI18n()
  const [entry, setEntry] = useState<CallLog | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    if (callID === null) return
    let cancelled = false
    getCallLog(callID)
      .then((data) => { if (!cancelled) { setEntry(data); setError(null) } })
      .catch((err) => { if (!cancelled) setError(err instanceof Error ? err.message : t("Unknown error")) })
    return () => { cancelled = true; setEntry(null); setError(null) }
  }, [callID, t])

  const seconds = (ms: number) => ms > 0 ? `${(ms / 1000).toFixed(2)} s` : "—"
  const usage = entry
    ? entry.total_tokens || entry.prompt_tokens || entry.completion_tokens
      ? `${entry.prompt_tokens.toLocaleString()} / ${entry.completion_tokens.toLocaleString()} tok${entry.cached_tokens ? ` (${t("cached")} ${entry.cached_tokens.toLocaleString()})` : ""}`
      : entry.image_count ? `${entry.image_count} img`
      : entry.video_count ? `${entry.video_count} vid${entry.video_seconds ? ` · ${entry.video_seconds}s` : ""}`
      : "—"
    : ""
  const rows: [string, string][] = entry ? [
    [t("Date"), new Date(entry.created_at).toLocaleString()],
    [t("Model"), entry.model || "—"],
    [t("Status"), entry.status === "success" ? t("Success") : `${t("Failed")}${entry.error_message ? ` · ${entry.error_message}` : ""}`],
    [t("Usage"), usage],
    [t("First token / Total"), `${seconds(entry.first_token_ms)} / ${seconds(entry.duration_ms)}`],
    [t("App"), entry.app_name || "—"],
    [t("API Key"), entry.api_key_name || (entry.api_key_id ? `#${entry.api_key_id}` : "—")],
    [t("Charged"), formatMoney(entry.charged_micro_usd)],
    [t("Request ID"), entry.request_id || "—"],
  ] : []

  return <Dialog open={callID !== null} onOpenChange={(open) => { if (!open) onClose() }}>
    <DialogContent><DialogHeader><DialogTitle>{t("Call #{id}", { id: callID ?? "" })}</DialogTitle><DialogDescription>{t("The API call behind this charge.")}</DialogDescription></DialogHeader>
      {error ? <p className="text-sm text-destructive">{error}</p>
        : !entry ? <p className="text-sm text-muted-foreground">{t("Loading…")}</p>
        : <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2 text-sm">
          {rows.map(([label, value]) => <div key={label} className="contents"><dt className="text-muted-foreground">{label}</dt><dd className={`min-w-0 break-all ${label === t("Request ID") ? "font-mono text-xs" : ""} ${label === t("Charged") ? "font-mono font-semibold" : ""}`}>{value}</dd></div>)}
        </dl>}
    </DialogContent>
  </Dialog>
}

export default function WalletPage() {
  const { user: currentUser } = useAuth()
  const { t } = useI18n()
  const { toast } = useToast()
  const [wallet, setWallet] = useState<Wallet | null>(null)
  const [transactions, setTransactions] = useState<WalletTransaction[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [activityFilter, setActivityFilter] = useState<WalletActivityFilter>("all")
  const [callID, setCallID] = useState<number | null>(null)
  const [loading, setLoading] = useState(true)
  const [redeemOpen, setRedeemOpen] = useState(false)
  const [code, setCode] = useState("")
  const [submitting, setSubmitting] = useState(false)

  const loadWallet = useCallback(async (nextPage: number, filter: WalletActivityFilter) => {
    setLoading(true)
    try {
      const result = await getMyWallet(PAGE_SIZE, (nextPage - 1) * PAGE_SIZE, filter)
      setWallet(result.data); setTransactions(result.transactions ?? []); setTotal(result.total ?? 0); setPage(nextPage)
    } catch (err) {
      toast({ title: t("Failed to load wallet"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally { setLoading(false) }
  }, [toast, t])

  useEffect(() => {
    if (!currentUser) return
    void loadWallet(1, "all")
  }, [currentUser, loadWallet])

  async function handleRedeem() {
    if (!code.trim()) return
    setSubmitting(true)
    try {
      await redeemWallet(code.trim())
      setCode(""); setRedeemOpen(false)
      toast({ title: t("Code redeemed"), description: t("Credit was added to your wallet.") })
      await loadWallet(1, activityFilter)
    } catch (err) { toast({ title: t("Redemption failed"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }) }
    finally { setSubmitting(false) }
  }

  return <div className="space-y-6">
    <div className="flex items-end justify-between gap-4"><div><h1 className="text-2xl font-bold tracking-tight">{t("Wallet")}</h1><p className="text-muted-foreground">{t("Track credits and API usage for your account.")}</p></div>
      <div className="flex items-center gap-2"><RefreshButton loading={loading} onRefresh={() => loadWallet(page, activityFilter)} /><Button variant="outline" onClick={() => setRedeemOpen(true)}><Ticket />{t("Redeem code")}</Button></div>
    </div>
    <div className="w-fit min-w-44 rounded-xl border bg-card px-5 py-4">
      <p className="text-xs text-muted-foreground">{t("Available balance")}</p>
      <p className={`mt-1 font-mono text-xl font-semibold tabular-nums ${wallet && wallet.balance_micro_usd <= 0 ? "text-destructive" : ""}`}>{wallet ? formatMoney(wallet.balance_micro_usd) : "—"}</p>
    </div>
    <div className="flex w-fit items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label="Wallet activity">
      {([['all', 'All'], ['income', 'Income'], ['expense', 'Expenses']] as const).map(([value, label]) => <button key={value} type="button" role="tab" aria-selected={activityFilter === value} onClick={() => { if (value === activityFilter) return; setActivityFilter(value); void loadWallet(1, value) }} className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${activityFilter === value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}>{t(label)}</button>)}
    </div>
    <div className="data-panel"><Table><TableHeader><TableRow><TableHead>{t("Date")}</TableHead><TableHead>{t("Type")}</TableHead><TableHead>{t("Amount")}</TableHead><TableHead>{t("Balance after")}</TableHead><TableHead>{t("API Key")}</TableHead><TableHead>{t("Reference / note")}</TableHead></TableRow></TableHeader><TableBody>{loading ? <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading wallet activity…")}</TableCell></TableRow> : transactions.length === 0 ? <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{activityFilter === "all" ? t("No wallet transactions yet.") : "—"}</TableCell></TableRow> : transactions.map((item) => { const income = item.amount_micro_usd > 0; return <TableRow key={item.id}><TableCell className="whitespace-nowrap">{new Date(item.created_at).toLocaleString()}</TableCell><TableCell><Badge variant={income ? "default" : "secondary"}>{t(transactionLabel(item.type))}</Badge></TableCell><TableCell className={`font-mono font-medium tabular-nums ${income ? "text-emerald-700" : ""}`}>{income ? "+" : "−"}{formatMoney(Math.abs(item.amount_micro_usd))}</TableCell><TableCell className="font-mono tabular-nums">{formatMoney(item.balance_after_micro_usd)}</TableCell><TableCell className="text-sm">{item.api_key_id ? <Link to="/keys" className="text-primary hover:underline" title={t("Open API keys")}>{item.api_key_name || `#${item.api_key_id}`}</Link> : <span className="text-muted-foreground">—</span>}</TableCell><TableCell className="text-muted-foreground">{item.note || (item.redemption_code_id ? `${t("Redemption")} #${item.redemption_code_id}` : item.call_log_id ? <button type="button" className="text-primary hover:underline" onClick={() => setCallID(item.call_log_id ?? null)}>{t("Call #{id}", { id: item.call_log_id })}</button> : "—")}</TableCell></TableRow> })}</TableBody></Table></div>
    <DataPagination page={page} total={total} loading={loading} onPageChange={(next) => void loadWallet(next, activityFilter)} />
    <Dialog open={redeemOpen} onOpenChange={setRedeemOpen}><DialogContent><DialogHeader><DialogTitle>{t("Redeem credit")}</DialogTitle><DialogDescription>{t("Enter a one-time redemption code to add funds to your wallet.")}</DialogDescription></DialogHeader><div className="grid gap-2 py-2"><Label htmlFor="redeem-code">{t("Redemption code")}</Label><Input id="redeem-code" className="font-mono uppercase" placeholder="GR-XXXXXX-XXXXXX-XXXXXX-XXXXXX" value={code} onChange={(event) => setCode(event.target.value)} autoFocus /></div><DialogFooter><Button variant="outline" onClick={() => setRedeemOpen(false)}>{t("Cancel")}</Button><Button onClick={handleRedeem} disabled={submitting || !code.trim()}>{submitting ? t("Redeeming…") : t("Redeem code")}</Button></DialogFooter></DialogContent></Dialog>
    <CallDetailDialog callID={callID} onClose={() => setCallID(null)} />
  </div>
}
