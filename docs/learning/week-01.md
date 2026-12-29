# Week 01 — Runnable gateway skeleton

## What we built

| Artifact | Why it exists |
|----------|---------------|
| `internal/config` | YAML-driven server and logger settings without env-var sprawl |
| `internal/logger` | Structured JSON logs (Zap) from day one |
| `internal/app` | Composition root: wires logger, router, and `http.Server` |
| `internal/transport/http` | Gin router, middleware, health and chat handlers |
| `internal/protocol/openai` | Accept OpenAI-shaped JSON at the HTTP boundary |
| `internal/protocol/normalized` | Internal envelope shared by future transports |
| `internal/gateway` | Core seam; `Complete` stub until provider routing |
| `cmd/gateway/main.go` | Thin bootstrap: load config, run app, graceful shutdown |
| `configs/dev.yaml` | Local dev profile |
| `tools/configvar` | Read config values for Makefile curl targets |
| `testdata/openai/basic_chat.json` | Sample request for `make curl-chat` |

## Config: why value fields, not pointers?

| Option | Pros | Cons |
|--------|------|------|
| **Value fields + post-unmarshal defaults (chosen)** | Simple YAML binding; no nil dereference; defaults filled after unmarshal | Slightly larger struct copy (negligible) |
| Pointer fields (`*string`, `*int`) | Distinguish unset vs zero | Boilerplate deref; nil checks; no key needs tri-state yet |
| Map-based config | Very flexible | No compile-time keys; runtime type assertions |
| Env-var only | No file needed | Hard to swap profiles; noisy `os.Getenv` spread |

**Chosen:** value fields with defaults in `defaultConfig()` and `applyDefaults()` after unmarshal.

YAML keys: `app` (name), `server` (addr, mode), and `logger` (environment, level). See [configs/dev.yaml](../../configs/dev.yaml).

## Logger: internal/logger

- Zap with JSON encoding (`Encoding: "json"`).
- `logger.environment: prod` switches to production preset; otherwise development.
- `logger.level` maps to Zap levels (`debug`, `info`, `warn`, `error`).
- `logger.L()` is the process-wide accessor after `InitializeLogging`.

## HTTP middleware order

Registered in `httptransport.NewRouter`:

1. **RequestID** — propagate or generate `X-Request-ID`.
2. **AccessLog** — structured `http_request` log after handler completes.
3. **Recovery** — catch panics, log, return 500 JSON.

Order matters: request ID must exist before access log and recovery run.

## Chat completions flow

```mermaid
flowchart LR
  client[POST v1/chat/completions] --> handler[Handler.ChatCompletions]
  handler --> openaiReq[openai.ChatCompletionRequest]
  openaiReq --> norm[normalized.ChatRequest]
  norm --> gw[gateway.Service.Complete]
  gw --> openaiResp[openai.ChatCompletionResponse]
```

Validate request → map to normalized envelope → call gateway → return OpenAI-shaped JSON. Request ID from middleware becomes `chatcmpl_{id}` in the response.

## Composition flow

```mermaid
flowchart LR
  main[cmd/gateway/main] --> config[config.LoadConfig]
  config --> app[app.New]
  app --> logger[logger.InitializeLogging]
  app --> router[httptransport.NewRouter]
  router --> middleware[RequestID AccessLog Recovery]
  router --> health["GET /v1/check/health"]
  router --> chat["POST /v1/chat/completions"]
  app --> server[http.Server]
```

## Verify locally

```bash
make run          # terminal 1
make curl-health  # terminal 2
make curl-chat
```

Or run both curls in one step (server must already be running):

```bash
make smoke
```

Expected health: `{"status":"ok","service":"agent-smith"}`.

Expected chat: `"object":"chat.completion"` with assistant content `stub response from Agent-Smith gateway`.

## Open items

- Server/shutdown timeouts in `app.New` are hardcoded — move to config later.
- `stream: true` is accepted but not implemented (SSE later).
- `gateway.Service.Complete` returns a fixed stub — no provider routing yet.
- No automated tests for handler validation or gateway stub.

Further reading: [ADR 0001](../adr/0001-initial-layout.md) (layout), [ADR 0002](../adr/0002-initial-bootstrap.md) (bootstrap), [ADR 0003](../adr/0003-chat-completions-stub.md) (chat stub).

## Status

Closed — week 1 milestone (runnable skeleton + chat stub, no tenant auth).

## Amendments (added in later weeks)

| When | What changed | Where to read |
|------|--------------|---------------|
| Week 02 | Chat requires `X-Tenant-ID`; middleware on chat route | [week-02.md](week-02.md), [ADR 0004](../adr/0004-tenant-route-resolution.md) |
| Week 02 | Tool-call contract (`tools`, `tool_calls`) | [week-02-tool-calls.md](week-02-tool-calls.md) |
| Week 02.5 | `POST /v1/responses`; shared `v1` middleware group | [week-02-responses.md](week-02-responses.md), [ADR 0005](../adr/0005-api-surfaces.md) |

**What we'd do differently:** register a versioned API route group early so tenant middleware doesn't get bolted onto a single handler later.

**Run the app today:** see [overview.md](../overview.md) or `make smoke` in [README.md](../../README.md).
