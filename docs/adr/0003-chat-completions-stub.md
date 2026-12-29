# ADR 0003 — Chat Completions Stub

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Questions we must answer before we merge | Answer |
|---|----------|------------------------------------------|--------|
| **1** | **Problem** | *What exact gap or pain are we solving?* Link to roadmap item / ADR / bug. | Gateway must accept OpenAI chat JSON so existing SDKs can switch by `baseURL` only. |
| **2** | **Design** | *What options did we consider?* Why is the chosen approach better for **today** and **extensible for tomorrow**? Trade-offs? | HTTP handler binds OpenAI structs, maps to `normalized.ChatRequest`, calls `gateway.Service.Complete`, maps back to OpenAI response. Gateway returns a fixed stub string for now. |
| **3** | **API / Contract** | *What new types, funcs, endpoints, files, or config keys exist after this change?* Provide signatures & examples. | `POST /v1/chat/completions`; OpenAI and normalized chat types; `gateway.Service.Complete`. See contract table below. |
| **4** | **Impact** | *What breaks if we merge?* Migration steps, config changes, perf/latency delta, security/privacy risk. | `NewRouter` now takes `config.Config` and `*gateway.Service`; no provider, DB, or streaming yet. `stream: true` is accepted in JSON but not honored. |
| **5** | **Evidence** | *How do we know it works?* Unit/integration test names, `curl` examples, CI job URL. | `make curl-health`; `make curl-chat`; fixture `testdata/openai/basic_chat.json`. |

## Context

[ADR 0001](0001-initial-layout.md) defines protocol seams: OpenAI types at the HTTP boundary, normalized envelope internally, gateway core for business logic. [ADR 0002](0002-initial-bootstrap.md) makes the binary runnable with config, logging, and health. Week 1 next step: expose the first provider-facing endpoint so clients can point an OpenAI SDK at Agent Smith.

## Decision

1. **HTTP route** — `POST /v1/chat/completions` under Gin group `v1/chat`.
2. **Request binding** — `openai.ChatCompletionRequest` via JSON; validate `model`, `messages`, roles, and content.
3. **Normalization** — map to `normalized.ChatRequest`; propagate request ID from middleware.
4. **Gateway seam** — `gateway.Service.Complete(ctx, req)` returns `normalized.ChatResponse` (stub content for now).
5. **Response** — map to `openai.ChatCompletionResponse` with `object: chat.completion` and one choice.

### API / Contract

```
POST /v1/chat/completions
Content-Type: application/json
```

Request (OpenAI-shaped):

```json
{
  "model": "stub",
  "messages": [{"role": "user", "content": "hello"}],
  "stream": false
}
```

Response:

```json
{
  "id": "chatcmpl_<request-id>",
  "object": "chat.completion",
  "choices": [{
    "index": 0,
    "message": {"role": "assistant", "content": "..."},
    "finish_reason": "stop"
  }]
}
```

Core types:

```go
// internal/protocol/openai
type ChatCompletionRequest struct { Model, Messages, Stream }
type ChatCompletionResponse struct { Id, Object, Choices }

// internal/protocol/normalized
type ChatRequest struct { RequestId, Model, Messages, Stream }
type ChatResponse struct { RequestId, Content }

// internal/gateway
func (s *Service) Complete(ctx context.Context, req normalized.ChatRequest) (*normalized.ChatResponse, error)
```

Validation (handler):

- `model` required
- `messages` non-empty
- each message: `role` in `system|user|assistant`, `content` non-empty
- invalid input → 400 with OpenAI-shaped `error` object

Example:

```bash
make run          # terminal 1
make curl-chat    # terminal 2
```

## Alternatives considered

1. **OpenAI structs as internal model**
    - Faster initially, but blocks Anthropic, gRPC, and future protocols (rejected in ADR 0001).

2. **Handler calls provider directly**
    - Skips gateway seam; duplicates logic when gRPC/WebSocket arrive. Rejected.

3. **Unversioned `/chat/completions`**
    - Common in OpenAI API. Chose `v1/chat` group to version the public surface from day one.

## Consequences

Good:

- OpenAI SDKs can target Agent Smith with a base URL change.
- Normalization is explicit; gateway core stays transport-agnostic.
- Request ID flows from middleware into response `id`.

Bad:

- `gateway.Complete` is a stub — no real provider routing.
- Streaming (`stream: true`) is not implemented.
- No auth, rate limits, or redaction yet.

## Amendments

Records later changes without rewriting the Decision above.

### Amended by [ADR 0004](0004-tenant-route-resolution.md)

- Chat route now sits behind `TenantAuth` + `RouteResolution` (initially on `v1/chat` group).
- `normalized.ChatRequest` gains `TenantID`, `RouteID`; `make curl-chat` sends `X-Tenant-ID`.

### Extended by tool-call work ([week-02-tool-calls.md](../learning/week-02-tool-calls.md))

- Tool fields (`tools`, `tool_calls`, `function.arguments` as JSON string).
- Mapping moved to `openai/mapper.go`; gateway stub returns canned `tool_calls` when `tools` present.
- Additional evidence: `make curl-tool`, handler/mapper tests, `scripts/sdk_smoke.py`.

### Routing note ([ADR 0005](0005-api-surfaces.md))

- Gin group refactored from `v1/chat` to shared `v1` for Responses adapter. Path `/v1/chat/completions` unchanged.

**Current contract:** [docs/overview.md](../overview.md).

## Revisit when

- Real provider routing in `gateway.Complete` — **done** (ADR 0006)
- `stream: true` / SSE support — **done** (week 05; see Amendments below)
- Auth, rate limits, and redaction middleware

---

## Amendment — Provider integration v1 (week 03)

**Status:** Partially superseded by [ADR 0006](0006-provider-integration-v1.md).

### What changed

| Original decision | Current state |
|-------------------|---------------|
| `gateway.Complete` returns a fixed stub string | **Done** — dispatches to OpenAI or Anthropic via `provider.Registry` |
| `stream: true` accepted but not honored | **Changed** — `stream: true` now returns **400** until SSE lands |
| Response: `id`, `object`, `choices` only | **Extended** — response now includes `model` and `usage` |
| `normalized.ChatResponse{RequestId, Content}` | **Extended** — adds `Model`, `StopReason`, `InputTokens`, `OutputTokens` |
| Request: `model`, `messages`, `stream` only | **Extended** — optional params: `max_tokens`, `temperature`, `top_p`, `top_k`, penalties, `stop`, `reasoning_effort` |

### Still open from this ADR

- Auth, rate limits, and redaction middleware (unchanged)

### Amended — Streaming chat gateway (week 05)

**Status:** Partially superseded — streaming is now supported on `POST /v1/chat/completions`.

| Prior state | Current state |
|-------------|---------------|
| `stream: true` returns **400** | `stream: true` returns **SSE** (`text/event-stream`) with incremental passthrough |
| Handler rejects streaming before gateway | Handler calls `gateway.CompleteStream`; pre-stream errors still return JSON |
| No audit lifecycle events | `internal/audit` emits `request_started`, `provider_request_started`, `stream_completed` / `stream_aborted`, `usage_reconciled` |

**Still rejected:** `stream: true` with `tools` → 400. `/v1/responses` streaming not supported.

Evidence: `make curl-stream`; `go test ./internal/transport/http/... -run Stream`; [week-05-streaming-audit.md](../learning/week-05-streaming-audit.md).
