import { useState, useEffect, useRef } from "react"
import {
  type Provider,
  type CreateProviderRequest,
  type UpdateProviderRequest,
  type TestProviderResponse,
  listProviders,
  createProvider,
  updateProvider,
  deleteProvider,
  testProvider,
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
import { Badge } from "@/components/ui/badge"
import { DataPagination, RefreshButton } from "@/components/data-list-controls"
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
  Plus,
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
  9: { label: "MiniMax Token Plan", name: "minimax", api_type: "anthropic", base_url: "https://api.minimax.io/anthropic", test_model: "MiniMax-M3" },
  10: { label: "GLM Coding Plan", name: "glm", api_type: "anthropic", base_url: "https://api.z.ai/api/anthropic", test_model: "GLM-5.2" },
  7: { label: "Fal", name: "fal", api_type: "other", base_url: "https://fal.run", test_model: "fal-ai/flux/schnell", test_model_type: "image" },
  11: { label: "Kie", name: "kie", api_type: "other", base_url: "https://api.kie.ai", test_model: "gpt-image-2-text-to-image", test_model_type: "image" },
  12: { label: "APIMart", name: "apimart", api_type: "other", base_url: "https://api.apimart.ai", test_model: "gpt-image-2", test_model_type: "image" },
  13: { label: "Replicate", name: "replicate", api_type: "other", base_url: "https://api.replicate.com", test_model: "google/veo-3-fast", test_model_type: "video" },
  14: { label: "ElevenLabs", name: "elevenlabs", api_type: "other", base_url: "https://api.elevenlabs.io", test_model: "eleven_multilingual_v2", test_model_type: "audio" },
  15: { label: "Tavily", name: "tavily", api_type: "other", base_url: "https://api.tavily.com", test_model: "search", test_model_type: "search" },
  16: { label: "Exa", name: "exa", api_type: "other", base_url: "https://api.exa.ai", test_model: "search", test_model_type: "search" },
  17: { label: "SearXNG", name: "searxng", api_type: "other", base_url: "", test_model: "search", test_model_type: "search" },
  18: { label: "Browserbase", name: "browserbase", api_type: "other", base_url: "https://api.browserbase.com", test_model: "browser", test_model_type: "browser" },
  19: { label: "E2B", name: "e2b", api_type: "other", base_url: "https://api.e2b.app", test_model: "base", test_model_type: "sandbox" },
  20: { label: "Cloudflare Sandbox", name: "cloudflare-sandbox", api_type: "other", base_url: "", test_model: "", test_model_type: "sandbox" },
  21: { label: "BoxLite Server", name: "boxlite", api_type: "other", base_url: "", test_model: "alpine:latest", test_model_type: "sandbox" },
  6: { label: "OpenRouter", name: "openrouter", api_type: "openai", base_url: "https://openrouter.ai/api", test_model: "openai/gpt-4o-mini" },
  5: { label: "Custom", name: "", api_type: "openai", base_url: "", test_model: "" },
}
const PROVIDER_TYPE_GROUPS = [
  { label: "Language models", types: [1, 2, 6, 8, 9, 10] },
  { label: "Media generation", types: [7, 11, 12, 13, 14] },
  { label: "Web tools", types: [15, 16, 17] },
  { label: "Cloud environments", types: [18, 19, 20, 21] },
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
  { value: "search", label: "Web search" },
  { value: "fetch", label: "Web fetch" },
  { value: "browser", label: "Browser automation" },
]

const isSandboxProvider = (type: number) => type === 19 || type === 20 || type === 21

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
  if (type === 12) return `${base}/v1/${modelType === "video" ? "videos" : "images"}/generations` // APIMart
  if (type === 14) { // ElevenLabs: a different endpoint per media kind
    if (modelType === "music") return `${base}/v1/music`
    if (testModel.toLowerCase().includes("sound")) return `${base}/v1/sound-generation`
    return `${base}/v1/text-to-speech/{voice_id}`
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
  if (type === 15) return `${base}/${modelType === "fetch" ? "extract" : "search"}`
  if (type === 16) return `${base}/${modelType === "fetch" ? "contents" : "search"}`
  if (type === 17) return `${base}/search?format=json`
  if (type === 18) return `${base}/v1/sessions`
  if (type === 19) return `${base}/sandboxes`
  if (type === 20) return `${base}/v1/sandbox`
  if (type === 21) return `${base.replace(/\/v1$/, "")}/v1/boxes`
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
}

