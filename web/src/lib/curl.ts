// cURL helpers for the playground's cURL mode. Commands are parsed as a
// request description only: nothing is executed by a shell, and variables,
// files, and shell operators are rejected rather than expanded.

const quote = (value: string) => "'" + value.replace(/'/g, "'\\''") + "'"

export function makeCurl(url: string, apiKey: string, body?: Record<string, unknown>, method = "POST"): string {
  const lines = [`curl${body && body.stream ? " -N" : ""}${method === "POST" ? "" : ` -X ${method}`} ${quote(url)}`]
  lines.push(`-H ${quote(`Authorization: Bearer ${apiKey}`)}`)
  if (body) {
    lines.push(`-H 'Content-Type: application/json'`)
    lines.push(`--data-raw ${quote(JSON.stringify(body, null, 2))}`)
  }
  return lines.join(" \\\n  ")
}

export interface CurlRequest {
  method: string
  // Gateway path relative to the API root, e.g. "chat/completions"
  path: string
  headers: Record<string, string>
  body?: string
}

const NO_VALUE_FLAGS = new Set(["-N", "--no-buffer", "-s", "--silent", "-S", "--show-error", "-sS", "-i", "--include", "-L", "--location", "--compressed"])
const DATA_FLAGS = new Set(["-d", "--data", "--data-raw", "--data-binary", "--json"])

function splitWords(command: string): string[] {
  const words: string[] = []
  let word = "", quoteChar = "", started = false
  for (let i = 0; i < command.length; i++) {
    const char = command[i]
    if (char === "\\" && quoteChar !== "'") {
      const next = command[++i]
      if (next === undefined) throw new Error("Incomplete cURL escape")
      // Backslash-newline is a line continuation
      if (next !== "\n" && next !== "\r") {
        word += quoteChar === '"' && !["\\", "$", "`", '"'].includes(next) ? "\\" + next : next
        started = true
      } else if (next === "\r" && command[i + 1] === "\n") i++
    } else if (quoteChar) {
      if (char === quoteChar) quoteChar = ""
      else {
        if (quoteChar === '"' && (char === "$" || char === "`")) throw new Error("Shell variables and substitutions are not supported")
        word += char
      }
    } else if (char === "'" || char === '"') { quoteChar = char; started = true }
    else if (/\s/.test(char)) { if (started) words.push(word); word = ""; started = false }
    else {
      if (/[;|&<>`$]/.test(char)) throw new Error("Shell operators and variables are not supported")
      word += char; started = true
    }
  }
  if (quoteChar) throw new Error("Unclosed quote in cURL command")
  if (started) words.push(word)
  return words
}

// parseCurl accepts only requests to this gateway's API: either the
// configured public API base URL or this console's own origin under /api/v1/.
export function parseCurl(command: string, apiBaseURL: string): CurlRequest {
  const words = splitWords(command.trim())
  if (words.shift() !== "curl") throw new Error("Start the request with curl")
  let url = "", method = "", body: string | undefined
  const headers: Record<string, string> = {}
  while (words.length) {
    const flag = words.shift()!
    const value = () => {
      const next = words.shift()
      if (next === undefined) throw new Error(`Missing value for ${flag}`)
      return next
    }
    if (NO_VALUE_FLAGS.has(flag)) continue
    if (flag === "-X" || flag === "--request") method = value().toUpperCase()
    else if (flag === "-H" || flag === "--header") {
      const header = value(), colon = header.indexOf(":")
      if (colon < 1) throw new Error(`Invalid header: ${header}`)
      headers[header.slice(0, colon).trim()] = header.slice(colon + 1).trim()
    } else if (DATA_FLAGS.has(flag)) {
      if (body !== undefined) throw new Error("Use a single request body")
      body = value()
      if (body.startsWith("@")) throw new Error("Reading the body from a file is not supported")
      if (flag === "--json") {
        headers["Content-Type"] ??= "application/json"
        headers["Accept"] ??= "application/json"
      }
    } else if (flag === "--url") {
      if (url) throw new Error("Use a single request URL")
      url = value()
    } else if (!flag.startsWith("-") && !url) url = flag
    else throw new Error(`Unsupported cURL option: ${flag}`)
  }
  if (!url) throw new Error("Missing request URL")
  method ||= body === undefined ? "GET" : "POST"
  if (!["GET", "POST", "DELETE"].includes(method)) throw new Error(`Unsupported method: ${method}`)
  if (method === "GET" && body !== undefined) throw new Error("GET requests cannot have a body")

  let parsed: URL
  try { parsed = new URL(url) } catch { throw new Error(`Invalid URL: ${url}`) }
  if (parsed.username || parsed.password || parsed.hash) throw new Error("URLs with credentials or fragments are not supported")
  const roots = [apiBaseURL.replace(/\/+$/, ""), `${window.location.origin}/api/v1`]
  const full = `${parsed.origin}${parsed.pathname}`
  const root = roots.find((candidate) => candidate && full.startsWith(candidate + "/"))
  if (!root) throw new Error(`Send requests to this gateway: ${roots[0]}/…`)
  return { method, path: full.slice(root.length + 1) + parsed.search, headers, body }
}
