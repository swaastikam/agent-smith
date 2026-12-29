# Agent-Smith — Project Overview

> **Living document.** Update this file as modules are added, flows change, or decisions evolve.
> For *why* a specific decision was made, follow the linked ADRs. For *what was built each week*, follow the linked learning notes.
> Learning timeline → [learning/README.md](learning/README.md)

---

## What Is Agent-Smith?

Agent-Smith is a **deterministic LLM traffic control plane** — a gateway that sits between AI applications and model providers (OpenAI, Anthropic, etc.).

Instead of calling a provider directly, clients call Agent-Smith. It:

1. **Accepts** OpenAI-compatible requests (existing SDKs work with a `baseURL` change only)
2. **Authenticates** the caller via `X-Tenant-ID` — unknown or disabled tenants are rejected
3. **Resolves the route** via `X-Gateway-Route` (or a default chain) — determines which model config applies
4. **Validates & normalizes** the request into a protocol-agnostic internal envelope
5. **Validates parameters** against per-route bounds and applies route defaults
6. **Routes** the request to the configured provider (`openai`, `anthropic`, or `azure_openai`)
7. **Returns** an OpenAI-shaped response with `model`, `usage`, `X-Gateway-Route`, and `X-Request-ID`

---

## Project Layout

```
agent-smith/
├── cmd/
│   └── gateway/
│       └── main.go                   # Binary entry point
├── internal/
│   ├── app/
│   │   └── app.go                    # Composition root — wires all components
│   ├── config/
│   │   └── config.go                 # YAML config loader + Validate()
│   ├── logger/
│   │   └── logging.go                # Zap structured logger
│   ├── gateway/
│   │   └── service.go                # Core gateway — validate, dispatch, Complete + CompleteStream
│   ├── audit/
│   │   ├── event.go                  # Lifecycle audit event types
│   │   ├── logger.go                 # LogLogger (Zap), NopLogger, RecordingLogger
│   │   └── reconciler.go             # SSE passthrough + usage reconciliation
│   ├── httpx/
│   │   ├── client.go                 # Shared outbound HTTP executor (Do, DoStream)
│   │   ├── config.go                 # Config, DefaultConfig, HTTPXConfig bridge
│   │   ├── retry.go                  # RetryPolicy, DefaultLLMRetry
│   │   ├── request.go, response.go, meta.go
│   │   └── doer.go                   # Doer interface for test injection
│   ├── provider/
│   │   ├── provider.go               # Provider interface + CompletionRequest/Response + StreamResponse
│   │   ├── registry.go               # Register and lookup providers by name
│   │   ├── catalog/catalog.go        # Production provider assembly (openai + anthropic + azure_openai)
│   │   ├── openai/provider.go        # OpenAI protocol mapping → httpx.Do / DoStream
│   │   ├── anthropic/provider.go     # Anthropic protocol mapping → httpx.Do / DoStream
│   │   └── azureopenai/provider.go   # Azure OpenAI deployment URL → httpx.Do / DoStream
│   ├── validator/
│   │   └── params.go                 # ValidateAndMerge — bounds, defaults, model override
│   ├── resolver/
│   │   └── resolve.go                # Pure ResolveRoute function (no HTTP deps)
│   ├── tenantctx/
│   │   └── context.go                # Typed getters/setters for tenant data on Gin context
│   ├── routectx/
│   │   └── context.go                # Typed getters/setters for route data on Gin context
│   ├── protocol/
│   │   ├── openai/
│   │   │   └── types.go              # OpenAI-shaped request/response (HTTP boundary)
│   │   └── normalized/
│   │       └── types.go              # Internal protocol-agnostic envelope
│   └── transport/
│       └── http/
│           ├── routes.go             # URL registrations + middleware stack
│           ├── handlers.go           # HTTP handler functions
│           └── middleware.go         # RequestID, AccessLog, Recovery, TenantAuth, RouteResolution
├── tools/
│   └── configvar/
│       └── main.go                   # CLI helper: read config values for Makefile
├── configs/
│   └── dev.yaml                      # Local dev configuration (includes tenants)
├── testdata/
│   └── openai/
│       └── basic_chat.json           # Sample request payload
├── docs/
│   ├── overview.md                   # ← you are here
│   ├── adr/                          # Architecture Decision Records
│   │   ├── 0001-initial-layout.md
│   │   ├── 0002-initial-bootstrap.md
│   │   ├── 0003-chat-completions-stub.md
│   │   ├── 0004-tenant-route-resolution.md
│   │   ├── 0005-api-surfaces.md
│   │   ├── 0006-provider-integration-v1.md
│   │   └── 0007-outbound-http-client.md
│   ├── learning/
│   │   ├── week-01.md
│   │   ├── ...
│   │   └── week-05-streaming-audit.md
│       
├── go.mod
├── Makefile
└── README.md
```