export default function ProvidersPage() {
  const { toast } = useToast()
  const { t } = useI18n()
  const [channels, setChannels] = useState<Provider[]>([])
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

  const [copiedName, setCopiedName] = useState<string | null>(null)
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
      test_model: channel.models?.[0] || PROVIDER_PRESETS[channel.type]?.test_model || "",
      test_model_type: PROVIDER_PRESETS[channel.type]?.test_model_type ?? (channel.api_type === "other" || channel.api_type === "openai-image" ? "image" : "chat"),
    })
    setTestResults(null)
    setTestError(null)
    setDialogOpen(true)
  }

  const openDeleteDialog = (channel: Provider) => {
    setDeletingChannel(channel)
    setDeleteDialogOpen(true)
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

  const handleToggleStatus = async (channel: Provider) => {
    const newStatus = channel.status === 1 ? 0 : 1
    try {
      await updateProvider(channel.id, { status: newStatus })
      toast({
        title: newStatus === 1 ? t("Provider enabled") : t("Provider disabled"),
      })
      fetchChannels()
    } catch (err) {
      toast({
        title: t("Failed to update status"),
        description: err instanceof Error ? err.message : t("Unknown error"),
        variant: "destructive",
      })
    }
  }

  const handleTest = async () => {
    setTestResults(null)
    const testModel = form.test_model.trim()
    if (!testModel && !isSandboxProvider(form.type)) {
      setTestError(t("Enter a model to test"))
      return
    }
    if (form.type !== 17 && !form.key && !editingChannel) {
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
        model_type: isSandboxProvider(form.type) ? "sandbox" : form.test_model_type,
      })
      setTestResults(result)
    } catch (err) {
      setTestError(err instanceof Error ? err.message : t("Test failed"))
    } finally {
      setTesting(false)
    }
  }

  const totalPages = Math.max(1, Math.ceil(channels.length / PAGE_SIZE))
  const currentPage = Math.min(page, totalPages)
  const visibleChannels = channels.slice((currentPage - 1) * PAGE_SIZE, currentPage * PAGE_SIZE)

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold tracking-tight">{t("Providers")}</h1>
          <p className="text-muted-foreground">
            {t("Manage upstream API providers and their configurations.")}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <RefreshButton loading={loading} onRefresh={fetchChannels} />
          <Button onClick={openCreateDialog}>
            <Plus className="mr-2 h-4 w-4" />
            {t("Add Provider")}
          </Button>
        </div>
      </div>

      <div className="data-panel"><Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("Name")}</TableHead>
              <TableHead>{t("API Type")}</TableHead>
              <TableHead>{t("Base URL")}</TableHead>
              <TableHead>{t("Status")}</TableHead>
              <TableHead>{t("Actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loading ? (
              <TableRow>
                <TableCell colSpan={5} className="h-28 text-center text-muted-foreground">
                  {t("Loading providers…")}
                </TableCell>
              </TableRow>
            ) : channels.length === 0 ? (
              <TableRow>
                <TableCell colSpan={5} className="h-32 text-center text-muted-foreground">
                  {t('No providers yet. Click "Add Provider" to create one.')}
                </TableCell>
              </TableRow>
            ) : (
            visibleChannels.map((channel) => (
              <TableRow key={channel.id}>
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
                <TableCell>{apiTypeLabel(channel.api_type)}</TableCell>
                <TableCell className="font-mono text-xs text-muted-foreground">
                  {channel.base_url || "default"}
                </TableCell>
                <TableCell>
                  <button onClick={() => handleToggleStatus(channel)}>
                    <Badge
                      className={
                        channel.status === 1
                          ? "bg-green-500/15 text-green-700 border-green-500/25 hover:bg-green-500/25 cursor-pointer"
                          : "bg-gray-500/15 text-gray-500 border-gray-500/25 hover:bg-gray-500/25 cursor-pointer"
                      }
                    >
                      {channel.status === 1 ? t("Enabled") : t("Disabled")}
                    </Badge>
                  </button>
                </TableCell>
                <TableCell>
                  <div className="flex items-center gap-1">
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
                  disabled={isSandboxProvider(form.type)}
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
              <Label htmlFor="key">{t("API Key")} {form.type === 17 && <span className="font-normal text-muted-foreground">({t("optional")})</span>}</Label>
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
                    : form.type === 17 ? t("Optional bearer token") : "sk-xxx..."
                }
              />
            </div>

            <div className="grid gap-2">
              <Label htmlFor="test_model">{isSandboxProvider(form.type) ? t("Sandbox template / image") : t("Test model")}</Label>
              <div className={isSandboxProvider(form.type) ? "grid" : "grid grid-cols-[1fr_180px] gap-2"}>
                <Input
                  id="test_model"
                  value={form.test_model}
                  onChange={(e) =>
                    setForm((f) => ({ ...f, test_model: e.target.value }))
                  }
                  placeholder={PROVIDER_PRESETS[form.type]?.test_model || "gpt-5.6-sol"}
                />
                {!isSandboxProvider(form.type) && <Select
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
                </Select>}
              </div>
              <p className="text-xs text-muted-foreground">
                {isSandboxProvider(form.type) ? t("Creates a 60-second cloud sandbox and releases it immediately. The test may incur a small provider charge.") : t("Sends one minimal request in the selected API format to verify the key and base URL. Image generation tests produce one real image and may incur upstream cost; video tests only queue a job and never render a clip.")}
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
