# Week 03 — Azure OpenAI provider

> **Frozen snapshot** of the Azure OpenAI provider milestone. For current architecture, see [overview.md](../overview.md). For decisions, see [ADR 0006](../adr/0006-provider-integration-v1.md) Amendments.

---

## Problem

Week 03 integrated direct OpenAI and Anthropic. Enterprise deployments often use **Azure OpenAI** with a different URL shape, `api-key` auth, deployment names, and `api-version` query parameters — not the public OpenAI `/v1/chat/completions` path.

---

## Design

| Topic | Azure OpenAI | Direct OpenAI (week 03) |
|-------|--------------|-------------------------|
| Registry name | `azure_openai` | `openai` |
| Route `provider` | `azure_openai` | `openai` |
| Model field | **Deployment name** (`route.primary`) | Model ID |
| URL | `{base_url}/openai/deployments/{deployment}/chat/completions?api-version=` | `{base_url}/chat/completions` |
| Auth header | `api-key` | `Authorization: Bearer` |
| Extra config | `provider_keys.azure_openai.api_version` | `base_url` optional |

Gateway still uses the same `Provider` interface and `validator.ValidateAndMerge` — only the Azure adapter differs.

---

## What we built

| Artifact | Purpose |
|----------|---------|
| [`internal/provider/azureopenai/provider.go`](../../internal/provider/azureopenai/provider.go) | Azure deployment URL, `api-key` auth, request/response mapping |
| [`internal/provider/azureopenai/provider_test.go`](../../internal/provider/azureopenai/provider_test.go) | URL path, auth, param omission (`top_k`), error mapping |
| [`internal/config`](../../internal/config/config.go) — `APIVersion` on `ProviderKeyConfig` | Optional `api_version` in YAML |
| [`internal/gateway/service.go`](../../internal/gateway/service.go) | Passes `APIVersion` from resolved credentials to `CompletionRequest` |
| [`internal/provider/catalog/catalog.go`](../../internal/provider/catalog/catalog.go) | Registers `azure_openai` with shared `httpx.Doer` + `DefaultLLMRetry()` |
| [`configs/dev.yaml`](../../configs/dev.yaml) | `acme` tenant: `provider_keys.azure_openai` + `azure` route |

---

## Param mapping

| Param | Sent to Azure? |
|-------|----------------|
| `max_tokens`, `temperature`, `top_p` | Yes |
| `presence_penalty`, `frequency_penalty`, `stop` | Yes |
| `reasoning_effort` | Yes |
| `top_k` | **Dropped** (OpenAI-compatible Azure surface) |

---

## Limitations (v1)

- `SupportedModels()` returns `["gpt-4o"]` only — deployment validation is route/YAML responsibility for now.
- Same streaming/tool limitations as week 03 (no SSE; tool requests still hit gateway stub).

---

## Config example

```yaml
tenants:
  acme:
    provider_keys:
      azure_openai:
        api_key_env: "ACME_AZURE_OPENAI_KEY"
        base_url: "https://your-resource.openai.azure.com"
        api_version: "2024-08-01-preview"
    routes:
      azure:
        provider: "azure_openai"
        primary: "gpt-4o"   # deployment name in Azure
```

---

## Verify locally

```bash
export ACME_AZURE_OPENAI_KEY=...
make run   # terminal 1

# Terminal 2
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: azure" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'
```

Or: `make curl-azure` (requires Azure credentials).

```bash
go test ./internal/provider/azureopenai/...
go test ./internal/provider/catalog/...
```

---

## Reading order

1. [week-03.md](week-03.md) — provider integration v1 (OpenAI + Anthropic)
2. [ADR 0006](../adr/0006-provider-integration-v1.md) — Amendments section
3. [week-04-outbound-http.md](week-04-outbound-http.md) — shared `httpx` executor

## Status

Closed — Azure OpenAI provider milestone.
