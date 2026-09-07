# gRouter integration reference

## Remote MCP

Connect a Streamable HTTP MCP client to:

```text
https://YOUR_GROUTER_HOST/mcp
Authorization: Bearer YOUR_API_KEY
```

The server exposes these stable tools:

- `grouter_list_models`
- `grouter_chat`
- `grouter_web_search`, `grouter_web_fetch`
- `grouter_generate_image`
- `grouter_generate_video`
- `grouter_generate_audio`
- `grouter_generate_music`
- `grouter_get_generation`
- `grouter_sandbox_create`, `grouter_sandbox_exec`
- `grouter_sandbox_read_file`, `grouter_sandbox_write_file`, `grouter_sandbox_list_files`
- `grouter_sandbox_process`, `grouter_sandbox_expose_port`, `grouter_sandbox_close`
- `grouter_browser_create`, `grouter_browser_navigate`, `grouter_browser_observe`
- `grouter_browser_act`, `grouter_browser_screenshot`, `grouter_browser_close`

Tool discovery supplies their current JSON Schemas. Do not duplicate the
schemas in a system prompt.

## CLI and local stdio MCP

Configure credentials in the process environment:

```bash
export GROUTER_BASE_URL="https://YOUR_GROUTER_HOST/api/v1"
export GROUTER_API_KEY="YOUR_API_KEY"
```

Discover capabilities and service IDs from the unified model catalog:

```bash
grouter-cli capabilities
grouter-cli models --type image
grouter-cli models --type sandbox
```

Examples:

```bash
grouter-cli chat --model MODEL --prompt "Explain this code"
grouter-cli image --model MODEL --prompt "A quiet coastal observatory at dusk"
grouter-cli video --model MODEL --prompt "Slow aerial move over a forest" --duration 5
grouter-cli audio --model MODEL --prompt "Soft rain on a canvas tent"
grouter-cli audio --model MODEL --prompt "Hello" --voice VOICE --format mp3
grouter-cli music --model MODEL --prompt "Warm analog ambient track"
grouter-cli get --type video --id TASK_ID
```

Use repeatable `--param key=value` flags for provider-specific inputs. Values
that are valid JSON are typed automatically, for example:

```bash
grouter-cli image --model MODEL --prompt "Poster" \
  --param seed=42 --param safety_tolerance=2 --param raw=true
```

For Agent products that only support local stdio MCP, configure the command
`grouter-cli` with argument `mcp` and pass the two environment variables above.
Search, fetch, sandbox, and browser operations are exposed through that MCP
server even though they do not have dedicated top-level CLI commands.

## Direct REST

The canonical generation endpoints relative to `GROUTER_BASE_URL` are
`/chat/completions`, `/images/generations`, `/videos/generations`,
`/audios/generations`, and `/music/generations`. Use the same
collection path plus `/{id}` to poll media jobs.

Web tools use `/web/search` and `/web/fetch`. Stateful sessions start with
`POST /sandbox/sessions` or `POST /browser/sessions`; pass the public route in
the `model` field, then use the returned session ID with the corresponding
operation endpoints and close it with `DELETE`.

## Parameter mapping

| Capability | Generic fields |
| --- | --- |
| Image | `prompt`, `images`, `n`, `size`, `quality`, `params` |
| Video | `prompt`, `duration`, `size`, `aspect_ratio`, `resolution`, keyframe/reference URLs, `params` |
| Audio | `prompt`, `voice`, `speed`, `instructions`, `duration`, `reference_audio`, `response_format`, `params` |
| Music | `prompt`, `lyrics`, `instrumental`, `duration`, `reference_audio`, `params` |
| Search | `query`, `max_results`, `mode`, domain/date filters, `params` |
| Fetch | `urls`, `format`, `mode`, `max_characters`, `params` |
| Sandbox create | `model`, `timeout_seconds`, `params` |
| Browser create | `model`, `timeout_seconds`, `viewport`, `region`, `proxies`, `params` |