> **`internal/` rule:** packages under `internal/` cannot be imported by code outside this module — enforced by the Go compiler.

---

## Architecture Decision Records

| ADR | Topic | Summary |
|-----|-------|---------|
| [0001](adr/0001-initial-layout.md) | Initial project layout | Why `transport`, `protocol`, and `gateway` are separate packages |
| [0002](adr/0002-initial-bootstrap.md) | Bootstrap — config, logging, HTTP, shutdown | YAML config, Zap logger, Gin middleware, graceful shutdown |
| [0003](adr/0003-chat-completions-stub.md) | Chat completions stub | OpenAI-compatible endpoint, normalization, gateway seam *(amended: real provider routing; tool contract stub; SSE streaming)* |
| [0004](adr/0004-tenant-route-resolution.md) | Tenant auth + route resolution | X-Tenant-ID middleware, ResolveRoute, context propagation, observability |
| [0005](adr/0005-api-surfaces.md) | API surfaces — Chat vs Responses | Dual OpenAI adapters sharing normalized envelope and `v1` middleware group |
| [0006](adr/0006-provider-integration-v1.md) | Provider integration v1 | OpenAI + Anthropic + Azure OpenAI via registry, env credentials, param validation, usage in response *(amended: streaming + audit)* |
| [0007](adr/0007-outbound-http-client.md) | Centralized outbound HTTP | `internal/httpx` executor, catalog wiring, `http_client` config, `Meta` debug logs, `DefaultLLMRetry` |

---

## Configuration

Config is loaded from a YAML file at startup (`CONFIG_PATH` env, default `configs/dev.yaml`). After parsing, `Validate()` is called — startup fails fast if route keys, providers, or credential env vars are misconfigured.

### Core keys

| Key | Default | Purpose |
|-----|---------|---------|
| `app.name` | `agent-smith` | Service identifier — appears in health response and logs |
| `server.addr` | `:8081` | HTTP listen address |
| `server.mode` | `debug` | Gin mode: `debug` or `release` |
| `logger.environment` | `dev` | Zap preset: `dev` or `prod` (JSON) |
| `logger.level` | `debug` | Log verbosity: `debug`, `info`, `warn`, `error` |

### Outbound HTTP keys

| Key | Default | Purpose |
|-----|---------|---------|
| `http_client.timeout` | `60s` | Outbound request timeout (applied via context when no inbound deadline) |
| `http_client.max_idle_conns` | `100` | Shared transport connection pool size |
| `http_client.max_idle_conns_per_host` | `10` | Per-host idle connection limit |
| `http_client.idle_conn_timeout` | `90s` | Idle connection TTL |
| `http_client.max_response_bytes` | `16777216` (16 MiB) | Cap buffered `Do` responses (`ErrResponseTooLarge`) |

### Gateway + tenant keys

