import { useCallback, useEffect, useMemo, useState } from "react"
import { Check, Copy, Search } from "lucide-react"

import { listAvailableModels, type AvailableModel } from "@/lib/api"
import { PriceSummary } from "@/components/price-summary"
import { rowsFromPublishedRules } from "@/lib/price-ranges"
import { MODEL_TYPE_OPTIONS } from "@/lib/pricing"
import { RefreshButton } from "@/components/data-list-controls"
import { Badge } from "@/components/ui/badge"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

const typeLabel = (type: string) => MODEL_TYPE_OPTIONS.find((option) => option.value === type)?.label ?? type

export default function AvailableModelsPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [models, setModels] = useState<AvailableModel[]>([])
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState("")
  const [typeFilter, setTypeFilter] = useState("all")
  const [copied, setCopied] = useState("")

  // loading starts true and is only cleared in promise callbacks, so the
  // initial fetch from the effect never sets state synchronously
  const loadModels = useCallback(() => listAvailableModels()
    .then(setModels)
    .catch((err) => toast({ title: t("Failed to load models"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" }))
    .finally(() => setLoading(false)), [toast, t])

  useEffect(() => { void loadModels() }, [loadModels])

  const types = useMemo(() => MODEL_TYPE_OPTIONS.filter((option) => models.some((item) => item.type === option.value)), [models])
  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase()
    return models
      .filter((item) => typeFilter === "all" || item.type === typeFilter)
      .filter((item) => !needle || item.name.toLowerCase().includes(needle) || item.display_name?.toLowerCase().includes(needle))
      .sort((a, b) => MODEL_TYPE_OPTIONS.findIndex((o) => o.value === a.type) - MODEL_TYPE_OPTIONS.findIndex((o) => o.value === b.type) || a.name.localeCompare(b.name))
  }, [models, query, typeFilter])

  async function copyName(name: string) {
    try {
      await navigator.clipboard.writeText(name)
      setCopied(name)
      window.setTimeout(() => setCopied((current) => current === name ? "" : current), 1500)
    } catch {
      toast({ title: t("Copy failed"), description: t("Unable to copy to clipboard."), variant: "destructive" })
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">{t("Model Pricing")}</h1>
          <p className="text-muted-foreground">{t("Models you can call with your API keys, and what each one costs.")}</p>
        </div>
        <RefreshButton loading={loading} onRefresh={() => { setLoading(true); return loadModels() }} />
      </div>
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex w-fit flex-wrap items-center rounded-lg border bg-muted/35 p-1" role="tablist" aria-label={t("Type")}>
          {[{ value: "all", label: "All" }, ...types].map((option) => (
            <button
              key={option.value}
              type="button"
              role="tab"
              aria-selected={typeFilter === option.value}
              onClick={() => setTypeFilter(option.value)}
              className={`rounded-md px-4 py-1.5 text-sm font-medium transition-colors ${typeFilter === option.value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground"}`}
            >
              {t(option.label)}
            </button>
          ))}
        </div>
        <div className="relative sm:w-72">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-9" placeholder={t("Search models…")} value={query} onChange={(event) => setQuery(event.target.value)} />
        </div>
      </div>
      <div className="data-panel">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("Model")}</TableHead>
              <TableHead>{t("Type")}</TableHead>
              <TableHead>{t("Price")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading && models.length === 0 ? (
              <TableRow><TableCell colSpan={3} className="h-28 text-center text-muted-foreground">{t("Loading models…")}</TableCell></TableRow>
            ) : visible.length === 0 ? (
              <TableRow><TableCell colSpan={3} className="h-32 text-center text-muted-foreground">{models.length === 0 ? t("No models are available to your account yet.") : t("No results")}</TableCell></TableRow>
            ) : visible.map((item) => (
              <TableRow key={item.name}>
                <TableCell className="align-top">
                  <div className="flex items-center gap-1.5">
                    <span className="font-mono text-sm font-medium">{item.name}</span>
                    <button
                      type="button"
                      onClick={() => void copyName(item.name)}
                      className="grid size-6 place-items-center rounded text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                      title={t("Copy")}
                      aria-label={`${t("Copy")} ${item.name}`}
                    >
                      {copied === item.name ? <Check className="size-3.5 text-emerald-600" /> : <Copy className="size-3.5" />}
                    </button>
                  </div>
                  {item.display_name && item.display_name !== item.name && <div className="text-xs text-muted-foreground">{item.display_name}</div>}
                </TableCell>
                <TableCell className="align-top"><Badge variant="outline">{t(typeLabel(item.type))}</Badge></TableCell>
                <TableCell className="align-top"><PriceSummary rules={rowsFromPublishedRules(item.pricing)} modelType={item.type} emptyLabel="Free" /></TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
