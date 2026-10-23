import { useState, useEffect, useCallback } from "react"
import { ExternalLink, Info } from "lucide-react"
import { type CallLog, type LogFacets, getLogFacets, listCallLogs } from "@/lib/api"
import { Button } from "@/components/ui/button"
import { SearchableSelect } from "@/components/searchable-select"
import { FilterTabs } from "@/components/filter-tabs"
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

const PRICING_RATE_LABELS: Record<string, { label: string; suffix: string }> = {
  per_request_micro_usd: { label: "Per request", suffix: "/ req" },
  per_output_micro_usd: { label: "Per output", suffix: "/ output" },
  per_second_micro_usd: { label: "Per second", suffix: "/ s" },
  input_tokens_micro_usd_per_m: { label: "Input tokens", suffix: "/ 1M" },
  cached_input_tokens_micro_usd_per_m: { label: "Cached input tokens", suffix: "/ 1M" },
  output_tokens_micro_usd_per_m: { label: "Output tokens", suffix: "/ 1M" },
  input_characters_micro_usd_per_k: { label: "Input characters", suffix: "/ 1K" },
  provider_credits_micro_usd_per_k: { label: "Provider credits", suffix: "/ 1K" },
}

const PRICING_USAGE_LABELS: Record<string, { label: string; suffix: string }> = {
  requests: { label: "Requests", suffix: "" },
  outputs: { label: "Outputs", suffix: "" },
  seconds: { label: "Seconds", suffix: "s" },
  input_tokens: { label: "Input tokens", suffix: " tok" },
  cached_input_tokens: { label: "Cached input tokens", suffix: " tok" },
  output_tokens: { label: "Output tokens", suffix: " tok" },
  input_characters: { label: "Input characters", suffix: " ch" },
  provider_credits: { label: "Provider credits", suffix: " cr" },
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

type TimeRange = "1h" | "24h" | "7d" | "30d" | "all"
const TIME_RANGES: { value: TimeRange; label: string; hours?: number }[] = [
  { value: "1h", label: "1 hour", hours: 1 },
  { value: "24h", label: "24 hours", hours: 24 },
  { value: "7d", label: "7 days", hours: 24 * 7 },
  { value: "30d", label: "30 days", hours: 24 * 30 },
  { value: "all", label: "All time" },
]

export default function LogsPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [logs, setLogs] = useState<CallLog[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(true)
  const [facets, setFacets] = useState<LogFacets>({ models: [], api_keys: [], apps: [] })
  const [modelFilter, setModelFilter] = useState("")
  const [keyFilter, setKeyFilter] = useState("")
  const [appFilter, setAppFilter] = useState("")
  const [range, setRange] = useState<TimeRange>("all")

  useEffect(() => {
    getLogFacets().then(setFacets).catch(() => { /* filters just stay empty */ })
  }, [])

  const loadLogs = useCallback(
    async (currentOffset: number) => {
      setLoading(true)
      try {
        const hours = TIME_RANGES.find((item) => item.value === range)?.hours
        const res = await listCallLogs(PAGE_SIZE, currentOffset, {
          model: modelFilter,
          api_key_id: keyFilter ? Number(keyFilter) : undefined,
          app: appFilter,
          // Computed at load time, so refreshing keeps the window current
          since: hours ? new Date(Date.now() - hours * 3_600_000).toISOString() : undefined,
        })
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
    [toast, t, modelFilter, keyFilter, appFilter, range]
  )

  useEffect(() => {
    loadLogs(offset)
  }, [offset, loadLogs])

  // Any filter change starts again from the first page
  const filterBy = (apply: () => void) => { apply(); setOffset(0) }
  const filtered = Boolean(modelFilter || keyFilter || appFilter || range !== "all")

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">{t("Request Logs")}</h1>
          <p className="text-muted-foreground">
            {t("Recent requests through the relay API.")}
          </p>
        </div>
        <RefreshButton loading={loading} onRefresh={() => loadLogs(offset)} />
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="w-56"><SearchableSelect value={modelFilter} onValueChange={(value) => filterBy(() => setModelFilter(value))} searchPlaceholder={t("Search models…")} emptyLabel={t("No models found")}
            options={[{ value: "", label: t("All models") }, ...facets.models.map((name) => ({ value: name, label: name }))]} /></div>
          <div className="w-48"><SearchableSelect value={keyFilter} onValueChange={(value) => filterBy(() => setKeyFilter(value))} searchPlaceholder={t("Search API keys…")} emptyLabel={t("No API keys found")}
            options={[{ value: "", label: t("All API keys") }, ...facets.api_keys.map((key) => ({ value: String(key.id), label: key.name || `#${key.id}` }))]} /></div>
          <div className="w-48"><SearchableSelect value={appFilter} onValueChange={(value) => filterBy(() => setAppFilter(value))} searchPlaceholder={t("Search apps…")} emptyLabel={t("No apps found")}
            options={[{ value: "", label: t("All apps") }, ...facets.apps.map((name) => ({ value: name, label: name === "Unknown" ? t("Unknown") : name }))]} /></div>
          {filtered && <Button variant="ghost" size="sm" onClick={() => filterBy(() => { setModelFilter(""); setKeyFilter(""); setAppFilter(""); setRange("all") })}>{t("Clear filters")}</Button>}
        </div>
        <FilterTabs value={range} onChange={(value) => filterBy(() => setRange(value))} label="Time range" options={TIME_RANGES.map((item) => ({ value: item.value, label: item.label }))} />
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
              <TableHead>{t("Status")}</TableHead>
              <TableHead>{t("Finish Reason / Error")}</TableHead>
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
                const isWebTool = entry.call_type === "search" || entry.call_type === "fetch"
                // Video, audio and music are all billed per generated file plus
                // per second, and report the same trio of columns.
                const media =
                  entry.call_type === "video"
                    ? { unit: "vid", label: t("Video price"), count: entry.video_count, seconds: entry.video_seconds, price: entry.video_price_micro_usd, perSecond: entry.video_price_micro_usd_per_second }
                    : entry.call_type === "audio"
                    ? { unit: "aud", label: t("Audio price"), count: entry.audio_count, seconds: entry.audio_seconds, price: entry.audio_price_micro_usd, perSecond: entry.audio_price_micro_usd_per_second }
                    : entry.call_type === "music"
                    ? { unit: "trk", label: t("Music price"), count: entry.music_count, seconds: entry.music_seconds, price: entry.music_price_micro_usd, perSecond: entry.music_price_micro_usd_per_second }
                    : null
                // Media calls report generated units instead of tokens
                const units = isImage
                  ? `${entry.image_count} img`
                  : media
                  ? `${media.count} ${media.unit}${media.seconds > 0 ? ` · ${media.seconds}s` : ""}`
                  : ""
                const totalTokens = entry.total_tokens || entry.prompt_tokens + entry.completion_tokens
                const markup = entry.markup_bps / 10000 || 1
                const billingMode = entry.billing_mode || ((entry.credits > 0 || entry.credit_price_micro_usd_per_k > 0) ? "provider_credits" : "media")
                const hasUnitUsage = !!media && (billingMode === "input_characters" || billingMode === "provider_credits")
                const usageLabel = billingMode === "input_characters" ? t("Input characters") : t("Provider credits")
                const usageSuffix = billingMode === "input_characters" ? "ch" : "cr"
                let pricingUsageRows: TipRow[] = []
                let webResultCount = 0
                if (entry.pricing_usage) {
                  try {
                    const usage = JSON.parse(entry.pricing_usage) as Record<string, number>
                    webResultCount = Number(usage.outputs ?? 0)
                    pricingUsageRows = Object.entries(usage).flatMap(([key, value]) => {
                      const spec = PRICING_USAGE_LABELS[key]
                      return spec && Number(value) > 0 ? [{ label: t(spec.label), value: `${Number(value).toLocaleString()}${spec.suffix}` }] : []
                    })
                  } catch { /* Older log rows do not have a unified usage snapshot. */ }
                }
                const tokenRows: TipRow[] = pricingUsageRows.length > 0
                  ? pricingUsageRows
                  : hasUnitUsage
                  ? [
                      { label: usageLabel, value: `${entry.credits.toLocaleString()}${entry.credits_estimated ? ` (${t("estimated")})` : ""}` },
                      { label: t("Generated"), value: units, strong: true, sep: true },
                    ]
                  : [
                      { label: t("Input"), value: formatTokens(entry.prompt_tokens) },
                      ...(entry.cached_tokens > 0 ? [{ label: t("Cache"), value: formatTokens(entry.cached_tokens) }] : []),
                      { label: t("Output"), value: isImage || media ? units : formatTokens(entry.completion_tokens) },
                      { label: t("Total"), value: isImage || media ? units : formatTokens(totalTokens), strong: true, sep: true },
                    ]
                const modelRows: TipRow[] = [
                  { label: t("Route"), value: entry.route_name || "-" },
                  { label: t("Provider"), value: entry.provider_name || "-" },
                  { label: t("Upstream model"), value: entry.upstream_model || entry.model || "-" },
                  ...(entry.user_group_id ? [{ label: t("User Group"), value: entry.user_group_name || `#${entry.user_group_id}` }] : []),
                ]
                let pricingRateRows: TipRow[] = []
                if (entry.pricing_rates) {
                  try {
                    const rates = JSON.parse(entry.pricing_rates) as Record<string, number>
                    pricingRateRows = Object.entries(rates).flatMap(([key, value]) => {
                      const spec = PRICING_RATE_LABELS[key]
                      return spec ? [{ label: t(spec.label), value: `${formatUnitPrice(Number(value))} ${spec.suffix}` }] : []
                    })
                  } catch { /* Older log rows do not have a unified rate snapshot. */ }
                }
                const costRows: TipRow[] = [
                  ...(entry.pricing_rule
                    ? [{ label: t("Cost rule"), value: entry.pricing_rule }]
                    : []),
                  ...(pricingRateRows.length > 0
                    ? pricingRateRows
                    : hasUnitUsage
                    ? [{ label: t(billingMode === "input_characters" ? "Character price" : "Credits price"), value: `${formatUnitPrice(entry.credit_price_micro_usd_per_k)} / 1K` }]
                    : isImage
                    ? [{ label: t("Image price"), value: `${formatUnitPrice(entry.image_price_micro_usd)} / img` }]
                    : media
                    ? [
                        { label: media.label, value: `${formatUnitPrice(media.price)} / ${media.unit}` },
                        { label: t("Price / s"), value: `${formatUnitPrice(media.perSecond)} / s` },
                      ]
                    : [
                        { label: t("Input price"), value: `${formatUnitPrice(entry.input_price_micro_usd_per_m)} / M` },
                        { label: t("Output price"), value: `${formatUnitPrice(entry.output_price_micro_usd_per_m)} / M` },
                      ]),
                  ...(entry.selling_pricing_rule
                    ? [{ label: t("Selling rule"), value: `${entry.selling_pricing_rule}${entry.selling_pricing_params && entry.selling_pricing_params !== "{}" ? ` · ${entry.selling_pricing_params}` : ""}` }]
                    : [{ label: t("Markup"), value: `${markup.toFixed(2)}×` }]),
                  ...(entry.user_group_id
                    ? [{ label: t("User group multiplier"), value: `${Number((entry.user_group_markup_bps / 10_000).toFixed(4))}×` }]
                    : []),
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
                      {(isImage || media || isWebTool) && <Badge variant="secondary">{entry.call_type}</Badge>}
                      {entry.loss_routed && <Badge variant="outline" className="border-amber-500/40 text-amber-700 dark:text-amber-300">{t("Served at a loss")}</Badge>}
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
                      {isWebTool ? `${webResultCount.toLocaleString()} ${t("results")}` : hasUnitUsage ? `${entry.credits.toLocaleString()} ${usageSuffix} · ${units}` : isImage || media ? units : formatTokens(totalTokens)}
                      <DetailTip title={hasUnitUsage || isWebTool ? t("Usage breakdown") : t("Token breakdown")} rows={tokenRows} />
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
                  <TableCell>
                    <Badge variant={entry.status === "success" ? "default" : "destructive"}>
                      {entry.status === "success" ? t("success") : t("error")}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    {entry.status === "error" ? (
                      <div className="flex max-w-72 items-center gap-1.5">
                        <span
                          className="block truncate text-xs text-destructive"
                          title={entry.error_message || t("Unknown error")}
                        >
                          {entry.error_message || t("Unknown error")}
                        </span>
                        <DetailTip
                          title={t("Error details")}
                          rows={[{ label: t("Error message"), value: entry.error_message || t("Unknown error") }]}
                        />
                      </div>
                    ) : (
                      entry.finish_reason || "-"
                    )}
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
