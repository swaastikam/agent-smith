# ADR 0006 — Provider Integration v1 (OpenAI + Anthropic)

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Question | Answer |
|---|----------|----------|--------|
| **1** | **Problem** | What exact gap or pain are we solving? | [ADR 0003](0003-chat-completions-stub.md) left `gateway.Complete` as a fixed stub. Tenants need real model responses from configured providers with per-route parameter policy. |
| **2** | **Design** | What options did we consider? | Common `Provider` interface + registry; per-route param bounds in YAML; env-referenced credentials resolved at startup; `validator.ValidateAndMerge` before dispatch; handler maps errors to 400/502/500. |
| **3** | **API / Contract** | What new types, endpoints, and config keys exist? | Extended `ChatCompletionRequest`/`Response`; `internal/provider/*`, `internal/validator`; `provider_keys`, route `provider`, param configs; `ResolveKeys()`. `stream: true` → 400. See contract below. |
| **4** | **Impact** | What breaks if we merge? | `gateway.New` signature changes (registry + resolved config). `app.New` fails if provider env vars missing. `RouteConfig.MaxTokens` is now a param config object, not a plain int. `configs/dev.yaml` must include `provider` + `provider_keys` per route. |
| **5** | **Evidence** | How do we know it works? | Unit tests: validator, config.ResolveKeys, openai/anthropic httptest clients, gateway mock provider. Integration: stream rejection, validation 400, provider 502, usage in 200. |

## Context

[ADR 0004](0004-tenant-route-resolution.md) established tenant identity and route selection. With `RouteID` and `RouteConfig` on context, the gateway can select a provider and model. Week 03 replaces the stub with real HTTP calls to OpenAI and Anthropic behind a shared interface.

## Decision

### 1. Provider interface + registry

```go
type Provider interface {
    Name() string
    SupportedModels() []string
    Complete(ctx context.Context, req CompletionRequest) (*CompletionResponse, error)
    Stream(ctx context.Context, req CompletionRequest) (*StreamResponse, error)
}
```

`internal/provider/registry.go` registers implementations by `Name()` (`"openai"`, `"anthropic"`). `app.New` builds the registry and passes it to `gateway.New`.

### 2. Credentials via environment variables

```yaml
tenants:
  acme:
    provider_keys:
      openai:
        api_key_env: "ACME_OPENAI_KEY"
        base_url: "https://api.openai.com/v1"
```

`config.ResolveKeys(cfg)` reads env vars for enabled tenants at startup. Missing var → process exit. Keys never logged (`ResolvedProviderKey.String()` → `[REDACTED]`).

### 3. Per-route provider + parameter policy

Each route declares:

- `provider` — registry lookup key
- `primary` — model name sent to provider (overrides client `model`)
- Optional param configs: `max_tokens`, `temperature`, `top_p`, `top_k`, penalties, `reasoning_effort`, `stop_sequences`

`config.Validate()` ensures every enabled route has `provider`, `primary`, and a matching `provider_keys` entry.

### 4. Validator: reject on bounds, apply defaults

`validator.ValidateAndMerge(normalized.ChatRequest, RouteConfig)` returns `provider.CompletionRequest` with:

- Model always `route.primary`
- Client params validated against route bounds (400 on violation, no clamping)
- Route defaults applied when client omits a param

### 5. Gateway rewrite

`gateway.Service.Complete`:

1. Look up tenant + route in `ResolvedConfig`
2. `ValidateAndMerge`
3. Attach credentials from `tenant.ProviderKeys[route.Provider]`
4. `registry.Get(route.Provider).Complete`
5. Map to `normalized.ChatResponse` (content, model, stop reason, token counts)

### 6. Handler updates

- `stream: true` → 400 before gateway (streaming deferred)
- Map all in-scope optional fields into `normalized.ChatRequest`
- Success response includes `model` and `usage`
- `ValidationError` → 400; `ProviderError` → 502

### 7. Provider-specific mapping

| Param | OpenAI | Anthropic |
|-------|:------:|:---------:|
| max_tokens | sent | sent (default 1024 if nil) |
| top_k | **dropped** | sent |
| presence/frequency penalty | sent | **dropped** |
| reasoning_effort | sent | **dropped** |
| stop | `stop` | `stop_sequences` |
| system messages | passed through | extracted to `system` field |

### API / Contract

**Request** (extended OpenAI shape):

