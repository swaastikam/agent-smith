# Week 03 — Provider integration v1 (OpenAI + Anthropic)

## What we built

| Artifact | Why it exists |
|----------|---------------|
| `internal/provider/provider.go` | Common `Provider` interface, `CompletionRequest`/`CompletionResponse`, `ProviderError` |
| `internal/provider/registry.go` | Register and dispatch providers by name (`openai`, `anthropic`) |
| `internal/provider/openai` | Real `POST /chat/completions` client (60s timeout, param mapping) |
| `internal/provider/anthropic` | Real `POST /v1/messages` client (system extraction, required `max_tokens`) |
| `internal/validator/params.go` | `ValidateAndMerge` — bounds, defaults, model override to `route.primary` |
| `internal/config` — extended | `ProviderKeyConfig`, param bounds (`FloatParamConfig`, `IntParamConfig`), `ResolveKeys()`, route `provider` field |
| `internal/gateway/service.go` | Rewritten: validate → attach creds → registry dispatch → map response |
| `internal/protocol/openai` — extended | Optional pointer params on request; `model`, `usage` on response |
| `internal/protocol/normalized` — extended | Client params on request; token counts + `StopReason` on response |
| `internal/app/app.go` | `ResolveKeys` at startup, register providers, wire registry into gateway |
| `configs/dev.yaml` | Per-tenant `provider_keys` (env-referenced), openai + anthropic routes with param configs |
| Tests | Unit (validator, config, providers, gateway) + integration (stream rejection, validation, 502, usage) |

---

## End-to-end flow (updated)

```mermaid
flowchart LR
  client[POST v1/chat/completions] --> tenant[TenantAuth]
  tenant --> route[RouteResolution]
  route --> handler[Handler.ChatCompletions]
  handler --> norm[normalized.ChatRequest\n+ optional params]
  norm --> gw[gateway.Service.Complete]
  gw --> val[validator.ValidateAndMerge]
  val --> reg[provider.Registry]
  reg --> oai[OpenAI]
  reg --> ant[Anthropic]
  oai --> resp[openai.ChatCompletionResponse\n+ usage]
  ant --> resp
```

---

## Tenant-facing request fields (in scope)

Optional params use **pointers** in Go so "omitted" vs "explicit zero" is distinguishable.

| Field | Role in v1 |
|-------|------------|
| `model` | Required in JSON; **routing ignores it** — gateway uses `route.primary` |
| `messages` | Required `{role, content}` (string content only) |
| `stream` | `true` → **400** (`streaming is not supported`) |
| `max_tokens`, `temperature`, `top_p`, `top_k` | Validated/merged against per-route bounds |
| `presence_penalty`, `frequency_penalty` | Validated/merged; dropped for Anthropic |
| `stop` | Mapped to OpenAI `stop` / Anthropic `stop_sequences` |
| `reasoning_effort` | Validated (`low`/`medium`/`high`); OpenAI o-series only |

**Out of scope:** `tools`, `tool_choice`, `response_format`, `n`, `seed`, `logprobs`, `user`, multimodal content blocks.

---

## Tenant-facing response fields

| Field | Source |
|-------|--------|
| `id`, `object` | Gateway-generated |
| `model` | Provider response |
| `choices[0].message.content` | Provider text |
| `choices[0].finish_reason` | Provider stop reason |
| `usage.prompt_tokens` / `completion_tokens` / `total_tokens` | Provider token counts |

Plus trace headers: `X-Request-ID`, `X-Gateway-Route`.

---

## Parameter validation policy

`validator.ValidateAndMerge(req, route)` runs inside `gateway.Service.Complete`:

| Policy | Behaviour |
|--------|-----------|
| Client sends value + route has bounds | Validate; **400** if out of range (no clamping) |
| Client sends value + no bounds | Accept as-is |
| Client omits + route has default | Use route default |
| Client omits + no default | Leave nil (provider decides) |
| Model | Always `route.primary` |

`Min/Max == 0` on a bound means "no bound on that side" (documented ambiguity when valid min is literally `0`).

---

## Provider parameter matrix

| Param | OpenAI | Anthropic |
|-------|:------:|:---------:|
| max_tokens | yes | yes (defaults to 1024 if nil) |
| temperature | yes | yes |
| top_p | yes | yes |
| top_k | dropped | yes |
| presence_penalty | yes | dropped |
| frequency_penalty | yes | dropped |
| stop | yes | yes (`stop_sequences`) |
| reasoning_effort | yes | dropped |

