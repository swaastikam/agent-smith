# ADR 0002 — Initial Configuration, Logging, and HTTP Bootstrap

## Status

Accepted

## 5×5 Healthy-Change Checklist

| # | Category | Questions we must answer before we merge | Answer |
|---|----------|------------------------------------------|--------|
| **1** | **Problem** | *What exact gap or pain are we solving?* Link to roadmap item / ADR / bug. | We need runtime-tunable server and logging parameters without recompiling or exporting many env-vars. Week-1 goal: load a config file and run the gateway locally (or in Docker). |
| **2** | **Design** | *What options did we consider?* Why is the chosen approach better for **today** and **extensible for tomorrow**? Trade-offs? | Value-field YAML config with post-unmarshal defaults; Zap JSON logging in `internal/logger`; Gin middleware stack (request ID, access log, recovery); `internal/app` as composition root; thin `main.go` with signal-based graceful shutdown. |
| **3** | **API / Contract** | *What new types, funcs, endpoints, files, or config keys exist after this change?* Provide signatures & examples. | `config.LoadConfig(path string) (Config, error)`; `Config{App, Server, Logger}`; `config.DefaultConfigPath`; `CONFIG_PATH` env (default `configs/dev.yaml`); `tools/configvar` for Makefile/scripts; `GET /v1/check/health` returns `{"status":"ok","service":"agent-smith"}`. See contract table below. |
| **4** | **Impact** | *What breaks if we merge?* Migration steps, config changes, perf/latency delta, security/privacy risk. | `internal/observability` renamed to `internal/logger`; HTTP package renamed to `httptransport`; server timeouts are hardcoded in `app.New` (config-driven later). No DB or provider integrations yet. |
| **5** | **Evidence** | *How do we know it works?* Unit/integration test names, `curl` examples, CI job URL. | `make curl-health` (reads port from config via `tools/configvar`); `go test ./...` when tests land. |

## Context

[ADR 0001](0001-initial-layout.md) defines folder seams for transports, protocol types, and gateway core. Week 1 still needs a **runnable binary**: load config, emit structured logs, serve HTTP with baseline middleware, and shut down cleanly on SIGINT/SIGTERM.

## Decision

1. **Configuration** — YAML file loaded via `config.LoadConfig`, selected by `CONFIG_PATH` (default `configs/dev.yaml`).
2. **Logging** — `internal/logger` initializes Zap with JSON encoding; `environment` selects dev vs prod preset; `level` sets log verbosity.
3. **Composition** — `internal/app.New` wires logger, Gin router, and `http.Server`.
4. **HTTP transport** — `httptransport.NewRouter` registers middleware and `GET /v1/check/health`.
5. **Bootstrap** — `cmd/gateway/main.go` loads config, starts the app in a goroutine, and calls `Shutdown` on signal.

### API / Contract

```go
const DefaultConfigPath = "configs/dev.yaml"

func LoadConfig(path string) (Config, error)

type Config struct {
    App    AppConfig    `yaml:"app"`
    Server ServerConfig `yaml:"server"`
    Logger LoggerConfig `yaml:"logger"`
}

type AppConfig struct {
    Name string `yaml:"name"` // default "agent-smith"
}

type ServerConfig struct {
    Addr string `yaml:"addr"` // default ":8081"
    Mode string `yaml:"mode"` // "debug" | "release" | "prod"
}

type LoggerConfig struct {
    Environment string `yaml:"environment"` // "dev" | "prod"
    Level       string `yaml:"level"`       // "debug" | "info" | "warn" | "error"
}
```

| Env / file | Purpose |
|------------|---------|
| `CONFIG_PATH` | Path to YAML config; defaults to `config.DefaultConfigPath` (`configs/dev.yaml`) |
| `configs/dev.yaml` | Local dev defaults (`app`, `server`, `logger` keys) |
| `tools/configvar` | Prints config values (`base-url`, `port`, `app.name`) for Makefile and scripts |
| `GET /v1/check/health` | Liveness probe; returns `status: ok` |

Example:

```bash
export CONFIG_PATH=configs/dev.yaml
go run ./cmd/gateway
make curl-health
```

## Alternatives considered

1. **Pointer config fields (`*string`, `*int`)**
    - Can distinguish unset vs zero, but adds nil checks everywhere. Rejected for Week 1 — every key has a sane default.

2. **`internal/observability` vs `internal/logger`**
    - `observability` is broader (metrics, tracing later). Chose `logger` now — clearer purpose and shorter imports; can introduce `internal/observability` when metrics/tracing arrive.

3. **`/healthz` vs `/v1/check/health`**
    - `/healthz` is common for k8s. Chose versioned `v1/check/health` to group health under the public API namespace from day one.

4. **Env-var-only configuration**
    - No file needed, but noisy `os.Getenv` spread and harder to run multiple profiles locally.

## Consequences

Good:

- Gateway runs locally by swapping a YAML file.
- Structured JSON logs from day one; ready for OpenTelemetry/Grafana later.
- HTTP concerns (middleware, routes) stay in `internal/transport/http`.
- Graceful shutdown avoids dropped in-flight requests during deploys.

Bad:

- Server timeouts are hardcoded in `app.New` for now.
- Chat HTTP route lives in [ADR 0003](0003-chat-completions-stub.md); provider routing still a stub.
- Config loader must stay in sync with `configs/dev.yaml` key names.

## Revisit when

- Server/shutdown timeouts move into config.
- Chat completions contract changes — see [ADR 0003](0003-chat-completions-stub.md).
- Metrics or tracing justify an `internal/observability` package.
