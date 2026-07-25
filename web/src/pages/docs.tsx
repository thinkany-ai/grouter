import { useEffect, useRef, useState } from "react"
import { Check, Copy } from "lucide-react"

import { getRuntimeMeta } from "@/lib/api"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

function MethodBadge({ method }: { method: string }) {
  const color = method === "GET" ? "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400" : "bg-primary/10 text-primary"
  return <span className={`rounded-md px-2 py-0.5 font-mono text-xs font-bold ${color}`}>{method}</span>
}

function CodeBlock({ code, label }: { code: string; label?: string }) {
  const { t } = useI18n()
  const { toast } = useToast()
  const [copied, setCopied] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(code)
      setCopied(true)
      setTimeout(() => setCopied(false), 1400)
    } catch {
      toast({ title: t("Copy failed"), variant: "destructive" })
    }
  }

  return <div className="overflow-hidden rounded-lg border bg-muted/25">
    <div className="flex items-center justify-between border-b bg-muted/40 px-3 py-1.5">
      <span className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{label ?? t("Example")}</span>
      <button type="button" onClick={copy} className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-muted-foreground hover:text-foreground">
        {copied ? <Check className="size-3.5 text-emerald-600" /> : <Copy className="size-3.5" />}{copied ? t("Copied") : t("Copy")}
      </button>
    </div>
    <pre className="overflow-x-auto p-4 font-mono text-[12.5px] leading-6">{code}</pre>
  </div>
}

type ParamRow = { name: string; type: string; description: string }

function ParamTable({ title, rows }: { title: string; rows: ParamRow[] }) {
  return <div className="overflow-hidden rounded-lg border">
    <div className="border-b bg-muted/40 px-3 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{title}</div>
    <table className="w-full text-sm">
      <tbody>
        {rows.map((row) => <tr key={row.name} className="border-b last:border-b-0">
          <td className="w-[38%] px-3 py-2 align-top">
            <code className="font-mono text-[13px] font-medium">{row.name}</code>
            <span className="ml-2 text-xs text-muted-foreground">{row.type}</span>
          </td>
          <td className="px-3 py-2 align-top text-[13px] leading-5 text-muted-foreground">{row.description}</td>
        </tr>)}
      </tbody>
    </table>
  </div>
}

function Section({ id, method, path, title, description, children }: { id: string; method?: string; path?: string; title: string; description: string; children?: React.ReactNode }) {
  return <section id={id} data-docs-section className="scroll-mt-6 space-y-4 rounded-xl border bg-card p-6">
    <div>
      <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
      {method && path && <div className="mt-2 flex flex-wrap items-center gap-2">
        <MethodBadge method={method} />
        <code className="break-all font-mono text-sm text-foreground/90">{path}</code>
      </div>}
      <p className="mt-3 text-sm leading-6 text-muted-foreground">{description}</p>
    </div>
    {children}
  </section>
}

