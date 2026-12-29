package audit_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/agent-smith/internal/audit"
)

type flushWriter struct {
	buf bytes.Buffer
}

func (f *flushWriter) Write(p []byte) (int, error) {
	return f.buf.Write(p)
}

func (f *flushWriter) Flush() {}

func TestCopyStream_OpenAIUsage(t *testing.T) {
	src := io.NopCloser(strings.NewReader(
		"data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n" +
			"data: {\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\n" +
			"data: [DONE]\n\n",
	))
	dst := &flushWriter{}
	recorder := &audit.RecordingLogger{}

	result := audit.CopyStream(context.Background(), dst, src, dst, audit.StreamCopyConfig{
		Provider: "openai",
		Logger:   recorder,
		BaseEvent: audit.Event{
			RequestID: "req-1",
			TenantID:  "acme",
			RouteID:   "premium",
		},
	})

	if !result.Completed {
		t.Fatalf("expected completed stream, got %+v", result)
	}
	if result.UsageSource != audit.UsageSourceProviderReported {
		t.Fatalf("usage source = %q, want provider_reported", result.UsageSource)
	}
	if result.InputTokens != 10 || result.OutputTokens != 5 {
		t.Fatalf("unexpected tokens: %+v", result)
	}
	if len(recorder.Events) != 1 || recorder.Events[0].EventType != audit.EventUsageReconciled {
		t.Fatalf("unexpected audit events: %+v", recorder.Events)
	}
}

func TestCopyStream_AnthropicUsage(t *testing.T) {
	src := io.NopCloser(strings.NewReader(
		"event: message_delta\n" +
			"data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":7}}\n\n",
	))
	dst := &flushWriter{}
	recorder := &audit.RecordingLogger{}

	result := audit.CopyStream(context.Background(), dst, src, dst, audit.StreamCopyConfig{
		Provider: "anthropic",
		Logger:   recorder,
		BaseEvent: audit.Event{
			RequestID: "req-1",
		},
	})

	if !result.Completed {
		t.Fatalf("expected completed stream, got %+v", result)
	}
	if result.OutputTokens != 7 || result.UsageSource != audit.UsageSourceProviderReported {
		t.Fatalf("unexpected usage result: %+v", result)
	}
}

func TestCopyStream_EstimatedUsageOnAbort(t *testing.T) {
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte("data: {\"choices\":[]}\n\n"))
		_ = pw.CloseWithError(io.ErrClosedPipe)
	}()

	dst := &flushWriter{}
	recorder := &audit.RecordingLogger{}

	result := audit.CopyStream(context.Background(), dst, pr, dst, audit.StreamCopyConfig{
		Provider: "openai",
		Logger:   recorder,
		BaseEvent: audit.Event{
			RequestID: "req-1",
		},
	})

	if result.UsageSource != audit.UsageSourceEstimated {
		t.Fatalf("usage source = %q, want estimated", result.UsageSource)
	}
	if len(recorder.Events) != 1 {
		t.Fatalf("expected one usage_reconciled event, got %d", len(recorder.Events))
	}
}

func TestCopyStream_ContextCanceledBeforeWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	src := io.NopCloser(strings.NewReader("data: {}\n\n"))
	dst := &flushWriter{}

	result := audit.CopyStream(ctx, dst, src, dst, audit.StreamCopyConfig{
		Provider: "openai",
	})

	if result.AbortReason != audit.AbortReasonContextCanceled {
		t.Fatalf("abort reason = %q, want context_canceled", result.AbortReason)
	}
}
