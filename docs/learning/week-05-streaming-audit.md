# Week 05 — Streaming chat gateway + audit skeleton

> **Frozen snapshot** of the streaming and audit milestone. For current architecture and curl examples, see [overview.md](../overview.md). For decisions, see amendments in [ADR 0003](../adr/0003-chat-completions-stub.md), [ADR 0006](../adr/0006-provider-integration-v1.md), and [ADR 0007](../adr/0007-outbound-http-client.md).

---

## Problem we were solving

`stream: true` on `POST /v1/chat/completions` returned HTTP 400 even though the provider `Stream` interface, empty `StreamResponse`, and `httpx.DoStream` already existed. Clients using OpenAI SDK streaming APIs could not point at Agent-Smith without changing call patterns.

The gateway also had no lifecycle audit trail — only a single `http_request` access log per request, with no provider-call timing, stream completion/abort, or usage reconciliation signal.

---

## What we built

### Track 1 — Streaming gateway

| Component | Change |
|-----------|--------|
| `provider.StreamResponse` | `Body io.ReadCloser`, `Header http.Header`, `Provider`, `Model` |
| `httpx.Doer` | Added `DoStream(ctx, Request) (*http.Response, error)` |
| OpenAI / Anthropic / Azure providers | Real `Stream` implementations via `DoStream`; no SSE parsing in provider code |
| OpenAI / Azure | `stream_options.include_usage: true` for provider-reported usage chunks |
| `gateway.CompleteStream` | Shared `resolveCompletion` with `Complete`; audit `provider_request_started` |
| `handlers.ChatCompletions` | SSE path: headers, write-deadline clear, `audit.CopyStream`, abort mapping |
| Cancellation | `c.Request.Context()` propagated through gateway → `DoStream` |

**Anthropic decision:** provider-native SSE passthrough — no normalization to OpenAI chunk shape.

**Rejected:** `stream: true` with `tools` (400). `/v1/responses` streaming (still 400).

### Track 2 — Audit skeleton

| Component | Change |
|-----------|--------|
| `internal/audit` | `Event` types, `LogLogger` (Zap `info`, `audit: true`), `RecordingLogger` for tests |
| `audit.CopyStream` | Forward SSE bytes, flush per frame, observe usage, emit `usage_reconciled` |
| `CompletionResponse.UsagePresent` | Distinguish `provider_reported` vs `estimated` for non-streaming |
| `internal/audit/schema.sql` | Future `audit_events` table reference (no DB persistence) |

### Audit emit points

| Event | Where |
|-------|-------|
| `request_started` | Handler, after validation |
| `provider_request_started` | Gateway, before `Complete` / `Stream` |
| `request_completed` | Handler, non-streaming success |
| `stream_completed` | Handler, streaming clean EOF |
| `stream_aborted` | Handler, streaming failure/cancel |
| `usage_reconciled` | Reconciler (stream) or handler (non-stream) |

---

## How to run

```bash
# Terminal 1
export ACME_OPENAI_KEY=sk-...
export ACME_ANTHROPIC_KEY=sk-ant-...
make run

# Terminal 2 — health
curl http://localhost:8081/v1/check/health

# Non-streaming chat (unchanged)
make curl-chat

# Streaming chat — use -N so curl does not buffer SSE
make curl-stream
```

Manual streaming example:

```bash
curl -N http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"stream":true}'
```

Anthropic route (native SSE events):

```bash
curl -N http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: haiku" \
  -d '{"model":"claude-3-haiku","messages":[{"role":"user","content":"hello"}],"stream":true}'
```

---

## Evidence

| Test area | Location |
|-----------|----------|
| Provider streaming 2xx / non-2xx | `internal/provider/*/provider_test.go` (`TestStream_*`) |
| OpenAI upstream cancellation | `TestStream_ContextCancellation` |
| Gateway `CompleteStream` | `internal/gateway/stream_test.go` |
| Audit reconciler | `internal/audit/reconciler_test.go` |
| Handler integration | `internal/transport/http/integration_test.go`, `streaming_test.go` |
| Full suite | `go test ./...` |

---

## Explicitly deferred

- `/v1/responses` streaming
- Tool-call streaming
- Per-chunk audit events
- DB-backed audit logger
- Anthropic → OpenAI SSE chunk normalization
- Fallback model streaming

---

## Amendments

*(None yet — add future changes here without editing the body above.)*
