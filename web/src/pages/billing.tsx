import { useCallback, useEffect, useRef, useState } from "react"
import { Check, Copy, Plus, Ticket } from "lucide-react"

import {
  createRedemptionCode,
  listUsers,
  listRedemptionCodes,
  type User,
  type RedemptionCode,
} from "@/lib/api"
import { PAGE_SIZE } from "@/lib/pagination"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

function formatMoney(microUSD: number): string {
  return `$${(microUSD / 1_000_000).toFixed(2)}`
}

function formatDate(date: string | null): string {
  if (!date) return "—"
  return new Date(date).toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  })
}

export default function RedemptionCodesPage() {
  const { toast } = useToast()
  const { t } = useI18n()
  const [codes, setCodes] = useState<RedemptionCode[]>([])
  const [users, setUsers] = useState<User[]>([])
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [amount, setAmount] = useState("")
  const [creating, setCreating] = useState(false)
  const [createdCode, setCreatedCode] = useState("")
  const [copied, setCopied] = useState(false)
  const [copiedCodeID, setCopiedCodeID] = useState<number | null>(null)
  const [statusTab, setStatusTab] = useState<"available" | "redeemed">("available")
  const copiedCodeTimer = useRef<number | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [nextCodes, nextUsers] = await Promise.all([listRedemptionCodes(), listUsers()])
      setCodes(nextCodes)
      setUsers(nextUsers)
    } catch (err) {
      toast({
        title: t("Failed to load billing data"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setLoading(false)
    }
  }, [toast, t])

  useEffect(() => { load() }, [load])
  useEffect(() => () => {
    if (copiedCodeTimer.current !== null) window.clearTimeout(copiedCodeTimer.current)
  }, [])

  const availableCodes = codes.filter((code) => !code.redeemed_at && code.status === 1)
  const issuedValue = codes.reduce((sum, code) => sum + code.amount_micro_usd, 0)
  const redeemedValue = codes.reduce((sum, code) => sum + (code.redeemed_at ? code.amount_micro_usd : 0), 0)
  const totalWalletBalance = users.reduce((sum, user) => sum + user.wallet_balance_micro_usd, 0)
  const filteredCodes = codes.filter((code) => statusTab === "available" ? !code.redeemed_at : !!code.redeemed_at)
  const totalPages = Math.max(1, Math.ceil(filteredCodes.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleCodes = filteredCodes.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  async function handleCreate() {
    const amountUSD = Number(amount)
    if (!Number.isFinite(amountUSD) || amountUSD <= 0) {
      toast({ title: t("Enter an amount greater than zero"), variant: "destructive" })
      return
    }
    setCreating(true)
    try {
      const code = await createRedemptionCode(Math.round(amountUSD * 1_000_000))
      setCreatedCode(code.code || "")
      setAmount("")
      await load()
    } catch (err) {
      toast({
        title: t("Failed to create redemption code"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setCreating(false)
    }
  }

  async function copyCode() {
    try {
      await navigator.clipboard.writeText(createdCode)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      toast({ title: t("Copy failed"), description: t("Copy the code manually and try again."), variant: "destructive" })
    }
  }

  async function copyAvailableCode(code: RedemptionCode) {
    if (!code.code) return
    try {
      await navigator.clipboard.writeText(code.code)
      if (copiedCodeTimer.current !== null) window.clearTimeout(copiedCodeTimer.current)
      setCopiedCodeID(code.id)
      copiedCodeTimer.current = window.setTimeout(() => {
        setCopiedCodeID(null)
        copiedCodeTimer.current = null
      }, 2000)
    } catch {
      toast({ title: t("Copy failed"), description: t("The redemption code could not be copied."), variant: "destructive" })
    }
  }

  function closeCreateDialog(open: boolean) {
    setCreateOpen(open)
    if (!open) {
      setCreatedCode("")
      setAmount("")
      setCopied(false)
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">{t("Redemption Codes")}</h1>
          <p className="text-muted-foreground">{t("Create one-time prepaid codes and track their redemption.")}</p>
        </div>
        <div className="flex items-center gap-2">
          <RefreshButton loading={loading} onRefresh={load} />
          <Button onClick={() => setCreateOpen(true)}><Plus />{t("Create code")}</Button>
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {[
          [t("Wallet balance"), formatMoney(totalWalletBalance)],
          [t("Available codes"), availableCodes.length.toLocaleString()],
          [t("Issued value"), formatMoney(issuedValue)],
          [t("Redeemed value"), formatMoney(redeemedValue)],
        ].map(([label, value]) => (
          <div key={label} className="rounded-xl border bg-card px-5 py-4">
            <p className="text-xs font-medium text-muted-foreground">{label}</p>
            <p className="mt-2 font-mono text-xl font-semibold tabular-nums">{value}</p>
          </div>
        ))}
      </div>

      <div className="flex w-fit items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label="Redemption code status">
        {([["available", "Available"], ["redeemed", "Redeemed"]] as const).map(([value, label]) => <button key={value} type="button" role="tab" aria-selected={statusTab === value} onClick={() => { if (value === statusTab) return; setStatusTab(value); setPage(1) }} className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${statusTab === value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}>{t(label)}</button>)}
      </div>

      <div className="data-panel">
        <Table>
          <TableHeader><TableRow>
            <TableHead>{t("Code")}</TableHead><TableHead>{t("Value")}</TableHead><TableHead>{t("Status")}</TableHead>
            <TableHead>{t("Redeemed by")}</TableHead><TableHead>{t("Created")}</TableHead><TableHead>{t("Redeemed at")}</TableHead>
          </TableRow></TableHeader>
          <TableBody>
            {loading ? (
              <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">{t("Loading billing data…")}</TableCell></TableRow>
            ) : filteredCodes.length === 0 ? (
              <TableRow><TableCell colSpan={6} className="h-32 text-center text-muted-foreground">{statusTab === "available" ? t("No available codes.") : t("No redeemed codes yet.")}</TableCell></TableRow>
            ) : visibleCodes.map((code) => {
              const redeemedBy = users.find((user) => user.id === code.redeemed_by_user_id)
              return <TableRow key={code.id}>
                <TableCell>
                  <div className="flex items-center gap-2">
                    <code className="font-mono text-sm">{code.code_preview}</code>
                    {!code.redeemed_at && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="size-7 shrink-0"
                        disabled={!code.code}
                        onClick={() => copyAvailableCode(code)}
                        aria-label={copiedCodeID === code.id ? "Redemption code copied" : "Copy redemption code"}
                        title={!code.code ? t("This code predates encryption and cannot be copied.") : copiedCodeID === code.id ? t("Copied") : t("Copy code")}
                      >
                        {copiedCodeID === code.id
                          ? <Check className="size-3.5 text-emerald-600" />
                          : <Copy className="size-3.5" />}
                      </Button>
                    )}
                  </div>
                </TableCell>
                <TableCell className="font-mono tabular-nums">{formatMoney(code.amount_micro_usd)}</TableCell>
                <TableCell><Badge variant={code.redeemed_at ? "secondary" : code.status === 1 ? "default" : "outline"}>{code.redeemed_at ? t("Redeemed") : code.status === 1 ? t("Available") : t("Disabled")}</Badge></TableCell>
                <TableCell>{redeemedBy?.name || (code.redeemed_by_user_id ? `${t("User")} #${code.redeemed_by_user_id}` : "—")}</TableCell>
                <TableCell className="whitespace-nowrap">{formatDate(code.created_at)}</TableCell>
                <TableCell className="whitespace-nowrap">{formatDate(code.redeemed_at)}</TableCell>
              </TableRow>
            })}
          </TableBody>
        </Table>
      </div>
      <DataPagination page={currentPage} total={filteredCodes.length} loading={loading} onPageChange={setPage} />

      <Dialog open={createOpen} onOpenChange={closeCreateDialog}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{createdCode ? t("Redemption code created") : t("Create redemption code")}</DialogTitle>
            <DialogDescription>{createdCode ? t("Copy this code now. Only its hash is stored, so the full code cannot be shown again.") : t("Set the USD credit added to the user wallet that redeems this code.")}</DialogDescription>
          </DialogHeader>
          {createdCode ? (
            <div className="rounded-xl border border-emerald-500/20 bg-emerald-500/5 p-4">
              <div className="mb-2 flex items-center gap-2 text-xs font-medium text-emerald-700"><Ticket className="size-4" />{t("One-time code")}</div>
              <div className="flex items-center gap-2">
                <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap rounded-lg bg-background px-3 py-3 text-sm font-semibold">{createdCode}</code>
                <Button variant="outline" size="icon" onClick={copyCode} aria-label="Copy redemption code">{copied ? <Check /> : <Copy />}</Button>
              </div>
            </div>
          ) : (
            <div className="grid gap-2 py-2">
              <Label htmlFor="code-amount">{t("Credit amount (USD)")}</Label>
              <Input id="code-amount" type="number" min="0.01" step="0.01" inputMode="decimal" placeholder="10.00" value={amount} onChange={(event) => setAmount(event.target.value)} autoFocus />
            </div>
          )}
          <DialogFooter>
            {createdCode ? <Button onClick={() => closeCreateDialog(false)}>{t("Done")}</Button> : <>
              <Button variant="outline" onClick={() => closeCreateDialog(false)}>{t("Cancel")}</Button>
              <Button onClick={handleCreate} disabled={creating || !amount}>{creating ? t("Creating…") : t("Create code")}</Button>
            </>}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
