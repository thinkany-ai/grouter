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
- `grouter_generate_image`
- `grouter_generate_video`
- `grouter_generate_audio`
- `grouter_generate_music`
- `grouter_get_generation`

Tool discovery supplies their current JSON Schemas. Do not duplicate the
schemas in a system prompt.

## CLI and local stdio MCP

Configure credentials in the process environment:

```bash
export GROUTER_BASE_URL="https://YOUR_GROUTER_HOST/api/v1"
export GROUTER_API_KEY="YOUR_API_KEY"
```

Discover capabilities and model IDs from the model catalog:

```bash
grouter-cli capabilities
grouter-cli models --type image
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

## Direct REST

The canonical generation endpoints relative to `GROUTER_BASE_URL` are
`/chat/completions`, `/images/generations`, `/videos/generations`,
`/audios/generations`, and `/music/generations`. Use the same
collection path plus `/{id}` to poll media jobs.


## Parameter mapping

| Capability | Generic fields |
| --- | --- |
| Image | `prompt`, `images`, `n`, `size`, `quality`, `params` |
| Video | `prompt`, `duration`, `size`, `aspect_ratio`, `resolution`, keyframe/reference URLs, `params` |
| Audio | `prompt`, `voice`, `speed`, `instructions`, `duration`, `reference_audio`, `response_format`, `params` |
| Music | `prompt`, `lyrics`, `instrumental`, `duration`, `reference_audio`, `params` |