```json
{
  "model": "gpt-4o",
  "messages": [{"role": "user", "content": "hello"}],
  "temperature": 0.7,
  "max_tokens": 512,
  "stream": false
}
```

**Response** (extended):

```json
{
  "id": "chatcmpl_<request-id>",
  "object": "chat.completion",
  "model": "gpt-4o",
  "choices": [{
    "index": 0,
    "message": {"role": "assistant", "content": "..."},
    "finish_reason": "stop"
  }],
  "usage": {
    "prompt_tokens": 10,
    "completion_tokens": 5,
    "total_tokens": 15
  }
}
```

| Condition | Status | `error.type` |
|-----------|--------|--------------|
| `stream: true` | 400 | `invalid_request_error` |
| Param out of bounds | 400 | `invalid_request_error` |
| Provider upstream failure | 502 | `provider_error` |
| Gateway internal error | 500 | `internal_error` |

## Alternatives considered

1. **Handler calls provider directly**
   - Skips gateway seam; duplicates validation when gRPC arrives. Rejected.

2. **API keys in YAML**
   - Simple for dev, unsafe for production. Rejected — env vars with fail-fast resolution.

3. **Clamp out-of-range params instead of rejecting**
   - Hides caller mistakes. Rejected — explicit 400 per spec.

4. **Ignore `stream: true` and return 200 JSON**
   - Surprises clients expecting SSE. Rejected — explicit 400 until streaming lands.

## Consequences

Good:

- Real OpenAI and Anthropic responses through the same OpenAI-compatible surface.
- Per-tenant, per-route parameter policy enforced centrally.
- Provider additions require only a new `Provider` implementation + registry registration.
- Credentials never touch logs or YAML.

Bad:

- Startup requires all provider env vars for enabled tenants (no lazy resolution).
- `RouteConfig.Fallback` still parsed but not executed.
- `stream: true` rejected — clients must wait for SSE story.
- `Min/Max == 0` means "unbounded" — ambiguous for params whose valid minimum is `0`.

## Revisit when

- SSE / streaming support — **done** (week 05; see Amendments)
- Fallback model execution on provider failure
- Response caching (`RouteConfig.Cache`)
- Secret manager instead of env vars
- Tool calling and multimodal content

---

## Amendments

Records later changes without rewriting the Decision above.

### Amended — Azure OpenAI provider

- Third built-in registry name: `azure_openai` ([week-03-azure-openai.md](../learning/week-03-azure-openai.md)).
- `ProviderKeyConfig` gains optional `api_version` (YAML `api_version`); plumbed via `CompletionRequest.APIVersion` from gateway.
- Azure uses deployment URL (`/openai/deployments/{deployment}/chat/completions?api-version=`) and `api-key` header — not Bearer auth on `/v1/chat/completions`.
- `catalog.NewRegistry` registers openai, anthropic, and azure_openai.
- Evidence: `go test ./internal/provider/azureopenai/...`; `go test ./internal/provider/catalog/...`.

**Current provider list:** [docs/overview.md](../overview.md).

### Amended — Streaming + audit skeleton (week 05)

**Status:** Accepted (extends provider and handler contracts).

| Prior decision | Current state |
|----------------|---------------|
| `stream: true` → 400 before gateway | `stream: true` on chat completions → SSE passthrough via `gateway.CompleteStream` |
| `Stream` returns `ErrStreamNotImplemented` | OpenAI, Anthropic, Azure OpenAI implement `Stream` via `httpx.DoStream` |
| Empty `StreamResponse` | `StreamResponse{Body, Header, Provider, Model}` |
| No usage presence signal | `CompletionResponse.UsagePresent` for non-streaming `usage_reconciled` |
| No audit events | `internal/audit` — Zap `LogLogger` with lifecycle events |

**Handler streaming contract:**

- SSE headers: `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `Connection: keep-alive`, `X-Accel-Buffering: no`
- Write deadline cleared for SSE path (server `WriteTimeout: 30s` otherwise applies)
- OpenAI/Azure inject `stream_options.include_usage` for provider-reported stream usage
- Anthropic streams provider-native SSE (no OpenAI chunk normalization)
- `stream: true` + `tools` → 400

**Gateway:** `gateway.New(registry, resolved, audit.Logger)`; shared `resolveCompletion` for `Complete` and `CompleteStream`.

 `go test ./...`; `make curl-stream`.
