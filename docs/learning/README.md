# Learning notes — build timeline

This folder records **what we built and why** at each milestone. For how the system works **today**, see [overview.md](../overview.md).

## Doc types

| Type | Location | Rule |
|------|----------|------|
| **Week notes** | `week-*.md` | Body is a **frozen snapshot** when the week closed. Later changes go in an **Amendments** footer only. |
| **ADRs** | [../adr/](../adr/) | **Decision** section is immutable at acceptance. Cross-milestone changes go in **Amendments** or a new ADR. |
| **Living docs** | [overview.md](../overview.md), [README.md](../../README.md) | Always reflect current code, endpoints, and `make` targets. |

## Timeline

| Milestone | Learning doc | ADR(s) |
|-----------|--------------|--------|
| Week 01 — runnable skeleton | [week-01.md](week-01.md) | [0001](../adr/0001-initial-layout.md), [0002](../adr/0002-initial-bootstrap.md), [0003](../adr/0003-chat-completions-stub.md) |
| Week 02 — tenant auth + route resolution | [week-02.md](week-02.md) | [0004](../adr/0004-tenant-route-resolution.md) |
| Week 02 — tool-call contract | [week-02-tool-calls.md](week-02-tool-calls.md) | amends [0003](../adr/0003-chat-completions-stub.md) |
| Week 02.5 — Responses API adapter | [week-02-responses.md](week-02-responses.md) | [0005](../adr/0005-api-surfaces.md) |
| Week 03 — provider integration v1 | [week-03.md](week-03.md) | [0006](../adr/0006-provider-integration-v1.md) |
| Week 03 — Azure OpenAI provider | [week-03-azure-openai.md](week-03-azure-openai.md) | amends [0006](../adr/0006-provider-integration-v1.md) |
| Week 04 — centralized outbound HTTP | [week-04-outbound-http.md](week-04-outbound-http.md) | [0007](../adr/0007-outbound-http-client.md) |
| Week 04 — retry policy | [week-04-retry-policy.md](week-04-retry-policy.md) | amends [0007](../adr/0007-outbound-http-client.md) |
| Week 05 — streaming + audit skeleton | [week-05-streaming-audit.md](week-05-streaming-audit.md) | amends [0003](../adr/0003-chat-completions-stub.md), [0006](../adr/0006-provider-integration-v1.md), [0007](../adr/0007-outbound-http-client.md) |

## Reading order for newcomers

1. [overview.md](../overview.md) — current architecture and curl examples
2. [week-01.md](week-01.md) → [week-02.md](week-02.md) → [week-03.md](week-03.md) → [week-04-outbound-http.md](week-04-outbound-http.md) — how the gateway grew milestone by milestone
3. Spin-offs as needed: [week-02-tool-calls.md](week-02-tool-calls.md), [week-02-responses.md](week-02-responses.md), [week-03-azure-openai.md](week-03-azure-openai.md), [week-04-retry-policy.md](week-04-retry-policy.md), [week-05-streaming-audit.md](week-05-streaming-audit.md)
4. ADRs for decision rationale and amendment history

> **Week note rule:** each `week-*.md` body is a frozen snapshot when that week closed. New milestones get a new week file — not retroactive edits to prior weeks.
