import { useCallback, useEffect, useState } from "react"
import { BadgeDollarSign, Check, ChevronRight, Copy, ExternalLink, KeyRound, Plus, ScrollText, TerminalSquare, WalletCards, type LucideIcon } from "lucide-react"
import { useNavigate } from "react-router"

import { getMyWallet, getRuntimeMeta, isCallableApiKey, listApiKeys, listCallLogs, listPlaygroundModels, type ApiKey, type PlaygroundModel } from "@/lib/api"
import { Button } from "@/components/ui/button"
import { CodeEditor } from "@/components/code-editor"
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useToast } from "@/components/ui/toast"
import { useAuth } from "@/lib/auth"
import { useI18n } from "@/lib/i18n"

type ExampleLanguage = "env" | "json" | "curl" | "python" | "node"
type ApiProtocol = "openai" | "anthropic"

const moneyFormatter = new Intl.NumberFormat("en-US", { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 2 })
const formatMoney = (value: number) => moneyFormatter.format(value / 1_000_000)

function maskKey(key: string): string {
  if (key.length < 12) return key
  return `${key.slice(0, 7)}${"•".repeat(8)}${key.slice(-4)}`
}

// Models grouped by type, in the same order and labels as the playground
const MODEL_GROUPS = [
  { type: "chat", label: "Text models" },
  { type: "image", label: "Image models" },
  { type: "video", label: "Video models" },
  { type: "audio", label: "Audio models" },
  { type: "music", label: "Music models" },
]

