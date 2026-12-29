# ADR 0005 — API Surfaces: Chat Completions vs Responses

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Questions we must answer before we merge | Answer |
|---|----------|------------------------------------------|--------|
| **1** | **Problem** | *What exact gap or pain are we solving?* | OpenAI recommends Responses for new apps; our gateway must not be locked to Chat Completions only. Clients using `client.responses.create` need a compatible inbound surface. |
| **2** | **Design** | *What options did we consider?* | (A) Chat Completions only — rejected (legacy corner). (B) Responses only — rejected (breaks existing SDK `chat.completions` clients). (C) Dual adapters → same normalized envelope — **chosen**. |
| **3** | **API / Contract** | *What new types, funcs, endpoints exist?* | `POST /v1/responses`; `internal/protocol/openai/responses_types.go`; `responses_mapper.go`; handler `Responses`. See [week-02-responses.md](../learning/week-02-responses.md). |
| **4** | **Impact** | *What breaks if we merge?* | Route group refactored from `v1/chat` to `v1` for shared middleware; path `/v1/chat/completions` unchanged. No gateway core changes. |
| **5** | **Evidence** | *How do we know it works?* | `go test ./internal/protocol/openai -run Responses`; `go test ./internal/transport/http -run Responses`; `scripts/sdk_responses_smoke.py`. |

## Context

[ADR 0001](0001-initial-layout.md) defines protocol seams: OpenAI types at the HTTP boundary, normalized envelope internally, gateway core independent of transport.

[ADR 0003](0003-chat-completions-stub.md) implements the first OpenAI adapter (`POST /v1/chat/completions`) for drop-in `base_url` compatibility.

Amends routing scope in [ADR 0003](0003-chat-completions-stub.md) and middleware registration in [ADR 0004](0004-tenant-route-resolution.md) — see their Amendments sections.

OpenAI's current guidance recommends the [Responses API](https://platform.openai.com/docs/guides/migrate-to-responses) for new text-generation apps. Responses uses an **items** model (`input` / `output[]`) rather than Chat Completions' `messages` / `choices[].message`.

We are building a **gateway**, not a new OpenAI app. Adoption friction favors Chat Completions first; strategic direction favors Responses as a second surface.

## Decision

1. **Two OpenAI inbound adapters**, both mapping to `normalized.ChatRequest` / `normalized.ChatResponse`:

   | Surface | Path | SDK entrypoint | Role |
   |---------|------|----------------|------|
   | Chat Completions | `POST /v1/chat/completions` | `client.chat.completions.create` | Compatibility — existing clients change `base_url` only |
   | Responses | `POST /v1/responses` | `client.responses.create` | Future-facing OpenAI adapter |

2. **Gateway core** (`internal/gateway`) must not depend on either external API shape.

3. **Week 2.5 spike scope** (this ADR): text input/output, `function_call` output items, tool definitions. Deferred: streaming, `store`, `previous_response_id`, built-in tools, reasoning items.

4. **Week 4 streaming** should introduce internal typed stream events so both Chat SSE and Responses stream events can be adapters — not Chat-only SSE.

## Mapping model

```text
Responses instructions     → normalized system message (prepend)
Responses input string     → normalized user message
Responses input[] items    → normalized messages (message, function_call_output)
Responses tools            → normalized tools (same as chat adapter)

normalized Content         → Responses output message item
normalized ToolCalls       → Responses output function_call items
```

## Alternatives considered

1. **Migrate entirely to Responses, deprecate Chat Completions**
   - Breaks existing SDK clients; too aggressive for a compatibility gateway.

2. **Use Chat Completions as the internal model forever**
   - Forces awkward translation for reasoning models and Responses-only features later.

3. **Rename normalized to item-based model now**
   - Premature; message-shaped normalized is sufficient while adapters own translation.

## Consequences

Good:

- Existing Chat Completions clients keep working.
- Responses clients can adopt without waiting for provider executor.
- Clear pattern for Anthropic `/v1/messages` adapter later.

Bad:

- Two OpenAI adapters to maintain until shared mapper utilities emerge.
- Normalized model is still message-centric; reasoning items need a future envelope extension.

## Revisit when

- Week 3 provider executor (upstream may use chat or responses API per route)
- Week 4 streaming (internal `normalized.StreamEvent`)
- Reasoning model support requires `reasoning` output items

---

## Amendments

### Amended — Responses upstream routing ([ADR 0008](0008-responses-upstream.md))

**Status:** Accepted.

| Prior decision | Current state |
|----------------|---------------|
| Both surfaces map to `ChatRequest` for gateway execution | Responses uses `ResponseRequest` and `gateway.Respond` |
| Deferred real provider upstream | OpenAI/Azure call `/responses` natively; Anthropic/Gemini return 501 on Responses inbound |

Inbound adapters remain separate. Chat Completions path unchanged.
