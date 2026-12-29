# ADR 0007 — Centralized Outbound HTTP Client

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Question | Answer |
|---|----------|----------|--------|
| **1** | **Problem** | What exact gap or pain are we solving? | [ADR 0006](0006-provider-integration-v1.md) placed outbound HTTP inside each provider with duplicated stdlib boilerplate (client construction, request build, body read, no shared timeout/transport config). |
| **2** | **Design** | What options did we consider? | stdlib `net/http` + thin `internal/httpx`; Resty v2; hashicorp/go-retryablehttp; status quo. Chose stdlib wrapper with injectable `Doer` interface. |
| **3** | **API / Contract** | What new types, endpoints, and config keys exist? | `internal/httpx` (`Client`, `Doer`, `Request`, `Response`, `DoStream`, `Meta`); `internal/provider/catalog`; optional `http_client` block in YAML. `ProviderError` → 502 unchanged. Provider constructors accept `httpx.Doer`. |
| **4** | **Impact** | What breaks if we merge? | `openai.New()` and `anthropic.New()` require `httpx.Doer` (nil falls back to default). `app.New` constructs shared client and uses `catalog.NewRegistry`. No handler or gateway contract changes. |
| **5** | **Evidence** | How do we know it works? | Unit tests: `internal/httpx` (200/429, timeout, cancel, Meta), `internal/provider/catalog`. Existing provider httptest suites unchanged. Full `go test ./...`. |

## Context

OpenAI and Anthropic providers each embed a private `*http.Client{Timeout: 60s}` and repeat the same transport sequence: marshal JSON, `NewRequestWithContext`, set headers, `Do`, `ReadAll`, map non-200 to `ProviderError`. [ADR 0006](0006-provider-integration-v1.md) defers streaming; the outbound layer must not block future SSE via `Provider.Stream`.

Prior art from express-tracking-service uses a Resty singleton mutated per request (`SetRetryCount`, `SetTimeout` on shared client), no `context.Context`, stringly HTTP methods, and untyped `map[string]interface{}` responses — patterns we explicitly reject.

## Decision

### 1. Package: `internal/httpx`

Thin wrapper over stdlib `net/http`:

- `Doer` interface with `Do(ctx, Request) (*Response, error)` for test injection.
- `Do` reads full body for buffered JSON completions.
- `DoStream` returns raw `*http.Response` for future SSE (caller closes body).
- Timeouts applied via `context.WithTimeout` when parent ctx has no deadline.
- Transport failures return wrapped errors; never `ProviderError`.

### 2. Wiring

Single shared `httpx.Client` constructed in `internal/app/app.go` from `http_client` YAML defaults. `internal/provider/catalog` registers all built-in providers with that executor via `catalog.NewRegistry(catalog.Dependencies{HTTP: outbound})`. `app.go` does not import concrete provider packages.

### 3. Provider boundary

Providers keep: JSON DTOs, param mapping, auth headers, non-200 → `ProviderError`, success decode.

Shared layer owns: client/transport, context timeout, execute, read body.

### 4. Config

```yaml
http_client:
  timeout: 60s
  max_idle_conns: 100
  max_idle_conns_per_host: 10
  idle_conn_timeout: 90s
```

Global gateway defaults; per-route timeouts deferred.

## Alternatives considered

1. **Resty v2 singleton**
   - Fluent API and retries, but concurrency hazard when mutating shared client; extra dependency; SSE requires `SetDoNotParseResponse`. Rejected.

2. **hashicorp/go-retryablehttp**
   - Retries not required for v1; LLM 429 needs `Retry-After` policy. Rejected as premature.

3. **Port express-tracking pattern**
   - No context, untyped responses, single-token auth. Rejected.

4. **Status quo**
   - Duplication grows with each provider. Rejected.

## Consequences

Good:

- DRY transport; one place for timeout, connection pool, future tracing `RoundTripper`.
- Context-aware timeouts compose with inbound request cancellation.
- `DoStream` API ready for SSE without redesign.
- No new third-party HTTP dependencies.

Bad:

- Retries and OTel hooks deferred to follow-up work.
- Per-provider timeout overrides not in v1.

## Revisit when

- SSE / streaming support ([ADR 0006](0006-provider-integration-v1.md) revisit list)
- Fallback model execution with retry policy on 429/5xx
- OpenTelemetry or metrics on outbound calls
- Three or more outbound HTTP callers beyond providers

---