---

## Credentials: env vars, fail fast

Per-tenant `provider_keys` in YAML reference env var names — keys are **never** stored in config files:

```yaml
provider_keys:
  openai:
    api_key_env: "ACME_OPENAI_KEY"
    base_url: "https://api.openai.com/v1"
```

`config.ResolveKeys(cfg)` runs in `app.New`. Missing env var for an **enabled** tenant → startup error. `ResolvedProviderKey.String()` always returns `[REDACTED]`.

---

## Error mapping (handler)

| Error type | Status | `error.type` |
|------------|--------|--------------|
| `validator.ValidationError` | 400 | `invalid_request_error` |
| `provider.ProviderError` | 502 | `provider_error` |
| Other gateway errors | 500 | `internal_error` |

---

## Composition flow (updated)

```mermaid
flowchart LR
  main[cmd/gateway/main] --> config[config.LoadConfig\n+ Validate]
  config --> app[app.New]
  app --> keys[config.ResolveKeys]
  app --> reg[provider.NewRegistry\n+ Register openai/anthropic]
  app --> gw[gateway.New registry, resolved]
  app --> router[httptransport.NewRouter]
  router --> chat["POST /v1/chat/completions\nTenantAuth → RouteResolution → Handler"]
  app --> server[http.Server]
```

---

## Verify locally

```bash
export ACME_OPENAI_KEY=sk-...
export ACME_ANTHROPIC_KEY=sk-ant-...
export DEMO_OPENAI_KEY=sk-...

make run   # terminal 1

# OpenAI route (acme → premium)
curl -si http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: premium" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.7}'

# Anthropic route (acme → haiku)
curl -si http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: haiku" \
  -d '{"model":"claude-3-haiku","messages":[{"role":"user","content":"hello"}]}'
```

**Shell quoting tip:** apostrophes inside a single-quoted `-d '...'` string break the shell. Use a heredoc for messages containing `I'm`:

```bash
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: premium" \
  -d @- <<'EOF'
{"model":"gpt-4o","messages":[{"role":"user","content":"I'm testing the gateway"}]}
EOF
```

---

## Test coverage

| Package | What's covered |
|---------|---------------|
| `internal/validator` | Bounds, defaults, model override, top_k acceptance |
| `internal/config` | `Validate` (provider required), `ResolveKeys` (set/missing/disabled tenant) |
| `internal/provider/openai` | Success, top_k omitted, 429 errors |
| `internal/provider/anthropic` | System extraction, max_tokens default, headers, penalties dropped |
| `internal/gateway` | Success, validation error, provider error, unknown provider |
| `internal/transport/http` | Route resolution (week 02) + stream 400, validation 400, provider 502, usage in 200 |

---

## Explicit non-goals (deferred)

- SSE / `stream: true` support
- Retries and fallback model execution
- Response caching (`RouteConfig.Cache` parsed, not enforced)
- Tool calling, multimodal content, cost recording
- Secret manager integration (env vars only for v1)

---

## Open items

- Server/shutdown timeouts still hardcoded in `app.New`.
- `RouteConfig.Fallback` parsed but not executed on provider failure.
- Per-route timeouts not configurable.
- JSON parse errors still return generic `invalid request body` (could surface bind detail).

Further reading: [ADR 0006](../adr/0006-provider-integration-v1.md), [ADR 0004](../adr/0004-tenant-route-resolution.md) (amendment), [ADR 0003](../adr/0003-chat-completions-stub.md) (amendment), [week-02.md](week-02.md).

## Status

Closed — provider integration v1 milestone (OpenAI + Anthropic).

## Amendments (added in later work)

| When | What changed | Where to read |
|------|--------------|---------------|
| Week 04 | Upstream retry via `DefaultLLMRetry` on provider `httpx.Do` | [week-04-retry-policy.md](week-04-retry-policy.md), [ADR 0007](../adr/0007-outbound-http-client.md) |
| Post week-03 | Azure OpenAI third provider (`azure_openai`) | [week-03-azure-openai.md](week-03-azure-openai.md), [ADR 0006](../adr/0006-provider-integration-v1.md) Amendments |

**Still deferred:** fallback model execution on provider failure (`RouteConfig.Fallback`).

**Current providers + verify:** [overview.md](../overview.md).
