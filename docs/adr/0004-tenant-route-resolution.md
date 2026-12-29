# ADR 0004 — Tenant Auth + Route Resolution

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Question | Answer |
|---|----------|----------|--------|
| **1** | **Problem** | What exact gap or pain are we solving? | Gateway must identify *who* is calling (tenant) and *which model config* applies (route) before touching provider logic. Without this, all traffic is anonymous and unroutable. |
| **2** | **Design** | What options did we consider? | Pure resolver in `internal/resolver`; typed context packages (`tenantctx`, `routectx`); two Gin middleware functions registered only on the chat group; `Validate()` at startup; two typed sentinel errors mapped to stable machine reason strings. |
| **3** | **API / Contract** | What new types, headers, and error codes exist? | `X-Tenant-ID` (required), `X-Gateway-Route` (optional); `GatewayConfig`, `TenantConfig`, `RouteConfig` in config; `ErrUnknownRoute`, `ErrNoRouteResolvable` in `internal/resolver`; `normalized.ChatRequest.TenantID` + `RouteID`; `X-Gateway-Route` response header on success. See contract table below. |
| **4** | **Impact** | What breaks if we merge? | `POST /v1/chat/completions` now requires `X-Tenant-ID`. Callers without the header get 400. `NewRouter` signature unchanged (still takes `config.Config`). `normalized.ChatRequest` gains two fields (additive, no breaking change to gateway stub). |
| **5** | **Evidence** | How do we know it works? | 26 passing tests: 10 unit (`ResolveRoute`), 8 unit (`Validate`), 8 httptest acceptance (health open, 400/403 paths, fallback chain, header echo). |

## Context

[ADR 0003](0003-chat-completions-stub.md) established the chat completions endpoint with a stub gateway. Before real provider routing can work, the gateway needs to know:

1. **Who** is calling — tenant identity for billing, rate limiting, and policy.
2. **What** model config to use — route selection drives provider choice, model, cache, and token limits.

Both concerns are resolved at the HTTP boundary before the handler runs.

## Decision

### 1. Config model

Extend `config.Config` with:

- `GatewayConfig.DefaultRoute` — global fallback route ID, looked up only in the already-resolved **tenant's** routes map (not a separate global routes table).
- `TenantConfig{Enabled, DefaultRoute, Routes map[string]RouteConfig}` — per-tenant config.
- `RouteConfig{Primary, Fallback, Cache, MaxTokens}` — route settings (parsed now, enforced when provider routing lands).
- `Config.Validate()` called inside `LoadConfig` — fails startup if `default_route` keys are missing.

### 2. Pure resolver

`internal/resolver.ResolveRoute(header, tenant, gateway)` — no Gin or `net/http` imports.

Resolution order:
1. Non-empty header → lookup in `tenant.Routes`. Miss → `ErrUnknownRoute` (no silent fallback).
2. Absent/empty header → `tenant.DefaultRoute` → `gateway.DefaultRoute` (both looked up in `tenant.Routes`).
3. Nothing resolves → `ErrNoRouteResolvable`.

### 3. Context propagation

Two packages with typed getters/setters (value copies, not pointers):

- `internal/tenantctx` — `tenant_id` string + `TenantConfig` snapshot.
- `internal/routectx` — `route_id` string + `RouteConfig` snapshot + `route_resolution_error` reason string.

### 4. Middleware — chat group only

Registered on `router.Group("v1/chat")` before the handler, in order:

1. **`TenantAuth`** — 400 on missing header, 403 on unknown/disabled tenant.
2. **`RouteResolution`** — 400 on `ErrUnknownRoute` (reason `"unknown_route"`) or `ErrNoRouteResolvable` (reason `"no_default_route"`); sets `X-Gateway-Route` response header on success.

Health endpoint is unaffected — it is registered directly on the root router.

### 5. Normalized contract

`normalized.ChatRequest` gains `TenantID` and `RouteID` fields. The handler reads both from context and sets them before calling `gateway.Service.Complete`. The gateway stub ignores them for now; real routing will use them.

### 6. Observability

`AccessLog` already calls `context.Next()` and reads fields after the full chain returns. Added:
- `tenant_id` field when tenant resolves.
- `route_id` field on success; `route_id: "unresolved"` + `route_resolution_error: <reason>` on failure.
- `X-Gateway-Route` response header set by route middleware on success only (never on error).

