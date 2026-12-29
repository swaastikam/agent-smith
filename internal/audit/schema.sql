-- Future audit_events table schema (not implemented in this milestone).
CREATE TABLE audit_events (
    id            BIGSERIAL PRIMARY KEY,
    event_type    TEXT        NOT NULL,
    request_id    TEXT        NOT NULL,
    tenant_id     TEXT        NOT NULL,
    route_id      TEXT        NOT NULL,
    provider      TEXT,
    model         TEXT,
    occurred_at   TIMESTAMPTZ NOT NULL,
    duration_ms   BIGINT,
    input_tokens  INT,
    output_tokens INT,
    usage_source  TEXT,
    abort_reason  TEXT
);

CREATE INDEX ON audit_events (tenant_id, occurred_at);
CREATE INDEX ON audit_events (request_id);
