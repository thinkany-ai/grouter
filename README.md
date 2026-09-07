# gRouter

gRouter is a self-hosted AI gateway and control plane. It provides one OpenAI-compatible endpoint for multiple upstream providers, with model routing, failover, usage accounting, API-key limits, user wallets, and a built-in web console.

## Features

- Unified chat, image, video, audio and music generation endpoints, routed web search/page fetch, and stateful cloud browser tools
- OpenAI, Anthropic, Azure OpenAI, Gemini, OpenRouter, DeepSeek, MiniMax, fal.ai, Replicate, Kie, APIMart, ElevenLabs, Tavily, Exa, SearXNG, Browserbase, and custom providers
- Weighted and priority-based model routing with provider failover
- Multi-tenant username/password authentication
- Per-user API keys, logs, wallet balances, and transaction history
- User groups with public-model allow-lists and selling-price multipliers
- API-key spending limits and expiration dates
- Redemption codes and administrator wallet credits
- Request cost, token, latency, and throughput observability
- React control panel embedded in a single Go binary

## Architecture

The Go service exposes the control API, model API, and compiled dashboard on port `8080`. During development, Vite runs the same dashboard source on port `5173` and proxies `/api` requests to Go.

```text
Production:  browser/client -> gRouter :8080 -> upstream AI providers
Development: browser -> Vite :5173 -> gRouter :8080 -> upstream AI providers
```

Production only needs one public origin:

```text
Dashboard: https://cloud.example.com
API base:  https://cloud.example.com/api/v1
```

## Requirements

- PostgreSQL 14 or newer
- Docker 24+ for the container workflow, or Go 1.26 and Node.js 22 for local builds

## Quick start with Docker

1. Create a local runtime configuration:

   ```bash
   cp env.example.toml env.toml
   ```

2. Replace every `CHANGE_ME` value. Generate strong secrets, for example:

   ```bash
   openssl rand -base64 32
   openssl rand -hex 32
   ```

3. Set `database.dsn` to a PostgreSQL server reachable from the container. Use a database container name or `host.docker.internal`; `localhost` inside the container refers to the gRouter container itself.

4. Build and run:

   ```bash
   docker build -t grouter .

   docker run --name grouter --rm \
     -p 8080:8080 \
     -v "$(pwd)/env.toml:/app/env.toml:ro" \
     grouter
   ```