export default function OverviewPage() {
  const { t } = useI18n()
  const { user } = useAuth()
  const navigate = useNavigate()
  const { toast } = useToast()
  const [apiKeys, setApiKeys] = useState<ApiKey[]>([])
  const [models, setModels] = useState<PlaygroundModel[]>([])
  const [selectedKeyID, setSelectedKeyID] = useState("")
  const [selectedModel, setSelectedModel] = useState("")
  const [apiBaseURL, setApiBaseURL] = useState("")
  const [language, setLanguage] = useState<ExampleLanguage>("env")
  const [protocolChoice, setProtocolChoice] = useState<ApiProtocol>("openai")
  const [copied, setCopied] = useState("")
  const [loading, setLoading] = useState(true)
  const [draft, setDraft] = useState<string | null>(null)
  const [modelCount, setModelCount] = useState<number>()
  const [balance, setBalance] = useState<number>()
  const [requestTotal, setRequestTotal] = useState<number>()

  const load = useCallback(async () => {
    setLoading(true)
    // Summary figures are secondary: a failure leaves the tile at "—".
    getMyWallet(1).then((res) => setBalance(res.data.balance_micro_usd)).catch(() => {})
    listCallLogs(1, 0).then((res) => setRequestTotal(res.total)).catch(() => {})
    try {
      const [nextKeys, nextModels, meta] = await Promise.all([listApiKeys(), listPlaygroundModels(), getRuntimeMeta()])
      const enabledKeys = nextKeys.filter((key) => isCallableApiKey(key, user?.id))
      setApiKeys(enabledKeys)
      const exampleModels = nextModels.filter(model => ["chat", "image", "video", "audio", "music"].includes(model.type))
      setModels(exampleModels)
      setModelCount(nextModels.length)
      setApiBaseURL(meta.api_base_url)
      setSelectedKeyID((current) => enabledKeys.some((key) => String(key.id) === current) ? current : String(enabledKeys[0]?.id ?? ""))
      setSelectedModel((current) => exampleModels.some((model) => model.name === current) ? current : (exampleModels[0]?.name ?? ""))
    } catch (err) {
      toast({ title: t("Failed to load API setup"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally { setLoading(false) }
  }, [toast, t, user?.id])

  useEffect(() => { void load() }, [load])

  const baseURL = apiBaseURL || "API_BASE_URL"
  // The Anthropic surface lives beside the OpenAI one: .../api/v1 -> .../api/anthropic
  const anthropicBaseURL = apiBaseURL ? apiBaseURL.replace(/\/v1\/?$/, "") + "/anthropic" : "API_BASE_URL"
  const selectedKey = apiKeys.find((key) => String(key.id) === selectedKeyID)
  const model = models.find((item) => item.name === selectedModel)
  const isImage = model?.type === "image"
  const isVideo = model?.type === "video"
  const isAudio = model?.type === "audio"
  const isMusic = model?.type === "music"
  // Audio and music have no OpenAI SDK method, so their samples call the
  // gateway's endpoints over plain HTTP; jobPath is the collection they poll.
  const jobPath = isAudio ? "audios/generations" : isMusic ? "music/generations" : ""
  const isMedia = isImage || isVideo || isAudio || isMusic
  // Media and web tools use native endpoints on the /api/v1 surface.
  const protocol: ApiProtocol = isMedia ? "openai" : protocolChoice
  const activeBaseURL = protocol === "anthropic" ? anthropicBaseURL : baseURL
  const requestPath = isImage ? "images/generations" : isVideo ? "videos/generations" : jobPath || "chat/completions"
  const endpoint = protocol === "anthropic"
    ? `${anthropicBaseURL}/v1/messages`
    : `${baseURL}/${requestPath}`
  const chatModel = selectedModel || "your-model"
  const videoModel = selectedModel || "your-video-model"
  const jobModel = selectedModel || (isMusic ? "your-music-model" : "your-audio-model")
  const jobPrompt = isMusic ? "Upbeat lo-fi hip hop with a warm Rhodes piano" : "Gentle ocean waves on a quiet beach"
  const jobSeconds = isMusic ? "30" : "10"
  const payload = protocol === "anthropic"
    ? { model: chatModel, max_tokens: 1024, messages: [{ role: "user", content: "Why is the sky blue?" }] }
        : isImage
      ? { model: selectedModel || "your-image-model", prompt: "A quiet harbor at blue hour", size: "1024x1024" }
      : isVideo
        ? { model: videoModel, prompt: "A slow drone shot over a misty forest at dawn", duration: "8", size: "1280x720" }
        : jobPath
          ? { model: jobModel, prompt: jobPrompt, duration: jobSeconds }
          : { model: chatModel, messages: [{ role: "user", content: "Why is the sky blue?" }], stream: false }
  const payloadJSON = JSON.stringify(payload, null, 2)
  const key = selectedKey?.key ?? "YOUR_API_KEY"

  const examples: Record<ExampleLanguage, string> = protocol === "anthropic" ? ({
    env: `ANTHROPIC_BASE_URL=${anthropicBaseURL}\nANTHROPIC_API_KEY=${key}\nANTHROPIC_MODEL=${chatModel}`,
    json: JSON.stringify({ base_url: anthropicBaseURL, api_key: key, model: chatModel }, null, 2),
    curl: `curl ${endpoint} \\\n  -H "x-api-key: ${key}" \\\n  -H "anthropic-version: 2023-06-01" \\\n  -H "Content-Type: application/json" \\\n  -d '${payloadJSON}'`,
    python: `from anthropic import Anthropic

client = Anthropic(
    api_key="${key}",
    base_url="${anthropicBaseURL}",
)

response = client.messages.create(
    model="${chatModel}",
    max_tokens=1024,
    messages=[{"role": "user", "content": "Why is the sky blue?"}],
)
print(response.content[0].text)`,
    node: `import Anthropic from "@anthropic-ai/sdk";

const client = new Anthropic({
  apiKey: "${key}",
  baseURL: "${anthropicBaseURL}",
});

const response = await client.messages.create({
  model: "${chatModel}",
  max_tokens: 1024,
  messages: [{ role: "user", content: "Why is the sky blue?" }],
});
console.log(response.content[0].text);`,
  }) : ({
    env: `OPENAI_BASE_URL=${baseURL}\nOPENAI_API_KEY=${key}\nOPENAI_MODEL=${selectedModel || "your-model"}`,
    json: JSON.stringify({ base_url: baseURL, api_key: key, model: selectedModel || "your-model" }, null, 2),
    curl: `curl ${endpoint} \\\n  -H "Authorization: Bearer ${key}" \\\n  -H "Content-Type: application/json" \\\n  -d '${payloadJSON}'`,
    python: jobPath ? `import time

import requests

BASE_URL = "${baseURL}"
headers = {"Authorization": "Bearer ${key}"}

job = requests.post(
    f"{BASE_URL}/${jobPath}",
    headers=headers,
    json={"model": "${jobModel}", "prompt": "${jobPrompt}", "duration": "${jobSeconds}"},
).json()

# Creation is asynchronous: poll until the file is ready
while job["status"] in ("queued", "in_progress"):
    time.sleep(5)
    job = requests.get(f"{BASE_URL}/${jobPath}/{job['id']}", headers=headers).json()
print(job["data"][0]["url"])` : `${isVideo ? "import time\n\n" : ""}from openai import OpenAI

client = OpenAI(
    api_key="${key}",
    base_url="${baseURL}",
)

${isImage ? `response = client.images.generate(
    model="${selectedModel || "your-image-model"}",
    prompt="A quiet harbor at blue hour",
)` : isVideo ? `video = client.videos.create(
    model="${videoModel}",
    prompt="A slow drone shot over a misty forest at dawn",
    extra_body={"duration": "8"},
)

# Creation is asynchronous: poll until the clip is ready
while video.status in ("queued", "in_progress"):
    time.sleep(5)
    video = client.videos.retrieve(video.id)
print(video.data[0]["url"])` : `response = client.chat.completions.create(
    model="${chatModel}",
    messages=[{"role": "user", "content": "Why is the sky blue?"}],
)
print(response.choices[0].message.content)`}`,
    node: jobPath ? `const BASE_URL = "${baseURL}";
const headers = {
  Authorization: "Bearer ${key}",
  "Content-Type": "application/json",
};

let job = await (await fetch(\`\${BASE_URL}/${jobPath}\`, {
  method: "POST",
  headers,
  body: JSON.stringify({ model: "${jobModel}", prompt: "${jobPrompt}", duration: "${jobSeconds}" }),
})).json();

// Creation is asynchronous: poll until the file is ready
while (job.status === "queued" || job.status === "in_progress") {
  await new Promise((resolve) => setTimeout(resolve, 5000));
  job = await (await fetch(\`\${BASE_URL}/${jobPath}/\${job.id}\`, { headers })).json();
}
console.log(job.data[0].url);` : `import OpenAI from "openai";

const client = new OpenAI({
  apiKey: "${key}",
  baseURL: "${baseURL}",
});

${isImage ? `const response = await client.images.generate({
  model: "${selectedModel || "your-image-model"}",
  prompt: "A quiet harbor at blue hour",
});` : isVideo ? `let video = await client.videos.create({
  model: "${videoModel}",
  prompt: "A slow drone shot over a misty forest at dawn",
  extra_body: { duration: "8" },
});

// Creation is asynchronous: poll until the clip is ready
while (video.status === "queued" || video.status === "in_progress") {
  await new Promise((resolve) => setTimeout(resolve, 5000));
  video = await client.videos.retrieve(video.id);
}
console.log(video.data[0].url);` : `const response = await client.chat.completions.create({
  model: "${chatModel}",
  messages: [{ role: "user", content: "Why is the sky blue?" }],
});
console.log(response.choices[0].message.content);`}`,
  })

  const example = examples[language]
  const [prevExample, setPrevExample] = useState(example)
  if (prevExample !== example) {
    setPrevExample(example)
    setDraft(null)
  }
  const exampleCode = draft ?? example

  async function copy(value: string, target: string) {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(target)
      setTimeout(() => setCopied(""), 1400)
    } catch { toast({ title: t("Copy failed"), variant: "destructive" }) }
  }

  return <div className="space-y-6">
    <section className="flex flex-wrap items-center justify-between gap-5">
      <p className="text-2xl font-bold leading-snug tracking-[-0.03em] text-foreground">{t("One API key for every model.")}</p>
      <div className="flex items-center gap-2"><Button variant="outline" onClick={() => navigate("/playground")}><TerminalSquare />{t("Open Playground")}</Button><Button onClick={() => navigate("/keys")}><Plus />{t("Create API Key")}</Button></div>
    </section>

    <section className="grid overflow-hidden rounded-xl border bg-card shadow-xs lg:grid-cols-[400px_minmax(0,1fr)]" aria-labelledby="connection-title">
      <div className="space-y-5 border-b p-6 lg:border-b-0 lg:border-r">
        <div>
          <h2 id="connection-title" className="text-base font-semibold">{t("Connection parameters")}</h2>
          <p className="mt-1 text-sm leading-6 text-muted-foreground">{t("Use these values in any client that supports a custom API endpoint.")}</p>
        </div>

        <div className="grid grid-cols-2 rounded-lg border bg-muted/40 p-1" role="tablist" aria-label={t("API protocol")}>
          {([["openai", t("OpenAI compatible")], ["anthropic", "Anthropic"]] as const).map(([value, label]) => <button key={value} type="button" role="tab" aria-selected={protocol === value} disabled={isMedia && value === "anthropic"} onClick={() => setProtocolChoice(value)} title={isMedia && value === "anthropic" ? t("Media generation is only available on the OpenAI API.") : undefined} className={`cursor-pointer rounded-md px-3 py-1.5 text-sm font-semibold transition-colors disabled:cursor-not-allowed disabled:opacity-40 ${protocol === value ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground"}`}>{label}</button>)}
        </div>

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-1">
          <label className="block space-y-1.5">
            <span className="text-xs font-medium text-muted-foreground">{t("API Key")}</span>
            {apiKeys.length
              ? <Select value={selectedKeyID} onValueChange={(value) => setSelectedKeyID(String(value))} items={apiKeys.map((item) => ({ value: String(item.id), label: item.name }))}><SelectTrigger className="h-9 w-full"><SelectValue /></SelectTrigger><SelectContent>{apiKeys.map((item) => <SelectItem key={item.id} value={String(item.id)}><span className="font-sans">{item.name}</span><span className="font-mono text-xs text-muted-foreground">{maskKey(item.key)}</span></SelectItem>)}</SelectContent></Select>
              : <div className="flex h-9 items-center justify-between gap-2 rounded-md border border-dashed px-3 text-sm text-muted-foreground">{loading ? t("Loading…") : t("No enabled API key.")}{!loading && <Button size="sm" variant="ghost" className="-mr-2 h-7" onClick={() => navigate("/keys")}><KeyRound />{t("Create one")}</Button>}</div>}
          </label>
          <label className="block space-y-1.5">
            <span className="text-xs font-medium text-muted-foreground">{t("Model")}</span>
            {models.length
              ? <Select value={selectedModel} onValueChange={(value) => setSelectedModel(String(value))} items={models.map((item) => ({ value: item.name, label: item.name }))}><SelectTrigger className="h-9 w-full"><SelectValue /></SelectTrigger><SelectContent>{MODEL_GROUPS.map((group) => models.some((item) => (item.type || "chat") === group.type) && <SelectGroup key={group.type}><SelectLabel>{t(group.label)}</SelectLabel>{models.filter((item) => (item.type || "chat") === group.type).map((item) => <SelectItem key={item.name} value={item.name}>{item.name}</SelectItem>)}</SelectGroup>)}</SelectContent></Select>
              : <div className="flex h-9 items-center rounded-md border border-dashed px-3 text-sm text-muted-foreground">{loading ? t("Loading…") : t("No model is currently available.")}</div>}
          </label>
        </div>

        <div className="divide-y rounded-lg border">
          <ConnectionField label="Base URL" value={apiBaseURL ? activeBaseURL : ""} copied={copied === "url"} onCopy={() => copy(activeBaseURL, "url")} />
          <ConnectionField label="API Key" value={selectedKey?.key ?? ""} display={selectedKey ? maskKey(selectedKey.key) : ""} copied={copied === "key"} onCopy={() => selectedKey && copy(selectedKey.key, "key")} />
          <ConnectionField label={t("Model")} value={selectedModel} copied={copied === "model"} onCopy={() => copy(selectedModel, "model")} />
        </div>
        <p className="text-xs leading-5 text-muted-foreground">{protocol === "anthropic" ? t("Anthropic clients add /v1/messages themselves, so the base URL has no /v1.") : t("OpenAI-compatible clients append paths such as /chat/completions to the base URL.")}</p>
      </div>

      <div className="flex min-w-0 flex-col bg-muted/15">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b px-5 py-3">
          <div className="flex w-fit flex-wrap rounded-lg border bg-background p-1" role="tablist" aria-label={t("Snippet format")}>{([["env", t("Environment variables")], ["json", "JSON"], ["curl", "cURL"], ["python", "Python"], ["node", "Node.js"]] as const).map(([value, label]) => <button key={value} type="button" role="tab" aria-selected={language === value} onClick={() => setLanguage(value)} className={`cursor-pointer rounded-md px-3 py-1.5 text-sm font-semibold transition-colors ${language === value ? "bg-primary/8 text-primary" : "text-muted-foreground hover:text-foreground"}`}>{label}</button>)}</div>
          <button type="button" onClick={() => copy(exampleCode, "example")} className="inline-flex cursor-pointer items-center gap-1.5 text-sm font-semibold text-primary hover:text-primary/80">{copied === "example" ? <Check className="size-4" /> : <Copy className="size-4" />}{copied === "example" ? t("Copied") : t("Copy")}</button>
        </div>
        {(language === "curl" || language === "python" || language === "node") && <div className="border-b px-6 py-3 text-xs text-muted-foreground"><span className="font-mono text-foreground">POST</span><span className="mx-2 text-border">/</span>{endpoint}</div>}
        <div className="min-h-[360px] flex-1 overflow-auto p-6 font-mono text-[12.5px] leading-6 text-foreground">
          {loading
            ? <pre>{t("Loading your API setup…")}</pre>
            : <CodeEditor value={exampleCode} onChange={setDraft} />}
        </div>
        <div className="flex items-center gap-2 border-t px-6 py-4 text-xs text-muted-foreground"><ExternalLink className="size-3.5" />{protocol === "anthropic" ? t("The same API key works with the Anthropic SDK and Claude Code.") : t("The same API key works with OpenAI-compatible SDKs.")}</div>
      </div>
    </section>

    <section className="grid gap-3.5 sm:grid-cols-2 xl:grid-cols-4" aria-label={t("Overview")}>
      <SummaryTile icon={WalletCards} label={t("Balance")} value={balance === undefined ? undefined : formatMoney(balance)} onClick={() => navigate("/wallet")} />
      <SummaryTile icon={KeyRound} label={t("API Keys")} value={loading ? undefined : apiKeys.length.toLocaleString()} onClick={() => navigate("/keys")} />
      <SummaryTile icon={BadgeDollarSign} label={t("Models")} value={modelCount?.toLocaleString()} onClick={() => navigate("/available-models")} />
      <SummaryTile icon={ScrollText} label={t("Requests")} value={requestTotal?.toLocaleString()} onClick={() => navigate("/logs")} />
    </section>
  </div>
}

function ConnectionField({ label, value, display, copied, onCopy }: { label: string; value: string; display?: string; copied: boolean; onCopy: () => void }) {
  return <div className="flex min-w-0 items-center gap-3 px-3.5 py-2.5">
    <span className="w-16 shrink-0 text-xs font-medium text-muted-foreground">{label}</span>
    <code className="min-w-0 flex-1 truncate text-[13px]" title={value}>{(display || value) || "—"}</code>
    <button type="button" disabled={!value} onClick={onCopy} aria-label={label} className="shrink-0 cursor-pointer text-muted-foreground hover:text-foreground disabled:cursor-not-allowed disabled:opacity-40">{copied ? <Check className="size-4 text-emerald-600" /> : <Copy className="size-4" />}</button>
  </div>
}

function SummaryTile({ icon: Icon, label, value, onClick }: { icon: LucideIcon; label: string; value?: string; onClick: () => void }) {
  return <button type="button" onClick={onClick} className="flex min-w-0 cursor-pointer items-center gap-3 rounded-xl border bg-card px-5 py-5 text-left shadow-xs transition-[box-shadow,transform] duration-150 hover:-translate-y-px hover:shadow-md">
    <Icon className="box-content size-5 shrink-0 rounded-lg bg-primary/10 p-2 text-primary" />
    <span className="whitespace-nowrap text-[13px] font-medium text-muted-foreground">{label}</span>
    <strong className="ml-auto truncate font-mono text-2xl font-medium tracking-[-0.03em]" title={value}>{value ?? "—"}</strong>
    <ChevronRight className="size-4 shrink-0 text-muted-foreground" />
  </button>
}
