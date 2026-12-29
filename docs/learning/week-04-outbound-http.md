# Week 04 — Centralized outbound HTTP (httpx + catalog)

> **Frozen snapshot** of the outbound HTTP refactor milestone. For current architecture, see [overview.md](../overview.md). For decisions, see [ADR 0007](../adr/0007-outbound-http-client.md).

---

## Problem we were solving

Week 03 put real HTTP inside each provider (`openai`, `anthropic`). Both duplicated the same stdlib sequence:

- private `*http.Client{Timeout: 60s}`
- `json.Marshal` → `NewRequestWithContext` → set headers → `Do` → `ReadAll`
- non-200 → parse provider error JSON → `ProviderError`

That worked, but duplicated transport concerns and had no shared config seam for timeouts, connection pooling, or future observability.

---

## Options we considered

| Option | Why we rejected or deferred it |
|--------|-------------------------------|
| **Status quo** (per-provider HTTP) | Duplication grows with every new provider |
| **Resty v2 singleton** (express-tracking pattern) | Shared client mutated per request (`SetTimeout` on singleton) — concurrency hazard; no first-class context in prior art |
| **God-object API** (`httpClient.Complete(ctx, "openai", req)`) | Moves provider routing into HTTP layer — fake centralization |
| **Gateway owns outbound HTTP** | Gateway should dispatch, not know upstream protocol details |
| **Per-provider default clients** (`New(nil)`) | Weakens shared transport/config; fine for tests only |
| **stdlib + thin `internal/httpx`** | **Chosen** — minimal deps, context-native, SSE-ready via `DoStream` |

---

## Design invariant

> The HTTP executor knows **how** to send a request. It does not know **why** the request exists.

```
app.go          → builds one httpx.Client (transport config from YAML)
catalog         → wires providers with that executor
provider        → builds URL, headers, JSON, Meta; parses response/error JSON
httpx           → executes request; returns status + body bytes
```

Provider-owned: `defaultBaseURL`, paths, auth header shape, JSON DTOs, `ProviderError` mapping.

Executor-owned: timeout defaults, connection pool, request execution, body read, transport errors, debug logging (with redaction).

---

## What we built

| Artifact | Why it exists |
|----------|---------------|
| `internal/httpx` | Shared outbound executor: `Doer`, `Client`, `Request`, `Response`, `DoStream`, `Meta` |
| `internal/httpx/log.go` | Debug outbound logs (`provider`, `request_id`, `url_host`, `status`, `duration_ms`) — never auth headers |
| `internal/provider/catalog` | `NewRegistry(Dependencies{HTTP})` — production provider assembly without import cycles |
| `internal/config` — `HTTPClientConfig` | `http_client` block in YAML (timeout, pool settings) |
| `internal/app/app.go` | Builds `httpx.NewFromConfig`, calls `catalog.NewRegistry`; no direct openai/anthropic imports |
| Provider updates | `httpx.Do` replaces duplicated stdlib; `Meta{Provider, RequestID}` on each outbound call |
| [ADR 0007](../adr/0007-outbound-http-client.md) | Documents stdlib choice, catalog wiring, Meta rules |

---

## Composition flow (this milestone)

```mermaid
flowchart LR
  app[app.New] --> http[httpx.NewFromConfig]
  app --> cat[catalog.NewRegistry]
  cat --> reg[provider.Registry]
  app --> gw[gateway.New]
  gw --> prov[provider.Complete]
  prov --> httpxDo[httpx.Do]
  httpxDo --> upstream[OpenAI / Anthropic APIs]
```

Week 03 registered providers directly in `app.go` — that snapshot remains valid in [week-03.md](week-03.md).

---

## httpx.Meta

Providers attach observability labels only:

```go
Meta: httpx.Meta{
    Provider:  "openai",
    RequestID: req.RequestID,
}
```

Rules we enforced:

- Meta is **never** copied onto the wire
- Meta must **not** change timeout, routing, or retry behavior
- httpx consumes Meta only for debug logging

---

## What we explicitly deferred

- OpenTelemetry / metrics `RoundTripper`
- Retries on 429 (needs `Retry-After` policy)
- Per-provider HTTP client overrides
- Lazy provider factory registry
- SSE via `DoStream` (API exists; providers still use buffered `Do`)

---

## Verify locally

Same as week 03 — outbound refactor is wiring-only; curl examples unchanged. See [overview.md](../overview.md#running-locally).

Run tests:

```bash
go test ./internal/httpx/...
go test ./internal/provider/catalog/...
go test ./...
```

At `logger.level: debug`, outbound calls log `provider`, `request_id`, and `url_host` without credentials.

---

## Amendment — httpx hardening (post-milestone)

After the initial outbound HTTP milestone:

- `httpx.Config` struct replaces positional `NewFromConfig(...)`; `httpx.New()` uses the same transport defaults as production.
- `Do` caps buffered responses at 16 MiB (`ErrResponseTooLarge`); `DoStream` unchanged.
- `Request.Timeout` for per-call overrides when parent ctx has no deadline.
- Invalid `http_client` duration strings fail at startup (`HTTPClientConfig.Validate`).
- Inbound `WriteTimeout` reverted to 30s (SSE will revisit separately).
- Retries still deferred.

---

## Amendment — retry policy (post-hardening)

- `RetryPolicy` interface with `NoRetry()` (default) and `DefaultLLMRetry()` for LLM upstream calls.
- `httpx.Do` retry loop; `DoStream` retries transport errors only.
- Providers opt in via `Request.Retry`; catalog wires `DefaultLLMRetry()` for all built-in providers (openai, anthropic, azure_openai).
- See [week-04-retry-policy.md](week-04-retry-policy.md).

---

## Reading order

1. [overview.md](../overview.md) — current architecture
2. [week-03.md](week-03.md) — provider integration v1 (prior milestone)
3. [ADR 0007](../adr/0007-outbound-http-client.md) — decision record + amendments
