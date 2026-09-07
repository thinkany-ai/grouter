---
name: grouter
description: Use gRouter to discover and call routed AI generation, web search/fetch, cloud sandbox, and browser automation services. Apply when the user asks to use gRouter or when gRouter MCP tools or grouter-cli are configured; do not use it for unrelated local execution or browsing.
---

# gRouter

Use the gRouter MCP tools when available. If they are not registered, use
`grouter-cli` with `GROUTER_BASE_URL` and `GROUTER_API_KEY` from the environment.
Never place the API key in a prompt, generated file, or command argument.

## Workflow

1. Map the request to `chat`, `image`, `video`, `audio`, `music`, `search`,
   `fetch`, `sandbox`, or `browser`.
2. When the user did not specify a model, call `grouter_list_models` with that
   type (or `grouter-cli models --type TYPE`) and select a compatible model.
   Never invent or retain a hard-coded model list.
3. Call the matching tool. Send provider-specific options only in `params`,
   and only when the request or known service behavior requires them.
4. Image, video, audio, and music tools return background tasks by default.
   Poll `grouter_get_generation` using the returned ID and type until the task
   is `completed` or `failed`. Return completed `data[].url` values to the user.
5. Sandbox and browser tools create stateful cloud sessions. Reuse the returned
   session ID for subsequent operations and always close the session when the
   work is complete. For browser actions, observe first and pass the current
   `page_version` with element refs.

Calls can incur cost, especially generation and stateful sessions. Do not
silently create variants or retry paid work unless the user requested it or the
failure is clearly transient and one retry is reasonable.

For MCP connection examples, CLI commands, and parameter mappings, read
[references/integration.md](references/integration.md).
