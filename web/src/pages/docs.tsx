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
    { id: "videos", label: t("Video generation") },
    { id: "videos-poll", label: t("Poll a video job") },
    { id: "videos-content", label: t("Download a video") },
    { id: "audio", label: t("Audio generation") },
    { id: "music", label: t("Music generation") },
  ]

  const chatRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "messages", type: "array", description: t("Conversation history in OpenAI message format, required.") },
    { name: "stream", type: "boolean", description: t("false (default) returns one JSON response; true streams SSE chunks.") },
    { name: "stream_options", type: "object", description: t('Set {"include_usage": true} to receive token usage on the final SSE chunk.') },
    { name: "temperature / top_p / max_tokens / stop", type: "—", description: t("Standard sampling parameters, forwarded to the upstream as-is.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and override model defaults.") },
  ]

  const imageRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("What to generate, required.") },
    { name: "n / size / quality / style", type: "—", description: t("Standard image parameters. They are available to model cost rules and route selling-price rules.") },
    { name: "image", type: "string | string[]", description: t("Source image for image-to-image requests: an http(s) URL or a base64 data URI.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and route selling-price rules, and override model defaults.") },
    { name: "async", type: "boolean", description: t("Run the image generation as a background task when true.") },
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

  const videoRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("What to generate, required.") },
    { name: "mode", type: "string", description: t("Optional compatibility discriminator. Normally omit it: any reference_*_urls field selects reference-to-video, first_image_url selects image-to-video, and a request without media inputs selects text-to-video.") },
    { name: "duration", type: "string | number", description: t('Clip length in seconds, e.g. "8". When omitted, the selected model\'s configured duration default is used. The former seconds key is still accepted for compatibility.') },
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
    { name: "seed / n / quality / user", type: "—", description: t("Forwarded when set. Anything else a model supports can be added to the model's default params.") },
  ]

  const videoResponseFields: ParamRow[] = [
    { name: "id", type: "string", description: t("Job id, used to poll status and download the clip.") },
    { name: "status", type: "string", description: t("queued, in_progress, completed or failed.") },
    { name: "progress", type: "integer", description: t("0 until the job completes, then 100.") },
    { name: "data[].url", type: "string", description: t("Generated clips, added on completion. When storage rehosting is configured these point at your own storage.") },
    { name: "error", type: "object", description: t("Present when status is failed: the upstream's message, error type, HTTP status and provider.") },
  ]

  // Audio and music share one request and response shape; only the models
  // and the endpoint differ.
  const mediaRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "prompt", type: "string", description: t("What to generate. Required unless lyrics is set.") },
    { name: "duration", type: "string | number", description: t('Length in seconds, e.g. "30". When omitted, the selected model\'s configured duration default is used. The former seconds key is still accepted for compatibility.') },
    { name: "lyrics", type: "string", description: t("Words for music models that take them apart from the style prompt.") },
    { name: "instrumental", type: "boolean", description: t("Ask a music model for a track without vocals.") },
    { name: "voice", type: "string", description: t("Speaker id for speech models.") },
    { name: "response_format", type: "string", description: t('Output container, e.g. "mp3" or "wav", when the model supports choosing.') },
    { name: "audio", type: "string | string[]", description: t("Reference track for continuation, cover and voice cloning: an http(s) URL or a base64 data URI.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and override model defaults.") },
    { name: "async", type: "boolean", description: t("true (default) queues the job and returns immediately; false blocks until the file is ready.") },
    { name: "seed / n / user", type: "—", description: t("Forwarded when set. Anything else a model supports can be added to the model's default params.") },
  ]

  const mediaResponseFields: ParamRow[] = [
    { name: "id", type: "string", description: t("Job id, used to poll status and download the file.") },
    { name: "status", type: "string", description: t("queued, in_progress, completed or failed.") },
    { name: "progress", type: "integer", description: t("0 until the job completes, then 100.") },
    { name: "data[].url", type: "string", description: t("Generated files, added on completion. When storage rehosting is configured these point at your own storage.") },
    { name: "error", type: "object", description: t("Present when status is failed: the upstream's message, error type, HTTP status and provider.") },
  ]

  const speechRequestParams: ParamRow[] = [
    { name: "model", type: "string", description: t("Public model or route name, required.") },
    { name: "input", type: "string", description: t("Text to turn into speech, required.") },
    { name: "voice", type: "string | object", description: t("Speaker name, id, or custom voice object, required.") },
    { name: "response_format", type: "string", description: t('Output container, e.g. "mp3" or "wav", when the model supports choosing.') },
    { name: "speed", type: "number", description: t("Speaking speed from 0.25 to 4.0.") },
    { name: "instructions", type: "string", description: t("Optional direction for speaking style and delivery.") },
    { name: "params", type: "object", description: t("Provider-specific inputs. They can be used by model cost rules and override model defaults.") },
  ]

  const anthropicResponseFields: ParamRow[] = [
    { name: "content[]", type: "array", description: t('Generated content blocks; text lives in content[0].text when type is "text".') },
    { name: "stop_reason", type: "string", description: t('Why generation stopped: "end_turn", "max_tokens", etc.') },
    { name: "usage", type: "object", description: t("input_tokens and output_tokens for billing.") },
  ]

  return <div className="space-y-6">
    <div>
      <h1 className="text-2xl font-bold tracking-tight">{t("API Docs")}</h1>
      <p className="text-muted-foreground">{t("Everything the gateway exposes to your applications: authentication, chat, image, video, audio and music generation, and async tasks.")}</p>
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

        <Section id="videos" method="POST" path={`${baseURL}/videos/generations`} title={t("Video generation")} description={t("OpenAI-compatible video endpoint, served by fal, Replicate, Kie and APIMart models. Creation is asynchronous by default — the job comes back immediately and you poll it — because rendering takes minutes. Pass async: false to block until the clip is ready and receive the completed object in one call.")}>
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
        </Section>

        <Section id="videos-poll" method="GET" path={`${baseURL}/videos/generations/{id}`} title={t("Poll a video job")} description={t("Status moves from queued to in_progress, then completed or failed. On completion the clips are listed under data; jobs are only visible to the user that created them. GET /videos/generations lists your recent jobs and DELETE /videos/generations/{id} forgets one.")}>
          <CodeBlock code={`curl ${baseURL}/videos/generations/video_1a2b3c4d5e6f7a8b9c0d1e2f \\\n  -H "Authorization: Bearer $API_KEY"`} />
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
        </Section>

        <Section id="videos-content" method="GET" path={`${baseURL}/videos/generations/{id}/content`} title={t("Download a video")} description={t("Streams the finished clip's bytes, which is what OpenAI's SDKs fetch. Range requests are forwarded, so players can seek. The URL under data works just as well when you would rather link straight to the file.")}>
          <CodeBlock code={`curl ${baseURL}/videos/generations/video_1a2b3c4d5e6f7a8b9c0d1e2f/content \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -o clip.mp4`} />
        </Section>

        <Section id="speech" method="POST" path={`${baseURL}/audio/speech`} title={t("Speech generation")} description={t("Synchronous text-to-speech compatible with OpenAI clients. The response is the audio file itself, not a generation job.")}>
          <ParamTable title={t("Request parameters")} rows={speechRequestParams} />
          <CodeBlock code={`curl ${baseURL}/audio/speech \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-tts-model",
    "input": "Hello from gRouter.",
    "voice": "alloy",
    "response_format": "mp3"
  }' \\\n  --output speech.mp3`} />
        </Section>

        <Section id="audio" method="POST" path={`${baseURL}/audios/generations`} title={t("Audio generation")} description={t("Speech, sound effects and ambience, served by fal, Replicate, Kie, MiniMax and ElevenLabs models. The endpoint works exactly like the videos one: creation is asynchronous by default, async: false blocks until the file is ready, GET and DELETE on /audios/generations/{id} poll and forget a job, and /content streams the bytes.")}>
          <ParamTable title={t("Request parameters")} rows={mediaRequestParams} />
          <CodeBlock code={`curl ${baseURL}/audios/generations \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
    "model": "your-audio-model",
    "prompt": "Gentle ocean waves on a quiet beach",
    "duration": "10"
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
        </Section>

        <Section id="music" method="POST" path={`${baseURL}/music`} title={t("Music generation")} description={t("Music models such as Suno on Kie, minimax-music on fal, and MiniMax's and ElevenLabs' own endpoints. Same shape as audio generation, with lyrics and instrumental for models that separate the words from the style prompt. Poll with GET /music/{id} and stream the track from /music/{id}/content.")}>
          <CodeBlock code={`curl ${baseURL}/music \\\n  -H "Authorization: Bearer $API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{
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
        </Section>
      </div>
    </div>
  </div>
}
