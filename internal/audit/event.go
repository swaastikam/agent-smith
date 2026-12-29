package audit

import "time"

type EventType string

const (
	EventRequestStarted         EventType = "request_started"
	EventProviderRequestStarted EventType = "provider_request_started"
	EventRequestCompleted       EventType = "request_completed"
	EventStreamCompleted        EventType = "stream_completed"
	EventStreamAborted          EventType = "stream_aborted"
	EventUsageReconciled        EventType = "usage_reconciled"
)

const (
	UsageSourceProviderReported = "provider_reported"
	UsageSourceEstimated        = "estimated"
)

const (
	AbortReasonClientDisconnect = "client_disconnect"
	AbortReasonContextCanceled  = "context_canceled"
	AbortReasonProviderError    = "provider_error"
)

type Event struct {
	EventType  EventType
	RequestID  string
	TenantID   string
	RouteID    string
	Provider   string
	Model      string
	OccurredAt time.Time

	DurationMs int64

	InputTokens  int
	OutputTokens int
	UsageSource  string

	AbortReason string
}
