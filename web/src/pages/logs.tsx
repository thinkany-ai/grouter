import { useState, useEffect, useCallback } from "react"
import { ExternalLink, Info } from "lucide-react"
import { type CallLog, listCallLogs } from "@/lib/api"
import { PAGE_SIZE } from "@/lib/pagination"
import {
  Table,
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from "@/components/ui/table"
import { Badge } from "@/components/ui/badge"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

function formatDateTime(dateStr: string): string {
  return new Date(dateStr).toLocaleString("en-US", {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  })
}

function formatTokens(n: number): string {
  return `${n.toLocaleString()} tok`
}

function formatSpeed(n: number): string {
  if (!n) return "-"
  return `${n.toFixed(1)} tok/s`
}

function formatMoney(microUSD: number): string {
  if (!microUSD) return "$0.000000"
  return `$${(microUSD / 1_000_000).toFixed(6)}`
}

function formatMs(ms: number): string {
  if (!ms) return "--"
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(2)}s`
}

function formatUnitPrice(microUSD: number): string {
  return `$${(microUSD / 1_000_000).toFixed(4).replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "")}`
}

interface TipRow {
  label: string
  value: React.ReactNode
  strong?: boolean
  sep?: boolean
}

// The table wrapper clips overflow, so the panel is fixed-positioned from the trigger rect.
function DetailTip({ title, rows }: { title: string; rows: TipRow[] }) {
  const [pos, setPos] = useState<{ left: number; top: number; above: boolean } | null>(null)
  return (
    <span
      className="inline-flex"
      onMouseEnter={(e) => {
        const rect = e.currentTarget.getBoundingClientRect()
        const above = rect.bottom + rows.length * 30 + 70 > window.innerHeight
        setPos({
          left: Math.max(8, Math.min(rect.left - 10, window.innerWidth - 260)),
          top: above ? rect.top - 8 : rect.bottom + 8,
          above,
        })
      }}
      onMouseLeave={() => setPos(null)}
    >
      <Info className="size-3.5 cursor-help text-muted-foreground/60 hover:text-foreground" />
      {pos && (
        <div
          style={{ position: "fixed", left: pos.left, top: pos.top, transform: pos.above ? "translateY(-100%)" : undefined }}
          className="z-50 w-60 whitespace-normal rounded-lg border bg-popover p-3 text-popover-foreground shadow-lg"
        >
          <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{title}</div>
          <div className="mt-2 space-y-1.5 text-[13px]">
            {rows.map((row, index) => (
              <div key={index}>
                {row.sep && <div className="mb-1.5 border-t" />}
                <div className="flex items-start justify-between gap-6">
                  <span className="shrink-0 text-muted-foreground">{row.label}</span>
                  <span className={`break-all text-right tabular-nums ${row.strong ? "font-semibold" : ""}`}>{row.value}</span>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </span>
  )
}

export default function LogsPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [logs, setLogs] = useState<CallLog[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(true)

  const loadLogs = useCallback(
    async (currentOffset: number) => {
      setLoading(true)
      try {
        const res = await listCallLogs(PAGE_SIZE, currentOffset)
        setLogs(res.data || [])
        setTotal(res.total || 0)
      } catch (err) {
        toast({
          title: t("Failed to load logs"),
          description: err instanceof Error ? err.message : t("Unknown error"),
          variant: "destructive",
        })
      } finally {
        setLoading(false)
      }
    },
    [toast, t]
  )

  useEffect(() => {
    loadLogs(offset)
  }, [offset, loadLogs])

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">{t("Logs")}</h1>
          <p className="text-muted-foreground">
            {t("Recent requests through the relay API.")}
          </p>
        </div>
        <RefreshButton loading={loading} onRefresh={() => loadLogs(offset)} />
      </div>

      <div className="data-panel">
        <Table>
          <TableHeader>
            <TableRow className="whitespace-nowrap">
              <TableHead>{t("Date")}</TableHead>
              <TableHead>{t("Model")}</TableHead>
              <TableHead>{t("API Key")}</TableHead>
              <TableHead>{t("App")}</TableHead>
              <TableHead>{t("Tokens")}</TableHead>
              <TableHead>{t("Cost")}</TableHead>
              <TableHead>{t("Speed")}</TableHead>
              <TableHead>{t("First token / Total")}</TableHead>
              <TableHead>{t("Finish Reason")}</TableHead>
              <TableHead>{t("Status")}</TableHead>
              <TableHead>{t("Request ID")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell colSpan={11} className="text-center py-8 text-muted-foreground">
                  {t("Loading logs…")}
                </TableCell>
              </TableRow>
            ) : logs.length === 0 ? (
              <TableRow>
                <TableCell colSpan={11} className="text-center py-8 text-muted-foreground">
                  {t("No requests logged yet.")}
                </TableCell>
              </TableRow>
            ) : (
              logs.map((entry) => {
                const isImage = entry.call_type === "image"
                const totalTokens = entry.total_tokens || entry.prompt_tokens + entry.completion_tokens
                const markup = entry.markup_bps / 10000 || 1
                const tokenRows: TipRow[] = [
                  { label: t("Input"), value: formatTokens(entry.prompt_tokens) },
                  ...(entry.cached_tokens > 0 ? [{ label: t("Cache"), value: formatTokens(entry.cached_tokens) }] : []),
                  { label: t("Output"), value: isImage ? `${entry.image_count} img` : formatTokens(entry.completion_tokens) },
                  { label: t("Total"), value: isImage ? `${entry.image_count} img` : formatTokens(totalTokens), strong: true, sep: true },
                ]
                const modelRows: TipRow[] = [
                  { label: t("Route"), value: entry.route_name || "-" },
                  { label: t("Provider"), value: entry.provider_name || "-" },
                  { label: t("Upstream model"), value: entry.upstream_model || entry.model || "-" },
                ]
                const costRows: TipRow[] = [
                  ...(isImage
                    ? [{ label: t("Image price"), value: `${formatUnitPrice(entry.image_price_micro_usd)} / img` }]
                    : [
                        { label: t("Input price"), value: `${formatUnitPrice(entry.input_price_micro_usd_per_m)} / M` },
                        { label: t("Output price"), value: `${formatUnitPrice(entry.output_price_micro_usd_per_m)} / M` },
                      ]),
                  { label: t("Markup"), value: `${markup.toFixed(2)}×` },
                  { label: t("Provider cost"), value: formatMoney(entry.cost_micro_usd) },
                  { label: t("Charged"), value: formatMoney(entry.charged_micro_usd), strong: true, sep: true },
                ]
                return (
                <TableRow key={entry.id} className="whitespace-nowrap">
                  <TableCell className="whitespace-nowrap">
                    {formatDateTime(entry.created_at)}
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-1.5 font-medium">
                      {entry.model || entry.route_name || "-"}
                      {entry.call_type === "image" && <Badge variant="secondary">image</Badge>}
                      <DetailTip title={t("Model details")} rows={modelRows} />
                    </div>
                  </TableCell>
                  <TableCell>{entry.api_key_name || "-"}</TableCell>
                  <TableCell>
                    <span className="inline-flex items-center gap-1">
                      {entry.app_name && entry.app_name !== "Unknown" ? entry.app_name : t("Unknown")}
                      {entry.app_url && <a href={entry.app_url} target="_blank" rel="noreferrer" title={entry.app_url} aria-label={`Open ${entry.app_name}`} className="text-muted-foreground/60 hover:text-foreground"><ExternalLink className="size-3.5" /></a>}
                    </span>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-1.5 tabular-nums">
                      {isImage ? `${entry.image_count} img` : formatTokens(totalTokens)}
                      <DetailTip title={t("Token breakdown")} rows={tokenRows} />
                    </div>
                  </TableCell>
                  <TableCell>
                    <div className="flex items-center gap-1.5 font-medium tabular-nums">
                      {formatMoney(entry.charged_micro_usd)}
                      <DetailTip title={t("Cost breakdown")} rows={costRows} />
                    </div>
                  </TableCell>
                  <TableCell>{formatSpeed(entry.tokens_per_second)}</TableCell>
                  <TableCell className="tabular-nums">
                    <div className="flex items-center gap-1.5">
                      {`${entry.stream ? formatMs(entry.first_token_ms) : "--"} / ${formatMs(entry.duration_ms)}`}
                      <Badge variant="outline" className="text-[10px]">{entry.async ? "ASYNC" : entry.stream ? "STREAM" : "SYNC"}</Badge>
                    </div>
                  </TableCell>
                  <TableCell>{entry.finish_reason || "-"}</TableCell>
                  <TableCell>
                    <Badge variant={entry.status === "success" ? "default" : "destructive"}>
                      {entry.status === "success" ? t("success") : t("error")}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    {entry.request_id
                      ? <span className="block max-w-36 truncate font-mono text-xs text-muted-foreground" title={entry.request_id}>{entry.request_id}</span>
                      : "-"}
                  </TableCell>
                </TableRow>
                )
              })
            )}
          </TableBody>
        </Table>
      </div>

      <DataPagination
        page={Math.floor(offset / PAGE_SIZE) + 1}
        total={total}
        loading={loading}
        onPageChange={(page) => setOffset((page - 1) * PAGE_SIZE)}
      />
    </div>
  )
}