## Amendment — Provider catalog + httpx.Meta

**Status:** Accepted (extends wiring and observability).

### Provider catalog

`internal/provider/catalog` constructs and registers all built-in providers. `app.go` builds the shared `httpx.Client` from `http_client` config and passes it via `catalog.Dependencies{HTTP: outbound}`. `app.go` no longer imports concrete provider packages.

Import-cycle rule: `catalog` imports `openai`, `anthropic`, and `provider`; `internal/provider` does not import `catalog`.

### httpx.Meta

`httpx.Request.Meta` carries observability labels (`Provider`, `RequestID`). Providers set Meta when calling `Do`; httpx emits debug-level outbound logs with `provider`, `request_id`, `url_host`, `status`, and `duration_ms`. Meta is never sent on the wire and must not alter timeout, routing, or retry behavior.

### Revisit when (additional)

- OpenTelemetry `RoundTripper` (Meta fields become span attributes)
- Per-provider HTTP client overrides
- Lazy provider factory registry

---

## Amendment — httpx hardening (Config struct, body cap, fail-fast YAML)

**Status:** Accepted (extends transport safety and configuration).

### httpx.Config

`NewFromConfig` now accepts `httpx.Config` instead of positional parameters. `httpx.New()` and `NewFromConfig(DefaultConfig())` share the same transport defaults (dial 30s, TLS 10s, expect-continue 1s). `DefaultConfig()` also sets `MaxResponseBytes` to 16 MiB.

### Buffered response cap

`Do` reads responses through `io.LimitReader` and returns `ErrResponseTooLarge` when the body exceeds `MaxResponseBytes`. `DoStream` is unchanged (no read, no cap).

### Request.Timeout

`httpx.Request.Timeout` optionally overrides the client default for a single `Do` call when the parent context has no deadline.

### Fail-fast YAML

`http_client.timeout` and `http_client.idle_conn_timeout` are validated at startup via `HTTPClientConfig.Validate()`. Invalid duration strings fail `config.Validate()` instead of silently falling back.

Optional `http_client.max_response_bytes` maps to `httpx.Config.MaxResponseBytes`.

### Retries

Still deferred to a follow-up PR. Production was already safe via the prior `NewFromConfig` transport; this change unifies test and `httpx.New()` fallback paths with production defaults.

### Revisit when (additional)

- Inbound SSE server write timeouts (decoupled from outbound `http_client.timeout`)

---

## Amendment — httpx retry policy

**Status:** Accepted (extends outbound resilience for LLM upstream calls).

### RetryPolicy in httpx

Retries live in `internal/httpx`, not hashicorp/go-retryablehttp. `httpx` owns the attempt loop, backoff sleep, context cancellation, and `Retry-After` parsing. `RetryPolicy` decides whether an attempt is retryable.

- `NoRetry()` — default client behavior (`MaxAttempts: 1`)
- `DefaultLLMRetry()` — retries transport errors and HTTP 429/502/503/504 with jittered exponential backoff
- HTTP 500 is **not** retried (ambiguous completion; duplicate token cost risk)
- `Request.Retry` overrides client default; `Meta` does not affect retry behavior

### Provider opt-in

Built-in providers (openai, anthropic, azure_openai) pass `Retry: p.retryPolicy` on `Complete` calls. `catalog.NewRegistry` wires `DefaultLLMRetry()` for all three.

### DoStream

Retries only on transport errors before a response is returned. Never retries after `*http.Response` is handed to the caller.

### Revisit when (additional)

- Per-route retry overrides via YAML `http_client.retry`
- Global client default retry enablement after soak

### Amended — DoStream wired for provider streaming (week 05)

**Status:** Accepted (closes the SSE-ready API from the original decision).

| Prior state | Current state |
|-------------|---------------|
| `DoStream` documented as "future SSE path" | `Doer.DoStream` is part of the provider contract; all built-in providers call it from `Stream` |
| Providers use `Do` only | `Stream` builds streaming request body, calls `DoStream`, returns raw `resp.Body` on 2xx |
| Inbound SSE write timeouts deferred | Handler attempts `http.ResponseController.SetWriteDeadline(time.Time{})` before first SSE byte |

Non-2xx streaming responses: bounded error body read via `provider.ReadStreamErrorBody`, then `ProviderError` (same style as `Complete`).

Evidence: `internal/provider/openai/provider_test.go` (`TestStream_*`); `internal/httpx/client_test.go` (`TestDoStream_*`).