| Key | Purpose |
|-----|---------|
| `gateway.default_route` | Route ID used when a tenant has no `default_route` of its own and the request carries no `X-Gateway-Route` header |
| `tenants.<id>.enabled` | `true` to allow requests from this tenant; `false` skips validation too |
| `tenants.<id>.default_route` | Per-tenant fallback route ID (overrides `gateway.default_route`) |
| `tenants.<id>.provider_keys.<provider>.api_key_env` | Env var name holding the provider API key (resolved at startup) |
| `tenants.<id>.provider_keys.<provider>.base_url` | Optional provider base URL override |
| `tenants.<id>.provider_keys.<provider>.api_version` | Azure OpenAI API version (optional; default in provider if omitted) |
| `tenants.<id>.routes.<id>.provider` | Provider name (`openai`, `anthropic`, `azure_openai`) — registry lookup key |
| `tenants.<id>.routes.<id>.primary` | Model or deployment name sent to the provider (overrides client `model` in JSON) |
| `tenants.<id>.routes.<id>.fallback` | Fallback model name (parsed, not yet executed) |
| `tenants.<id>.routes.<id>.max_tokens` | Param config: `default`, `min`, `max` bounds |
| `tenants.<id>.routes.<id>.temperature` | Param config: `default`, `min`, `max` bounds |
| `tenants.<id>.routes.<id>.top_p` | Param config: `default`, `min`, `max` bounds |
| `tenants.<id>.routes.<id>.top_k` | Param config: `default`, `min`, `max` bounds (Anthropic only) |
| `tenants.<id>.routes.<id>.presence_penalty` | Param config (OpenAI only) |
| `tenants.<id>.routes.<id>.frequency_penalty` | Param config (OpenAI only) |
| `tenants.<id>.routes.<id>.reasoning_effort` | Route default: `low`, `medium`, or `high` (OpenAI o-series) |
| `tenants.<id>.routes.<id>.stop_sequences` | Route default stop sequences |
| `tenants.<id>.routes.<id>.cache` | Whether to enable response caching (parsed, not enforced) |

See [`configs/dev.yaml`](../configs/dev.yaml) for a working example: `acme` (four routes: `premium`, `haiku`, `standard`, `azure`) and `demo` (openai only).

**Local dev credentials** (required before `make run`):

```bash
export ACME_OPENAI_KEY=sk-...
export ACME_ANTHROPIC_KEY=sk-ant-...
export ACME_AZURE_OPENAI_KEY=...
export DEMO_OPENAI_KEY=sk-...
```

> **Hardcoded for now:** HTTP server timeouts (`ReadTimeout: 30s`, `WriteTimeout: 30s`, `IdleTimeout: 60s`) and shutdown grace period (`10s`) live in `internal/app/app.go` and will move into config later.

---

## Application Startup Flow

```
main.go
  │
  ├── 1. Read CONFIG_PATH env → default "configs/dev.yaml"
  ├── 2. config.LoadConfig(path)
  │       ├── parse YAML → Config struct
  │       ├── applyDefaults()
  │       └── cfg.Validate()   ← route keys, providers, http_client durations
  │
  ├── 3. app.New(cfg)           → composition root:
  │       ├── logger.InitializeLogging(cfg.Logger)
  │       ├── config.ResolveKeys(cfg)   ← fail fast if provider env vars missing
  │       ├── httpx.NewFromConfig(httpx.HTTPXConfig(cfg.HTTPClient))   ← shared outbound executor
  │       ├── catalog.NewRegistry({HTTP: outbound}) ← register openai + anthropic + azure_openai
  │       ├── audit.NewLogLogger(logger.L())
  │       ├── gateway.New(registry, resolved, auditLogger)
  │       ├── httptransport.NewRouter(cfg, gatewayService, auditLogger)
  │       │       ├── Global:  RequestID → AccessLog → Recovery
  │       │       ├── GET  /v1/check/health          (open)
  │       │       └── v1 group (TenantAuth → RouteResolution)
  │       │               ├── POST /v1/chat/completions → Handler.ChatCompletions
  │       │               └── POST /v1/responses       → Handler.Responses
  │       └── http.Server{Handler: router, Timeouts: ...}
  │
  ├── 4. go application.Run()   → ListenAndServe
  └── 5. Block on SIGINT / SIGTERM
          └── application.Shutdown(10s ctx)
```

---

## HTTP Middleware Stack

Two layers of middleware — global (every route) and v1 API group (chat + responses).

### Global — all routes

```
Incoming request
      │
      ▼
 1. RequestID       — generate or propagate X-Request-ID; store in Gin context
      │
      ▼
 2. AccessLog       — structured log written *after* the handler returns;
      │               includes tenant_id, route_id (or route_resolution_error)
      ▼
 3. Recovery        — catch panics; log; return 500 JSON
      │
      ▼
 (route-specific middleware below)
```

### v1 API group — POST /v1/chat/completions and POST /v1/responses

