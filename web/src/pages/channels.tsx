import { useState, useEffect } from "react"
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
} from "lucide-react"

interface ProviderPreset {
  label: string
  api_type: string
  base_url: string
  test_model: string
}

// Built-in presets: picking a type auto-fills name, API type, base URL and
// the default test model
const PROVIDER_PRESETS: Record<number, ProviderPreset> = {
  1: { label: "OpenAI", api_type: "openai", base_url: "https://api.openai.com/v1", test_model: "gpt-5.6-sol" },
  2: { label: "Anthropic", api_type: "anthropic", base_url: "https://api.anthropic.com", test_model: "claude-sonnet-5" },
  8: { label: "DeepSeek", api_type: "openai", base_url: "https://api.deepseek.com", test_model: "deepseek-v4-flash" },
  9: { label: "MiniMax Token Plan", api_type: "anthropic", base_url: "https://api.minimax.io/anthropic", test_model: "MiniMax-M3" },
  10: { label: "GLM Coding Plan", api_type: "anthropic", base_url: "https://api.z.ai/api/anthropic", test_model: "GLM-5.2" },
  7: { label: "Fal", api_type: "other", base_url: "https://fal.run", test_model: "fal-ai/flux/schnell" },
  6: { label: "OpenRouter", api_type: "openai", base_url: "https://openrouter.ai/api", test_model: "xiaomi/mimo-v2.5" },
  5: { label: "Custom", api_type: "openai", base_url: "", test_model: "" },
}
const TYPE_ORDER = [1, 2, 6, 8, 9, 10, 7, 5]

// Legacy types kept for existing rows but no longer offered in the picker
const TYPE_LABELS: Record<number, string> = {
  ...Object.fromEntries(TYPE_ORDER.map((t) => [t, PROVIDER_PRESETS[t].label])),
  3: "Azure",
  4: "Gemini",
}

const API_TYPE_OPTIONS = [
  { value: "anthropic", label: "Anthropic Messages" },
  { value: "openai", label: "OpenAI Chat Completions" },
  { value: "other", label: "Other" },
]
const apiTypeLabel = (value: string) =>
  API_TYPE_OPTIONS.find((o) => o.value === value)?.label ??
  (value === "openai-image" ? "Other" : value) // legacy value

// Preview of the endpoint a connectivity test actually calls, per API type
const testEndpointFor = (baseUrl: string, apiType: string, testModel: string) => {
  const base = (baseUrl || "https://api.example.com").replace(/\/+$/, "")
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
  type: number
  api_type: string
  key: string
  base_url: string
  test_model: string
}

