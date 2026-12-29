# Week 02 — Tenant auth + route resolution

## What we built

| Artifact | Why it exists |
|----------|---------------|
| `internal/config` — `GatewayConfig`, `TenantConfig`, `RouteConfig`, `Validate()` | YAML-driven tenant + route definitions; startup fails fast if default_route keys are missing |
| `internal/resolver/resolve.go` | Pure `ResolveRoute` function: header → tenant default → gateway default chain, typed sentinel errors, no HTTP/Gin imports |
| `internal/tenantctx/context.go` | Typed getters/setters for `tenant_id` and `TenantConfig` snapshot on Gin context |
| `internal/routectx/context.go` | Typed getters/setters for `route_id`, `RouteConfig` snapshot, and `route_resolution_error` on Gin context |
| `TenantAuth` middleware | Reads `X-Tenant-ID`; 400 if missing, 403 if unknown/disabled; stores tenant data on context |
| `RouteResolution` middleware | Reads `X-Gateway-Route`; resolves via fallback chain; 400 on failure; sets `X-Gateway-Route` response header on success |
| Updated `AccessLog` | Now emits `tenant_id`, `route_id` on success or `route_id: unresolved` + `route_resolution_error` on failure |
| Updated `normalized.ChatRequest` | `TenantID` and `RouteID` fields; gateway has full context without touching HTTP types |
| Updated handler wiring | Reads both context values, sets on `normalized.ChatRequest` before calling gateway |
| `configs/dev.yaml` | Two tenants (`acme` with two routes + own default, `demo` with gateway default fallback) |
| Tests (26 cases) | Unit tests for `ResolveRoute` and `Validate`; httptest acceptance tests for full middleware chain |

---

## Middleware order: why tenant before route

Route resolution needs the tenant config snapshot (to look up `tenant.Routes`). If tenant middleware hasn't run — or aborted with 400/403 — route middleware has nothing to work with.

The chain on the chat group is:

```
TenantAuth → RouteResolution → Handler
```

Global middleware (`RequestID → AccessLog → Recovery`) wraps everything. Because `AccessLog` calls `context.Next()` and reads fields _after_ the handler chain returns, it captures whatever tenant/route state was set — even on aborted requests.

---

## Route resolution: two fallback steps, no silent defaults

```
X-Gateway-Route: "premium"
  → lookup "premium" in tenant.Routes
  → hit: use it. miss: 400 ErrUnknownRoute (no fallback for explicit routes)

X-Gateway-Route absent
  → tenant.default_route set? → lookup in tenant.Routes
  → gateway.default_route set? → lookup in tenant.Routes
  → nothing resolves → 400 ErrNoRouteResolvable
```

Why no silent fallback for explicit routes? Sending an unknown route ID is a caller mistake. Silent fallback would hide misconfiguration. If you want a default, don't send the header.

---

## Why a pure resolver package?

`internal/resolver` has **zero imports from Gin or `net/http`**. This means:

- Unit tests are plain `go test` table tests — no HTTP server, no `httptest.NewRecorder`.
- The same function could be called from a gRPC interceptor or a CLI tool.
- Error types (`ErrUnknownRoute`, `ErrNoRouteResolvable`) are defined once; the middleware maps them to HTTP status codes. Business logic and transport stay separate.

---

## Why typed context packages?

Without typed wrappers, passing values on a Gin context looks like:
```go
c.Set("some_string_key", value)
v, _ := c.Get("some_string_key")
cfg := v.(SomeType)  // unchecked type assertion everywhere
```

`tenantctx` and `routectx` centralise the key strings and type assertions. Callers get:
```go
tenantID, ok := tenantctx.GetTenantID(c)
routeCfg, ok  := routectx.GetRouteConfig(c)
```

No raw string keys scattered across files; type assertions fail loudly in one place.

---

## Why store value copies, not pointers?

`TenantConfig` and `RouteConfig` are stored by value (not `*TenantConfig`). Go copies structs on assignment. Downstream code that receives the copy cannot mutate the shared `cfg.Tenants` map that lives in memory for the entire process lifetime. A pointer would allow accidental mutation.

---