### API / Contract

| Header (request) | Required | Behaviour |
|------------------|----------|-----------|
| `X-Tenant-ID` | Yes (chat only) | 400 if absent; 403 if unknown or `enabled: false` |
| `X-Gateway-Route` | No | If present: exact lookup, 400 on miss. If absent: tenant default → gateway default → 400 |

| Header (response) | Set when |
|-------------------|----------|
| `X-Gateway-Route` | Route resolved successfully (never on error) |
| `X-Request-ID` | Always (from `RequestID` middleware) |

| Error condition | Status | `type` |
|-----------------|--------|--------|
| Missing `X-Tenant-ID` | 400 | `invalid_request_error` |
| Unknown / disabled tenant | 403 | `invalid_request_error` |
| Explicit route not in tenant routes | 400 | `invalid_request_error` |
| No route resolvable | 400 | `invalid_request_error` |

Stable `route_resolution_error` log values: `"unknown_route"` | `"no_default_route"`.

## Alternatives considered

1. **Global routes table separate from tenants**
   - Simpler YAML at first, but requires two-step lookup (global table + per-tenant override). Rejected — `gateway.default_route` is already a route ID in the tenant's map; no second table needed.

2. **Inline resolver logic in middleware**
   - Fewer files, but makes the resolution logic untestable without a full HTTP stack. Rejected — pure function is easier to test and reuse.

3. **Pointer fields on context instead of value copies**
   - Less copying, but downstream code can mutate the shared `cfg.Tenants` map. Rejected — value semantics are safer for config that must not change mid-request.

4. **Single context package for both tenant and route**
   - Slightly fewer files, but mixes two distinct concerns. Rejected — separate packages keep import graphs clean and make it clear what each middleware owns.

## Consequences

Good:
- Chat completions are now tenant-aware and route-aware end-to-end.
- Provider routing (next story) can read `RouteID` from `normalized.ChatRequest` without touching HTTP.
- Misconfigured YAML (bad `default_route`) fails at startup, not silently at runtime.
- 26 tests covering the resolver, validator, and full middleware chain.

Bad:
- Existing callers of `POST /v1/chat/completions` must now send `X-Tenant-ID` — breaking change for any direct test scripts (update curl commands / Makefile targets).
- `RouteConfig` fields (`Cache`, `MaxTokens`, `Fallback`) are parsed and propagated but not yet enforced by the gateway stub.

## Revisit when

- Real provider routing lands in `gateway.Service.Complete` — start using `RouteID` to select provider and model.
- `RouteConfig.Cache` and `MaxTokens` need to be enforced.
- Auth tokens or API keys are added per-tenant (extend `TenantConfig`).
- Rate limiting middleware is added (reads `tenant_id` from context).

## Amendments

### Amended by [ADR 0005](0005-api-surfaces.md)

- Middleware registration moved from `router.Group("v1/chat")` to `router.Group("v1")` so `POST /v1/responses` shares the same tenant/route chain.
- `X-Tenant-ID` is now required on **both** chat and responses endpoints (was chat-only at ADR 0004 acceptance).

### Amended by [ADR 0006](0006-provider-integration-v1.md) — Provider integration v1 (week 03)

| Original decision | Current state |
|-------------------|---------------|
| `RouteConfig{Primary, Fallback, Cache, MaxTokens int}` | **Extended** — `provider`, param configs (`max_tokens`, `temperature`, etc.), `stop_sequences`, `reasoning_effort`; `MaxTokens` is now `*IntParamConfig` |
| `RouteConfig` fields parsed, not enforced | **Partially enforced** — params validated/merged at runtime via `validator.ValidateAndMerge`; `Cache` and `Fallback` still not enforced |
| `TenantConfig` has routes only | **Extended** — `provider_keys` map with `api_key_env` + optional `base_url` per provider |
| Gateway ignores `TenantID` / `RouteID` | **Done** — gateway uses both to look up route, credentials, and provider |
| Startup `Validate()` checks default_route keys | **Extended** — also validates `provider`, `primary`, `provider_keys` per route |

`config.ResolveKeys(cfg)` in `app.New` resolves env-referenced API keys for enabled tenants. Missing env var → startup failure.

**Still open:** `RouteConfig.Cache`, `Fallback` execution, per-tenant auth tokens, rate limiting.