export default function DocsPage() {
  const { t } = useI18n()
  const [apiBaseURL, setApiBaseURL] = useState("")
  const [activeSection, setActiveSection] = useState("auth")
  const contentRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    getRuntimeMeta().then((meta) => setApiBaseURL(meta.api_base_url)).catch(() => {})
  }, [])

  useEffect(() => {
    const root = contentRef.current
    if (!root) return
    const sections = Array.from(root.querySelectorAll("[data-docs-section]"))
    const visible = new Set<string>()
    const observer = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (entry.isIntersecting) visible.add(entry.target.id)
        else visible.delete(entry.target.id)
      }
      const topmost = sections.find((section) => visible.has(section.id))
      if (topmost) setActiveSection(topmost.id)
    }, { rootMargin: "-10% 0px -55% 0px" })
    sections.forEach((section) => observer.observe(section))
    return () => observer.disconnect()
  }, [])

  const baseURL = apiBaseURL || "https://your-gateway/api/v1"
  const anthropicBaseURL = apiBaseURL ? apiBaseURL.replace(/\/v1\/?$/, "") + "/anthropic" : "https://your-gateway/api/anthropic"

  const nav: Array<{ id: string; label: string }> = [
    { id: "auth", label: t("Authentication") },
    { id: "models", label: t("List models") },
    { id: "chat", label: t("Chat completions") },
    { id: "anthropic", label: t("Anthropic messages") },
    { id: "images", label: t("Image generation") },
    { id: "images-edit", label: t("Image edit (image-to-image)") },
    { id: "images-async", label: t("Async image generation") },
    { id: "images-poll", label: t("Poll an async task") },
  ]

  const chatRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "messages", type: "array", description: t("Conversation history in OpenAI message format, required.") },
    { name: "stream", type: "boolean", description: t("false (default) returns one JSON response; true streams SSE chunks.") },
    { name: "stream_options", type: "object", description: t('Set {"include_usage": true} to receive token usage on the final SSE chunk.') },
    { name: "temperature / top_p / max_tokens / stop", type: "—", description: t("Standard sampling parameters, forwarded to the upstream as-is.") },
  ]

  const chatResponseFields: ParamRow[] = [
    { name: "id / created / model", type: "—", description: t("Response id, Unix timestamp and the model that served the request.") },
    { name: "choices[].message.content", type: "string", description: t("The generated reply. In streaming mode the text arrives incrementally in choices[].delta.content.") },
    { name: "choices[].finish_reason", type: "string", description: t('Why generation stopped: "stop", "length", etc.') },
    { name: "usage", type: "object", description: t("prompt_tokens, completion_tokens and total_tokens; cached input is reported under prompt_tokens_details.cached_tokens.") },
  ]

  const anthropicRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "max_tokens", type: "integer", description: t("Maximum tokens to generate, required by the Anthropic protocol.") },
    { name: "messages", type: "array", description: t("Conversation history in Anthropic message format, required.") },
    { name: "system", type: "string", description: t("Optional system prompt.") },
    { name: "stream", type: "boolean", description: t("true streams Anthropic-native SSE events (message_start, content_block_delta, …).") },
  ]

  const anthropicResponseFields: ParamRow[] = [
    { name: "content[]", type: "array", description: t('Generated content blocks; text lives in content[0].text when type is "text".') },
    { name: "stop_reason", type: "string", description: t('Why generation stopped: "end_turn", "max_tokens", etc.') },
    { name: "usage", type: "object", description: t("input_tokens and output_tokens for billing.") },
  ]

  return <div className="space-y-6">
    <div>
      <h1 className="text-2xl font-bold tracking-tight">{t("API Docs")}</h1>
      <p className="text-muted-foreground">{t("Everything the gateway exposes to your applications: authentication, chat, image generation and async tasks.")}</p>
    </div>

    <div className="grid gap-8 lg:grid-cols-[220px_minmax(0,1fr)]">
      <nav className="hidden self-start lg:sticky lg:top-6 lg:block" aria-label="API docs sections">
        {nav.map(({ id, label }) => <a
          key={id}
          href={`#${id}`}
          onClick={(event) => {
            event.preventDefault()
            setActiveSection(id)
            document.getElementById(id)?.scrollIntoView({ behavior: "smooth", block: "start" })
          }}
          className={cn(
            "block border-l-2 py-2 pl-4 text-sm transition-colors",
            activeSection === id
              ? "border-primary font-medium text-primary"
              : "border-border text-foreground/70 hover:text-foreground"
          )}
        >{label}</a>)}
      </nav>

      <div ref={contentRef} className="min-w-0 max-w-3xl space-y-6">
        <Section id="auth" title={t("Authentication")} description={t("Every request needs an API key, created on the API Keys page. Send it as a Bearer token; the Anthropic surface also accepts the x-api-key header.")}>
          <CodeBlock label="Base URL" code={baseURL} />
          <CodeBlock label={t("Request header")} code={`Authorization: Bearer sk-...`} />
        </Section>

        <Section id="models" method="GET" path={`${baseURL}/models`} title={t("List models")} description={t("Returns the public models this gateway serves, in OpenAI's list format.")}>
          <CodeBlock code={`curl ${baseURL}/models \\\n  -H "Authorization: Bearer $API_KEY"`} />
          <CodeBlock label={t("Response")} code={`{
  "object": "list",
  "data": [
    { "id": "gpt-image-pro", "object": "model", "owned_by": "grouter" },
    { "id": "claude-fable-5", "object": "model", "owned_by": "grouter" }
  ]
}`} />
        </Section>

        <Section id="chat" method="POST" path={`${baseURL}/chat/completions`} title={t("Chat completions")} description={t("OpenAI-compatible chat endpoint. Set stream: true for server-sent events; usage is reported on the final chunk.")}>
          <ParamTable title={t("Request parameters")} rows={chatRequestParams} />
          <CodeBlock label={t("Non-streaming request")} code={`curl ${baseURL}/chat/completions \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-model",
    "messages": [{ "role": "user", "content": "Why is the sky blue?" }],
    "stream": false
  }'`} />
          <CodeBlock label={t("Response")} code={`{
  "id": "chatcmpl-abc123",
  "object": "chat.completion",
  "created": 1753420000,
  "model": "your-model",
  "choices": [{
    "index": 0,
    "message": { "role": "assistant", "content": "Sunlight scatters..." },
    "finish_reason": "stop"
  }],
  "usage": { "prompt_tokens": 12, "completion_tokens": 96, "total_tokens": 108 }
}`} />
          <CodeBlock label={t("Streaming request")} code={`curl ${baseURL}/chat/completions \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-model",
    "messages": [{ "role": "user", "content": "Why is the sky blue?" }],
    "stream": true,
    "stream_options": { "include_usage": true }
  }'`} />
          <CodeBlock label={t("Streaming response (SSE)")} code={`data: {"id":"chatcmpl-abc123","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"Sun"},"finish_reason":null}]}

data: {"id":"chatcmpl-abc123","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"light"},"finish_reason":null}]}

data: {"id":"chatcmpl-abc123","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":96,"total_tokens":108}}

data: [DONE]`} />
          <ParamTable title={t("Response fields")} rows={chatResponseFields} />
        </Section>

        <Section id="anthropic" method="POST" path={`${anthropicBaseURL}/v1/messages`} title={t("Anthropic messages")} description={t("Anthropic-native Messages endpoint over the same keys, routing and billing. Works with the Anthropic SDK and Claude Code by setting the base URL. Supports both streaming and non-streaming.")}>
          <ParamTable title={t("Request parameters")} rows={anthropicRequestParams} />
          <CodeBlock label={t("Non-streaming request")} code={`curl ${anthropicBaseURL}/v1/messages \\\n  -H "x-api-key: $API_KEY" \\\n  -H "anthropic-version: 2023-06-01" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-model",
    "max_tokens": 1024,
    "messages": [{ "role": "user", "content": "Why is the sky blue?" }]
  }'`} />
          <CodeBlock label={t("Response")} code={`{
  "id": "msg_abc123",
  "type": "message",
  "role": "assistant",
  "model": "your-model",
  "content": [{ "type": "text", "text": "Sunlight scatters..." }],
  "stop_reason": "end_turn",
  "usage": { "input_tokens": 12, "output_tokens": 96 }
}`} />
          <CodeBlock label={t("Streaming request")} code={`curl ${anthropicBaseURL}/v1/messages \\\n  -H "x-api-key: $API_KEY" \\\n  -H "anthropic-version: 2023-06-01" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-model",
    "max_tokens": 1024,
    "stream": true,
    "messages": [{ "role": "user", "content": "Why is the sky blue?" }]
  }'`} />
          <CodeBlock label={t("Streaming response (SSE)")} code={`event: message_start
data: {"type":"message_start","message":{"id":"msg_abc123","role":"assistant","usage":{"input_tokens":12}}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Sunlight"}}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":96}}

event: message_stop
data: {"type":"message_stop"}`} />
          <ParamTable title={t("Response fields")} rows={anthropicResponseFields} />
        </Section>

        <Section id="images" method="POST" path={`${baseURL}/images/generations`} title={t("Image generation")} description={t("OpenAI-compatible image generation. The response follows OpenAI's Images API; when storage rehosting is configured, returned URLs point to your own storage.")}>
          <CodeBlock code={`curl ${baseURL}/images/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-image-model",
    "prompt": "A quiet harbor at blue hour",
    "size": "1024x1024"
  }'`} />
          <CodeBlock label={t("Response")} code={`{
  "created": 1753420000,
  "data": [{ "url": "https://img.example.com/i/abc.png" }]
}`} />
        </Section>

        <Section id="images-edit" method="POST" path={`${baseURL}/images/generations`} title={t("Image edit (image-to-image)")} description={t("Pass source images via the image field to switch the same endpoint into edit mode — the model name stays the same. Each entry is an http(s) URL or a base64 data URI; async: true works here too.")}>
          <CodeBlock code={`curl ${baseURL}/images/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-image-model",
    "prompt": "Make it snow",
    "image": ["https://example.com/source.png"]
  }'`} />
          <CodeBlock label={t("Response")} code={`{
  "created": 1753420000,
  "data": [{ "url": "https://img.example.com/i/def.png" }]
}`} />
        </Section>

        <Section id="images-async" method="POST" path={`${baseURL}/images/generations`} title={t("Async image generation")} description={t("Add async: true to run generation as a background task — useful for slow models. The request returns a task envelope immediately; poll the task until it completes.")}>
          <CodeBlock code={`curl ${baseURL}/images/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-image-model",
    "prompt": "A quiet harbor at blue hour",
    "async": true
  }'`} />
          <CodeBlock label={t("Response (202 Accepted)")} code={`{
  "id": "imggen_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "image.generation",
  "model": "your-image-model",
  "status": "queued",
  "created_at": 1753420000
}`} />
        </Section>

        <Section id="images-poll" method="GET" path={`${baseURL}/images/generations/{id}`} title={t("Poll an async task")} description={t("Status moves from queued to in_progress, then completed or failed. On completion the standard Images response is embedded under result; tasks are only visible to the user that created them.")}>
          <CodeBlock code={`curl ${baseURL}/images/generations/imggen_1a2b3c4d5e6f7a8b9c0d1e2f \\\n  -H "Authorization: Bearer $API_KEY"`} />
          <CodeBlock label={t("Response (completed)")} code={`{
  "id": "imggen_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "image.generation",
  "model": "your-image-model",
  "status": "completed",
  "created_at": 1753420000,
  "completed_at": 1753420042,
  "result": {
    "created": 1753420042,
    "data": [{ "url": "https://img.example.com/i/abc.png" }]
  }
}`} />
          <CodeBlock label={t("Response (failed)")} code={`{
  "id": "imggen_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "image.generation",
  "status": "failed",
  "created_at": 1753420000,
  "completed_at": 1753420042,
  "error": {
    "message": "The content could not be processed because it contained material flagged by a content checker.",
    "type": "content_policy_violation",
    "code": 422,
    "provider": "fal"
  }
}`} />
          <p className="text-muted-foreground text-sm">{t("The error object carries the upstream's own message, error type, HTTP status (code) and the provider that produced it. When a route has several providers and all of them fail, every attempt is listed under errors.")}</p>
        </Section>
      </div>
    </div>
  </div>
}
