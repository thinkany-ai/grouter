import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import ReactMarkdown from "react-markdown"
import remarkGfm from "remark-gfm"
import { SendHorizontal, Trash2, Loader2, XCircle, Plus, X, Braces, AudioLines, Upload } from "lucide-react"
import { listApiKeys, listPlaygroundModels, type ApiKey } from "@/lib/api"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Badge } from "@/components/ui/badge"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectGroup, SelectItem, SelectLabel, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"

interface PlaygroundModel { name: string; type: string; source: "route" | "model" }

// How often the playground re-checks an in-flight media job
const MEDIA_POLL_MS = 3000

// Model types served by an async job endpoint, and the collection each polls.
// They share one code path: submit, poll until settled, render the files.
const MEDIA_JOB_PATHS: Record<string, string> = {
  video: "videos/generations",
  audio: "audios/generations",
  music: "music",
}

// Non-text model types, in the order they are grouped in the model picker.
// Labels are translation keys; the page runs them through t().
const MEDIA_MODEL_GROUPS = [
  { type: "image", groupLabel: "Image models", badge: "Image generation", emptyHint: "Describe an image to generate.", placeholder: "A serene mountain lake at sunrise…" },
  { type: "video", groupLabel: "Video models", badge: "Video generation", emptyHint: "Describe a video to generate. Rendering can take a few minutes.", placeholder: "A slow drone shot over a misty forest at dawn…" },
  { type: "audio", groupLabel: "Audio models", badge: "Audio generation", emptyHint: "Describe the audio to generate. Rendering can take a while.", placeholder: "Gentle ocean waves on a quiet beach…" },
  { type: "music", groupLabel: "Music models", badge: "Music generation", emptyHint: "Describe the music to generate. Rendering can take a while.", placeholder: "Upbeat lo-fi hip hop with a warm Rhodes piano…" },
] as const

// Markdown rendering for assistant replies, styled inline (no typography plugin)
function Markdown({ children }: { children: string }) {
  return <ReactMarkdown
    remarkPlugins={[remarkGfm]}
    components={{
      p: props => <p className="mb-2 last:mb-0" {...props} />,
      ul: props => <ul className="mb-2 list-disc space-y-1 pl-5 last:mb-0" {...props} />,
      ol: props => <ol className="mb-2 list-decimal space-y-1 pl-5 last:mb-0" {...props} />,
      h1: props => <h3 className="mb-2 mt-3 text-base font-semibold first:mt-0" {...props} />,
      h2: props => <h3 className="mb-2 mt-3 text-base font-semibold first:mt-0" {...props} />,
      h3: props => <h4 className="mb-1.5 mt-2.5 text-sm font-semibold first:mt-0" {...props} />,
      a: props => <a className="text-primary underline underline-offset-2" target="_blank" rel="noreferrer" {...props} />,
      code: ({ className, children, ...props }) => {
        const block = /language-/.test(className ?? "")
        return block
          ? <code className={className} {...props}>{children}</code>
          : <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em]" {...props}>{children}</code>
      },
      pre: props => <pre className="mb-2 overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs leading-relaxed last:mb-0" {...props} />,
      blockquote: props => <blockquote className="mb-2 border-l-2 border-muted-foreground/30 pl-3 text-muted-foreground last:mb-0" {...props} />,
      table: props => <div className="mb-2 overflow-x-auto last:mb-0"><table className="w-full border-collapse text-xs" {...props} /></div>,
      th: props => <th className="border bg-muted/50 px-2 py-1 text-left font-semibold" {...props} />,
      td: props => <td className="border px-2 py-1" {...props} />,
      hr: () => <hr className="my-3 border-border" />,
    }}
  >{children}</ReactMarkdown>
}
interface ChatMessage { role: "user" | "assistant"; content: string; reasoning?: string; images?: string[]; videos?: string[]; audios?: string[]; raw?: unknown }
interface LastCall { promptTokens: number; cachedTokens: number; completionTokens: number; durationMs: number }
interface AudioOptions {
  voice: string
  duration: string
  responseFormat: string
  referenceURL: string
  referenceData: string
  referenceName: string
  lyrics: string
  instrumental: boolean
}