```
      │
      ▼
 4. TenantAuth      — reads X-Tenant-ID; 400 if missing, 403 if unknown/disabled;
      │               stores tenant ID + config snapshot on context
      ▼
 5. RouteResolution — reads X-Gateway-Route; resolves via tenant → gateway default
      │               chain; 400 on unknown or unresolvable route;
      │               stores route ID + config snapshot; sets X-Gateway-Route header
      ▼
 Handler
```

> `RequestID` must be first so every subsequent log line and response carries the same ID. `TenantAuth` must precede `RouteResolution` — route resolution needs the tenant config from context.

---

## Request Flow — POST /v1/chat/completions

```
Client
  │  POST /v1/chat/completions
  │  Headers: X-Tenant-ID: acme, X-Gateway-Route: premium (optional)
  │  Body: {"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}
  │
  ▼
[TenantAuth middleware]
  ├── lookup "acme" in cfg.Tenants → found, enabled
  ├── store tenant_id="acme" + TenantConfig snapshot on context
  └── continue ──▶
        │
        ▼
[RouteResolution middleware]
  ├── header "premium" → lookup in acme.Routes → found
  ├── store route_id="premium" + RouteConfig{Primary:"gpt-4o",...} on context
  ├── set response header X-Gateway-Route: premium
  └── continue ──▶
        │
        ▼
Handler.ChatCompletions
  ├── Reject stream: true + tools → 400
  ├── Decode JSON body → openai.ChatCompletionRequest
  ├── Validate: model, messages, roles, content
  ├── Emit audit: request_started
  ├── Map → normalized.ChatRequest
  │         { RequestId, TenantID, RouteID, Model, Messages, Stream, optional params }
  │
  ├── [stream: false] gateway.Service.Complete → JSON response + audit events
  │
  └── [stream: true] gateway.Service.CompleteStream → SSE passthrough (see below)
```

### Non-streaming path (`stream: false`)

```
gateway.Service.Complete(ctx, normalizedReq)
  ├── validator.ValidateAndMerge → provider.CompletionRequest
  ├── audit: provider_request_started
  ├── attach credentials from ResolvedConfig
  ├── registry.Get(route.Provider).Complete(ctx, req)
  │       ├── provider builds httpx.Request (URL, auth headers, JSON body, Meta)
  │       ├── httpx.Do → upstream API
  │       └── provider maps status/body → CompletionResponse or ProviderError
  │
  ▼
normalized.ChatResponse → openai.ChatCompletionResponse + audit: request_completed, usage_reconciled
```

### Streaming path (`stream: true`)

```
gateway.Service.CompleteStream(ctx, normalizedReq)
  ├── same resolution as Complete (tenant, route, validate, credentials)
  ├── audit: provider_request_started
  └── registry.Get(route.Provider).Stream(ctx, req)
          ├── provider builds streaming request (stream: true; OpenAI/Azure: stream_options.include_usage)
          ├── httpx.DoStream → raw SSE body (not buffered)
          └── StreamResponse{Body, Header, Provider, Model}

Handler (on success)
  ├── Clear write deadline (SSE may exceed server WriteTimeout: 30s)
  ├── Set SSE headers: Content-Type: text/event-stream, Cache-Control: no-cache, ...
  ├── audit.CopyStream: forward bytes to client, flush per frame, observe usage
  └── audit: stream_completed or stream_aborted + usage_reconciled
```

Client disconnect cancels `c.Request.Context()`, which propagates to the upstream `DoStream` call.

### Non-streaming response shape

```
normalized.ChatResponse → openai.ChatCompletionResponse
  {
    "id":      "chatcmpl_<request-id>",
    "object":  "chat.completion",
    "model":   "<provider model>",
    "choices": [{ "index": 0, "message": {"role":"assistant","content":"..."}, "finish_reason": "stop" }],
    "usage":   { "prompt_tokens": N, "completion_tokens": N, "total_tokens": N }
  }
  │
  ▼
Client (200 + X-Gateway-Route: premium + X-Request-ID: <uuid>)
```

### Route fallback chain (when X-Gateway-Route header is absent)

```
1. tenant.default_route  →  look up in tenant.Routes
2. gateway.default_route →  look up in tenant.Routes
3. neither resolves      →  400 no_default_route
```

Full design: [ADR 0004](adr/0004-tenant-route-resolution.md).

---

## Error Response Shape

All errors return OpenAI-shaped JSON so existing clients handle them uniformly:

