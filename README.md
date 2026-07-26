# gRouter

gRouter is a self-hosted AI gateway and control plane. It provides one OpenAI-compatible endpoint for multiple upstream providers, with model routing, failover, usage accounting, API-key limits, user wallets, and a built-in web console.

## Features

- OpenAI-compatible chat and image-generation endpoints
- OpenAI, Anthropic, Azure OpenAI, Gemini, OpenRouter, DeepSeek, MiniMax, fal.ai, and custom providers
- Weighted and priority-based model routing with provider failover
- Multi-tenant username/password authentication
- Per-user API keys, logs, wallet balances, and transaction history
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

Available model endpoints:

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/models` | List available public models. |
| `POST` | `/api/v1/chat/completions` | OpenAI-compatible chat completion. |
| `POST` | `/api/v1/images/generations` | OpenAI-compatible image generation. Pass `"image": [url or data URI, ...]` for image-to-image editing; add `"async": true` to run as a background task. |
| `GET` | `/api/v1/images/generations/{id}` | Poll an async image task. Returns `queued`/`in_progress`/`completed`/`failed`; on completion the standard Images response is embedded under `result`. |
| `POST` | `/api/anthropic/v1/messages` | Anthropic-native Messages endpoint. Also served at `/api/v1/v1/messages` and `/api/v1/messages`, so Anthropic SDKs pointed at the OpenAI base URL (`…/api/v1`) work unchanged. |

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