const emptyForm: ChannelFormState = {
  name: "",
  type: 1,
  api_type: "openai",
  key: "",
  base_url: "",
  test_model: "",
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

  const fetchChannels = async () => {
    try {
      setLoading(true)
      const data = await listProviders()
      setChannels(data || [])
    } catch (err) {
      toast({
        title: "Failed to load providers",
        description: err instanceof Error ? err.message : "Unknown error",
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
    setForm({ ...emptyForm, name: preset.label, api_type: preset.api_type, base_url: preset.base_url, test_model: preset.test_model })
    setTestResults(null)
    setTestError(null)
    setDialogOpen(true)
  }

  const openEditDialog = (channel: Provider) => {
    setEditingChannel(channel)
    setForm({
      name: channel.name,
      type: channel.type,
      api_type: channel.api_type,
      key: "",
      base_url: channel.base_url,
      test_model: channel.models?.[0] || PROVIDER_PRESETS[channel.type]?.test_model || "",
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
      toast({ title: "Name is required", variant: "destructive" })
      return
    }

    try {
      setSaving(true)
      if (editingChannel) {
        const req: UpdateProviderRequest = {
          name: form.name,
          type: form.type,
          api_type: form.api_type,
          base_url: form.base_url,
        }
        if (form.key) {
          req.key = form.key
        }
        await updateProvider(editingChannel.id, req)
        toast({ title: "Provider updated" })
      } else {
        if (!form.key.trim()) {
          toast({ title: "Key is required", variant: "destructive" })
          setSaving(false)
          return
        }
        const req: CreateProviderRequest = {
          name: form.name,
          type: form.type,
          api_type: form.api_type,
          key: form.key,
          base_url: form.base_url,
        }
        await createProvider(req)
        toast({ title: "Provider created" })
      }
      setDialogOpen(false)
      fetchChannels()
    } catch (err) {
      toast({
        title: "Failed to save provider",
        description: err instanceof Error ? err.message : "Unknown error",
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
      toast({ title: "Provider deleted" })
      setDeleteDialogOpen(false)
      setDeletingChannel(null)
      fetchChannels()
    } catch (err) {
      toast({
        title: "Failed to delete provider",
        description: err instanceof Error ? err.message : "Unknown error",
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
        title: `Provider ${newStatus === 1 ? "enabled" : "disabled"}`,
      })
      fetchChannels()
    } catch (err) {
      toast({
        title: "Failed to update status",
        description: err instanceof Error ? err.message : "Unknown error",
        variant: "destructive",
      })
    }
  }

  const handleTest = async () => {
    setTestResults(null)
    const testModel = form.test_model.trim()
    if (!testModel) {
      setTestError("Enter a model to test")
      return
    }
    if (!form.key && !editingChannel) {
      setTestError("Key is required to test")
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
        models: [testModel],
        model_type: form.api_type === "other" || form.api_type === "openai-image" ? "image" : "chat",
      })
      setTestResults(result)
    } catch (err) {
      setTestError(err instanceof Error ? err.message : "Test failed")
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
            Manage upstream API providers and their configurations.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <RefreshButton loading={loading} onRefresh={fetchChannels} />
          <Button onClick={openCreateDialog}>
            <Plus className="mr-2 h-4 w-4" />
            Add Provider
          </Button>
        </div>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-12">
          <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
        </div>
      ) : channels.length === 0 ? (
        <div className="text-center py-12 text-muted-foreground">
          No providers yet. Click "Add Provider" to create one.
        </div>
      ) : (
        <div className="data-panel"><Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("Name")}</TableHead>
              <TableHead>{t("Type")}</TableHead>
              <TableHead>{t("API Type")}</TableHead>
              <TableHead>{t("Base URL")}</TableHead>
              <TableHead>{t("Status")}</TableHead>
              <TableHead className="text-right">{t("Actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {visibleChannels.map((channel) => (
              <TableRow key={channel.id}>
                <TableCell className="font-medium">{channel.name}</TableCell>
                <TableCell>
                  {TYPE_LABELS[channel.type] || `Unknown (${channel.type})`}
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
                      {channel.status === 1 ? "Enabled" : "Disabled"}
                    </Badge>
                  </button>
                </TableCell>
                <TableCell className="text-right">
                  <div className="flex items-center justify-end gap-1">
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
            ))}
          </TableBody>
        </Table></div>
      )}

      <DataPagination page={currentPage} total={channels.length} loading={loading} onPageChange={setPage} />

      {/* Create / Edit Dialog */}
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className="max-h-[90vh] overflow-y-auto">
          <DialogHeader>
            <DialogTitle>
              {editingChannel ? "Edit Provider" : "Create Provider"}
            </DialogTitle>
            <DialogDescription>
              {editingChannel
                ? "Update the provider configuration."
                : "Add a new upstream API provider."}
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4 py-4">
            <div className="grid grid-cols-2 gap-4">
              <div className="grid gap-2">
                <Label htmlFor="type">Provider Type</Label>
                <Select
                  value={String(form.type)}
                  onValueChange={(v) => {
                    const type = Number(v)
                    const preset = PROVIDER_PRESETS[type]
                    setForm((f) => ({
                      ...f,
                      type,
                      name: type === 5 ? f.name : preset?.label ?? f.name,
                      api_type: preset?.api_type ?? f.api_type,
                      base_url: preset?.base_url ?? f.base_url,
                      test_model: preset?.test_model ?? f.test_model,
                    }))
                  }}
                  items={Object.entries(TYPE_LABELS).map(([value, label]) => ({ value, label }))}
                >
                  <SelectTrigger id="type" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {TYPE_ORDER.map((t) => (
                      <SelectItem key={t} value={String(t)}>
                        {PROVIDER_PRESETS[t].label}
                      </SelectItem>
                    ))}
                    {!TYPE_ORDER.includes(form.type) && (
                      <SelectItem value={String(form.type)}>
                        {TYPE_LABELS[form.type] || `Unknown (${form.type})`}
                      </SelectItem>
                    )}
                  </SelectContent>
                </Select>
              </div>

              <div className="grid gap-2">
                <Label htmlFor="api_type">API Type</Label>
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

            <div className="grid gap-2">
              <Label htmlFor="name">Provider Name</Label>
              <Input
                id="name"
                value={form.name}
                onChange={(e) =>
                  setForm((f) => ({ ...f, name: e.target.value }))
                }
                placeholder="My Provider"
              />
            </div>


            <div className="grid gap-2">
              <Label htmlFor="base_url">API Base URL</Label>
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
              <Label htmlFor="key">API Key</Label>
              <Input
                id="key"
                type="password"
                value={form.key}
                onChange={(e) =>
                  setForm((f) => ({ ...f, key: e.target.value }))
                }
                placeholder={
                  editingChannel
                    ? "Leave empty to keep current"
                    : "sk-xxx..."
                }
              />
            </div>

            <div className="grid gap-2">
              <Label htmlFor="test_model">Test model</Label>
              <Input
                id="test_model"
                value={form.test_model}
                onChange={(e) =>
                  setForm((f) => ({ ...f, test_model: e.target.value }))
                }
                placeholder={PROVIDER_PRESETS[form.type]?.test_model || "gpt-5.6-sol"}
              />
              <p className="text-xs text-muted-foreground">
                Sends one minimal request in the selected API format to verify the key and base URL. Image generation tests produce one real image and may incur upstream cost.
              </p>
              <p className="text-xs text-muted-foreground">
                Test endpoint: <span className="font-mono">{testEndpointFor(form.base_url, form.api_type, form.test_model)}</span>
              </p>
            </div>

          </div>

          <DialogFooter>
            {/* Test result / validation errors shown inline, left of the buttons */}
            <div className="min-w-0 flex-1 self-center text-left">
              {testError ? (
                <div className="flex items-start gap-1.5 text-red-600">
                  <XCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span className="text-sm">{testError}</span>
                </div>
              ) : testResults?.results[0] ? (
                testResults.results[0].success ? (
                  <span className="flex items-center gap-1.5 text-sm text-green-600">
                    <CheckCircle2 className="h-4 w-4 shrink-0" />
                    Test passed
                  </span>
                ) : (
                  <div className="flex items-start gap-1.5 text-red-600">
                    <XCircle className="mt-0.5 h-4 w-4 shrink-0" />
                    <span className="max-h-16 overflow-y-auto break-words font-mono text-xs leading-relaxed">
                      {testResults.results[0].error || "Test failed"}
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
              Test
            </Button>
            <Button onClick={handleSave} disabled={saving || testing}>
              {saving && <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />}
              Save
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete Provider</DialogTitle>
            <DialogDescription>
              Are you sure you want to delete "{deletingChannel?.name}"? This
              action cannot be undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant="outline"
              onClick={() => setDeleteDialogOpen(false)}
              disabled={deleting}
            >
              Cancel
            </Button>
            <Button
              variant="destructive"
              onClick={handleDelete}
              disabled={deleting}
            >
              {deleting && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
              Delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
