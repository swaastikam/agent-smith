package audit

import (
	"context"

	"go.uber.org/zap"
)

type Logger interface {
	Record(ctx context.Context, event Event)
}

type LogLogger struct {
	log *zap.Logger
}

func NewLogLogger(log *zap.Logger) *LogLogger {
	if log == nil {
		log = zap.NewNop()
	}
	return &LogLogger{log: log}
}

func (l *LogLogger) Record(_ context.Context, event Event) {
	fields := []zap.Field{
		zap.Bool("audit", true),
		zap.String("event_type", string(event.EventType)),
		zap.String("request_id", event.RequestID),
		zap.String("tenant_id", event.TenantID),
		zap.String("route_id", event.RouteID),
		zap.Time("occurred_at", event.OccurredAt),
	}
	if event.Provider != "" {
		fields = append(fields, zap.String("provider", event.Provider))
	}
	if event.Model != "" {
		fields = append(fields, zap.String("model", event.Model))
	}
	if event.DurationMs > 0 {
		fields = append(fields, zap.Int64("duration_ms", event.DurationMs))
	}
	if event.InputTokens > 0 || event.OutputTokens > 0 || event.UsageSource != "" {
		fields = append(fields,
			zap.Int("input_tokens", event.InputTokens),
			zap.Int("output_tokens", event.OutputTokens),
		)
	}
	if event.UsageSource != "" {
		fields = append(fields, zap.String("usage_source", event.UsageSource))
	}
	if event.AbortReason != "" {
		fields = append(fields, zap.String("abort_reason", event.AbortReason))
	}
	l.log.Info("audit_event", fields...)
}

// NopLogger discards audit events; useful in tests.
type NopLogger struct{}

func (NopLogger) Record(context.Context, Event) {}

// RecordingLogger captures events for test assertions.
type RecordingLogger struct {
	Events []Event
}

func (r *RecordingLogger) Record(_ context.Context, event Event) {
	r.Events = append(r.Events, event)
}