```json
{
  "error": {
    "message": "<human-readable reason>",
    "type": "invalid_request_error"
  }
}
```

| Condition | Status | `message` / `type` |
|-----------|--------|-----------|
| Missing `X-Tenant-ID` | 400 | `X-Tenant-ID header is required` / `invalid_request_error` |
| Unknown / disabled tenant | 403 | `tenant not found or not enabled` / `invalid_request_error` |
| `X-Gateway-Route` not in tenant's routes | 400 | `unknown route: ...` / `invalid_request_error` |
| No route resolvable (no defaults set) | 400 | `no route resolvable: ...` / `invalid_request_error` |
| `stream: true` with `tools` | 400 | `streaming is not supported for tool requests` / `invalid_request_error` |
| `stream: true` on `/v1/responses` | 400 | `streaming is not supported` / `invalid_request_error` |
| Invalid request body / validation | 400 | field-specific message / `invalid_request_error` |
| Param out of route bounds | 400 | `invalid parameter "temperature": ...` / `invalid_request_error` |
| Provider upstream failure | 502 | provider message / `provider_error` |
| Gateway internal error | 500 | `gateway execute failed` / `internal_error` |

---

## Endpoints

| Method | Path | Auth | Description |
|--------|------|------|-------------|
| `GET` | `/v1/check/health` | None | Liveness probe. Returns `{"status":"ok","service":"<app.name>"}` |
| `POST` | `/v1/chat/completions` | `X-Tenant-ID` required | OpenAI-compatible chat. `X-Gateway-Route` optional. See [ADR 0003](adr/0003-chat-completions-stub.md). |
| `POST` | `/v1/responses` | `X-Tenant-ID` required | OpenAI Responses adapter. `X-Gateway-Route` optional. See [ADR 0005](adr/0005-api-surfaces.md). |

---

## Protocol Layer — Two Type Sets

| Package | Lives at | Purpose |
|---------|----------|---------|
| `openai` | `internal/protocol/openai/types.go` | HTTP boundary — request/response JSON shapes |
| `normalized` | `internal/protocol/normalized/types.go` | Internal envelope — gateway core input/output |
| `provider` | `internal/provider/` | Provider interface, registry, protocol implementations |
| `httpx` | `internal/httpx/` | Shared outbound HTTP executor (transport only) |
| `validator` | `internal/validator/params.go` | Param bounds, defaults, model override |

`normalized.ChatRequest` carries `TenantID`, `RouteID`, and optional client params. `normalized.ChatResponse` carries content, model, stop reason, and token counts. A future gRPC transport maps into the same normalized types. See [ADR 0001](adr/0001-initial-layout.md) and [ADR 0006](adr/0006-provider-integration-v1.md).

---

## Context Packages

Two small packages store resolved values on the Gin context so middleware and handlers can share them without threading extra parameters:

| Package | Key data stored | Set by | Read by |
|---------|----------------|--------|---------|
| `internal/tenantctx` | `tenant_id` (string), `TenantConfig` (copy) | `TenantAuth` middleware | `RouteResolution`, handler, `AccessLog` |
| `internal/routectx` | `route_id` (string), `RouteConfig` (copy), `route_resolution_error` (string) | `RouteResolution` middleware | Handler, `AccessLog` |

Storing **value copies** (not pointers) ensures downstream code cannot mutate the shared config maps.

---

## Resolver (`internal/resolver`)

`ResolveRoute(header, tenantConfig, gatewayConfig)` is a **pure function** with no HTTP or Gin imports. It:

1. Trims whitespace from the header.
2. Non-empty → looks up in `tenant.Routes`. Miss → `ErrUnknownRoute`.
3. Empty/absent → tries `tenant.DefaultRoute` → `gateway.DefaultRoute` (both looked up in `tenant.Routes`).
4. Nothing resolves → `ErrNoRouteResolvable`.

Two typed sentinel errors (`ErrUnknownRoute`, `ErrNoRouteResolvable`) let the middleware emit distinct 400 bodies without string matching.

---

## Provider layer (`internal/provider`)

### Assembly

| Component | Role |
|-----------|------|
| `catalog.NewRegistry` | Production wiring — constructs openai, anthropic, azure_openai with shared `httpx.Doer` + `DefaultLLMRetry()` |
| `Provider` interface | `Complete` + `Stream` → `CompletionResponse` / `StreamResponse` |
| `Registry` | `Register` / `Get` by provider name |

