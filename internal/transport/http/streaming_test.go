package httptransport_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/provider"
)

type blockingStreamProvider struct {
	cancelled chan struct{}
}

func (p *blockingStreamProvider) Name() string              { return "openai" }
func (p *blockingStreamProvider) SupportedModels() []string { return nil }
func (p *blockingStreamProvider) Complete(context.Context, provider.CompletionRequest) (*provider.CompletionResponse, error) {
	return nil, provider.ErrStreamNotImplemented
}
func (p *blockingStreamProvider) Stream(ctx context.Context, req provider.CompletionRequest) (*provider.StreamResponse, error) {
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n"))
		<-ctx.Done()
		if p.cancelled != nil {
			p.cancelled <- struct{}{}
		}
		_ = pw.CloseWithError(ctx.Err())
	}()
	return &provider.StreamResponse{
		Body:     pr,
		Provider: "openai",
		Model:    req.Model,
	}, nil
}

func TestIntegration_StreamCancellation(t *testing.T) {
	cancelled := make(chan struct{}, 1)
	recorder := &audit.RecordingLogger{}
	router := newTestRouterWithAudit(t, &blockingStreamProvider{cancelled: cancelled}, recorder)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	ctx, cancel := context.WithCancel(req.Context())
	req = req.WithContext(ctx)

	w := newCloseNotifierRecorder()
	done := make(chan struct{})
	go func() {
		router.ServeHTTP(w, req)
		close(done)
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("provider stream was not cancelled")
	}
	<-done

	hasAborted := false
	for _, event := range recorder.Events {
		if event.EventType == audit.EventStreamAborted {
			hasAborted = true
		}
	}
	if !hasAborted {
		t.Fatalf("expected stream_aborted audit event, got %+v", recorder.Events)
	}
}

type closeNotifierRecorder struct {
	httptest.ResponseRecorder
	closeOnce sync.Once
	closeCh   chan bool
}

func newCloseNotifierRecorder() *closeNotifierRecorder {
	return &closeNotifierRecorder{closeCh: make(chan bool, 1)}
}

func (c *closeNotifierRecorder) CloseNotify() <-chan bool {
	return c.closeCh
}

func (c *closeNotifierRecorder) close() {
	c.closeOnce.Do(func() {
		c.closeCh <- true
	})
}
