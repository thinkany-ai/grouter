import { useEffect, useRef, useState } from "react"
import { Check, Copy, Loader2, Play, Square, XCircle } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Switch } from "@/components/ui/switch"
import { parseCurl } from "@/lib/curl"
import { useI18n } from "@/lib/i18n"

interface CurlResponse { status: number; statusText: string; headers: [string, string][]; elapsedMs?: number }

// PlaygroundCurl edits and runs a cURL command against this gateway from the
// browser. The command is parsed, never executed: only requests to the
// gateway's own API are allowed, and they are sent with fetch from this page.
export function PlaygroundCurl({ initial, apiBaseURL }: { initial: string; apiBaseURL: string }) {
  const { t } = useI18n()
  const [command, setCommand] = useState(initial)
  const [output, setOutput] = useState("")
  const [response, setResponse] = useState<CurlResponse | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
  const [formatted, setFormatted] = useState(true)
  const [headersOpen, setHeadersOpen] = useState(false)
  const controller = useRef<AbortController | null>(null)

  useEffect(() => () => controller.current?.abort(), [])

  async function run() {
    if (controller.current) return
    let request
    try { request = parseCurl(command, apiBaseURL) } catch (err) { setError(t(err instanceof Error ? err.message : String(err))); return }
    const abort = new AbortController()
    controller.current = abort
    setBusy(true); setOutput(""); setResponse(null); setError("")
    const started = performance.now()
    try {
      const res = await fetch(`/api/v1/${request.path}`, { method: request.method, headers: request.headers, body: request.body, signal: abort.signal })
      setResponse({ status: res.status, statusText: res.statusText, headers: [...res.headers.entries()] })
      if (res.body) {
        const reader = res.body.getReader()
        const decoder = new TextDecoder()
        for (;;) {
          const { done, value } = await reader.read()
          if (done) break
          const text = decoder.decode(value, { stream: true })
          setOutput((previous) => previous + text)
        }
        const tail = decoder.decode()
        if (tail) setOutput((previous) => previous + tail)
      }
      const elapsedMs = Math.round(performance.now() - started)
      setResponse((previous) => previous && { ...previous, elapsedMs })
    } catch (err) {
      if (abort.signal.aborted) setError(t("Request stopped"))
      else setError(err instanceof Error ? err.message : t("Request failed"))
    } finally {
      controller.current = null
      setBusy(false)
    }
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(command)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    } catch { setError(t("Unable to copy to clipboard.")) }
  }

  let display = output
  if (formatted && output) { try { display = JSON.stringify(JSON.parse(output), null, 2) } catch { /* SSE and non-JSON stay raw */ } }
  const ok = response && response.status < 400

  return (
    <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-2">
      <section className="flex min-h-0 flex-col rounded-lg border bg-card">
        <div className="flex items-center justify-between border-b px-4 py-2.5">
          <h2 className="text-sm font-medium">{t("cURL request")}</h2>
          <Button variant="ghost" size="sm" onClick={() => void copy()}>
            {copied ? <Check className="h-3.5 w-3.5 text-emerald-600" /> : <Copy className="h-3.5 w-3.5" />}
            {t(copied ? "Copied" : "Copy")}
          </Button>
        </div>
        <textarea
          wrap="off"
          spellCheck={false}
          autoCapitalize="none"
          aria-label={t("cURL request")}
          value={command}
          disabled={busy}
          onChange={(event) => { setCommand(event.target.value); setCopied(false) }}
          onKeyDown={(event) => { if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) { event.preventDefault(); void run() } }}
          className="min-h-[240px] flex-1 resize-none bg-transparent p-4 font-mono text-xs leading-relaxed outline-none disabled:opacity-60"
        />
        <div className="flex items-center justify-between gap-2 border-t px-4 py-2.5">
          <span className="text-xs text-muted-foreground">{t("⌘/Ctrl + Enter to send")}</span>
          {busy
            ? <Button variant="outline" onClick={() => controller.current?.abort()}><Square className="h-3.5 w-3.5" />{t("Stop")}</Button>
            : <Button onClick={() => void run()} disabled={!command.trim()}><Play className="h-3.5 w-3.5" />{t("Send")}</Button>}
        </div>
      </section>
      <section className="flex min-h-0 flex-col rounded-lg border bg-card">
        <div className="flex items-center justify-between border-b px-4 py-2.5">
          <h2 className="text-sm font-medium">{t("Response")}</h2>
          <label className="flex items-center gap-2 text-xs text-muted-foreground">
            <Switch checked={formatted} onCheckedChange={setFormatted} />
            {t("Format JSON")}
          </label>
        </div>
        {error && <div className="mx-4 mt-3 flex items-start gap-1.5 text-red-600" role="alert">
          <XCircle className="mt-0.5 h-4 w-4 shrink-0" />
          <span className="break-words font-mono text-xs leading-relaxed">{error}</span>
        </div>}
        <pre className="min-h-[240px] flex-1 overflow-auto whitespace-pre-wrap break-words p-4 font-mono text-xs leading-relaxed">
          {display || <span className="text-muted-foreground">{t(busy ? "Waiting for response…" : "Send the request to see the response.")}</span>}
        </pre>
        <div className="flex min-h-[49px] items-center justify-between gap-2 border-t px-4 py-2.5 text-xs text-muted-foreground" aria-live="polite">
          <div className="flex items-center gap-3">
            {busy && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {response && <span className={ok ? "font-medium text-emerald-700" : "font-medium text-red-600"}>HTTP {response.status}{response.statusText ? ` ${response.statusText}` : ""}</span>}
            {response?.elapsedMs !== undefined && <span>{response.elapsedMs.toLocaleString()} ms</span>}
          </div>
          {response && response.headers.length > 0 && <Button variant="ghost" size="sm" onClick={() => setHeadersOpen(true)}>{t("Response headers")}</Button>}
        </div>
      </section>
      <Dialog open={headersOpen} onOpenChange={setHeadersOpen}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader><DialogTitle>{t("Response headers")}</DialogTitle></DialogHeader>
          <pre className="max-h-[60vh] overflow-auto rounded-md bg-muted p-3 font-mono text-xs leading-relaxed">
            {response?.headers.map(([key, value]) => `${key}: ${value}`).join("\n")}
          </pre>
        </DialogContent>
      </Dialog>
    </div>
  )
}