### Protocol implementations

| Component | Role |
|-----------|------|
| `openai.Provider` | Builds OpenAI URL/headers/JSON → `httpx.Do` / `DoStream` → maps response or SSE body |
| `anthropic.Provider` | Builds Anthropic URL/headers/JSON → `httpx.Do` / `DoStream` → maps response or native SSE |
| `azureopenai.Provider` | Deployment URL + `api-key` auth → `httpx.Do` / `DoStream` → maps Azure chat response |

Provider-specific param mapping (e.g. drop `top_k` for OpenAI and Azure, drop penalties for Anthropic) lives in each implementation. Upstream failures surface as `ProviderError` → HTTP 502.

## Outbound HTTP (`internal/httpx`)

| Component | Role |
|-----------|------|
| `Client` / `Doer` | Execute outbound requests; shared transport and timeout defaults |
| `Request` | Method, URL, headers, body, optional `Meta`, optional `Retry`, optional `Timeout` |
| `Do` | Buffered JSON path — read full body (capped), return status + bytes |
| `DoStream` | SSE path — return raw `*http.Response`; caller closes body; used by `Provider.Stream` |
| `RetryPolicy` | Opt-in retry rules (`NoRetry` default, `DefaultLLMRetry` for LLM upstream) |

`app.go` builds one `httpx.Client` via `httpx.NewFromConfig(httpx.HTTPXConfig(cfg.HTTPClient))`. Providers call `Do` with `Request.Retry` set to `DefaultLLMRetry()` from catalog wiring. See [ADR 0007](adr/0007-outbound-http-client.md).

### Retry policy

- Client default: `NoRetry()` (single attempt unless provider sets `Request.Retry`).
- Built-in providers use `DefaultLLMRetry()`: retries transport errors, HTTP 429 (`Retry-After`), 502/503/504; **not** HTTP 500 or other 4xx.
- `http_client.timeout` budgets the **entire** `Do` call including backoff sleeps (not per-attempt).
- `Request.Timeout` overrides client default for one call when parent context has no deadline.
- `DoStream` retries transport errors only — never after `*http.Response` is returned.

Details: [week-04-retry-policy.md](learning/week-04-retry-policy.md).

---

## Observability

### Inbound (every request)

Every request produces a structured JSON log line via the `AccessLog` middleware. Fields vary by what resolved:

**Successful chat request:**
```json
{
  "msg": "http_request", "status": 200,
  "tenant_id": "acme", "route_id": "premium",
  "request_id": "...", "latency": "312µs"
}
```

**Route resolution failure:**
```json
{
  "msg": "http_request", "status": 400,
  "tenant_id": "acme",
  "route_id": "unresolved",
  "route_resolution_error": "unknown_route"
}
```

**Tenant failure (403):** `tenant_id` is absent (never resolved); no route fields.

Stable `route_resolution_error` values: `"unknown_route"` | `"no_default_route"`.

### Outbound (provider upstream calls)

When logger level is `debug`, `httpx` emits structured logs after each outbound call:

```json
{
  "msg": "outbound http",
  "provider": "openai",
  "request_id": "...",
  "method": "POST",
  "url_host": "api.openai.com",
  "status": 200,
  "duration_ms": 842,
  "attempt": 2,
  "will_retry": true,
  "retry_after_ms": 512
}
```

Auth headers and request bodies are never logged. `Meta` on `httpx.Request` is for log labels only — it does not alter HTTP or retry behavior.

### Audit lifecycle events

Each accepted chat request emits structured audit lines at `info` via `internal/audit.LogLogger` (`"audit": true`):

**Non-streaming success:**
```json
{
  "msg": "audit_event", "audit": true, "event_type": "request_started",
  "request_id": "...", "tenant_id": "acme", "route_id": "premium", "model": "gpt-4o"
}
```
Followed by `provider_request_started`, `request_completed`, and `usage_reconciled` (with `usage_source`: `provider_reported` or `estimated`).

**Streaming success:**
`request_started` → `provider_request_started` → `usage_reconciled` → `stream_completed`

**Streaming abort** (client disconnect, context cancel, provider read error):
`request_started` → `provider_request_started` → `usage_reconciled` → `stream_aborted` (includes `abort_reason`)

