import { useCallback, useEffect, useMemo, useState } from "react"
import { Check, Copy, ExternalLink, KeyRound, Plus, TerminalSquare } from "lucide-react"
import { useNavigate } from "react-router-dom"

import { getRuntimeMeta, listApiKeys, listPlaygroundModels, type ApiKey, type PlaygroundModel } from "@/lib/api"
import { Button } from "@/components/ui/button"
import { CodeEditor } from "@/components/code-editor"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

type ExampleLanguage = "curl" | "python" | "node"
type ApiProtocol = "openai" | "anthropic"

function maskKey(key: string): string {
  if (key.length < 12) return key
  return `${key.slice(0, 7)}${"•".repeat(8)}${key.slice(-4)}`
}

export default function OverviewPage() {
  const { t } = useI18n()
  const navigate = useNavigate()
  const { toast } = useToast()
  const [apiKeys, setApiKeys] = useState<ApiKey[]>([])
  const [models, setModels] = useState<PlaygroundModel[]>([])
  const [selectedKeyID, setSelectedKeyID] = useState("")
  const [selectedModel, setSelectedModel] = useState("")
  const [apiBaseURL, setApiBaseURL] = useState("")
  const [language, setLanguage] = useState<ExampleLanguage>("curl")
  const [protocolChoice, setProtocolChoice] = useState<ApiProtocol>("openai")
  const [copied, setCopied] = useState("")
  const [loading, setLoading] = useState(true)
  const [draft, setDraft] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [nextKeys, nextModels, meta] = await Promise.all([listApiKeys(), listPlaygroundModels(), getRuntimeMeta()])
      const enabledKeys = nextKeys.filter((key) => key.status === 1)
      setApiKeys(enabledKeys)
      setModels(nextModels)
      setApiBaseURL(meta.api_base_url)
      setSelectedKeyID((current) => enabledKeys.some((key) => String(key.id) === current) ? current : String(enabledKeys[0]?.id ?? ""))
      setSelectedModel((current) => nextModels.some((model) => model.name === current) ? current : (nextModels[0]?.name ?? ""))
    } catch (err) {
      toast({ title: t("Failed to load API setup"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    } finally { setLoading(false) }
  }, [toast, t])

  useEffect(() => { void load() }, [load])

  const baseURL = apiBaseURL || "API_BASE_URL"
  // The Anthropic surface lives beside the OpenAI one: .../api/v1 -> .../api/anthropic
  const anthropicBaseURL = apiBaseURL ? apiBaseURL.replace(/\/v1\/?$/, "") + "/anthropic" : "API_BASE_URL"
  const selectedKey = apiKeys.find((key) => String(key.id) === selectedKeyID)
  const model = models.find((item) => item.name === selectedModel)
  const isImage = model?.type === "image"
  // Image generation only exists on the OpenAI surface
  const protocol: ApiProtocol = isImage ? "openai" : protocolChoice
  const activeBaseURL = protocol === "anthropic" ? anthropicBaseURL : baseURL
  const endpoint = protocol === "anthropic"
    ? `${anthropicBaseURL}/v1/messages`
    : `${baseURL}/${isImage ? "images/generations" : "chat/completions"}`
  const chatModel = selectedModel || "your-model"
  const payload = protocol === "anthropic"
    ? { model: chatModel, max_tokens: 1024, messages: [{ role: "user", content: "Why is the sky blue?" }] }
    : isImage
      ? { model: selectedModel || "your-image-model", prompt: "A quiet harbor at blue hour", size: "1024x1024" }
      : { model: chatModel, messages: [{ role: "user", content: "Why is the sky blue?" }], stream: false }
  const payloadJSON = JSON.stringify(payload, null, 2)
  const key = selectedKey?.key ?? "YOUR_API_KEY"

  const examples = useMemo<Record<ExampleLanguage, string>>(() => protocol === "anthropic" ? ({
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
    curl: `curl ${endpoint} \\\n  -H "Authorization: Bearer ${key}" \\\n  -H "Content-Type: application/json" \\\n  -d '${payloadJSON}'`,
    python: `from openai import OpenAI

client = OpenAI(
    api_key="${key}",
    base_url="${baseURL}",
)

${isImage ? `response = client.images.generate(
    model="${selectedModel || "your-image-model"}",
    prompt="A quiet harbor at blue hour",
)` : `response = client.chat.completions.create(
    model="${chatModel}",
    messages=[{"role": "user", "content": "Why is the sky blue?"}],
)
print(response.choices[0].message.content)`}`,
    node: `import OpenAI from "openai";

const client = new OpenAI({
  apiKey: "${key}",
  baseURL: "${baseURL}",
});

${isImage ? `const response = await client.images.generate({
  model: "${selectedModel || "your-image-model"}",
  prompt: "A quiet harbor at blue hour",
});` : `const response = await client.chat.completions.create({
  model: "${chatModel}",
  messages: [{ role: "user", content: "Why is the sky blue?" }],
});
console.log(response.choices[0].message.content);`}`,
  }), [anthropicBaseURL, baseURL, chatModel, endpoint, isImage, key, payloadJSON, protocol, selectedModel])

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
    <div className="flex items-end justify-between gap-4">
      <div><h1>{t("Overview")}</h1><p>{t("Connect your application to gRouter in a few lines of code.")}</p></div>
      <div className="flex items-center gap-2"><Button variant="outline" onClick={() => navigate("/playground")}><TerminalSquare />{t("Open Playground")}</Button><Button onClick={() => navigate("/apikeys")}><Plus />{t("Create API Key")}</Button></div>
    </div>

    <div className="grid overflow-hidden rounded-xl border bg-card lg:grid-cols-[360px_minmax(0,1fr)]">
      <section className="border-b p-6 lg:border-b-0 lg:border-r lg:p-8">
        <div className="text-xs font-semibold uppercase tracking-[.14em] text-primary">{t("Quick start")}</div>
        <p className="mt-2 text-sm leading-6 text-muted-foreground">{t("Choose an API key and model. The examples update automatically.")}</p>

        <div className="mt-7 space-y-3">
          <div className="rounded-xl border bg-muted/25 p-4">
            <div className="flex items-center justify-between"><span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">Base URL</span><button type="button" onClick={() => copy(activeBaseURL, "url")} className="cursor-pointer text-muted-foreground hover:text-foreground" title={t("Copy Base URL")}>{copied === "url" ? <Check className="size-4 text-emerald-600" /> : <Copy className="size-4" />}</button></div>
            <code className="mt-3 block truncate text-sm font-semibold">{apiBaseURL ? activeBaseURL : t("Loading endpoint…")}</code>
          </div>

          <div className="rounded-xl border bg-muted/25 p-4">
            <div className="flex items-center justify-between"><span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{t("API Key")}</span>{selectedKey && <button type="button" onClick={() => copy(selectedKey.key, "key")} className="cursor-pointer text-muted-foreground hover:text-foreground" title={t("Copy API key")}>{copied === "key" ? <Check className="size-4 text-emerald-600" /> : <Copy className="size-4" />}</button>}</div>
            {apiKeys.length ? <Select value={selectedKeyID} onValueChange={(value) => setSelectedKeyID(String(value))} items={apiKeys.map((item) => ({ value: String(item.id), label: item.name }))}><SelectTrigger className="mt-3 h-9 w-full border-0 bg-transparent px-0 font-mono shadow-none"><SelectValue /></SelectTrigger><SelectContent>{apiKeys.map((item) => <SelectItem key={item.id} value={String(item.id)}><span className="font-sans">{item.name}</span><span className="font-mono text-xs text-muted-foreground">{maskKey(item.key)}</span></SelectItem>)}</SelectContent></Select> : <div className="mt-3"><p className="text-sm text-muted-foreground">{t("No enabled API key.")}</p><Button size="sm" className="mt-3" onClick={() => navigate("/apikeys")}><KeyRound />{t("Create one")}</Button></div>}
            {selectedKey && <code className="mt-1 block truncate text-xs text-muted-foreground">{maskKey(selectedKey.key)}</code>}
          </div>

          <div className="rounded-xl border bg-muted/25 p-4">
            <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{t("Model")}</span>
            {models.length ? <Select value={selectedModel} onValueChange={(value) => setSelectedModel(String(value))} items={models.map((item) => ({ value: item.name, label: item.name }))}><SelectTrigger className="mt-3 h-9 w-full"><SelectValue /></SelectTrigger><SelectContent>{models.map((item) => <SelectItem key={item.name} value={item.name}>{item.name}<span className="text-xs text-muted-foreground">{item.type}</span></SelectItem>)}</SelectContent></Select> : <p className="mt-3 text-sm text-muted-foreground">{t("No model is currently available.")}</p>}
          </div>
        </div>
      </section>

      <section className="min-w-0 bg-muted/15">
        <div className="flex flex-col gap-3 border-b px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex w-fit rounded-lg border bg-background p-1">{([['curl', 'cURL'], ['python', 'Python'], ['node', 'Node.js']] as const).map(([value, label]) => <button key={value} type="button" onClick={() => setLanguage(value)} className={`rounded-md px-4 py-1.5 text-sm font-semibold transition-colors ${language === value ? "bg-primary/8 text-primary" : "text-muted-foreground hover:text-foreground"}`}>{label}</button>)}</div>
          <div className="flex items-center gap-3">
            <div className="flex w-fit rounded-lg border bg-background p-1">{([['openai', 'OpenAI'], ['anthropic', 'Anthropic']] as const).map(([value, label]) => <button key={value} type="button" disabled={isImage && value === "anthropic"} onClick={() => setProtocolChoice(value)} title={isImage && value === "anthropic" ? t("Image generation is only available on the OpenAI API.") : undefined} className={`cursor-pointer rounded-md px-3 py-1 text-xs font-semibold transition-colors disabled:cursor-not-allowed disabled:opacity-40 ${protocol === value ? "bg-primary/8 text-primary" : "text-muted-foreground hover:text-foreground"}`}>{label}</button>)}</div>
            <button type="button" onClick={() => copy(exampleCode, "example")} className="inline-flex cursor-pointer items-center gap-1.5 text-sm font-semibold text-primary hover:text-primary/80">{copied === "example" ? <Check className="size-4" /> : <Copy className="size-4" />}{copied === "example" ? t("Copied") : t("Copy")}</button>
          </div>
        </div>
        <div className="border-b px-6 py-3 text-xs text-muted-foreground"><span className="font-mono text-foreground">POST</span><span className="mx-2 text-border">/</span>{endpoint}</div>
        <div className="min-h-[430px] overflow-auto p-6 font-mono text-[12.5px] leading-6 text-foreground">
          {loading
            ? <pre>{t("Loading your API setup…")}</pre>
            : <CodeEditor value={exampleCode} onChange={setDraft} />}
        </div>
        <div className="flex items-center gap-2 border-t px-6 py-4 text-xs text-muted-foreground"><ExternalLink className="size-3.5" />{protocol === "anthropic" ? t("The same API key works with the Anthropic SDK and Claude Code.") : t("The same API key works with OpenAI-compatible SDKs.")}</div>
      </section>
    </div>
  </div>
}
