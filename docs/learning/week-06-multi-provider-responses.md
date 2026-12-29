# Week 06 — Multi-Provider + Responses Upstream

This document covers Anthropic/Gemini Chat-path providers and OpenAI Responses upstream routing. See [ADR 0008](../adr/0008-responses-upstream.md).

## Architecture (target state)

```text
POST /v1/chat/completions → ChatRequest → gateway.Complete → provider.Complete
  openai     → /chat/completions
  anthropic  → /v1/messages
  gemini     → generateContent
  azure      → /deployments/{d}/chat/completions

POST /v1/responses → ResponseRequest → gateway.Respond → ResponsesProvider.Respond
  openai     → /responses
  azure      → /openai/v1/responses
  anthropic  → 501 (no native Responses upstream)
  gemini     → 501
```

## Phase L1 — Anthropic Chat path

| Artifact | Purpose |
|----------|---------|
| `configs/dev.yaml` route `haiku` | `provider: anthropic`, `primary: claude-3-haiku-20240307` |
| `internal/transport/http/anthropic_integration_test.go` | End-to-end route → `/v1/messages` |
| `scripts/sdk_anthropic_smoke.py` | OpenAI SDK chat against haiku route |

```bash
export ACME_ANTHROPIC_KEY=sk-ant-...
go test ./internal/transport/http -run Anthropic -v
python3 scripts/sdk_anthropic_smoke.py
```

Use `X-Tenant-ID: acme` and `X-Gateway-Route: haiku`.

## Phase L2 — Gemini Chat path

| Artifact | Purpose |
|----------|---------|
| `internal/provider/gemini/` | `Complete` / `Stream` → Google Generative Language API |
| `configs/dev.yaml` route `flash` | `provider: gemini` |

```bash
export ACME_GEMINI_KEY=...
go test ./internal/provider/gemini/... -v
python3 scripts/sdk_gemini_smoke.py
```

## Phase L3–L5 — Responses upstream

| Phase | What changes |
|-------|--------------|
| L3 | `gateway.Respond`, OpenAI `/responses`, real `id`/`usage` |
| L4 | `stream: true` SSE passthrough |
| L5 | `store`, `previous_response_id`, `GET/DELETE /v1/responses/:id` |

```bash
go test ./internal/provider/openai -run Respond -v
go test ./internal/gateway -run Respond -v
python3 scripts/sdk_responses_smoke.py
```

## Why no Anthropic/Gemini Responses adapters yet

Responses is OpenAI-native. Adapting it to Messages or Gemini would require synthesizing `output[]` items, streaming event translation, and state emulation — a second product. Non-OpenAI routes return **501** with a clear message. See ADR 0008 and `TODO(responses-adapter)` in gateway code.

## Verify locally

```bash
make test
make curl-anthropic   # after L1
make curl-gemini      # after L2
make curl-responses   # after L3
```