DB persistence is deferred; schema reference: `internal/audit/schema.sql`.

---

## Key Dependencies

| Package | Version | Role |
|---------|---------|------|
| `github.com/gin-gonic/gin` | v1.12.0 | HTTP router and middleware framework |
| `go.uber.org/zap` | v1.28.0 | Structured JSON logging |
| `gopkg.in/yaml.v3` | v3.0.1 | YAML config parsing |
| `github.com/google/uuid` | v1.6.0 | Request ID generation |

---

## Running Locally

```bash
# Terminal 1 — set credentials, then start
export ACME_OPENAI_KEY=sk-...
export ACME_ANTHROPIC_KEY=sk-ant-...
export ACME_AZURE_OPENAI_KEY=...
export DEMO_OPENAI_KEY=sk-...
make run

# Terminal 2 — health (no auth)
curl http://localhost:8081/v1/check/health

# Chat — tenant default route (acme → premium, OpenAI)
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'

# Chat — explicit route with params
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: premium" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.7}'

# Chat — Anthropic route
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: haiku" \
  -d '{"model":"claude-3-haiku","messages":[{"role":"user","content":"hello"}]}'

# Chat — Azure OpenAI route (requires ACME_AZURE_OPENAI_KEY)
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: azure" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'

# Streaming — OpenAI route (use -N to disable curl buffering)
curl -N http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"stream":true}'

# Streaming — Anthropic route (provider-native SSE, not OpenAI chunk shape)
curl -N http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: haiku" \
  -d '{"model":"claude-3-haiku","messages":[{"role":"user","content":"hello"}],"stream":true}'

# Or use Makefile targets
make curl-stream
```

Full quick-start: [`README.md`](../README.md).

---

## Open Items

| Item | Location | Notes |
|------|----------|-------|
| `/v1/responses` streaming | `responses_handler.go` | Returns 400; chat streaming is supported |
| Tool-call streaming | `handlers.go` | `stream: true` + `tools` → 400 |
| DB-backed audit logger | `internal/audit/` | Zap logs only; `schema.sql` is reference |
| Anthropic → OpenAI SSE normalization | handler | Passthrough only; Anthropic routes emit native events |
| Fallback model execution | `gateway/service.go` | `RouteConfig.Fallback` parsed, not executed |
| Response caching | `RouteConfig.Cache` | Parsed, not enforced |
| Server/shutdown timeouts in config | `internal/app/app.go` | Hardcoded for now |
| gRPC / WebSocket transport | `internal/transport/` | Architecture supports it; HTTP is MVP |
| Secret manager | `config.ResolveKeys` | Env vars only for v1 |

---

## Week-by-Week Build Log

| Week | What was built | Detail |
|------|---------------|--------|
| 01 | Runnable gateway skeleton | Config, logging, health endpoint, chat completions stub → [week-01.md](learning/week-01.md) |
| 02 | Tenant auth + route resolution | X-Tenant-ID middleware, ResolveRoute, context packages, observability → [week-02.md](learning/week-02.md) |
| 02 | Tool-call contract | `tools` / `tool_calls` passthrough, mapper tests, SDK smoke → [week-02-tool-calls.md](learning/week-02-tool-calls.md) |
| 02.5 | Responses API adapter | `POST /v1/responses`, shared `v1` group → [week-02-responses.md](learning/week-02-responses.md) |
| 03 | Provider integration v1 | OpenAI + Anthropic, param validation, env credentials, usage in response → [week-03.md](learning/week-03.md) |
| 03 | Azure OpenAI provider | `azure_openai`, deployment URL, `api_version` → [week-03-azure-openai.md](learning/week-03-azure-openai.md) |
| 04 | Centralized outbound HTTP | `internal/httpx`, provider catalog, `Meta` observability → [week-04-outbound-http.md](learning/week-04-outbound-http.md) |
| 04 | Retry policy | `RetryPolicy`, `DefaultLLMRetry` → [week-04-retry-policy.md](learning/week-04-retry-policy.md) |
| 05 | Streaming + audit skeleton | SSE passthrough, `CompleteStream`, lifecycle audit events → [week-05-streaming-audit.md](learning/week-05-streaming-audit.md) |
