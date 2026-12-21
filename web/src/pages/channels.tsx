import { useState, useEffect, useRef } from "react"
import {
  type Provider,
  type CreateProviderRequest,
  type UpdateProviderRequest,
  type TestProviderResponse,
  type ProviderTestOutcome,
  listProviders,
  createProvider,
  updateProvider,
  deleteProvider,
  testProvider,
  testSavedProvider,
  refreshProviderBalance,
  refreshProviderBalances,
} from "@/lib/api"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Table,
  TableHeader,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
} from "@/components/ui/table"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogFooter,
  DialogTitle,
  DialogDescription,
} from "@/components/ui/dialog"
import { Switch } from "@/components/ui/switch"
import { DataPagination } from "@/components/data-list-controls"
import { ModelManagementHeader } from "@/components/model-management-header"
import { ConnectivityStatus, SelectionCheckbox } from "@/components/connectivity"
import { formatLatency, toggleInSet } from "@/lib/connectivity"
import { HoverTip } from "@/components/hover-tip"
import { PAGE_SIZE } from "@/lib/pagination"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"
import {
  Pencil,
  Trash2,
  FlaskConical,
  Loader2,
  CheckCircle2,
  XCircle,
  AlertTriangle,
  Copy,
  Check,
  Search,
  ChevronsUpDown,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  RefreshCw,
  Wallet,
} from "lucide-react"

interface ProviderPreset {
  label: string
  name: string // lowercase default for the name field
  api_type: string
  base_url: string
  test_model: string
  test_model_type?: string // model/capability type used by the connectivity test
}

// Built-in presets: picking a type auto-fills name, display name, API type,
// base URL and the default test model
const PROVIDER_PRESETS: Record<number, ProviderPreset> = {
  1: { label: "OpenAI", name: "openai", api_type: "openai", base_url: "https://api.openai.com/v1", test_model: "gpt-5.6-sol" },
  2: { label: "Anthropic", name: "anthropic", api_type: "anthropic", base_url: "https://api.anthropic.com", test_model: "claude-sonnet-5" },
  8: { label: "DeepSeek", name: "deepseek", api_type: "openai", base_url: "https://api.deepseek.com", test_model: "deepseek-v4-flash" },
  9: { label: "MiniMax", name: "minimax", api_type: "anthropic", base_url: "https://api.minimax.io/anthropic", test_model: "MiniMax-M3" },
  10: { label: "Z.AI", name: "z-ai", api_type: "anthropic", base_url: "https://api.z.ai/api/anthropic", test_model: "GLM-5.2" },
  7: { label: "Fal", name: "fal", api_type: "other", base_url: "https://fal.run", test_model: "fal-ai/flux/schnell", test_model_type: "image" },
  11: { label: "Kie", name: "kie", api_type: "other", base_url: "https://api.kie.ai", test_model: "gpt-image-2-text-to-image", test_model_type: "image" },
  12: { label: "APIMart", name: "apimart", api_type: "other", base_url: "https://api.apimart.ai", test_model: "gpt-image-2", test_model_type: "image" },
  13: { label: "Replicate", name: "replicate", api_type: "other", base_url: "https://api.replicate.com", test_model: "google/veo-3-fast", test_model_type: "video" },
  14: { label: "ElevenLabs", name: "elevenlabs", api_type: "other", base_url: "https://api.elevenlabs.io", test_model: "eleven_multilingual_v2", test_model_type: "audio" },
  22: { label: "Yir", name: "yir", api_type: "other", base_url: "https://gateway.yir.ai", test_model: "bytedance/seedance-2.0", test_model_type: "video" },
  23: { label: "TokenRouter", name: "tokenrouter", api_type: "other", base_url: "https://api.tokenrouter.cheap", test_model: "seedance-2.0-mini", test_model_type: "video" },
  6: { label: "OpenRouter", name: "openrouter", api_type: "openai", base_url: "https://openrouter.ai/api", test_model: "openai/gpt-4o-mini" },
  5: { label: "Custom", name: "", api_type: "openai", base_url: "", test_model: "" },
}
const PROVIDER_TYPE_GROUPS = [
  { label: "Language models", types: [1, 2, 6, 8, 9, 10] },
  { label: "Media generation", types: [7, 11, 12, 13, 14, 22, 23] },
  { label: "Custom integrations", types: [5] },
] as const
const TYPE_ORDER: number[] = PROVIDER_TYPE_GROUPS.flatMap((group) => [...group.types])

interface ProviderTypeOption {
  value: string
  label: string
}

interface ProviderTypeGroup {
  value: string
  items: ProviderTypeOption[]
}

interface ProviderTypePickerProps {
  groups: ProviderTypeGroup[]
  value: ProviderTypeOption | null
  onValueChange: (option: ProviderTypeOption) => void
  searchPlaceholder: string
  emptyLabel: string
  openLabel: string
}

