# Week 02 — OpenAI Tool-Call Contract

This document covers the **spreadsheet Week 2** deliverable: OpenAI-compatible tool-call passthrough. Tenant/route resolution was pulled forward intentionally; see [week-02.md](week-02.md). For the Responses API adapter, see [week-02-responses.md](week-02-responses.md).

## What we built

| Artifact | Purpose |
|----------|---------|
| [`internal/protocol/openai/types.go`](../../internal/protocol/openai/types.go) | OpenAI request/response types including `tools`, `tool_choice`, `tool_calls` |
| [`internal/protocol/openai/mapper.go`](../../internal/protocol/openai/mapper.go) | Validation + `ToNormalized` / `FromNormalized` mapping |
| [`internal/protocol/normalized/types.go`](../../internal/protocol/normalized/types.go) | Internal envelope with mirrored tool fields |
| [`internal/gateway/service.go`](../../internal/gateway/service.go) | Forwards `tools` through validator → provider; maps provider `tool_calls` back to OpenAI shape |
| [`testdata/openai/*.json`](../../testdata/openai/) | Fixtures for basic, invalid, tool, and parallel tool cases |
| [`internal/transport/http/handlers_test.go`](../../internal/transport/http/handlers_test.go) | Contract-focused httptest coverage |
| [`scripts/sdk_smoke.py`](../../scripts/sdk_smoke.py) | Python OpenAI SDK smoke proof |

## Provider passthrough (non-streaming)

Non-streaming requests with `tools[]` are forwarded to the configured upstream provider (OpenAI, Azure OpenAI, or Anthropic). The gateway never executes tool functions — it relays the model's `tool_calls` request and the client's `tool` result messages.

- OpenAI / Azure OpenAI: `tools`, `tool_choice`, and message `tool_calls`/`tool_call_id` pass through unchanged.
- Anthropic: OpenAI-shaped tools/messages are translated to Anthropic `tools` / `tool_use` / `tool_result` blocks; `tool_use` responses are mapped back to OpenAI `tool_calls`.
- `function.arguments` remains a raw JSON string end-to-end; Anthropic `input` objects are serialized once on the way out.

Streaming + tools still returns 400.

## Critical contract rule

`function.arguments` is a **JSON string**, not a nested object. The gateway must never double-encode it.

## Fixtures

| File | Purpose |
|------|---------|
| `basic_chat.json` | Valid minimal chat |
| `invalid_chat.json` | Empty `messages` → 400 |
| `tool_call_request.json` | `tools` + user message |
| `tool_call_response.json` | Golden single tool_call response |
| `parallel_tool_call_request.json` | Two tools + `parallel_tool_calls: true` |
| `parallel_tool_calls_response.json` | Golden two tool_calls response |

## Verify locally

```bash
# Terminal 1
make run

# Terminal 2 — Go contract tests
go test ./internal/transport/http -run TestHandler -v
go test ./internal/protocol/openai -v

# Python SDK smoke (requires: pip install openai)
python3 scripts/sdk_smoke.py

# Manual tool-call against real OpenAI credentials (requires OPENAI_API_KEY in env)
make curl-tool

# Parallel tool-call fixture
make curl-parallel-tool
```

## SDK usage note

The OpenAI SDK works with a `base_url` change, but **tenant context is required today**:

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:8081/v1",
    api_key="dummy",
    default_headers={"X-Tenant-ID": "acme"},
)
```

API-key → tenant mapping is deferred until auth is implemented.

## Exit criteria (spreadsheet Week 2)

- [x] Valid → 200; invalid JSON → 400; missing messages → 400
- [x] `request_id` in headers and logs
- [x] Tool-call round-trip preserves all fields including `tool_call_id` / `function.arguments`
- [x] `function.arguments` is not double-encoded
- [x] Python OpenAI SDK smoke script documented and runnable

Further reading: [ADR 0003](../adr/0003-chat-completions-stub.md), [week-02.md](week-02.md) (tenant/route).