## Startup validation: catch misconfiguration at boot

`config.Validate()` is called inside `LoadConfig` after YAML is parsed. Rules checked per enabled tenant:

1. If `tenant.default_route` is set → key must exist in `tenant.routes`.
2. If `gateway.default_route` is set and tenant has **no** `default_route` → `gateway.default_route` must exist in `tenant.routes`.

Rule 2 guarantees that for any tenant relying on the gateway fallback, the absent-header path always resolves. Without this check, a misconfigured YAML would produce 400s at runtime with no obvious cause.

---

## Chat completions flow (updated)

```mermaid
flowchart LR
  client[POST v1/chat/completions] --> tenant[TenantAuth]
  tenant --> route[RouteResolution]
  route --> handler[Handler.ChatCompletions]
  handler --> norm[normalized.ChatRequest\nTenantID + RouteID]
  norm --> gw[gateway.Service.Complete]
  gw --> resp[openai.ChatCompletionResponse\n+ X-Gateway-Route header]
```

---

## Composition flow (updated)

```mermaid
flowchart LR
  main[cmd/gateway/main] --> config[config.LoadConfig\n+ Validate]
  config --> app[app.New]
  app --> logger[logger.InitializeLogging]
  app --> router[httptransport.NewRouter]
  router --> global["RequestID → AccessLog → Recovery"]
  router --> health["GET /v1/check/health"]
  router --> chat["POST /v1/chat/completions\nTenantAuth → RouteResolution → Handler"]
  app --> server[http.Server]
```

---

## Verify locally

```bash
make run   # terminal 1

# Terminal 2
curl http://localhost:8081/v1/check/health

# Chat — tenant default (acme → premium)
curl -si http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'
# Response header: X-Gateway-Route: premium

# Error cases
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"stub","messages":[{"role":"user","content":"hi"}]}'
# → 400 X-Tenant-ID header is required

curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: nonexistent" \
  -d '{"model":"stub","messages":[{"role":"user","content":"hi"}]}'
# → 400 unknown route: route ID not found in tenant routes
```

---

## Test coverage

| File | Cases | What's covered |
|------|-------|---------------|
| `internal/resolver/resolve_test.go` | 10 | Explicit route, unknown route, whitespace trimming, all 3 fallback paths, edge cases |
| `internal/config/validate_test.go` | 8 | Bad tenant default, bad gateway default, disabled tenant skip, multi-tenant, cross-tenant isolation |
| `internal/transport/http/integration_test.go` | 8 | Health open, missing header 400, unknown tenant 403, unknown route 400, tenant default, explicit route, gateway fallback, whitespace header |

---

## Open items

- `gateway.Service.Complete` now dispatches to real providers — see [week-03.md](week-03.md).
- `RouteConfig.Cache`, `Fallback` are parsed but not yet enforced.
- `stream: true` returns 400 (not implemented).
- Server/shutdown timeouts still hardcoded in `app.New`.

Further reading: [ADR 0006](../adr/0006-provider-integration-v1.md) (provider integration), [ADR 0005](../adr/0005-api-surfaces.md) (responses API), [ADR 0004](../adr/0004-tenant-route-resolution.md), [week-03.md](week-03.md), [week-01.md](week-01.md).

## Status

Closed — tenant auth + route resolution milestone.

## Amendments (added in later work)

| When | What changed | Where to read |
|------|--------------|---------------|
| Tool-call spike | Extended chat adapter; stub `tool_calls`; handler/mapper tests | [week-02-tool-calls.md](week-02-tool-calls.md) |
| Week 02.5 | Route group refactored `v1/chat` → `v1`; `POST /v1/responses` shares middleware | [ADR 0005](../adr/0005-api-surfaces.md), [week-02-responses.md](week-02-responses.md) |
| Week 03 | Real OpenAI + Anthropic provider routing | [ADR 0006](../adr/0006-provider-integration-v1.md), [week-03.md](week-03.md) |

**What we'd do differently:** name the Gin group `v1` from the start if we knew a second adapter was coming in the same sprint.

**Current middleware + verify:** [overview.md](../overview.md); `make smoke` covers health + chat + tool + responses.
