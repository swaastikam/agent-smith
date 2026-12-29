# Harden Centralized HTTP Executor

## Summary
Keep the centralized `httpx` executor design, but harden the contract before it spreads: cap buffered responses, unify default/production transport behavior, fail fast on invalid HTTP config, and avoid unrelated inbound timeout changes.

## Key Changes
- Add `httpx.Config` with defaults: timeout, idle pool settings, dial timeout, TLS handshake timeout, expect-continue timeout, and max buffered response bytes.
- Make `httpx.New()` use the same robust default config as production; replace positional `NewFromConfig(...)` with `NewFromConfig(httpx.Config)`.
- In `Do`, replace unbounded `io.ReadAll` with capped read logic. Return an error if the upstream response exceeds the configured buffered limit.
- Keep `DoStream` uncapped and unread; caller owns context lifetime and SSE parsing.
- Add optional `Request.Timeout` for future per-provider/per-request timeout overrides without requiring separate clients.
- Validate `http_client` duration strings in config validation; invalid values should fail startup.
- Revert or separately configure the `WriteTimeout: 120s` change; do not couple it to outbound HTTP.

## Test Plan
- Add `httpx` test for oversized response body returning an error.
- Add `httpx` test proving `New()` zero/default path works with robust defaults.
- Add config validation tests for invalid `http_client.timeout` and `idle_conn_timeout`.
- Keep existing provider httptest suites passing unchanged.
- Run `go test ./...`.

## Assumptions
- Default buffered response cap: `16 MiB`.
- Retries are implemented in a follow-up PR via `RetryPolicy` on `httpx.Do` (`DefaultLLMRetry` wired in catalog for OpenAI/Anthropic).
- Provider-specific protocol mapping remains inside each provider; `httpx` remains provider-agnostic.
