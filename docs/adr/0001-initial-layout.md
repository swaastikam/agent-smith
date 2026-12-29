# ADR 0001 — Initial Project Layout

## Status

Accepted

## Context

Agent Smith (agent-smith) starts as a single Go gateway service. The MVP exposes HTTP/SSE first, but future versions may expose gRPC and WebSocket. We need a layout that supports future protocols without duplicating gateway logic.

## Decision

Use `cmd/gateway` as the binary entrypoint.

Use `internal/app` as the composition root.

Use `internal/transport/http` for HTTP-specific routing, handlers, middleware, status codes, and SSE behavior.

Use `internal/protocol/openai` for OpenAI-compatible request/response structs.

Use `internal/protocol/normalized` for internal gateway request/response envelopes.

Use `internal/config` for YAML-driven runtime configuration.

Use `internal/gateway` for the core gateway service that future transports will call.

Runtime bootstrap (logging, HTTP middleware, graceful shutdown) is documented in [ADR 0002](0002-initial-bootstrap.md).

## Why

HTTP is the first transport, not the whole architecture. Future gRPC or WebSocket transports should map into the same normalized request envelope and call the same gateway core.

This keeps the design DRY and prevents separate HTTP-gateway and gRPC-gateway implementations.

## Alternatives considered

1. Put everything under `internal/server`
    - Simpler at first, but encourages HTTP-specific logic to become the core architecture.

2. Use OpenAI structs as the internal model
    - Faster initially, but makes Anthropic, gRPC, and future protocols harder.

3. Create folders for every future component now
    - Looks architected, but creates empty abstractions and fake progress.

## Consequences

Good:
- gRPC and WebSocket can be added later as new transports.
- Core gateway logic remains protocol-independent.
- Request normalization is explicit from the beginning.

Bad:
- Week 1 has one extra mapping step.
- Slightly more files than a single `server.go`.

## Revisit when

We add the first non-HTTP transport or Anthropic-native adapter.

---

## Amendment — Provider integration v1 (week 03)

**Status:** Extended by [ADR 0006](0006-provider-integration-v1.md).

### New packages (fit existing layout)

| Package | Role | Why not in `gateway/` |
|---------|------|----------------------|
| `internal/provider` | Provider interface, registry, OpenAI + Anthropic HTTP clients | Multiple provider implementations; gateway dispatches, does not own HTTP client details |
| `internal/validator` | Param bounds and defaults before provider dispatch | Pure logic with no HTTP or provider imports; testable in isolation |

Transports still map to `normalized` types and call `gateway.Service.Complete`. Providers are wired in `internal/app` (composition root), not in HTTP handlers — consistent with the original decision.

---

## Amendment — Centralized outbound HTTP (week 04)

**Status:** Extended by [ADR 0007](0007-outbound-http-client.md).

### Additional packages

| Package | Role | Why not in `gateway/` or `provider/` |
|---------|------|--------------------------------------|
| `internal/httpx` | Shared outbound HTTP executor (transport, pooling, debug logs) | Providers and future callers share one transport layer; not inbound HTTP |
| `internal/provider/catalog` | Production provider assembly (`openai`, `anthropic` + shared `httpx.Doer`) | Avoids import cycle if `internal/provider` imported concrete providers |

`app.go` builds `httpx.Client`; `catalog.NewRegistry` registers providers. Gateway still dispatches via `provider.Registry`.