5. Open [http://localhost:8080](http://localhost:8080). The initial username is `admin`; its initial password is the value of `admin.key` in `env.toml`.

The image uses a multi-stage build, runs as an unprivileged user, contains the compiled dashboard, and exposes a `/health` container health check.

## Local development

Create `env.toml` as described above, ensure PostgreSQL is running, then install the development tools and dependencies:

```bash
go install github.com/air-verse/air@latest
cd web && npm ci && cd ..
make dev
```

- Dashboard with hot module replacement: [http://localhost:5173](http://localhost:5173)
- Go API and embedded production build: [http://localhost:8080](http://localhost:8080)

Build the production binary with:

```bash
make build
./grouter
```

`make build` also produces `grouter-cli`. Use `make cli` when only the client
binary is needed.

## Configuration

gRouter reads `env.toml` from its working directory.

| Setting | Required | Description |
| --- | --- | --- |
| `server.host` | Yes | Bind address, usually `0.0.0.0` in containers. |
| `server.port` | Yes | HTTP port. The default example uses `8080`. |
| `server.public_url` | No | External API origin such as `https://api.example.com`. The UI appends `/api/v1`. |
| `server.api_base_url` | No | Complete external API base URL, such as `https://api.example.com/v1`. Takes precedence over `public_url`. |
| `database.dsn` | Yes | PostgreSQL connection string. |
| `admin.username` | No | Login name for the built-in administrator. Defaults to `admin`. Email-style usernames are supported. |
| `admin.key` | Yes | Initial password for the built-in `admin` account and legacy encryption fallback. |
| `security.encryption_key` | Yes | Stable secret for redemption-code encryption. Changing it makes existing codes unreadable. |

Do not use the values from `env.example.toml` in production.

## API usage

Create and fund a user wallet in the dashboard, then create an API key for that user.

```bash
curl https://cloud.example.com/api/v1/chat/completions \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "YOUR_MODEL",
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": false
  }'
```

## Agent integrations

gRouter exposes the same routed capabilities through REST discovery, Remote
MCP, a CLI, and a distributable Agent skill. All authenticated surfaces use a
normal gRouter API key, so user model allow-lists, spending limits, wallets,
routing, and billing continue to apply.

The machine-readable registry and model list are:

```text
GET /api/v1/capabilities
GET /api/v1/models
```

The model list is the unified service catalog. Objects use `model_type` to
distinguish inference, web tools, sandboxes, and browsers, and include stable
`capabilities` fields. IDs remain dynamic and should be discovered instead of
copied into prompts or tool schemas.

### Remote MCP

Connect a Streamable HTTP MCP client to the following URL and configure its
Bearer token through the client's secret or credential settings:

```text
URL:           https://cloud.example.com/mcp
Authorization: Bearer YOUR_API_KEY
```

The tool set covers model discovery, chat, media, web search/fetch, stateful
cloud sandboxes, and stateful cloud browser automation.
The web tools default to the public routes `web-search` and `web-fetch`, so
agents normally only pass a query or URL list. Tool definitions are supplied by MCP
`tools/list`; they do not need to be repeated in the Agent system prompt.

To configure web tools in the dashboard:

1. Add one or more Tavily, Exa, or SearXNG providers. SearXNG requires its
   self-hosted base URL and may omit the API key.
2. Add a `search` atomic model for each search provider and a `fetch` atomic
   model for each extraction provider. Tavily and Exa support both; SearXNG
   supports search only. Use `search`/`extract` for Tavily and
   `search`/`contents` for Exa as the provider model names.
3. Create `web-search` and `web-fetch` routes and attach those atomic models.
   Members at the same priority are selected by weight; lower priorities are
   failover tiers.

To configure cloud browser tools:

1. Add a Browserbase provider with its API key. The default base URL is
   `https://api.browserbase.com`.
2. Open **Models** and add a `browser` model for the Browserbase provider.
   The upstream model is optional; set it to a project ID when the key has
   multiple projects, or use `params.project_id`.
3. Open **Routes**, create `browser-default`, and attach one or more browser models.
   Provider selection, priority failover, and weighted balancing happen when a
   session is created. A session then stays pinned to the selected provider.

To configure cloud sandbox tools:

1. Add one or more E2B, Cloudflare Sandbox, or BoxLite Server providers.
   Cloudflare requires the URL of a deployed official Sandbox Bridge. BoxLite
   requires a remotely deployed REST server; gRouter never embeds BoxLite or
   starts a local microVM.
2. Open **Models** and add a `sandbox` model for each provider. The upstream
   model is optional: use it for an E2B template ID or BoxLite OCI image; the
   Cloudflare Bridge image is selected at bridge deployment time. Provider
   costs use the same per-request/per-second pricing rules as other models.
3. Open **Routes**, create `sandbox-default`, and attach the sandbox models.
   Priority is the failover tier, and weight balances models within one tier.

Agents then use a portable cloud lifecycle:

```text
grouter_sandbox_create       -> session_id, workspace
grouter_sandbox_exec         -> stdout/stderr or background process_id
grouter_sandbox_read_file    -> UTF-8 or base64 content
grouter_sandbox_write_file   -> writes workspace files
grouter_sandbox_list_files   -> directory entries
grouter_sandbox_process      -> status/kill/logs
grouter_sandbox_expose_port  -> provider tunnel URL
grouter_sandbox_close        -> releases and finalizes duration billing
```

Agents use the following MCP lifecycle. All browser execution happens in the
cloud; gRouter only connects to the provider's remote CDP endpoint and never
starts a local Chrome process.

```text
grouter_browser_create       -> session_id
grouter_browser_navigate     -> page_version
grouter_browser_observe      -> text, element refs, page_version
grouter_browser_act          -> click/type/press/select/scroll/wait
grouter_browser_screenshot   -> native MCP image content
grouter_browser_close        -> releases the paid cloud session
```

Element refs are intentionally short-lived. Pass the `page_version` returned
by the latest observation when clicking, typing into, or selecting an element.
Always close a session when work is complete; abandoned sessions remain active
until their configured timeout (10 minutes by default).

### CLI and stdio MCP

Configure the CLI through environment variables so the API key does not enter
shell history:

```bash
export GROUTER_BASE_URL="https://cloud.example.com/api/v1"
export GROUTER_API_KEY="YOUR_API_KEY"

grouter-cli capabilities
grouter-cli models --type image
grouter-cli image --model YOUR_MODEL --prompt "A quiet coastal observatory at dusk"
grouter-cli get --type image --id imggen_TASK_ID
```

Run `grouter-cli help` or `grouter-cli COMMAND --help` for all commands and
fields. `--param key=value` is repeatable and automatically parses JSON values.

Agent products that support only local stdio MCP can launch:

```text
command: grouter-cli
args:    mcp
env:     GROUTER_BASE_URL, GROUTER_API_KEY
```

### Skill package

The reusable skill lives in [`skills/grouter`](skills/grouter) and is also
embedded into deployed servers. Its entrypoint can be fetched from:

```text
https://cloud.example.com/skills/grouter/SKILL.md
```

Copy the complete directory when the Agent supports local skills so its
`agents/openai.yaml` metadata and integration reference are retained.

Available model endpoints:

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/models` | List available public models. |
| `GET` | `/api/v1/capabilities` | Discover stable REST, MCP, CLI, and skill capabilities. |
| `POST` | `/api/v1/chat/completions` | OpenAI-compatible chat completion. |
| `POST` | `/api/v1/images/generations` | OpenAI-compatible image generation. Pass `"image": [url or data URI, ...]` for image-to-image editing; add `"async": true` to run as a background task. |
| `GET` | `/api/v1/images/generations/{id}` | Poll an async image task. Returns `queued`/`in_progress`/`completed`/`failed`; on completion the standard Images response is embedded under `result`. |
| `POST` | `/api/v1/videos/generations` | Unified video generation for fal, Replicate, Kie and APIMart. Use `"duration"` for length. Top-level `first_image_url`/`last_image_url` drive keyframe video, while `reference_image_urls`/`reference_audio_urls`/`reference_video_urls` drive reference-to-video. Omit media fields for text-to-video. Asynchronous by default; pass `"async": false` to block. |
| `GET` | `/api/v1/videos/generations/{id}` | Poll a video job. On completion the clips are listed under `data[].url`. |
| `GET` | `/api/v1/videos/generations/{id}/content` | Stream the finished clip's bytes. Range requests are forwarded. |
| `GET` | `/api/v1/videos/generations` | List your recent video jobs. |
| `DELETE` | `/api/v1/videos/generations/{id}` | Forget a video job. Files already rehosted to object storage are left in place. |
| `POST` | `/api/v1/audios/generations` | Unified audio generation for speech, sound effects, ambience, continuation and voice cloning. Same task shape as video generation: asynchronous by default, `"async": false` blocks until the file is ready. Speech models accept `"voice"`, `"speed"` and `"instructions"`. |
| `GET` | `/api/v1/audios/generations/{id}` | Poll an audio job. On completion the files are listed under `data[].url`. `GET` on the collection lists recent jobs, `DELETE` forgets one, and `/content` streams the bytes. |
| `POST` | `/api/v1/music/generations` | Music generation, served by Suno on Kie, minimax-music on fal, Replicate music models, and MiniMax's and ElevenLabs' own endpoints. Adds `"lyrics"` and `"instrumental"` for models that separate the words from the style prompt. |
| `GET` | `/api/v1/music/generations/{id}` | Poll a music job. Same collection, `DELETE` and `/content` routes as audio. |
| `POST` | `/api/v1/web/search` | Routed web search. `model` defaults to `web-search`; accepts `query`, `max_results`, `mode`, domain/date filters, and `params`. |
| `POST` | `/api/v1/web/fetch` | Routed page extraction. `model` defaults to `web-fetch`; accepts `urls`, `format`, `mode`, `max_characters`, and `params`. |
| `POST` | `/api/v1/sandbox/sessions` | Create a routed cloud sandbox. `model` defaults to `sandbox-default`; accepts timeout and provider params. |
| `GET` | `/api/v1/sandbox/sessions/{id}` | Read the caller-owned sandbox status. |
| `POST` | `/api/v1/sandbox/sessions/{id}/exec` | Execute a command in the pinned cloud sandbox, optionally in the background. |
| `GET`, `PUT` | `/api/v1/sandbox/sessions/{id}/files` | Read or write a UTF-8/base64 file. |
| `POST` | `/api/v1/sandbox/sessions/{id}/files/list` | List one cloud sandbox directory. |
| `POST` | `/api/v1/sandbox/sessions/{id}/processes` | Check, stop, or read logs from a background process. |
| `POST` | `/api/v1/sandbox/sessions/{id}/ports` | Create a provider-managed public tunnel to a sandbox port. |
| `DELETE` | `/api/v1/sandbox/sessions/{id}` | Release the sandbox and finalize request-plus-duration billing. |
| `POST` | `/api/v1/browser/sessions` | Create a routed cloud browser session. `model` defaults to `browser-default`; accepts timeout, viewport, region, proxies, and provider params. |
| `GET` | `/api/v1/browser/sessions/{id}` | Read the caller-owned cloud browser session status and current page metadata. |
| `POST` | `/api/v1/browser/sessions/{id}/navigate` | Navigate to a public HTTP(S) URL. |
| `POST` | `/api/v1/browser/sessions/{id}/observe` | Return visible text and interactive elements with short-lived refs. |
| `POST` | `/api/v1/browser/sessions/{id}/actions` | Perform a controlled click, type, press, select, scroll, or wait action. |
| `POST` | `/api/v1/browser/sessions/{id}/screenshots` | Capture a PNG or JPEG. MCP converts the base64 REST payload into native image content. |
| `DELETE` | `/api/v1/browser/sessions/{id}` | Release the upstream cloud browser and close the session. |
| `POST` | `/api/anthropic/v1/messages` | Anthropic-native Messages endpoint. Also served at `/api/v1/v1/messages` and `/api/v1/messages`, so Anthropic SDKs pointed at the OpenAI base URL (`…/api/v1`) work unchanged. |

ElevenLabs answers with audio bytes rather than a hosted URL, so
`/audios/generations` requires S3-compatible storage for those models to keep
the result addressable after the request. Configure it under Settings → Storage.

Every atomic model uses the same ordered request-variant rules. Each rule owns
three decisions: which request fields it matches, which provider model and
default parameters it calls, and which provider-cost schedule applies. Caller
parameters override model and variant defaults. Conditions can
compare typed values or test whether fields such as
`first_image_url`, `audio`, or `reference_image_urls` exist or are
non-empty. Conditions within a rule match all (`condition_logic: "all"`, the
backward-compatible default) or any (`condition_logic: "any"`) predicate, so
several alternative reference inputs can share one endpoint and price. A rule
can contain several additive charges, each with its own optional conditions.
This lets one endpoint charge different output-second rates for 768p and 2K
without duplicating the routing rule. Charges can use requests, generated
outputs, output seconds, input/cached/output tokens, input characters,
provider-reported credits, or the number of items in a request parameter array.
Parameter-array charges support included free items, such as five free
`reference_image_urls` followed by a per-image overage. The first
matching rule wins; an optional conditionless rule at the end
acts as the default. Without a default, an unmatched request is rejected before
an upstream call is made. Generation endpoints perform this pricing preflight
before creating an async task, so an unpriced request returns HTTP 400 instead
of a queued task that later fails. A matched variant must also have at least one
applicable charge; otherwise it is rejected before the provider call. An
explicitly matched zero-rate charge remains valid for intentionally free use.

The rule system is identical for chat, image, video, audio, music, search, fetch, sandbox, and browser models;
`mode` is only a compatibility match field, never a routing requirement. For
video, the gateway derives reference-to-video when any `reference_*_urls`
field is non-empty, image-to-video when `first_image_url` is present, and text-to-video
otherwise. Adapters translate those canonical fields to each provider's native
request schema; `params` remains an escape hatch for inputs with no common
representation. Existing model/edit and video-mode settings remain
readable and are converted into request-variant rules when edited in the Models
panel.

Direct ElevenLabs supplies provider-credit usage in the `character-cost`
response header. fal's Eleven v3 response has no usage field, so its suggested
rule uses locally counted input characters. A route with no fixed selling
prices charges the measured provider cost from the matched rule multiplied by
the route's markup. Routes can instead define ordered selling-price rules with
the same public request conditions and additive billing units. Route rules do
not select provider endpoints or add request defaults: they only determine
what the caller pays. An unconditional route rule is the fixed-price case;
conditional rules add price tiers. When route rules are configured, every
request must match one before a task is created or a provider is called. Cost
markup remains the other configuration mode. Legacy fixed-price columns stay
readable and the Routes editor converts them to an unconditional rule on save.

Administrators can assign any user, including an administrator, to a user group. A grouped user can
only call the public model and route names selected for that group; the same
allow-list filters both `GET /api/v1/models` and the dashboard playground. An
empty allow-list denies every model. After the route selling price is
calculated, the group multiplier is applied to the final charge and recorded
on the call log. Users without a group remain unrestricted at `1×`.

## Deployment

Terminate TLS with a reverse proxy such as Caddy, Nginx, or a managed ingress. A single domain is sufficient. If the dashboard and model API use separate domains, point both hosts to the same gRouter service and restrict the API host to the model routes at the proxy.

Set `server.public_url` to the externally reachable API origin so the dashboard displays correct examples:

```toml
[server]
public_url = "https://api.example.com"
```

With the current route prefix, the displayed API base URL becomes `https://api.example.com/api/v1`.

When the reverse proxy exposes a different external prefix, set the complete base URL instead:

```toml
[server]
api_base_url = "https://api.example.com/v1"
```

## Security

- `env.toml`, `.env*`, private keys, database files, build output, and dependency directories are excluded from Git and Docker build contexts.
- Provider credentials are never returned by provider read APIs. Protect and back up the PostgreSQL database because it contains operational secrets and billing data.
- Use unique, randomly generated values for `admin.key` and `security.encryption_key`.
- Keep `security.encryption_key` stable and store it in your deployment secret manager.
- Put the service behind HTTPS before exposing it publicly.
- Rotate any credential that may have been committed or shared before publishing the repository.

## Contributing

Issues and pull requests are welcome. Before submitting a change, run:

```bash
go test ./...
go vet ./...
npm --prefix web run build
```

## License

gRouter is available under the [Apache License 2.0](LICENSE).
