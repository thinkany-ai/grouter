import { useEffect, useRef, useState } from "react"
import { Check, Copy } from "lucide-react"

import { getRuntimeMeta } from "@/lib/api"
import { useToast } from "@/components/ui/toast"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

function MethodBadge({ method }: { method: string }) {
  const color = method === "GET"
    ? "bg-emerald-500/12 text-emerald-600 dark:text-emerald-400"
    : method === "DELETE"
      ? "bg-red-500/10 text-red-600 dark:text-red-400"
      : "bg-primary/10 text-primary"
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
type EndpointRow = { method: string; path: string; description: string }

function ParamTable({ title, rows }: { title: string; rows: ParamRow[] }) {
  return <div className="overflow-x-auto rounded-lg border">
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

function EndpointTable({ title, rows }: { title: string; rows: EndpointRow[] }) {
  return <div className="overflow-x-auto rounded-lg border">
    <div className="border-b bg-muted/40 px-3 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">{title}</div>
    <table className="w-full min-w-[640px] text-sm">
      <tbody>
        {rows.map((row) => <tr key={`${row.method}-${row.path}`} className="border-b last:border-b-0">
          <td className="w-20 px-3 py-2.5 align-top"><MethodBadge method={row.method} /></td>
          <td className="w-[46%] px-3 py-2.5 align-top"><code className="break-all font-mono text-[13px]">{row.path}</code></td>
          <td className="px-3 py-2.5 text-[13px] leading-5 text-muted-foreground">{row.description}</td>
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
  const mcpURL = apiBaseURL ? apiBaseURL.replace(/\/(?:api\/)?v1\/?$/, "") + "/mcp" : "https://your-gateway/mcp"

  const nav: Array<{ id: string; label: string }> = [
    { id: "auth", label: t("Authentication") },
    { id: "endpoints", label: t("Supported endpoints") },
    { id: "capabilities", label: t("Discover capabilities") },
    { id: "mcp", label: t("Remote MCP") },
    { id: "models", label: t("List models") },
    { id: "chat", label: t("Chat completions") },
    { id: "anthropic", label: t("Anthropic messages") },
    { id: "images", label: t("Image generation") },
    { id: "videos", label: t("Video generation") },
    { id: "audio", label: t("Audio generation") },
    { id: "music", label: t("Music generation") },
    { id: "search", label: t("Web search") },
    { id: "fetch", label: t("Web fetch") },
    { id: "sandbox", label: t("Cloud sandbox") },
    { id: "browser", label: t("Browser automation") },
  ]

  const publicEndpoints: EndpointRow[] = [
    { method: "GET", path: `${baseURL}/capabilities`, description: t("Discover the stable REST, MCP and CLI capability manifest.") },
    { method: "GET", path: `${baseURL}/models`, description: t("List models available to the current API key.") },
    { method: "GET", path: `${baseURL}/runtimes`, description: t("List cloud sandbox and browser routes available to the current API key.") },
    { method: "POST", path: `${baseURL}/chat/completions`, description: t("Create a chat completion or SSE stream.") },
    { method: "POST", path: `${anthropicBaseURL}/v1/messages`, description: t("Create an Anthropic-native message or event stream.") },
    { method: "POST", path: `${baseURL}/images/generations`, description: t("Generate or edit an image; optionally create an async task.") },
    { method: "GET", path: `${baseURL}/images/generations/{id}`, description: t("Get an async image task.") },
    { method: "POST", path: `${baseURL}/videos/generations`, description: t("Create a video generation task.") },
    { method: "GET", path: `${baseURL}/videos/generations`, description: t("List recent video tasks.") },
    { method: "GET", path: `${baseURL}/videos/generations/{id}`, description: t("Get a video task.") },
    { method: "DELETE", path: `${baseURL}/videos/generations/{id}`, description: t("Delete a video task record.") },
    { method: "GET", path: `${baseURL}/videos/generations/{id}/content`, description: t("Stream a completed video file.") },
    { method: "POST", path: `${baseURL}/audios/generations`, description: t("Create a speech, sound-effect or audio generation task.") },
    { method: "GET", path: `${baseURL}/audios/generations`, description: t("List recent audio tasks.") },
    { method: "GET", path: `${baseURL}/audios/generations/{id}`, description: t("Get an audio task.") },
    { method: "DELETE", path: `${baseURL}/audios/generations/{id}`, description: t("Delete an audio task record.") },
    { method: "GET", path: `${baseURL}/audios/generations/{id}/content`, description: t("Stream a completed audio file.") },
    { method: "POST", path: `${baseURL}/music/generations`, description: t("Create a music generation task.") },
    { method: "GET", path: `${baseURL}/music/generations`, description: t("List recent music tasks.") },
    { method: "GET", path: `${baseURL}/music/generations/{id}`, description: t("Get a music task.") },
    { method: "DELETE", path: `${baseURL}/music/generations/{id}`, description: t("Delete a music task record.") },
    { method: "GET", path: `${baseURL}/music/generations/{id}/content`, description: t("Stream a completed music file.") },
    { method: "POST", path: `${baseURL}/web/search`, description: t("Search the web through a load-balanced provider route.") },
    { method: "POST", path: `${baseURL}/web/fetch`, description: t("Fetch clean content from one or more web pages.") },
    { method: "POST", path: `${baseURL}/sandbox/sessions`, description: t("Create a routed cloud sandbox session.") },
    { method: "GET", path: `${baseURL}/sandbox/sessions/{id}`, description: t("Get a caller-owned sandbox session.") },
    { method: "POST", path: `${baseURL}/sandbox/sessions/{id}/exec`, description: t("Execute a command in the cloud sandbox.") },
    { method: "GET / PUT", path: `${baseURL}/sandbox/sessions/{id}/files`, description: t("Read or write a cloud sandbox file.") },
    { method: "POST", path: `${baseURL}/sandbox/sessions/{id}/files/list`, description: t("List files in a cloud sandbox directory.") },
    { method: "POST", path: `${baseURL}/sandbox/sessions/{id}/processes`, description: t("Inspect or stop a background process.") },
    { method: "POST", path: `${baseURL}/sandbox/sessions/{id}/ports`, description: t("Expose a sandbox service through a provider tunnel.") },
    { method: "DELETE", path: `${baseURL}/sandbox/sessions/{id}`, description: t("Release the cloud sandbox and finalize billing.") },
    { method: "POST", path: `${baseURL}/browser/sessions`, description: t("Create a routed cloud browser session.") },
    { method: "GET", path: `${baseURL}/browser/sessions/{id}`, description: t("Get a caller-owned browser session.") },
    { method: "POST", path: `${baseURL}/browser/sessions/{id}/navigate`, description: t("Navigate the cloud browser to a public URL.") },
    { method: "POST", path: `${baseURL}/browser/sessions/{id}/observe`, description: t("Read page text and interactive element refs.") },
    { method: "POST", path: `${baseURL}/browser/sessions/{id}/actions`, description: t("Click, type, press, select, scroll, or wait.") },
    { method: "POST", path: `${baseURL}/browser/sessions/{id}/screenshots`, description: t("Capture the current cloud browser page.") },
    { method: "DELETE", path: `${baseURL}/browser/sessions/{id}`, description: t("Release the paid cloud browser session.") },
  ]

  const chatRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "messages", type: "array", description: t("Conversation history in OpenAI message format, required.") },
    { name: "stream", type: "boolean", description: t("false (default) returns one JSON response; true streams SSE chunks.") },
    { name: "stream_options", type: "object", description: t('Set {"include_usage": true} to receive token usage on the final SSE chunk.') },
    { name: "temperature / top_p / max_tokens / stop", type: "—", description: t("Standard sampling parameters, forwarded to the upstream as-is.") },
    { name: "tools", type: "array", description: t("OpenAI-compatible function tool definitions.") },
    { name: "tool_choice", type: "string | object", description: t("Controls whether and which tool the model should call.") },
    { name: "parallel_tool_calls", type: "boolean", description: t("Allow the model to request multiple tool calls in one turn.") },
    { name: "prompt_cache_key", type: "string", description: t("OpenAI-compatible cache key; also keeps routing affinity when possible.") },
    { name: "provider", type: "object", description: t("Optional OpenRouter provider routing controls.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and override model defaults.") },
  ]

  const imageRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("What to generate, required.") },
    { name: "n", type: "integer", description: t("Number of images to generate when the selected model supports it.") },
    { name: "size / quality / style", type: "string", description: t("Standard image controls, available to routing and pricing rules.") },
    { name: "response_format / output_format", type: "string", description: t("Requested response representation or image file format.") },
    { name: "output_compression", type: "integer", description: t("Output compression level when supported by the selected model.") },
    { name: "background / moderation", type: "string", description: t("OpenAI-compatible background and moderation controls.") },
    { name: "image", type: "string | string[]", description: t("Source image for image-to-image requests: an http(s) URL or a base64 data URI.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and route selling-price rules, and override model defaults.") },
    { name: "async", type: "boolean", description: t("Run the image generation as a background task when true.") },
    { name: "user", type: "string", description: t("Optional end-user identifier forwarded when supported.") },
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
    { name: "system", type: "string | array", description: t("Optional system prompt or content blocks.") },
    { name: "stream", type: "boolean", description: t("true streams Anthropic-native SSE events (message_start, content_block_delta, …).") },
    { name: "temperature / top_p / stop_sequences", type: "—", description: t("Anthropic sampling and stop controls.") },
    { name: "tools / tool_choice / thinking", type: "—", description: t("Passed through in full when the selected upstream uses the Anthropic protocol.") },
    { name: "params", type: "object", description: t("Gateway extension for provider-specific inputs and pricing rules.") },
  ]

  const videoRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("What to generate, required.") },
    { name: "duration", type: "string | number", description: t('Clip length in seconds, e.g. "8". When omitted, the selected model\'s configured duration default is used.') },
    { name: "size", type: "string", description: t('Frame size such as "1280x720". Translated to the aspect ratio the upstream expects.') },
    { name: "aspect_ratio", type: "string", description: t('Provider-neutral frame ratio such as "16:9". When both size and aspect_ratio are present, aspect_ratio wins.') },
    { name: "resolution", type: "string", description: t('Provider quality tier such as "768p" or "2K". Available to model cost and route selling-price rules, then forwarded to the provider.') },
    { name: "first_image_url", type: "string", description: t("First frame for image-to-video: an http(s) URL or base64 data URI.") },
    { name: "last_image_url", type: "string", description: t("Optional last frame. It requires first_image_url.") },
    { name: "reference_image_urls", type: "string | string[]", description: t("Reference images for identity, subject, or style conditioning.") },
    { name: "reference_audio_urls", type: "string | string[]", description: t("Reference audio for voice or sound conditioning.") },
    { name: "reference_video_urls", type: "string | string[]", description: t("Reference videos for motion or visual conditioning. Reference fields cannot be combined with first_image_url or last_image_url.") },
    { name: "generate_audio", type: "boolean", description: t("Ask the model to generate synchronized audio when supported. Available to model cost and route selling-price rules.") },
    { name: "params", type: "object", description: t("Escape hatch for provider-specific inputs only. The gateway maps standard video fields and references automatically; caller values override model defaults.") },
    { name: "async", type: "boolean", description: t("true (default) queues the job and returns immediately; false blocks until the clip is ready.") },
    { name: "seed / n / quality / user", type: "—", description: t("Optional standard controls, forwarded when supported by the selected model.") },
  ]

  const videoResponseFields: ParamRow[] = [
    { name: "id", type: "string", description: t("Job id, used to poll status and download the clip.") },
    { name: "status", type: "string", description: t("queued, in_progress, completed or failed.") },
    { name: "progress", type: "integer", description: t("0 until the job completes, then 100.") },
    { name: "data[].url", type: "string", description: t("Generated clips, added on completion. When storage rehosting is configured these point at your own storage.") },
    { name: "error", type: "object", description: t("Present when status is failed: the upstream's message, error type, HTTP status and provider.") },
  ]

  const audioRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("Speech text or a description of the sound to generate, required.") },
    { name: "voice", type: "string", description: t("Speaker name or voice ID for speech and voice-cloning models.") },
    { name: "speed", type: "number", description: t("Speaking speed from 0.25 to 4.0, when supported.") },
    { name: "instructions", type: "string", description: t("Optional speaking-style direction for speech models.") },
    { name: "duration", type: "string | number", description: t('Length in seconds, e.g. "10". When omitted, the selected model\'s configured duration default is used.') },
    { name: "response_format", type: "string", description: t('Output container, e.g. "mp3" or "wav", when the model supports choosing.') },
    { name: "audio", type: "string | string[]", description: t("Reference track for continuation, cover and voice cloning: an http(s) URL or a base64 data URI.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and override model defaults.") },
    { name: "async", type: "boolean", description: t("true (default) queues the job and returns immediately; false blocks until the file is ready.") },
    { name: "seed / n / user", type: "—", description: t("Optional standard controls, forwarded when supported by the selected model.") },
  ]

  const musicRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("Style or musical description. Optional when lyrics is provided.") },
    { name: "lyrics", type: "string", description: t("Lyrics for models that accept words separately from the style prompt.") },
    { name: "instrumental", type: "boolean", description: t("Ask the model to generate a track without vocals.") },
    { name: "duration", type: "string | number", description: t('Length in seconds, e.g. "30". When omitted, the selected model\'s configured duration default is used.') },
    { name: "response_format", type: "string", description: t('Output container, e.g. "mp3" or "wav", when the model supports choosing.') },
    { name: "audio", type: "string | string[]", description: t("Reference audio for continuation, cover or style conditioning.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and override model defaults.") },
    { name: "async", type: "boolean", description: t("true (default) queues the job and returns immediately; false blocks until the file is ready.") },
    { name: "seed / n / user", type: "—", description: t("Optional standard controls, forwarded when supported by the selected model.") },
  ]

  const mediaResponseFields: ParamRow[] = [
    { name: "id", type: "string", description: t("Job id, used to poll status and download the file.") },
    { name: "status", type: "string", description: t("queued, in_progress, completed or failed.") },
    { name: "progress", type: "integer", description: t("0 until the job completes, then 100.") },
    { name: "data[].url", type: "string", description: t("Generated files, added on completion. When storage rehosting is configured these point at your own storage.") },
    { name: "error", type: "object", description: t("Present when status is failed: the upstream's message, error type, HTTP status and provider.") },
  ]

  const searchRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Optional public search route. Defaults to web-search.") },
    { name: "query", type: "string", description: t("Search query, required.") },
    { name: "max_results", type: "integer", description: t("Maximum number of results, from 1 to 100. Defaults to 5.") },
    { name: "mode", type: "string", description: t("Portable search depth: fast, balanced, or deep. Provider-native values are also accepted.") },
    { name: "topic / time_range", type: "string", description: t("Optional topic and recency filters.") },
    { name: "start_date / end_date", type: "string", description: t("Optional publication date range.") },
    { name: "include_domains / exclude_domains", type: "string[]", description: t("Optional domain allow-list and deny-list.") },
    { name: "language / country", type: "string", description: t("Optional locale preferences when supported by the selected provider.") },
    { name: "safe_search / include_content", type: "boolean", description: t("Optional safety filter and full-page-content switch.") },
    { name: "params", type: "object", description: t("Provider-specific inputs and pricing-rule parameters.") },
  ]

  const fetchRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Optional public fetch route. Defaults to web-fetch.") },
    { name: "urls", type: "string[]", description: t("One to twenty http or https URLs, required.") },
    { name: "format", type: "string", description: t("markdown or text. Defaults to markdown.") },
    { name: "mode", type: "string", description: t("Portable extraction depth: fast, balanced, or deep.") },
    { name: "max_characters", type: "integer", description: t("Maximum returned characters per page. Defaults to 20000.") },
    { name: "params", type: "object", description: t("Provider-specific inputs and pricing-rule parameters.") },
  ]

  const anthropicResponseFields: ParamRow[] = [
    { name: "content[]", type: "array", description: t('Generated content blocks; text lives in content[0].text when type is "text".') },
    { name: "stop_reason", type: "string", description: t('Why generation stopped: "end_turn", "max_tokens", etc.') },
    { name: "usage", type: "object", description: t("input_tokens and output_tokens for billing.") },
  ]

  return <div className="space-y-6">
    <div>
      <h1 className="text-2xl font-bold tracking-tight">{t("API Docs")}</h1>
      <p className="text-muted-foreground">{t("Canonical public endpoints for authentication, discovery, chat and media generation.")}</p>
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

      <div ref={contentRef} className="min-w-0 max-w-4xl space-y-6">
        <Section id="auth" title={t("Authentication")} description={t("Every request needs an API key, created on the API Keys page. Send it as a Bearer token; the Anthropic surface also accepts the x-api-key header.")}>
          <CodeBlock label="Base URL" code={baseURL} />
          <CodeBlock label={t("Request header")} code={`Authorization: Bearer sk-...`} />
        </Section>

        <Section id="endpoints" title={t("Supported endpoints")} description={t("These are the canonical public REST endpoints. Compatibility aliases are intentionally omitted; new clients should use only the URLs below.")}>
          <EndpointTable title={t("Public REST API")} rows={publicEndpoints} />
        </Section>

        <Section id="capabilities" method="GET" path={`${baseURL}/capabilities`} title={t("Discover capabilities")} description={t("Returns a machine-readable manifest of the stable REST, MCP, CLI and skill surfaces. Agents can use it together with the model list instead of hard-coding model names.")}>
          <CodeBlock code={`curl ${baseURL}/capabilities \\\n  -H "Authorization: Bearer $API_KEY"`} />
          <CodeBlock label={t("Response")} code={`{
  "object": "capability_manifest",
  "version": "1.0",
  "name": "grouter",
  "models": "/api/v1/models",
  "mcp": {
    "transport": "streamable-http",
    "path": "/mcp",
    "authentication": "bearer"
  },
  "features": [{
    "id": "audios.generate",
    "model_type": "audio",
    "endpoint": { "method": "POST", "path": "/audios/generations" },
    "poll": { "method": "GET", "path": "/audios/generations/{id}" },
    "mcp_tool": "grouter_generate_audio",
    "cli_command": "audio",
    "async": true
  }]
}`} />
        </Section>

        <Section id="mcp" method="POST" path={mcpURL} title={t("Remote MCP")} description={t("Connect an MCP client with a gRouter API key. Tool discovery publishes the current schemas, including routed web and cloud browser tools.")}>
          <CodeBlock label={t("Connection")} code={`URL: ${mcpURL}\nAuthorization: Bearer $API_KEY\nTransport: Streamable HTTP`} />
          <CodeBlock label={t("Web tools")} code={`grouter_web_search({ "query": "latest gRouter release", "mode": "deep" })\n\ngrouter_web_fetch({ "urls": ["https://example.com/docs"] })`} />
          <CodeBlock label={t("Cloud browser tools")} code={`session = grouter_browser_create({ "model": "browser-default" })\n\ngrouter_browser_navigate({ "session_id": session.id, "url": "https://example.com" })\n\npage = grouter_browser_observe({ "session_id": session.id })\n\ngrouter_browser_act({ "session_id": session.id, "action": "click", "ref": "e1", "page_version": page.page_version })\n\ngrouter_browser_screenshot({ "session_id": session.id })\n\ngrouter_browser_close({ "session_id": session.id })`} />
          <CodeBlock label={t("Cloud sandbox tools")} code={`session = grouter_sandbox_create({ "route": "sandbox-default", "timeout_seconds": 900 })\n\ngrouter_sandbox_write_file({ "session_id": session.id, "path": "app.js", "content": "console.log('ready')" })\n\ngrouter_sandbox_exec({ "session_id": session.id, "command": "node app.js" })\n\ngrouter_sandbox_close({ "session_id": session.id })`} />
        </Section>

        <Section id="models" method="GET" path={`${baseURL}/models`} title={t("List models")} description={t("Returns the models available to the current API key. Use model_type and capabilities to choose the correct generation endpoint.")}>
          <CodeBlock code={`curl ${baseURL}/models \\\n  -H "Authorization: Bearer $API_KEY"`} />
          <CodeBlock label={t("Response")} code={`{
  "object": "list",
  "data": [{
    "id": "image-pro",
    "object": "model",
    "owned_by": "grouter",
    "display_name": "Image Pro",
    "model_type": "image",
    "capabilities": ["images.generate"]
  }, {
    "id": "voice-pro",
    "object": "model",
    "owned_by": "grouter",
    "model_type": "audio",
    "capabilities": ["audios.generate"]
  }]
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

        <Section id="images" method="POST" path={`${baseURL}/images/generations`} title={t("Image generation")} description={t("Generate or edit images through one endpoint. Pass image for image-to-image, and async: true when you want a background task.")}>
          <ParamTable title={t("Request parameters")} rows={imageRequestParams} />
          <CodeBlock code={`curl ${baseURL}/images/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-image-model",
    "prompt": "A quiet harbor at blue hour",
    "size": "1024x1024"
  }'`} />
          <CodeBlock label={t("Response")} code={`{
  "created": 1753420000,
  "data": [{ "url": "https://img.example.com/i/abc.png" }]
}`} />
          <CodeBlock label={t("Image-to-image request")} code={`curl ${baseURL}/images/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-image-model",
    "prompt": "Make it snow",
    "image": ["https://example.com/source.png"]
  }'`} />
          <CodeBlock label={t("Async request")} code={`curl ${baseURL}/images/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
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
          <EndpointTable title={t("Task endpoints")} rows={[
            { method: "GET", path: `${baseURL}/images/generations/{id}`, description: t("Get an async image task and its result.") },
          ]} />
          <CodeBlock label={t("Poll an async task")} code={`curl ${baseURL}/images/generations/imggen_1a2b3c4d5e6f7a8b9c0d1e2f \\\n  -H "Authorization: Bearer $API_KEY"`} />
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
        </Section>

        <Section id="videos" method="POST" path={`${baseURL}/videos/generations`} title={t("Video generation")} description={t("Generate video from text, keyframes or reference media. Creation is asynchronous by default; set async: false to wait for completion.")}>
          <ParamTable title={t("Request parameters")} rows={videoRequestParams} />
          <CodeBlock code={`curl ${baseURL}/videos/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-video-model",
    "prompt": "A slow drone shot over a misty forest at dawn",
    "duration": "8",
    "size": "1280x720",
    "resolution": "2K"
  }'`} />
          <CodeBlock label={t("Response")} code={`{
  "id": "video_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "video",
  "model": "your-video-model",
  "status": "queued",
  "progress": 0,
  "created_at": 1753420000,
  "seconds": "8",
  "size": "1280x720"
}`} />
          <CodeBlock label={t("Image-to-video request")} code={`curl ${baseURL}/videos/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-video-model",
    "prompt": "The camera pulls back slowly",
    "first_image_url": "https://example.com/first-frame.png",
    "last_image_url": "https://example.com/last-frame.png"
  }'`} />
          <CodeBlock label={t("Reference-to-video request")} code={`curl ${baseURL}/videos/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-video-model",
    "prompt": "Keep the character identity and clothing",
    "reference_image_urls": [
      "https://example.com/character-front.png",
      "https://example.com/character-side.png"
    ],
    "reference_audio_urls": "https://example.com/voice.mp3",
    "reference_video_urls": ["https://example.com/motion-reference.mp4"]
  }'`} />
          <ParamTable title={t("Response fields")} rows={videoResponseFields} />
          <EndpointTable title={t("Task endpoints")} rows={[
            { method: "GET", path: `${baseURL}/videos/generations`, description: t("List recent video tasks.") },
            { method: "GET", path: `${baseURL}/videos/generations/{id}`, description: t("Get a video task.") },
            { method: "DELETE", path: `${baseURL}/videos/generations/{id}`, description: t("Delete a video task record.") },
            { method: "GET", path: `${baseURL}/videos/generations/{id}/content`, description: t("Stream a completed video file.") },
          ]} />
          <CodeBlock label={t("Poll a video job")} code={`curl ${baseURL}/videos/generations/video_1a2b3c4d5e6f7a8b9c0d1e2f \\\n  -H "Authorization: Bearer $API_KEY"`} />
          <CodeBlock label={t("Response (completed)")} code={`{
  "id": "video_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "video",
  "model": "your-video-model",
  "status": "completed",
  "progress": 100,
  "created_at": 1753420000,
  "completed_at": 1753420185,
  "seconds": "8",
  "data": [{ "url": "https://cdn.example.com/v/abc.mp4" }]
}`} />
          <CodeBlock label={t("Download a video")} code={`curl ${baseURL}/videos/generations/video_1a2b3c4d5e6f7a8b9c0d1e2f/content \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -o clip.mp4`} />
        </Section>

        <Section id="audio" method="POST" path={`${baseURL}/audios/generations`} title={t("Audio generation")} description={t("One endpoint for speech, sound effects, ambience, transformation and voice cloning. Creation is asynchronous by default; set async: false to wait for completion.")}>
          <ParamTable title={t("Request parameters")} rows={audioRequestParams} />
          <CodeBlock code={`curl ${baseURL}/audios/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-audio-model",
    "prompt": "Gentle ocean waves on a quiet beach",
    "duration": "10"
  }'`} />
          <CodeBlock label={t("Speech request")} code={`curl ${baseURL}/audios/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-tts-model",
    "prompt": "Hello from gRouter.",
    "voice": "alloy",
    "speed": 1,
    "response_format": "mp3"
  }'`} />
          <CodeBlock label={t("Response (completed)")} code={`{
  "id": "audiogen_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "audio.generation",
  "model": "your-audio-model",
  "status": "completed",
  "progress": 100,
  "created_at": 1753420000,
  "completed_at": 1753420042,
  "seconds": "10",
  "data": [{ "url": "https://cdn.example.com/a/abc.mp3" }]
}`} />
          <ParamTable title={t("Response fields")} rows={mediaResponseFields} />
          <EndpointTable title={t("Task endpoints")} rows={[
            { method: "GET", path: `${baseURL}/audios/generations`, description: t("List recent audio tasks.") },
            { method: "GET", path: `${baseURL}/audios/generations/{id}`, description: t("Get an audio task.") },
            { method: "DELETE", path: `${baseURL}/audios/generations/{id}`, description: t("Delete an audio task record.") },
            { method: "GET", path: `${baseURL}/audios/generations/{id}/content`, description: t("Stream a completed audio file.") },
          ]} />
        </Section>

        <Section id="music" method="POST" path={`${baseURL}/music/generations`} title={t("Music generation")} description={t("Generate music from a style prompt, lyrics or reference audio. Creation is asynchronous by default; set async: false to wait for completion.")}>
          <ParamTable title={t("Request parameters")} rows={musicRequestParams} />
          <CodeBlock code={`curl ${baseURL}/music/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-music-model",
    "prompt": "Upbeat lo-fi hip hop with a warm Rhodes piano",
    "lyrics": "[verse]\\nCity lights blur past the window",
    "duration": "30"
  }'`} />
          <CodeBlock label={t("Response (completed)")} code={`{
  "id": "musicgen_1a2b3c4d5e6f7a8b9c0d1e2f",
  "object": "music.generation",
  "model": "your-music-model",
  "status": "completed",
  "progress": 100,
  "created_at": 1753420000,
  "completed_at": 1753420120,
  "seconds": "30",
  "data": [{ "url": "https://cdn.example.com/m/abc.mp3" }]
}`} />
          <ParamTable title={t("Response fields")} rows={mediaResponseFields} />
          <EndpointTable title={t("Task endpoints")} rows={[
            { method: "GET", path: `${baseURL}/music/generations`, description: t("List recent music tasks.") },
            { method: "GET", path: `${baseURL}/music/generations/{id}`, description: t("Get a music task.") },
            { method: "DELETE", path: `${baseURL}/music/generations/{id}`, description: t("Delete a music task record.") },
            { method: "GET", path: `${baseURL}/music/generations/{id}/content`, description: t("Stream a completed music file.") },
          ]} />
        </Section>

        <Section id="search" method="POST" path={`${baseURL}/web/search`} title={t("Web search")} description={t("Search through the configured web-search route. Providers at the same priority are weighted; failures continue through the remaining providers and fallback tiers.")}>
          <ParamTable title={t("Request parameters")} rows={searchRequestParams} />
          <CodeBlock code={`curl ${baseURL}/web/search \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{ "query": "latest gRouter release", "mode": "deep", "max_results": 5 }'`} />
        </Section>

        <Section id="fetch" method="POST" path={`${baseURL}/web/fetch`} title={t("Web fetch")} description={t("Extract clean page content through the configured web-fetch route. Tavily and Exa are supported fetch providers.")}>
          <ParamTable title={t("Request parameters")} rows={fetchRequestParams} />
          <CodeBlock code={`curl ${baseURL}/web/fetch \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{ "urls": ["https://example.com/docs"], "format": "markdown" }'`} />
        </Section>

        <Section id="sandbox" method="POST" path={`${baseURL}/sandbox/sessions`} title={t("Cloud sandbox")} description={t("Run code and manipulate files entirely in configured cloud sandboxes. E2B is called directly; Cloudflare uses its deployed Sandbox Bridge; BoxLite must be a remote REST server.")}>
          <CodeBlock label={t("Configure")} code={`1. Add an E2B, Cloudflare Sandbox, or BoxLite Server provider.\n2. Open Runtimes → Sandboxes and add a profile with template/image and provider cost.\n3. Add sandbox-default and attach one or more profiles.\n4. Configure the Agent with only ${mcpURL} and a gRouter API key.`} />
          <CodeBlock code={`SESSION=$(curl -s ${baseURL}/sandbox/sessions \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{"route":"sandbox-default","timeout_seconds":900}')\n\n# Use the returned id with /exec, /files, /processes and /ports,\n# then DELETE /sandbox/sessions/{id} to release it.`} />
          <EndpointTable title={t("Sandbox session endpoints")} rows={publicEndpoints.filter(endpoint => endpoint.path.includes("/sandbox/sessions"))} />
        </Section>

        <Section id="browser" method="POST" path={`${baseURL}/browser/sessions`} title={t("Browser automation")} description={t("Run stateful browser automation entirely on configured cloud providers. Session creation is load-balanced, then navigation and actions stay pinned to the selected provider until close or timeout.")}>
          <CodeBlock label={t("Configure")} code={`1. Add a Browserbase provider with https://api.browserbase.com.\n2. Open Runtimes → Browsers and add a Browserbase profile.\n3. Add browser-default and attach one or more profiles.\n4. Configure the Agent with only ${mcpURL} and a gRouter API key.`} />
          <CodeBlock code={`SESSION=$(curl -s ${baseURL}/browser/sessions \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"browser-default","timeout_seconds":600,"viewport":{"width":1440,"height":900}}')\n\n# Use the returned id with /navigate, /observe, /actions and /screenshots,\n# then DELETE /browser/sessions/{id} to release the cloud browser.`} />
          <EndpointTable title={t("Browser session endpoints")} rows={publicEndpoints.filter(endpoint => endpoint.path.includes("/browser/sessions"))} />
        </Section>
      </div>
    </div>
  </div>
}
