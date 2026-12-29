# Week 04 — Retry policy (httpx follow-up)

> **Frozen snapshot** of the retry/backoff milestone. For current architecture, see [overview.md](../overview.md). For decisions, see [ADR 0007](../adr/0007-outbound-http-client.md).

---

## Problem

Week 04 centralized outbound HTTP (`httpx`) but deferred retries. LLM gateways need conservative retry on rate limits and transient upstream failures without duplicating policy in each provider.

---

## Design

| Layer | Responsibility |
|-------|----------------|
| `httpx` | Attempt loop, sleep/backoff, `Retry-After` parsing, context cancellation, replaying `Body []byte` |
| `RetryPolicy` | Whether to retry and advisory delay |
| Provider | Chooses policy per call via `Request.Retry`; maps final status → `ProviderError` |

**Default:** `NoRetry()` at client level — single attempt unless provider sets policy.

**Built-in `DefaultLLMRetry()`:**

| Condition | Retry? |
|-----------|--------|
| Transport error (no response) | Yes |
| HTTP 429 | Yes — honor `Retry-After` (seconds or HTTP-date) |
| HTTP 502, 503, 504 | Yes — jittered exponential backoff |
| HTTP 500 | No (ambiguous; duplicate cost risk) |
| HTTP 4xx (except 429) | No |
| Context canceled / deadline | No |
| Body read error after headers | No |

Defaults: `MaxAttempts: 3`, `BaseDelay: 500ms`, `MaxDelay: 30s`, full jitter.

---

## Wiring

```go
// catalog registers all built-in providers with DefaultLLMRetry
registry.Register(openai.New(http, openai.WithRetryPolicy(httpx.DefaultLLMRetry())))
registry.Register(anthropic.New(http, anthropic.WithRetryPolicy(httpx.DefaultLLMRetry())))
registry.Register(azureopenai.New(http, azureopenai.WithRetryPolicy(httpx.DefaultLLMRetry())))

// provider passes policy on Complete
p.http.Do(ctx, httpx.Request{..., Retry: p.retryPolicy})
```

`DoStream` retries transport errors only — never after response handoff.

---

## Verify locally

```bash
go test ./internal/httpx/...
go test ./internal/provider/openai/...
go test ./...
```

---

## Reading order

1. [week-04-outbound-http.md](week-04-outbound-http.md) — httpx + catalog milestone
2. [ADR 0007](../adr/0007-outbound-http-client.md) — amendments including retry policy

## Status

Closed — retry policy milestone (httpx follow-up to week-04-outbound-http).
