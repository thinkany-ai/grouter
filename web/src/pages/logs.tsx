import { useState, useEffect, useCallback } from "react"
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
          title: "Failed to load logs",
          description: err instanceof Error ? err.message : "Unknown error",
          variant: "destructive",
        })
      } finally {
        setLoading(false)
      }
    },
    [toast]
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
            Recent requests through the relay API.
          </p>
        </div>
        <RefreshButton loading={loading} onRefresh={() => loadLogs(offset)} />
      </div>

      <div className="data-panel">
        <Table>
          <TableHeader>
            <TableRow className="whitespace-nowrap">
              <TableHead>{t("Date")}</TableHead>
              <TableHead>{t("Route")}</TableHead>
              <TableHead>{t("Model")}</TableHead>
              <TableHead>{t("Provider")}</TableHead>
              <TableHead>{t("App")}</TableHead>
              <TableHead>{t("Input")}</TableHead>
              <TableHead>{t("Cache")}</TableHead>
              <TableHead>{t("Output")}</TableHead>
              <TableHead>{t("Cost")}</TableHead>
              <TableHead>{t("Speed")}</TableHead>
              <TableHead>{t("Finish Reason")}</TableHead>
              <TableHead>{t("API Key")}</TableHead>
              <TableHead>{t("Status")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell colSpan={13} className="text-center py-8 text-muted-foreground">
                  Loading...
                </TableCell>
              </TableRow>
            ) : logs.length === 0 ? (
              <TableRow>
                <TableCell colSpan={13} className="text-center py-8 text-muted-foreground">
                  No requests logged yet.
                </TableCell>
              </TableRow>
            ) : (
              logs.map((entry) => (
                <TableRow key={entry.id} className="whitespace-nowrap">
                  <TableCell className="whitespace-nowrap">
                    {formatDateTime(entry.created_at)}
                  </TableCell>
                  <TableCell>{entry.route_name || "-"}</TableCell>
                  <TableCell className="font-medium">
                    <div className="flex items-center gap-2">
                      {entry.upstream_model || entry.model}
                      {entry.call_type === "image" && <Badge variant="secondary">image</Badge>}
                    </div>
                  </TableCell>
                  <TableCell>{entry.provider_name || "-"}</TableCell>
                  <TableCell>{entry.app_name || "Unknown"}</TableCell>
                  <TableCell>{formatTokens(entry.prompt_tokens)}</TableCell>
                  <TableCell>
                    {entry.cached_tokens > 0 ? formatTokens(entry.cached_tokens) : "-"}
                  </TableCell>
                  <TableCell>
                    {entry.call_type === "image"
                      ? `${entry.image_count} img`
                      : formatTokens(entry.completion_tokens)}
                  </TableCell>
                  <TableCell title={`Provider cost ${formatMoney(entry.cost_micro_usd)} · ${(entry.markup_bps / 10000 || 1).toFixed(2)}× markup`} className="font-medium tabular-nums">{formatMoney(entry.charged_micro_usd)}</TableCell>
                  <TableCell>{formatSpeed(entry.tokens_per_second)}</TableCell>
                  <TableCell>{entry.finish_reason || "-"}</TableCell>
                  <TableCell>{entry.api_key_name || "-"}</TableCell>
                  <TableCell>
                    <Badge variant={entry.status === "success" ? "default" : "destructive"}>
                      {entry.status}
                    </Badge>
                  </TableCell>
                </TableRow>
              ))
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
