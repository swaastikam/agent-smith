# agent-smith

Agent Smith is a deterministic LLM traffic control plane: it sits between AI applications/agents and model providers, normalizes requests, applies privacy and policy rules, chooses where requests should go, executes them reliably, and records the truth about cost, latency, quality, and safety.

## Run locally

```bash
export CONFIG_PATH=configs/dev.yaml   # optional; see config.DefaultConfigPath
export ACME_OPENAI_KEY=sk-...
export ACME_ANTHROPIC_KEY=sk-ant-...
export ACME_AZURE_OPENAI_KEY=...      # required for azure route
export DEMO_OPENAI_KEY=sk-...
make run
```

In a second terminal: `make smoke` (health + chat + tool + responses curls), `make curl-stream` (SSE streaming), or run individual `make curl-*` targets.

Build narrative and week-by-week notes: [docs/learning/README.md](docs/learning/README.md).

## Health check

```bash
curl http://localhost:8081/v1/check/health
# {"status":"ok","service":"agent-smith"}
```

## Chat completions

Chat requires `X-Tenant-ID`. `X-Gateway-Route` is optional — omitting it falls back to the tenant's `default_route`, then to `gateway.default_route`.

```bash
# Tenant default route (acme → premium)
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'

# Explicit route
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: standard" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'
```

## Azure OpenAI route

Requires `ACME_AZURE_OPENAI_KEY` and `provider_keys.azure_openai` in config. See [docs/learning/week-03-azure-openai.md](docs/learning/week-03-azure-openai.md).

```bash
make curl-azure
# or:
curl -s http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -H "X-Gateway-Route: azure" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}'
```

Response is OpenAI-shaped. Successful responses include `X-Gateway-Route: <resolved-route>` and `X-Request-ID` headers.

## Streaming chat completions

`stream: true` on `POST /v1/chat/completions` returns Server-Sent Events (SSE) with incremental provider chunks. Use `curl -N` so output is not buffered.

```bash
# Terminal 1
export ACME_OPENAI_KEY=sk-...
export ACME_ANTHROPIC_KEY=sk-ant-...
make run

# Terminal 2 — OpenAI route (acme default → premium)
curl -N http://localhost:8081/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Tenant-ID: acme" \
  -d '{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"stream":true}'

# Or
make curl-stream
```

**Anthropic routes** (`X-Gateway-Route: haiku`) stream provider-native SSE events — not OpenAI-compatible chunks. Use an Anthropic SDK or raw SSE client for those routes.

**Not supported:** `stream: true` with `tools` (returns 400). `/v1/responses` streaming is also not supported yet.

Lifecycle audit events (`request_started`, `provider_request_started`, `stream_completed` / `stream_aborted`, `usage_reconciled`) are logged at `info` with `"audit": true`. See [docs/overview.md](docs/overview.md#observability) and [docs/learning/week-05-streaming-audit.md](docs/learning/week-05-streaming-audit.md).

Tool-call passthrough (`tools`, `tool_calls`, `function.arguments` as JSON string) is documented in [docs/learning/week-02-tool-calls.md](docs/learning/week-02-tool-calls.md). Fixtures live under `testdata/openai/`.

```bash
make curl-tool    # POST tool_call_request.json with tenant header
python3 scripts/sdk_smoke.py   # requires: pip install openai
```

## Responses API

OpenAI Responses adapter (`POST /v1/responses`) maps to the same normalized gateway core. See [docs/learning/week-02-responses.md](docs/learning/week-02-responses.md) and [ADR 0005](docs/adr/0005-api-surfaces.md).

```bash
make curl-responses
python3 scripts/sdk_responses_smoke.py   # requires: pip install openai
```

See [docs/adr/0004-tenant-route-resolution.md](docs/adr/0004-tenant-route-resolution.md) for tenant/route design.

## Configuration

| Key | Example | Purpose |
|-----|---------|---------|
| `app.name` | `agent-smith` | Service identifier (health JSON, logs) |
| `server.addr` | `:8081` | Listen address (local dev default) |
| `server.mode` | `debug` | Gin mode (`debug` / `release` / `prod`) |
| `logger.environment` | `dev` | Zap preset (`dev` → development, `prod` → production JSON) |
| `logger.level` | `debug` | Log level |
| `gateway.default_route` | `standard` | Fallback route ID when tenant has no `default_route` |
| `http_client.timeout` | `60s` | Outbound HTTP timeout (see [overview](docs/overview.md)) |
| `tenants.<id>.enabled` | `true` | Whether this tenant is active |
| `tenants.<id>.default_route` | `premium` | Per-tenant fallback route (overrides gateway default) |
| `tenants.<id>.provider_keys.<provider>` | — | Per-provider `api_key_env`, optional `base_url`, `api_version` (Azure) |
| `tenants.<id>.routes.<id>` | — | Route with `provider`, `primary`, param configs (`max_tokens`, `temperature`, etc.) |

See [configs/dev.yaml](configs/dev.yaml) for a full example (`acme` has four routes; `demo` has one).
