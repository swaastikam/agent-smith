# Week 02.5 — OpenAI Responses API Adapter

This document covers the **Responses API inbound adapter** added alongside Chat Completions. See [ADR 0005](../adr/0005-api-surfaces.md) for the dual-surface policy.

## What we built

| Artifact | Purpose |
|----------|---------|
| [`internal/protocol/openai/responses_types.go`](../../internal/protocol/openai/responses_types.go) | Responses request/response and item types |
| [`internal/protocol/openai/responses_mapper.go`](../../internal/protocol/openai/responses_mapper.go) | Validate + map Responses ↔ normalized |
| [`internal/transport/http/responses_handler.go`](../../internal/transport/http/responses_handler.go) | `POST /v1/responses` handler |
| [`testdata/openai/responses_*.json`](../../testdata/openai/) | Fixtures for basic, invalid, tool, and input items |
| [`internal/transport/http/responses_handler_test.go`](../../internal/transport/http/responses_handler_test.go) | Contract httptest coverage |
| [`scripts/sdk_responses_smoke.py`](../../scripts/sdk_responses_smoke.py) | Python `client.responses.create` smoke proof |

## Architecture

**Week 2.5 spike (superseded for execution):**

```text
POST /v1/responses → Responses adapter → normalized.ChatRequest → gateway.Complete → Responses JSON
```

**Target state ([ADR 0008](../adr/0008-responses-upstream.md)):**

```text
POST /v1/responses → Responses adapter → normalized.ResponseRequest → gateway.Respond → OpenAI /responses
POST /v1/chat/completions → Chat adapter → normalized.ChatRequest → gateway.Complete
```

Gateway core does not import Responses wire types.

## Mapping (spike scope)

| Responses | Normalized |
|-----------|------------|
| `instructions` | `system` message (prepend) |
| `input` string | `user` message |
| `input[]` message item | message by role |
| `input[]` function_call_output | `tool` message |
| `tools` | normalized tools |

| Normalized | Responses output |
|------------|------------------|
| `Content` | `output[].type = message` |
| `ToolCalls` | `output[].type = function_call` |

## Deferred

- `stream: true` (returns 400)
- `store`, `previous_response_id`
- Built-in tools, reasoning items

Tool requests on `/v1/responses` share the same `gateway.Complete` path as Chat Completions — provider tool passthrough applies to both surfaces (non-streaming only).

## Fixtures

| File | Purpose |
|------|---------|
| `responses_basic.json` | String `input` |
| `responses_invalid.json` | Empty `input` → 400 |
| `responses_tool_request.json` | `tools` + user input |
| `responses_tool_response.json` | Golden `function_call` output |
| `responses_input_items.json` | Instructions + message + function_call_output |

## Verify locally

```bash
# Terminal 1
make run

# Terminal 2
go test ./internal/transport/http -run TestResponses -v
go test ./internal/protocol/openai -run Responses -v
make curl-responses

# Python SDK (requires: pip install openai)
python3 scripts/sdk_responses_smoke.py
```

## SDK usage

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:8081/v1",
    api_key="dummy",
    default_headers={"X-Tenant-ID": "acme"},
)
resp = client.responses.create(model="gpt-4o", input="hello")
```

Further reading: [week-02-tool-calls.md](week-02-tool-calls.md) (Chat Completions), [week-02.md](week-02.md) (tenant/route).
