# ADR 0008 — Responses Upstream Routing and Multi-Provider Capabilities

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Question | Answer |
|---|----------|----------|--------|
| **1** | **Problem** | What gap are we solving? | Inbound `POST /v1/responses` was mapped to `normalized.ChatRequest` and upstream `/chat/completions`, losing Responses-native semantics. Multi-provider routes (anthropic, gemini) need explicit capability boundaries. |
| **2** | **Design** | What options did we consider? | (A) Shared `ChatRequest` forever — rejected. (B) Dual envelopes + `gateway.Respond` + optional `ResponsesProvider` — **chosen**. (C) Portkey-style universal Responses adapters for all providers — deferred. |
| **3** | **API / Contract** | What new types and endpoints exist? | `normalized.ResponseRequest` / `ResponseResponse`; `provider.ResponsesProvider`; `gateway.Respond` / `RespondStream`; OpenAI/Azure `Respond` → `/responses`; lifecycle `GET/DELETE /v1/responses/:id`. |
| **4** | **Impact** | What breaks if we merge? | Responses handler no longer calls `gateway.Complete`. Anthropic/Gemini routes return 501 on Responses inbound. Chat Completions path unchanged. |
| **5** | **Evidence** | How do we know it works? | Provider httptest asserts `/responses` URL; gateway capability tests; `scripts/sdk_responses_smoke.py`; Anthropic/Gemini smoke scripts on Chat path. |

## Context

[ADR 0005](0005-api-surfaces.md) added dual OpenAI inbound adapters with a Week 2.5 spike mapping both surfaces to `normalized.ChatRequest`. That was intentional for the inbound contract but deferred upstream routing.

[ADR 0006](0006-provider-integration-v1.md) established `Provider.Complete` / `Stream` against provider-native chat APIs (OpenAI `/chat/completions`, Anthropic `/v1/messages`).

OpenAI recommends the [Responses API](https://platform.openai.com/docs/guides/migrate-to-responses) for new apps. Responses uses an items model with capabilities (state, built-in tools, reasoning items) that do not map 1:1 to Chat Completions upstream.

## Decision

### 1. Dual normalized envelopes

| Surface | Normalized envelope | Gateway method |
|---------|---------------------|----------------|
| Chat Completions | `ChatRequest` / `ChatResponse` | `Complete` / `CompleteStream` |
| Responses | `ResponseRequest` / `ResponseResponse` | `Respond` / `RespondStream` |

Adapters own translation. Gateway core does not import OpenAI Responses wire types.

### 2. Provider capability model

```go
type ResponsesProvider interface {
    Respond(ctx context.Context, req ResponseRequest) (*ResponseResult, error)
    RespondStream(ctx context.Context, req ResponseRequest) (*StreamResponse, error)
}
```

Gateway type-asserts at dispatch. Providers without `ResponsesProvider` return **501** on Responses inbound — no silent Chat fallback.

| Provider | Chat upstream | Responses upstream |
|----------|---------------|-------------------|
| openai | `/chat/completions` | `/responses` |
| azure_openai | `/deployments/{d}/chat/completions` | `/openai/v1/responses` |
| anthropic | `/v1/messages` | not supported |
| gemini | `generateContent` | not supported |

### 3. Cross-provider Responses adapters — deferred

Anthropic and Gemini have no native `/responses` upstream. Building Responses adapters (inbound Responses → Messages/generateContent, synthesize `output[]`, map SSE events, emulate `store`) is a separate product layer (cf. Portkey adapter graph).

**Deferred because:**

- Hides the lesson that inbound surface ≠ upstream API
- Silent Chat fallback causes semantic loss
- State, built-in tools, and reasoning items cannot be faithfully proxied

Code TODOs mark future optional text-only adapters. See `internal/gateway/service.go`.

### 4. Phased rollout

| Phase | Scope |
|-------|-------|
| L1 | Anthropic Chat path end-to-end |
| L2 | Gemini Chat path provider |
| L3 | OpenAI Responses upstream (non-streaming) |
| L4 | Responses streaming (OpenAI SSE passthrough) |
| L5 | `store`, `previous_response_id`, lifecycle routes, Azure Responses |
| L6 | Built-in tools, reasoning items (documented, not implemented) |

## Alternatives considered

1. **Extend `ChatRequest` with surface kind**
   - Smaller diff but leaks Chat semantics into Responses execution.

2. **Auto-fallback Responses → Chat Completions on non-OpenAI routes**
   - Surprises clients expecting Responses output shape; rejected.

3. **Build universal Responses adapters now**
   - Out of scope for learning milestones; deferred with explicit 501.

## Consequences

Good:

- Clean isolation between Chat and Responses execution paths.
- Provider capability is explicit and testable.
- OpenAI Responses clients get real upstream behavior.

Bad:

- Two normalized envelopes to maintain.
- Anthropic/Gemini Responses clients must use Chat Completions or receive 501.

## Revisit when

- Optional text-only Responses→Messages adapter (post L5)
- Built-in tools and reasoning items (L6)
- Internal `normalized.StreamEvent` if gateway must normalize streams across surfaces

## Amendments

Amends [ADR 0005](0005-api-surfaces.md) Decision §1: Responses no longer maps to `ChatRequest` for gateway execution. Inbound spike mapping to `ChatRequest` is superseded by `ResponseRequest` for the `Respond` path.