const EMPTY_AUDIO_OPTIONS: AudioOptions = {
  voice: "",
  duration: "",
  responseFormat: "",
  referenceURL: "",
  referenceData: "",
  referenceName: "",
  lyrics: "",
  instrumental: false,
}

export default function PlaygroundPage() {
  const { t } = useI18n()
  const { toast } = useToast()
  const [apiKeys, setApiKeys] = useState<ApiKey[]>([])
  const [models, setModels] = useState<PlaygroundModel[]>([])
  const [selectedKey, setSelectedKey] = useState("")
  const [selectedModel, setSelectedModel] = useState("")
  const [params, setParams] = useState<{ key: string; value: string }[]>([])
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [input, setInput] = useState("")
  const composingRef = useRef(false)
  const [sending, setSending] = useState(false)
  const [lastCall, setLastCall] = useState<LastCall | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [jsonView, setJsonView] = useState<{ title: string; data: unknown } | null>(null)
  const [audioOptions, setAudioOptions] = useState<AudioOptions>(EMPTY_AUDIO_OPTIONS)
  const scrollRef = useRef<HTMLDivElement>(null)
  const audioFileRef = useRef<HTMLInputElement>(null)

  const load = useCallback(async () => {
    try {
      const [keys, list] = await Promise.all([listApiKeys(), listPlaygroundModels()])
      setApiKeys(keys.filter(k => k.status === 1))
      // Both public routes and atomic models are callable. Keeping both here
      // is especially important for audio providers, which are often tested
      // directly before a public route is created.
      setModels(list)
      setSelectedKey(k => k || (keys.find(x => x.status === 1)?.key ?? ""))
      setSelectedModel(m => m || (list[0]?.name ?? ""))
    } catch (err) {
      toast({ title: t("Failed to load playground data"), description: err instanceof Error ? err.message : t("Unknown error"), variant: "destructive" })
    }
  }, [toast, t])
  useEffect(() => { load() }, [load])

  const modelType = useMemo(() => models.find(m => m.name === selectedModel)?.type ?? "chat", [models, selectedModel])
  // Non-null for the media types, and what drives their prompts and badges
  const mediaGroup = MEDIA_MODEL_GROUPS.find(g => g.type === modelType)

  useEffect(() => { scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: "smooth" }) }, [messages, sending])

  const setParamAt = (i: number, patch: Partial<{ key: string; value: string }>) => setParams(prev => prev.map((p, idx) => idx === i ? { ...p, ...patch } : p))
  const addParam = () => setParams(prev => [...prev, { key: "", value: "" }])
  const removeParamAt = (i: number) => setParams(prev => prev.filter((_, idx) => idx !== i))
  const setAudioOption = <K extends keyof AudioOptions>(key: K, value: AudioOptions[K]) =>
    setAudioOptions(prev => ({ ...prev, [key]: value }))
  const clearReferenceAudio = () => {
    setAudioOptions(prev => ({ ...prev, referenceData: "", referenceName: "" }))
    if (audioFileRef.current) audioFileRef.current.value = ""
  }
  const selectReferenceAudio = (file?: File) => {
    if (!file) return
    const reader = new FileReader()
    reader.onload = () => setAudioOptions(prev => ({
      ...prev,
      referenceData: typeof reader.result === "string" ? reader.result : "",
      referenceName: file.name,
    }))
    reader.onerror = () => setError(t("Failed to read audio file"))
    reader.readAsDataURL(file)
  }
  // Values keep their JSON type when parseable ("0.2" -> number), else string
  const extraPayload = () => {
    const obj: Record<string, unknown> = {}
    for (const p of params) {
      if (!p.key.trim()) continue
      try { obj[p.key.trim()] = JSON.parse(p.value) } catch { obj[p.key.trim()] = p.value }
    }
    return obj
  }
  const mediaPayload = (prompt: string) => {
    const extras = extraPayload()
    const payload: Record<string, unknown> = { model: selectedModel, prompt }
    // Keep gateway-standard fields at the top level. Provider-specific inputs
    // live in params so every model family can match and forward them without
    // expanding the OpenAI-compatible request structs for each provider.
    const standardByType: Record<string, Set<string>> = {
      image: new Set(["n", "size", "quality", "style", "response_format", "output_format", "background", "image", "mask", "user"]),
      video: new Set(["duration", "size", "aspect_ratio", "resolution", "quality", "generate_audio", "n", "seed", "first_image_url", "last_image_url", "reference_image_urls", "reference_audio_urls", "reference_video_urls", "async", "user", "inputs", "input_reference", "image", "references", "mode", "seconds"]),
      audio: new Set(["duration", "n", "voice", "response_format", "audio", "speed", "async", "user", "seconds"]),
      music: new Set(["duration", "n", "response_format", "audio", "lyrics", "instrumental", "speed", "async", "user", "seconds"]),
    }
    const standard = standardByType[modelType] ?? new Set<string>()
    const providerParams: Record<string, unknown> = {}
    for (const [key, value] of Object.entries(extras)) {
      if (standard.has(key)) payload[key] = value
      else providerParams[key] = value
    }
    if (Object.keys(providerParams).length) payload.params = providerParams
    if (modelType !== "audio" && modelType !== "music") return payload

    if (audioOptions.duration.trim()) payload.duration = audioOptions.duration.trim()
    if (audioOptions.responseFormat.trim()) payload.response_format = audioOptions.responseFormat.trim()
    const referenceAudio = audioOptions.referenceData || audioOptions.referenceURL.trim()
    if (referenceAudio) payload.audio = referenceAudio
    if (modelType === "audio" && audioOptions.voice.trim()) payload.voice = audioOptions.voice.trim()
    if (modelType === "music") {
      if (audioOptions.lyrics.trim()) payload.lyrics = audioOptions.lyrics.trim()
      if (audioOptions.instrumental) payload.instrumental = true
    }
    return payload
  }

  const send = async () => {
    const text = input.trim()
    const hasMusicLyrics = modelType === "music" && !!audioOptions.lyrics.trim()
    if ((!text && !hasMusicLyrics) || sending) return
    if (!selectedKey) { setError(t("Create an API key first")); return }
    if (!selectedModel) { setError(t("Pick a model first")); return }
    setError(null)
    setInput("")
    setSending(true)
    const started = performance.now()
    try {
      if (MEDIA_JOB_PATHS[modelType]) {
        const jobPath = MEDIA_JOB_PATHS[modelType]
        const jobPayload = mediaPayload(text)
        setMessages(prev => [...prev, { role: "user", content: text || audioOptions.lyrics.trim(), raw: jobPayload }])
        const res = await fetch(`/api/v1/${jobPath}`, {
          method: "POST",
          headers: { "Content-Type": "application/json", Authorization: `Bearer ${selectedKey}`, "X-App-Name": "playground" },
          body: JSON.stringify(jobPayload),
        })
        let body = await res.json()
        if (!res.ok) throw new Error(body?.error?.message || `API error ${res.status}`)
        // Creation is asynchronous by default; poll the job until it settles
        while (body.status === "queued" || body.status === "in_progress") {
          await new Promise(resolve => setTimeout(resolve, MEDIA_POLL_MS))
          const poll = await fetch(`/api/v1/${jobPath}/${body.id}`, { headers: { Authorization: `Bearer ${selectedKey}` } })
          body = await poll.json()
          if (!poll.ok) throw new Error(body?.error?.message || `API error ${poll.status}`)
        }
        if (body.status === "failed") throw new Error(body?.error?.message || t("Request failed"))
        const urls = (body.data || []).map((d: { url?: string }) => d.url || "").filter(Boolean)
        const files = modelType === "video" ? { videos: urls } : { audios: urls }
        setMessages(prev => [...prev, { role: "assistant", content: urls.length ? "" : t("(no media returned)"), ...files, raw: body }])
        setLastCall({ promptTokens: 0, cachedTokens: 0, completionTokens: 0, durationMs: Math.round(performance.now() - started) })
      } else if (modelType === "image") {
        const imgPayload = mediaPayload(text)
        setMessages(prev => [...prev, { role: "user", content: text, raw: imgPayload }])
        const res = await fetch("/api/v1/images/generations", {
          method: "POST",
          headers: { "Content-Type": "application/json", Authorization: `Bearer ${selectedKey}`, "X-App-Name": "playground" },
          body: JSON.stringify(imgPayload),
        })
        const body = await res.json()
        if (!res.ok) throw new Error(body?.error?.message || `API error ${res.status}`)
        const images = (body.data || []).map((d: { url?: string; b64_json?: string }) => d.url || (d.b64_json ? `data:image/png;base64,${d.b64_json}` : "")).filter(Boolean)
        setMessages(prev => [...prev, { role: "assistant", content: images.length ? "" : t("(no images returned)"), images, raw: body }])
        setLastCall({ promptTokens: body.usage?.input_tokens ?? 0, cachedTokens: 0, completionTokens: body.usage?.output_tokens ?? 0, durationMs: Math.round(performance.now() - started) })
      } else {
        const history = [...messages.filter(m => !m.images && m.content), { role: "user" as const, content: text }]
        const payload: Record<string, unknown> = { model: selectedModel, messages: history.map(m => ({ role: m.role, content: m.content })), stream: true }
        const standard = new Set(["temperature", "top_p", "max_tokens", "stop", "provider", "prompt_cache_key", "tools", "tool_choice", "parallel_tool_calls"])
        const providerParams: Record<string, unknown> = {}
        for (const [key, value] of Object.entries(extraPayload())) {
          if (standard.has(key)) payload[key] = value
          else providerParams[key] = value
        }
        if (Object.keys(providerParams).length) payload.params = providerParams
        setMessages(prev => [...prev, { role: "user", content: text, raw: payload }, { role: "assistant", content: "" }])
        const res = await fetch("/api/v1/chat/completions", {
          method: "POST",
          headers: { "Content-Type": "application/json", Authorization: `Bearer ${selectedKey}`, "X-App-Name": "playground" },
          body: JSON.stringify(payload),
        })
        if (!res.ok || !res.body) {
          const body = await res.json().catch(() => null)
          throw new Error(body?.error?.message || `API error ${res.status}`)
        }

        // Parse the SSE stream, appending deltas to the live assistant bubble
        const appendDelta = (content: string, reasoning: string) =>
          setMessages(prev => {
            const next = [...prev]
            const last = next[next.length - 1]
            next[next.length - 1] = { ...last, content: last.content + content, reasoning: (last.reasoning ?? "") + reasoning || last.reasoning }
            return next
          })
        const reader = res.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ""
        let usage: Record<string, number> & { prompt_tokens_details?: { cached_tokens?: number } } | null = null
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          buffer += decoder.decode(value, { stream: true })
          const lines = buffer.split("\n")
          buffer = lines.pop() ?? ""
          for (const line of lines) {
            if (!line.startsWith("data: ")) continue
            const data = line.slice(6).trim()
            if (data === "[DONE]") continue
            try {
              const chunk = JSON.parse(data)
              const delta = chunk.choices?.[0]?.delta ?? {}
              if (delta.content || delta.reasoning_content) appendDelta(delta.content ?? "", delta.reasoning_content ?? "")
              if (chunk.usage) usage = chunk.usage
            } catch { /* ignore malformed chunks */ }
          }
        }
        const durationMs = Math.round(performance.now() - started)
        setMessages(prev => {
          const next = [...prev]
          const last = next[next.length - 1]
          const raw: Record<string, unknown> = { model: selectedModel, message: { role: "assistant", content: last.content } }
          if (last.reasoning) (raw.message as Record<string, unknown>).reasoning_content = last.reasoning
          if (usage) raw.usage = usage
          raw.duration_ms = durationMs
          next[next.length - 1] = { ...last, raw }
          return next
        })
        setLastCall({
          promptTokens: usage?.prompt_tokens ?? 0,
          cachedTokens: usage?.prompt_tokens_details?.cached_tokens ?? usage?.prompt_cache_hit_tokens ?? 0,
          completionTokens: usage?.completion_tokens ?? 0,
          durationMs,
        })
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t("Request failed"))
    } finally {
      setSending(false)
    }
  }

  return <div className="-mb-6 flex h-[calc(100vh-80px)] min-h-[480px] flex-col space-y-6">
    <div className="flex items-end justify-between gap-4">
      <div><h1 className="text-2xl font-bold tracking-tight">{t("Playground")}</h1><p className="text-muted-foreground">{t("Send real requests through the relay API to debug models and routes.")}</p></div>
    </div>

    <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[280px_1fr]">
      {/* Config panel */}
      <div className="max-h-full space-y-4 self-start overflow-y-auto rounded-lg border bg-card p-4">
        <div className="grid gap-2"><Label>{t("API Key")}</Label>
          <Select value={selectedKey} onValueChange={v => setSelectedKey(String(v))} items={apiKeys.map(k => ({ value: k.key, label: k.name }))}>
            <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>{apiKeys.map(k => <SelectItem key={k.id} value={k.key}>{k.name}</SelectItem>)}</SelectContent>
          </Select></div>
        <div className="grid gap-2"><Label>{t("Model")}</Label>
          <Select value={selectedModel} onValueChange={v => { setSelectedModel(String(v)); setMessages([]); setLastCall(null); setError(null) }} items={models.map(m => ({ value: m.name, label: m.name }))}>
            <SelectTrigger className="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              {models.some(m => !MEDIA_MODEL_GROUPS.some(g => g.type === m.type)) && <SelectGroup>
                <SelectLabel>{t("Text models")}</SelectLabel>
                {models.filter(m => !MEDIA_MODEL_GROUPS.some(g => g.type === m.type)).map(m => <SelectItem key={m.name} value={m.name}>{m.name}</SelectItem>)}
              </SelectGroup>}
              {MEDIA_MODEL_GROUPS.map(group => models.some(m => m.type === group.type) && <SelectGroup key={group.type}>
                <SelectLabel>{t(group.groupLabel)}</SelectLabel>
                {models.filter(m => m.type === group.type).map(m => <SelectItem key={m.name} value={m.name}>{m.name}</SelectItem>)}
              </SelectGroup>)}
            </SelectContent>
          </Select>
          {mediaGroup && <Badge variant="secondary" className="w-fit">{t(mediaGroup.badge)}</Badge>}</div>
        {(modelType === "audio" || modelType === "music") && <div className="space-y-3 rounded-lg border bg-muted/20 p-3">
          <div className="flex items-center gap-2">
            <AudioLines className="h-4 w-4 text-primary"/>
            <Label>{t(modelType === "audio" ? "Audio options" : "Music options")}</Label>
          </div>
          {modelType === "audio" && <div className="grid gap-1.5">
            <Label className="text-xs">{t("Voice")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label>
            <Input value={audioOptions.voice} onChange={e => setAudioOption("voice", e.target.value)} placeholder="Rachel / voice-id"/>
          </div>}
          {modelType === "music" && <div className="grid gap-1.5">
            <Label className="text-xs">{t("Lyrics")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label>
            <Textarea rows={3} value={audioOptions.lyrics} onChange={e => setAudioOption("lyrics", e.target.value)} placeholder={t("Paste lyrics here…")} className="resize-y"/>
            <div className="flex items-center justify-between rounded-md border bg-card px-2.5 py-2">
              <Label className="text-xs">{t("Instrumental")}</Label>
              <Switch checked={audioOptions.instrumental} onCheckedChange={v => setAudioOption("instrumental", v)} aria-label="Instrumental"/>
            </div>
          </div>}
          <div className="grid grid-cols-2 gap-2">
            <div className="grid gap-1.5">
              <Label className="text-xs">{t("Duration")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label>
              <Input type="number" min="0" step="0.1" value={audioOptions.duration} onChange={e => setAudioOption("duration", e.target.value)} placeholder="10"/>
            </div>
            <div className="grid gap-1.5">
              <Label className="text-xs">{t("Format")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label>
              <Input value={audioOptions.responseFormat} onChange={e => setAudioOption("responseFormat", e.target.value)} placeholder="mp3"/>
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label className="text-xs">{t("Reference audio")} <span className="font-normal text-muted-foreground">({t("optional")})</span></Label>
            <input ref={audioFileRef} type="file" accept="audio/*,.mp3,.wav,.m4a,.aac,.ogg,.flac" className="hidden" onChange={e => selectReferenceAudio(e.target.files?.[0])}/>
            {audioOptions.referenceName
              ? <div className="flex h-9 items-center gap-2 rounded-lg border bg-card px-2.5 text-xs">
                  <AudioLines className="h-3.5 w-3.5 text-primary"/>
                  <span className="min-w-0 flex-1 truncate">{audioOptions.referenceName}</span>
                  <Button variant="ghost" size="icon" className="h-7 w-7" onClick={clearReferenceAudio} aria-label="Remove reference audio"><X className="h-3.5 w-3.5"/></Button>
                </div>
              : <Button type="button" variant="outline" size="sm" className="w-full" onClick={() => audioFileRef.current?.click()}>
                  <Upload className="h-3.5 w-3.5"/>{t("Upload audio")}
                </Button>}
            <Input value={audioOptions.referenceURL} onChange={e => setAudioOption("referenceURL", e.target.value)} placeholder={t("Or paste an audio URL…")} disabled={!!audioOptions.referenceData}/>
            <p className="text-[11px] leading-4 text-muted-foreground">{t("For continuation, cover, or voice cloning. The uploaded file takes priority over the URL.")}</p>
          </div>
        </div>}
        <div className="grid gap-2">
          <div className="flex items-center justify-between"><Label>{t("Params")}</Label><Button variant="outline" size="sm" onClick={addParam}><Plus className="mr-1 h-3.5 w-3.5"/>{t("Add")}</Button></div>
          {params.length === 0 && <p className="rounded-md border border-dashed px-2 py-2 text-center text-xs text-muted-foreground">{t("No extra params.")}</p>}
          {params.map((p, i) => <div key={i} className="grid grid-cols-[1fr_1fr_28px] items-center gap-1.5">
            <Input value={p.key} onChange={e => setParamAt(i, { key: e.target.value })} placeholder="temperature" className="font-mono text-xs"/>
            <Input value={p.value} onChange={e => setParamAt(i, { value: e.target.value })} placeholder="0.2" className="font-mono text-xs"/>
            <Button variant="ghost" size="icon" className="h-8 w-8" aria-label="Remove param" onClick={() => removeParamAt(i)}><X className="h-3.5 w-3.5 text-muted-foreground"/></Button>
          </div>)}
        </div>
        {lastCall && <div className="space-y-1 rounded-md border bg-muted/25 p-3 text-xs text-muted-foreground">
          <div className="font-medium text-foreground">{t("Last request")}</div>
          <div>{lastCall.durationMs.toLocaleString()} ms</div>
          <div>{lastCall.promptTokens.toLocaleString()} in{lastCall.cachedTokens > 0 && ` (${lastCall.cachedTokens.toLocaleString()} cached)`} · {lastCall.completionTokens.toLocaleString()} out</div>
        </div>}
        <Button variant="outline" size="sm" className="w-full" onClick={() => { setMessages([]); setLastCall(null); setError(null) }} disabled={!messages.length}><Trash2 className="mr-2 h-3.5 w-3.5"/>{t("Clear conversation")}</Button>
      </div>

      {/* Chat area */}
      <div className="flex min-h-0 flex-col rounded-lg border bg-card">
        <div ref={scrollRef} className="min-h-0 flex-1 space-y-4 overflow-y-auto overflow-x-hidden p-4">
          {messages.length === 0 && <div className="flex h-full items-center justify-center text-sm text-muted-foreground">
            {mediaGroup ? t(mediaGroup.emptyHint) : t("Send a message to start debugging.")}
          </div>}
          {messages.map((m, i) => <div key={i} className={m.role === "user" ? "flex justify-end" : "flex justify-start"}>
            <div className={m.role === "user"
              ? "max-w-[80%] rounded-lg bg-primary px-3.5 py-2.5 text-sm text-primary-foreground"
              : "max-w-[80%] rounded-lg border bg-muted/30 px-3.5 py-2.5 text-sm"}>
              {m.reasoning && <div className="mb-1.5 whitespace-pre-wrap break-words border-l-2 border-muted-foreground/30 pl-2 text-xs italic text-muted-foreground">{m.reasoning}</div>}
              {m.content && (m.role === "assistant"
                ? <div className="break-words text-sm leading-relaxed"><Markdown>{m.content}</Markdown></div>
                : <div className="whitespace-pre-wrap break-words">{m.content}</div>)}
              {!m.content && !m.reasoning && !m.images?.length && !m.videos?.length && !m.audios?.length && (sending && i === messages.length - 1
                ? <Loader2 className="h-4 w-4 animate-spin text-muted-foreground"/>
                : <div className="text-xs italic text-muted-foreground">{t("(empty response)")}</div>)}
              {m.images && <div className="flex flex-wrap gap-2">{m.images.map((src, j) => <img key={j} src={src} alt="generated" className="max-h-64 rounded-md"/>)}</div>}
              {m.videos && <div className="flex flex-wrap gap-2">{m.videos.map((src, j) => <video key={j} src={src} controls className="max-h-64 rounded-md"/>)}</div>}
              {m.audios && <div className="flex min-w-[280px] flex-col gap-2">{m.audios.map((src, j) => <div key={j} className="rounded-md border bg-card p-2">
                <div className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-muted-foreground"><AudioLines className="h-3.5 w-3.5"/>{t("Audio result")} {m.audios!.length > 1 ? j + 1 : ""}</div>
                <audio src={src} controls preload="metadata" className="w-full"/>
              </div>)}</div>}
              {m.raw != null && <div className={m.role === "user" ? "-mb-1 mt-1 flex justify-end" : "-mb-1 mt-1"}>
                <button
                  className={"flex items-center gap-1 text-[11px] " + (m.role === "user" ? "text-primary-foreground/70 hover:text-primary-foreground" : "text-muted-foreground/70 hover:text-muted-foreground")}
                  onClick={() => setJsonView({ title: m.role === "user" ? t("Request JSON") : t("Response JSON"), data: m.raw })}
                  aria-label="View JSON"
                ><Braces className="h-3 w-3"/>JSON</button>
              </div>}
            </div>
          </div>)}
          {sending && mediaGroup && <div className="flex justify-start"><div className="rounded-lg border bg-muted/30 px-3.5 py-2.5"><Loader2 className="h-4 w-4 animate-spin text-muted-foreground"/></div></div>}
        </div>
        {error && <div className="mx-4 mb-2 flex items-start gap-1.5 text-red-600">
          <XCircle className="mt-0.5 h-4 w-4 shrink-0"/>
          <span className="max-h-16 overflow-y-auto break-words font-mono text-xs leading-relaxed">{error}</span>
        </div>}
        <div className="flex items-stretch gap-2 border-t p-3">
          <Textarea rows={1} value={input} placeholder={mediaGroup ? t(mediaGroup.placeholder) : t("Type a message… (Enter to send, Shift+Enter for newline)")}
            onChange={e => setInput(e.target.value)}
            onCompositionStart={() => { composingRef.current = true }}
            onCompositionEnd={() => { composingRef.current = false }}
            onKeyDown={e => { if (e.key === "Enter" && !e.shiftKey) { if (composingRef.current || e.nativeEvent.isComposing) return; e.preventDefault(); send() } }}
            className="min-h-0 flex-1 resize-none"/>
          <Button onClick={send} disabled={sending || (!input.trim() && !(modelType === "music" && audioOptions.lyrics.trim()))} aria-label="Send" className="h-auto w-12">
            {sending ? <Loader2 className="h-4 w-4 animate-spin"/> : <SendHorizontal className="h-4 w-4"/>}
          </Button>
        </div>
      </div>
    </div>

    <Dialog open={!!jsonView} onOpenChange={o => { if (!o) setJsonView(null) }}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader><DialogTitle>{jsonView?.title}</DialogTitle></DialogHeader>
        <pre className="max-h-[60vh] overflow-auto rounded-md bg-muted p-3 font-mono text-xs leading-relaxed">
          {jsonView ? JSON.stringify(jsonView.data, null, 2) : ""}
        </pre>
      </DialogContent>
    </Dialog>
  </div>
}