function ProviderTypePicker({
  groups,
  value,
  onValueChange,
  searchPlaceholder,
  emptyLabel,
  openLabel,
}: ProviderTypePickerProps) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const rootRef = useRef<HTMLDivElement>(null)
  const normalizedQuery = query.trim().toLocaleLowerCase()
  const filteredGroups = groups
    .map((group) => ({
      ...group,
      items: group.items.filter((item) => item.label.toLocaleLowerCase().includes(normalizedQuery)),
    }))
    .filter((group) => group.items.length > 0)

  useEffect(() => {
    if (!open) return
    const handlePointerDown = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) {
        setOpen(false)
        setQuery("")
      }
    }
    document.addEventListener("pointerdown", handlePointerDown)
    return () => document.removeEventListener("pointerdown", handlePointerDown)
  }, [open])

  const close = () => {
    setOpen(false)
    setQuery("")
  }

  return (
    <div
      ref={rootRef}
      className="relative w-full"
      onKeyDown={(event) => {
        if (open && event.key === "Escape") {
          event.preventDefault()
          event.stopPropagation()
          close()
        }
      }}
    >
      <button
        id="type"
        type="button"
        aria-label={openLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => {
          setOpen((current) => !current)
          setQuery("")
        }}
        className="flex h-9 w-full items-center justify-between gap-2 rounded-lg border border-input bg-transparent px-3 text-left text-sm outline-none transition-colors hover:bg-accent/50 focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 aria-expanded:border-ring aria-expanded:ring-3 aria-expanded:ring-ring/50 dark:bg-input/30"
      >
        <span className="min-w-0 flex-1 truncate">{value?.label}</span>
        <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" />
      </button>

      {open && (
        <div className="absolute top-full left-0 z-[70] mt-1 w-full isolate overflow-hidden rounded-lg border border-border bg-popover text-popover-foreground opacity-100 shadow-xl">
          <div className="relative border-b border-border bg-popover p-2">
            <Search className="pointer-events-none absolute left-4 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <input
              autoFocus
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "ArrowDown") {
                  event.preventDefault()
                  rootRef.current?.querySelector<HTMLButtonElement>("[data-provider-option]")?.focus()
                }
              }}
              placeholder={searchPlaceholder}
              className="h-9 w-full rounded-md border border-input bg-background pr-3 pl-9 text-sm outline-none placeholder:text-muted-foreground focus:border-ring focus:ring-2 focus:ring-ring/40"
            />
          </div>

          <div role="listbox" className="max-h-80 overflow-y-auto overscroll-contain bg-popover p-1">
            {filteredGroups.length === 0 ? (
              <div className="px-3 py-8 text-center text-sm text-muted-foreground">{emptyLabel}</div>
            ) : filteredGroups.map((group) => (
              <div key={group.value} role="group" aria-label={group.value} className="pb-1 last:pb-0">
                <div className="sticky top-0 z-10 flex h-8 items-center justify-between bg-popover px-2.5 text-xs font-medium text-muted-foreground">
                  <span>{group.value}</span>
                  <span className="tabular-nums text-[11px] text-muted-foreground/70">{group.items.length}</span>
                </div>
                {group.items.map((option) => {
                  const selected = option.value === value?.value
                  return (
                    <button
                      key={option.value}
                      type="button"
                      role="option"
                      aria-selected={selected}
                      data-provider-option
                      onClick={() => {
                        onValueChange(option)
                        close()
                      }}
                      className="flex h-9 w-full min-w-0 items-center gap-2 rounded-md px-2 text-left text-sm outline-none hover:bg-accent focus-visible:bg-accent focus-visible:text-accent-foreground aria-selected:bg-accent"
                    >
                      <span className="flex size-4 shrink-0 items-center justify-center text-primary">
                        {selected && <Check className="size-4" />}
                      </span>
                      <span className="min-w-0 flex-1 truncate">{option.label}</span>
                    </button>
                  )
                })}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

// Legacy types kept for existing rows but no longer offered in the picker
const TYPE_LABELS: Record<number, string> = {
  ...Object.fromEntries(TYPE_ORDER.map((t) => [t, PROVIDER_PRESETS[t].label])),
  3: "Azure",
  4: "Gemini",
}

// What a connectivity test sends. Media providers serve several kinds of
// model under one key, so the request format is picked explicitly.
const TEST_MODEL_TYPES = [
  { value: "chat", label: "Text generation" },
  { value: "image", label: "Image generation" },
  { value: "video", label: "Video generation" },
  { value: "audio", label: "Audio generation" },
  { value: "music", label: "Music generation" },
]

const API_TYPE_OPTIONS = [
  { value: "anthropic", label: "Anthropic Messages" },
  { value: "openai", label: "OpenAI Chat Completions" },
  { value: "other", label: "Other" },
]
const apiTypeLabel = (value: string) =>
  API_TYPE_OPTIONS.find((o) => o.value === value)?.label ??
  (value === "openai-image" ? "Other" : value) // legacy value

// Preview of the endpoint a connectivity test actually calls, per API type
// and provider type (task-based providers have fixed submit endpoints)
const testEndpointFor = (baseUrl: string, apiType: string, testModel: string, type: number, modelType: string) => {
  const base = (baseUrl || "https://api.example.com").replace(/\/+$/, "")
  if (type === 11) return `${base}/api/v1/jobs/createTask` // Kie
  if (type === 12) { // APIMart: media on its task API, text on its OpenAI/Anthropic endpoints
    if (modelType === "chat") return `${base}/v1/${apiType === "anthropic" ? "messages" : "chat/completions"}`
    return `${base}/v1/${modelType === "video" ? "videos" : modelType === "music" ? "music" : "images"}/generations`
  }
  if (type === 14) { // ElevenLabs: a different endpoint per media kind
    if (modelType === "music") return `${base}/v1/music`
    if (testModel.toLowerCase().includes("sound")) return `${base}/v1/sound-generation`
    return `${base}/v1/text-to-speech/{voice_id}`
  }
  if (type === 22) { // Yir: unified async media gateway
    const host = base.replace(/\/v1$/, "")
    if (modelType === "video") return `${host}/v1/videos/generations`
    if (modelType === "audio" || modelType === "music") return `${host}/v1/audio/generations`
    return `${host}/v1/images/generations`
  }
  if (type === 23) { // TokenRouter: unified video/image/speech/chat gateway
    const host = base.replace(/\/v1$/, "")
    if (modelType === "chat") return `${host}/v1/${apiType === "anthropic" ? "messages" : "chat/completions"}`
    if (modelType === "video") {
      return testModel.toLowerCase().startsWith("kling")
        ? `${host}/v1/video/generate`
        : `${host}/v1/videos`
    }
    if (modelType === "audio") return `${host}/v1/audio/speech`
    return `${host}/v1/images/generations`
  }
  if (type === 9 && (modelType === "audio" || modelType === "music")) { // MiniMax native media APIs
    // The configured base URL points at MiniMax's chat dialect; media lives
    // under /v1 on the bare host.
    const host = base.replace(/\/(anthropic|v1)$/, "")
    return `${host}/v1/${modelType === "music" ? "music_generation" : "t2a_v2"}`
  }
  if (type === 13) { // Replicate
    return testModel.includes(":")
      ? `${base}/v1/predictions`
      : `${base}/v1/models/${testModel.replace(/^\/+/, "") || "{model}"}/predictions`
  }
  switch (apiType) {
    case "anthropic":
      return `${base}/v1/messages`
    case "other":
    case "openai-image": // legacy value
      return `${base}/${testModel.replace(/^\/+/, "") || "{model}"}`
    default:
      return `${base}/chat/completions`
  }
}

interface ChannelFormState {
  name: string
  display_name: string
  type: number
  api_type: string
  key: string
  base_url: string
  test_model: string
  test_model_type: string
  low_balance_threshold: string // blank = no warning
}

const emptyForm: ChannelFormState = {
  name: "",
  display_name: "",
  type: 1,
  api_type: "openai",
  key: "",
  base_url: "",
  test_model: "",
  test_model_type: "chat",
  low_balance_threshold: "",
}

const balanceUnitLabel = (unit: string) => unit === "credits" ? "credits" : unit === "characters" ? "characters" : unit || "USD"

// formatBalance renders a balance in its reported unit: currency amounts
// with their symbol, credits and characters as plain counts.
const formatBalance = (value: number, unit: string) => {
  if (unit === "USD") return `$${value.toLocaleString(undefined, { maximumFractionDigits: 2 })}`
  if (unit === "CNY") return `¥${value.toLocaleString(undefined, { maximumFractionDigits: 2 })}`
  return value.toLocaleString(undefined, { maximumFractionDigits: 0 })
}

// BalanceCell shows a provider's last fetched account balance, red when it
// is below the provider's warning threshold; when there is none, why not.
function BalanceCell({ channel, refreshing, onRefresh }: { channel: Provider; refreshing: boolean; onRefresh: () => void }) {
  const { t } = useI18n()
  const low = channel.balance_value != null && channel.low_balance_threshold != null && channel.balance_value < channel.low_balance_threshold
  const checked = channel.balance_checked_at ? `${t("Checked")}: ${new Date(channel.balance_checked_at).toLocaleString()}` : ""
  const refresh = <button type="button" onClick={onRefresh} disabled={refreshing} className="text-muted-foreground opacity-0 transition-opacity hover:text-foreground group-hover:opacity-100 disabled:opacity-100" title={t("Refresh balance")} aria-label={t("Refresh balance")}>
    <RefreshCw className={`size-3.5 ${refreshing ? "animate-spin" : ""}`} />
  </button>
  if (channel.balance_value == null) {
    return <span className="group inline-flex items-center gap-1.5 text-xs text-muted-foreground">
      {channel.balance_error
        ? <HoverTip width={300} trigger={<span className="cursor-help underline decoration-dotted underline-offset-2">{t("Unavailable")}</span>}><div className="text-[13px]">{channel.balance_error}</div>{checked && <div className="mt-1 text-[11px] text-muted-foreground">{checked}</div>}</HoverTip>
        : t("Not checked")}
      {refresh}
    </span>
  }
  const unit = channel.balance_unit === "credits" || channel.balance_unit === "characters" ? ` ${t(channel.balance_unit)}` : ""
  const stale = channel.balance_error ? `\n${t("Last refresh failed")}: ${channel.balance_error}` : ""
  return <span className="group inline-flex items-center gap-1.5">
    <span className={`text-sm tabular-nums ${low ? "font-semibold text-destructive" : ""}`} title={`${checked}${low ? `\n${t("Below the warning threshold of {value}", { value: formatBalance(channel.low_balance_threshold ?? 0, channel.balance_unit) })}` : ""}${stale}`}>
      {formatBalance(channel.balance_value, channel.balance_unit)}{unit && <span className="text-xs font-normal text-muted-foreground">{unit}</span>}
    </span>
    {low && <span className="rounded bg-destructive/10 px-1.5 py-0.5 text-[11px] font-medium text-destructive">{t("Low")}</span>}
    {refresh}
  </span>
}

type SortKey = "name" | "status" | "connectivity"
type SortDirection = "asc" | "desc"

// sortValue orders providers ascending: by name, enabled first, and fastest
// passing test first with failures after; null (never tested) always sorts last.
function sortValue(channel: Provider, key: SortKey): string | number | null {
  if (key === "name") return channel.name.toLowerCase()
  if (key === "status") return channel.status === 1 ? 0 : 1
  if (!channel.last_test_at) return null
  return channel.last_test_ok ? channel.last_test_latency_ms : Number.MAX_SAFE_INTEGER
}

export default function ProvidersPage() {
  const { toast } = useToast()
  const { t } = useI18n()
  const [channels, setChannels] = useState<Provider[]>([])
  const [togglingIds, setTogglingIds] = useState<Set<number>>(new Set())
  const [testingIds, setTestingIds] = useState<Set<number>>(new Set())
  const [balanceIds, setBalanceIds] = useState<Set<number>>(new Set()) // providers whose balance is refreshing
  const [refreshingBalances, setRefreshingBalances] = useState(false)
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set())
  const [batchTesting, setBatchTesting] = useState(false)
  const [loading, setLoading] = useState(true)
  const [page, setPage] = useState(1)

  // Dialog state
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editingChannel, setEditingChannel] = useState<Provider | null>(null)
  const [form, setForm] = useState<ChannelFormState>(emptyForm)
  const [saving, setSaving] = useState(false)

  // Delete dialog state
  const [deleteDialogOpen, setDeleteDialogOpen] = useState(false)
  const [deletingChannel, setDeletingChannel] = useState<Provider | null>(null)
  const [deleting, setDeleting] = useState(false)

  // Test state
  const [testing, setTesting] = useState(false)
  const [testResults, setTestResults] = useState<TestProviderResponse | null>(null)
  const [testError, setTestError] = useState<string | null>(null)
  // the config the dialog test ran against; its result is saved only if unchanged
  const [testedConfig, setTestedConfig] = useState<string | null>(null)

  const [copiedName, setCopiedName] = useState<string | null>(null)
  const [sortKey, setSortKey] = useState<SortKey | null>(null)
  const [sortDirection, setSortDirection] = useState<SortDirection>("asc")
  const providerTypeGroups: ProviderTypeGroup[] = [
    ...PROVIDER_TYPE_GROUPS.map((group) => ({
      value: t(group.label),
      items: group.types.map((type) => ({ value: String(type), label: PROVIDER_PRESETS[type].label })),
    })),
    ...(!TYPE_ORDER.includes(form.type) ? [{
      value: t("Legacy providers"),
      items: [{ value: String(form.type), label: TYPE_LABELS[form.type] || `Unknown (${form.type})` }],
    }] : []),
  ]
  const selectedProviderType = providerTypeGroups.flatMap((group) => group.items).find((item) => item.value === String(form.type)) ?? null

  const selectProviderType = (type: number) => {
    const preset = PROVIDER_PRESETS[type]
    setForm((current) => ({
      ...current,
      type,
      name: type === 5 ? current.name : preset?.name ?? current.name,
      display_name: type === 5 ? current.display_name : preset?.label ?? current.display_name,
      api_type: preset?.api_type ?? current.api_type,
      base_url: preset?.base_url ?? current.base_url,
      test_model: preset?.test_model ?? current.test_model,
      test_model_type: preset?.test_model_type ?? current.test_model_type,
    }))
  }

  const copyName = async (name: string) => {
    try {
      await navigator.clipboard.writeText(name)
      setCopiedName(name)
      setTimeout(() => setCopiedName(c => (c === name ? null : c)), 1500)
    } catch {
      toast({ title: t("Copy failed"), variant: "destructive" })
    }
  }

  const fetchChannels = async () => {
    try {
      setLoading(true)
      const data = await listProviders()
      setChannels(data || [])
    } catch (err) {
      toast({
        title: t("Failed to load providers"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    fetchChannels()
  }, [])

  const openCreateDialog = () => {
    setEditingChannel(null)
    const preset = PROVIDER_PRESETS[emptyForm.type]
    setForm({ ...emptyForm, name: preset.name, display_name: preset.label, api_type: preset.api_type, base_url: preset.base_url, test_model: preset.test_model, test_model_type: preset.test_model_type ?? "chat" })
    setTestResults(null)
    setTestError(null)
    setDialogOpen(true)
  }

  const openEditDialog = (channel: Provider) => {
    setEditingChannel(channel)
    setForm({
      name: channel.name,
      display_name: channel.display_name || "",
      type: channel.type,
      api_type: channel.api_type,
      key: "",
      base_url: channel.base_url,
      test_model: channel.test_model || channel.models?.[0] || PROVIDER_PRESETS[channel.type]?.test_model || "",
      test_model_type: channel.test_model_type || (PROVIDER_PRESETS[channel.type]?.test_model_type ?? (channel.api_type === "other" || channel.api_type === "openai-image" ? "image" : "chat")),
      low_balance_threshold: channel.low_balance_threshold == null ? "" : String(channel.low_balance_threshold),
    })
    setTestResults(null)
    setTestError(null)
    setDialogOpen(true)
  }

  const openDeleteDialog = (channel: Provider) => {
    setDeletingChannel(channel)
    setDeleteDialogOpen(true)
  }

  const testConfigKey = () => JSON.stringify([form.type, form.api_type, form.key, form.base_url, form.test_model.trim(), form.test_model_type])
  const savedTestResult = (): ProviderTestOutcome | undefined => {
    const result = testResults?.results[0]
    if (!result || testedConfig !== testConfigKey()) return undefined
    return { success: result.success, latency_ms: testResults.latency_ms, error: result.error ?? "" }
  }

  const handleSave = async () => {
    if (!form.name.trim()) {
      toast({ title: t("Name is required"), variant: "destructive" })
      return
    }

    try {
      setSaving(true)
      if (editingChannel) {
        const req: UpdateProviderRequest = {
          name: form.name,
          display_name: form.display_name,
          type: form.type,
          api_type: form.api_type,
          base_url: form.base_url,
          test_model: form.test_model.trim(),
          test_model_type: form.test_model_type,
          test_result: savedTestResult(),
          low_balance_threshold: form.low_balance_threshold.trim() === "" ? null : Math.max(0, Number(form.low_balance_threshold) || 0),
        }
        if (form.key) {
          req.key = form.key
        }
        await updateProvider(editingChannel.id, req)
        toast({ title: t("Provider updated") })
      } else {
        if (form.type !== 17 && !form.key.trim()) {
          toast({ title: t("Key is required"), variant: "destructive" })
          setSaving(false)
          return
        }
        const req: CreateProviderRequest = {
          name: form.name,
          display_name: form.display_name,
          type: form.type,
          api_type: form.api_type,
          key: form.key,
          base_url: form.base_url,
          test_model: form.test_model.trim(),
          test_model_type: form.test_model_type,
          test_result: savedTestResult(),
        }
        await createProvider(req)
        toast({ title: t("Provider created") })
      }
      setDialogOpen(false)
      fetchChannels()
    } catch (err) {
      toast({
        title: t("Failed to save provider"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async () => {
    if (!deletingChannel) return
    try {
      setDeleting(true)
      await deleteProvider(deletingChannel.id)
      toast({ title: t("Provider deleted") })
      setDeleteDialogOpen(false)
      setDeletingChannel(null)
      fetchChannels()
    } catch (err) {
      toast({
        title: t("Failed to delete provider"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setDeleting(false)
    }
  }

  // Flip the switch immediately and roll back if the update fails, so the
  // list never reloads (and loses its scroll position) for a status change.
  const handleToggleStatus = async (channel: Provider) => {
    const newStatus = channel.status === 1 ? 0 : 1
    const setStatus = (status: number) => setChannels((list) => list.map((c) => (c.id === channel.id ? { ...c, status } : c)))
    const setToggling = (on: boolean) => setTogglingIds((ids) => {
      const next = new Set(ids)
      if (on) next.add(channel.id)
      else next.delete(channel.id)
      return next
    })
    setStatus(newStatus)
    setToggling(true)
    try {
      await updateProvider(channel.id, { status: newStatus })
      toast({
        title: newStatus === 1 ? t("Provider enabled") : t("Provider disabled"),
      })
    } catch (err) {
      setStatus(channel.status)
      toast({
        title: t("Failed to update status"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    } finally {
      setToggling(false)
    }
  }

  // runQuickTest tests one saved provider and reports whether it passed.
  // Batch runs pass silent and summarize in a single toast instead.
  const runQuickTest = async (channel: Provider, silent = false): Promise<boolean> => {
    const setTestingFlag = (on: boolean) => setTestingIds((ids) => {
      const next = new Set(ids)
      if (on) next.add(channel.id)
      else next.delete(channel.id)
      return next
    })
    setTestingFlag(true)
    try {
      // Providers saved before test models were stored fall back to the preset
      const { result, latency_ms, data } = await testSavedProvider(channel.id, PROVIDER_PRESETS[channel.type])
      setChannels((list) => list.map((c) => (c.id === channel.id ? { ...c, ...data } : c)))
      if (!silent) {
        toast(result.success
          ? { title: t("{name} is reachable", { name: channel.name }), description: `${result.model} · ${formatLatency(latency_ms)}${result.warning ? ` · ${result.warning}` : ""}` }
          : { title: t("{name} test failed", { name: channel.name }), description: result.error, variant: "destructive" })
      }
      return result.success
    } catch (err) {
      if (!silent) {
        toast({ title: t("{name} test failed", { name: channel.name }), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
      }
      return false
    } finally {
      setTestingFlag(false)
    }
  }

  const toggleSelected = (id: number, on: boolean) => setSelectedIds((ids) => {
    const next = new Set(ids)
    if (on) next.add(id)
    else next.delete(id)
    return next
  })

  // Tests the selected providers, or selects and tests the current page when
  // nothing is selected. All tests run in parallel.
  const handleBatchTest = async () => {
    let targets = channels.filter((c) => selectedIds.has(c.id))
    if (targets.length === 0) {
      targets = visibleChannels
      setSelectedIds(new Set(targets.map((c) => c.id)))
    }
    if (targets.length === 0) return
    setBatchTesting(true)
    try {
      const outcomes = await Promise.all(targets.map((c) => runQuickTest(c, true)))
      const passed = outcomes.filter(Boolean).length
      const failed = outcomes.length - passed
      toast({
        title: t("Batch test finished"),
        description: t("{passed} passed, {failed} failed", { passed, failed }),
        variant: failed > 0 && passed === 0 ? "destructive" : undefined,
      })
    } finally {
      setBatchTesting(false)
    }
  }

  const handleRefreshBalance = async (channel: Provider) => {
    setBalanceIds((ids) => toggleInSet(ids, channel.id, true))
    try {
      const updated = await refreshProviderBalance(channel.id)
      setChannels((list) => list.map((c) => (c.id === channel.id ? { ...c, ...updated } : c)))
    } catch (err) {
      toast({ title: t("Failed to refresh balance"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setBalanceIds((ids) => toggleInSet(ids, channel.id, false))
    }
  }

  const handleRefreshBalances = async () => {
    setRefreshingBalances(true)
    setBalanceIds(new Set(channels.filter((c) => c.status === 1).map((c) => c.id)))
    try {
      const updated = new Map((await refreshProviderBalances()).map((p) => [p.id, p]))
      setChannels((list) => list.map((c) => ({ ...c, ...(updated.get(c.id) ?? {}) })))
    } catch (err) {
      toast({ title: t("Failed to refresh balance"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally {
      setRefreshingBalances(false)
      setBalanceIds(new Set())
    }
  }

  const handleTest = async () => {
    setTestResults(null)
    const testModel = form.test_model.trim()
    if (!testModel) {
      setTestError(t("Enter a model to test"))
      return
    }
    if (!form.key && !editingChannel) {
      setTestError(t("Key is required to test"))
      return
    }

    try {
      setTesting(true)
      setTestError(null)
      const result = await testProvider({
        type: form.type,
        api_type: form.api_type,
        key: form.key,
        provider_id: editingChannel?.id,
        base_url: form.base_url || undefined,
        models: testModel ? [testModel] : [],
        model_type: form.test_model_type,
      })
      setTestResults(result)
      setTestedConfig(testConfigKey())
    } catch (err) {
      setTestError(err instanceof Error ? err.message : t("Test failed"))
    } finally {
      setTesting(false)
    }
  }

  const toggleSort = (key: SortKey) => {
    setPage(1)
    if (sortKey === key) {
      setSortDirection((current) => current === "asc" ? "desc" : "asc")
    } else {
      setSortKey(key)
      setSortDirection("asc")
    }
  }

  const sortIcon = (key: SortKey) => {
    if (sortKey !== key) return <ArrowUpDown className="h-3.5 w-3.5 opacity-45" />
    return sortDirection === "desc"
      ? <ArrowDown className="h-3.5 w-3.5" />
      : <ArrowUp className="h-3.5 w-3.5" />
  }

  const sortedChannels = sortKey ? [...channels].sort((a, b) => {
    const aValue = sortValue(a, sortKey)
    const bValue = sortValue(b, sortKey)
    if (aValue === null && bValue === null) return 0
    if (aValue === null) return 1
    if (bValue === null) return -1
    const result = typeof aValue === "string" ? aValue.localeCompare(bValue as string) : aValue - (bValue as number)
    return sortDirection === "asc" ? result : -result
  }) : channels
  const totalPages = Math.max(1, Math.ceil(sortedChannels.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleChannels = sortedChannels.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return (
    <div className="space-y-6">
      <ModelManagementHeader
        page="providers"
        loading={loading}
        onRefresh={fetchChannels}
        onCreate={openCreateDialog}
        actions={
          <>
          <Button variant="outline" onClick={handleRefreshBalances} disabled={refreshingBalances || loading || channels.length === 0}>
            <Wallet className={`mr-2 h-4 w-4 ${refreshingBalances ? "animate-pulse" : ""}`} />
            {t("Refresh balances")}
          </Button>
          <Button variant="outline" onClick={handleBatchTest} disabled={batchTesting || loading || channels.length === 0}>
            {batchTesting ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : <FlaskConical className="mr-2 h-4 w-4" />}
            {selectedIds.size > 0 ? t("Batch test ({count})", { count: selectedIds.size }) : t("Batch test")}
          </Button>
          </>
        }
      />

      <div className="data-panel"><Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">
                <SelectionCheckbox
                  checked={visibleChannels.length > 0 && visibleChannels.every((c) => selectedIds.has(c.id))}
                  indeterminate={visibleChannels.some((c) => selectedIds.has(c.id)) && !visibleChannels.every((c) => selectedIds.has(c.id))}
                  onChange={(on) => setSelectedIds((ids) => {
                    const next = new Set(ids)
                    for (const c of visibleChannels) {
                      if (on) next.add(c.id)
                      else next.delete(c.id)
                    }
                    return next
                  })}
                  label={t("Select all on this page")}
                />
              </TableHead>
              <TableHead>
                <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort("name")}>
                  {t("Name")} {sortIcon("name")}
                </button>
              </TableHead>
              <TableHead>{t("Base URL")}</TableHead>
              <TableHead>
                <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort("status")}>
                  {t("Status")} {sortIcon("status")}
                </button>
              </TableHead>
              <TableHead>
                <button type="button" className="inline-flex items-center gap-1.5 hover:text-foreground" onClick={() => toggleSort("connectivity")}>
                  {t("Connectivity")} {sortIcon("connectivity")}
                </button>
              </TableHead>
              <TableHead>{t("Balance")}</TableHead>
              <TableHead>{t("Actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell colSpan={7} className="h-28 text-center text-muted-foreground">
                  {t("Loading providers…")}
                </TableCell>
              </TableRow>
            ) : channels.length === 0 ? (
              <TableRow>
                <TableCell colSpan={7} className="h-32 text-center text-muted-foreground">
                  {t('No providers yet. Click "Add Provider" to create one.')}
                </TableCell>
              </TableRow>
            ) : (
            visibleChannels.map((channel) => (
              <TableRow key={channel.id} data-state={selectedIds.has(channel.id) ? "selected" : undefined}>
                <TableCell className="w-10">
                  <SelectionCheckbox
                    checked={selectedIds.has(channel.id)}
                    onChange={(on) => toggleSelected(channel.id, on)}
                    label={t("Select {name}", { name: channel.name })}
                  />
                </TableCell>
                <TableCell>
                  <div className="flex items-center gap-2">
                    <span className="font-medium">{channel.name}</span>
                    <button type="button" onClick={() => copyName(channel.name)} className="cursor-pointer text-muted-foreground transition-colors hover:text-foreground" title={t("Copy name")} aria-label="Copy name">
                      {copiedName === channel.name ? <Check className="h-3.5 w-3.5 text-emerald-600"/> : <Copy className="h-3.5 w-3.5"/>}
                    </button>
                  </div>
                  {channel.display_name && channel.display_name !== channel.name && (
                    <div className="mt-0.5 text-xs text-muted-foreground">{channel.display_name}</div>
                  )}
                </TableCell>
                <TableCell>
                  <div className="font-mono text-xs text-muted-foreground">{channel.base_url || "default"}</div>
                  <div className="mt-0.5 text-xs text-muted-foreground/70">{t(apiTypeLabel(channel.api_type))}</div>
                </TableCell>
                <TableCell>
                  <Switch
                    checked={channel.status === 1}
                    disabled={togglingIds.has(channel.id)}
                    onCheckedChange={() => handleToggleStatus(channel)}
                    aria-label={channel.status === 1 ? t("Enabled") : t("Disabled")}
                    title={channel.status === 1 ? t("Enabled") : t("Disabled")}
                  />
                </TableCell>
                <TableCell>
                  <ConnectivityStatus result={channel} testing={testingIds.has(channel.id)} />
                </TableCell>
                <TableCell>
                  <BalanceCell channel={channel} refreshing={balanceIds.has(channel.id)} onRefresh={() => handleRefreshBalance(channel)} />
                </TableCell>
                <TableCell>
                  <div className="flex items-center gap-1">
                    <Button
                      variant="ghost"
                      size="icon"
                      disabled={testingIds.has(channel.id)}
                      onClick={() => runQuickTest(channel)}
                      title={t("Test connectivity")}
                      aria-label={t("Test connectivity")}
                    >
                      {testingIds.has(channel.id) ? <Loader2 className="h-4 w-4 animate-spin" /> : <FlaskConical className="h-4 w-4" />}
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      onClick={() => openEditDialog(channel)}
                    >
                      <Pencil className="h-4 w-4" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      onClick={() => openDeleteDialog(channel)}
                    >
                      <Trash2 className="h-4 w-4 text-destructive" />
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            )))}
          </TableBody>
        </Table></div>

      <DataPagination page={currentPage} total={channels.length} loading={loading} onPageChange={setPage} />

      {/* Create / Edit Dialog */}
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {editingChannel ? t("Edit Provider") : t("Create Provider")}
            </DialogTitle>
            <DialogDescription>
              {editingChannel
                ? t("Update the provider configuration.")
                : t("Add a new upstream API provider.")}
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4 py-4">
            <div className="grid grid-cols-2 gap-4">
              <div className="grid gap-2">
                <Label htmlFor="type">{t("Provider Type")}</Label>
                <ProviderTypePicker
                  groups={providerTypeGroups}
                  value={selectedProviderType}
                  onValueChange={(option) => selectProviderType(Number(option.value))}
                  searchPlaceholder={t("Search providers…")}
                  emptyLabel={t("No providers found")}
                  openLabel={t("Open provider types")}
                />
              </div>

              <div className="grid gap-2">
                <Label htmlFor="api_type">{t("API Type")}</Label>
                <Select
                  value={form.api_type}
                  onValueChange={(v) =>
                    setForm((f) => ({ ...f, api_type: String(v) }))
                  }
                  items={API_TYPE_OPTIONS}
                >
                  <SelectTrigger id="api_type" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {API_TYPE_OPTIONS.map((t) => (
                      <SelectItem key={t.value} value={t.value}>
                        {t.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div className="grid grid-cols-2 gap-4">
              <div className="grid gap-2">
                <Label htmlFor="name">{t("Provider Name")}</Label>
                <Input
                  id="name"
                  value={form.name}
                  onChange={(e) =>
                    setForm((f) => ({ ...f, name: e.target.value }))
                  }
                  placeholder="my-provider"
                />
              </div>
              <div className="grid gap-2">
                <Label htmlFor="display_name">
                  {t("Display name")}{" "}
                  <span className="font-normal text-muted-foreground">({t("optional")})</span>
                </Label>
                <Input
                  id="display_name"
                  value={form.display_name}
                  onChange={(e) =>
                    setForm((f) => ({ ...f, display_name: e.target.value }))
                  }
                  placeholder={t("My Provider")}
                />
              </div>
            </div>


            <div className="grid gap-2">
              <Label htmlFor="base_url">{t("API Base URL")}</Label>
              <Input
                id="base_url"
                value={form.base_url}
                onChange={(e) =>
                  setForm((f) => ({ ...f, base_url: e.target.value }))
                }
                placeholder="https://api.openai.com/v1"
              />
            </div>

            <div className="grid gap-2">
              <Label htmlFor="key">{t("API Key")}</Label>
              <Input
                id="key"
                type="password"
                value={form.key}
                onChange={(e) =>
                  setForm((f) => ({ ...f, key: e.target.value }))
                }
                placeholder={
                  editingChannel
                    ? t("Leave empty to keep current")
                    : "sk-xxx..."
                }
              />
            </div>

            {editingChannel && <div className="grid gap-2">
              <Label htmlFor="low_balance_threshold">{t("Low balance warning")}</Label>
              <Input
                id="low_balance_threshold"
                type="number"
                min="0"
                step="any"
                value={form.low_balance_threshold}
                onChange={(e) => setForm((f) => ({ ...f, low_balance_threshold: e.target.value }))}
                placeholder={t("Off")}
              />
              <p className="text-xs text-muted-foreground">
                {editingChannel.balance_value != null
                  ? t("Flag this provider when its balance drops below this value ({unit}). Current balance: {balance}.", { unit: t(balanceUnitLabel(editingChannel.balance_unit)), balance: formatBalance(editingChannel.balance_value, editingChannel.balance_unit) })
                  : t("Flag this provider when its balance drops below this value, in the unit its balance is reported in.")}
              </p>
            </div>}

            <div className="grid gap-2">
              <Label htmlFor="test_model">{t("Test model")}</Label>
              <div className="grid grid-cols-[1fr_180px] gap-2">
                <Input
                  id="test_model"
                  value={form.test_model}
                  onChange={(e) =>
                    setForm((f) => ({ ...f, test_model: e.target.value }))
                  }
                  placeholder={PROVIDER_PRESETS[form.type]?.test_model || "gpt-5.6-sol"}
                />
                <Select
                  value={form.test_model_type}
                  onValueChange={(v) => setForm((f) => ({ ...f, test_model_type: String(v) }))}
                  items={TEST_MODEL_TYPES.map((o) => ({ value: o.value, label: t(o.label) }))}
                >
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TEST_MODEL_TYPES.map((o) => (
                      <SelectItem key={o.value} value={o.value}>
                        {t(o.label)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("Sends one minimal request in the selected API format to verify the key and base URL. Image generation tests produce one real image and may incur upstream cost; video tests only queue a job and never render a clip.")}
              </p>
              <p className="text-xs text-muted-foreground">
                {t("Test endpoint:")} <span className="break-all font-mono">{testEndpointFor(form.base_url, form.api_type, form.test_model, Number(form.type), form.test_model_type)}</span>
              </p>
            </div>

          </div>

          <DialogFooter>
            {/* Test result / validation errors shown inline, left of the buttons */}
            <div className="min-w-0 flex-1 self-center text-left">
              {testError ? (
                <div className="flex min-w-0 items-start gap-1.5 text-red-600">
                  <XCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span className="min-w-0 break-all text-sm">{testError}</span>
                </div>
              ) : testResults?.results[0] ? (
                testResults.results[0].success ? (
                  testResults.results[0].warning ? (
                    <div className="flex min-w-0 items-start gap-1.5 text-amber-600">
                      <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                      <span className="min-w-0">
                        <span className="text-sm font-medium">{t("Test passed")}</span>
                        <span className="block max-h-16 overflow-y-auto break-all font-mono text-xs leading-relaxed">
                          {testResults.results[0].warning}
                        </span>
                      </span>
                    </div>
                  ) : (
                  <span className="flex items-center gap-1.5 text-sm text-green-600">
                    <CheckCircle2 className="h-4 w-4 shrink-0" />
                    {t("Test passed")}
                  </span>
                  )
                ) : (
                  <div className="flex min-w-0 items-start gap-1.5 text-red-600">
                    <XCircle className="mt-0.5 h-4 w-4 shrink-0" />
                    <span className="max-h-16 min-w-0 overflow-y-auto break-all font-mono text-xs leading-relaxed">
                      {testResults.results[0].error || t("Test failed")}
                    </span>
                  </div>
                )
              ) : null}
            </div>
            <Button
              variant="outline"
              onClick={handleTest}
              disabled={testing || saving}
            >
              {testing ? (
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
              ) : (
                <FlaskConical className="mr-1.5 h-4 w-4" />
              )}
              {t("Test")}
            </Button>
            <Button onClick={handleSave} disabled={saving || testing}>
              {saving && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
              {t("Save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("Delete Provider")}</DialogTitle>
            <DialogDescription>
              {t('Are you sure you want to delete "{name}"? This action cannot be undone.', { name: deletingChannel?.name ?? "" })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteDialogOpen(false)}
              disabled={deleting}
            >
              {t("Cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={handleDelete}
              disabled={deleting}
            >
              {deleting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
              {t("Delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
