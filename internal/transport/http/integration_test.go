package httptransport_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/provider"
)

func TestIntegration(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	tests := []struct {
		name         string
		method       string
		path         string
		headers      map[string]string
		wantStatus   int
		wantRouteHdr string
		noRouteHdr   bool
	}{
		{
			name:       "health is open — no tenant headers required",
			method:     http.MethodGet,
			path:       "/v1/check/health",
			wantStatus: http.StatusOK,
		},
		{
			name:       "chat without X-Tenant-ID returns 400",
			method:     http.MethodPost,
			path:       "/v1/chat/completions",
			wantStatus: http.StatusBadRequest,
			noRouteHdr: true,
		},
		{
			name:   "chat with unknown tenant returns 403",
			method: http.MethodPost,
			path:   "/v1/chat/completions",
			headers: map[string]string{
				"X-Tenant-ID": "unknown-tenant",
			},
			wantStatus: http.StatusForbidden,
			noRouteHdr: true,
		},
		{
			name:   "chat with explicit unknown route returns 400",
			method: http.MethodPost,
			path:   "/v1/chat/completions",
			headers: map[string]string{
				"X-Tenant-ID":     "acme",
				"X-Gateway-Route": "nonexistent",
			},
			wantStatus: http.StatusBadRequest,
			noRouteHdr: true,
		},
		{
			name:   "acme with no route header uses tenant default (premium)",
			method: http.MethodPost,
			path:   "/v1/chat/completions",
			headers: map[string]string{
				"X-Tenant-ID": "acme",
			},
			wantStatus:   http.StatusOK,
			wantRouteHdr: "premium",
		},
		{
			name:   "acme with explicit valid route echoed in X-Gateway-Route",
			method: http.MethodPost,
			path:   "/v1/chat/completions",
			headers: map[string]string{
				"X-Tenant-ID":     "acme",
				"X-Gateway-Route": "standard",
			},
			wantStatus:   http.StatusOK,
			wantRouteHdr: "standard",
		},
		{
			name:   "demo with no route header falls back to gateway default (standard)",
			method: http.MethodPost,
			path:   "/v1/chat/completions",
			headers: map[string]string{
				"X-Tenant-ID": "demo",
			},
			wantStatus:   http.StatusOK,
			wantRouteHdr: "standard",
		},
		{
			name:   "whitespace-only X-Gateway-Route treated as absent, uses tenant default",
			method: http.MethodPost,
			path:   "/v1/chat/completions",
			headers: map[string]string{
				"X-Tenant-ID":     "acme",
				"X-Gateway-Route": "   ",
			},
			wantStatus:   http.StatusOK,
			wantRouteHdr: "premium",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body *bytes.Buffer
			if tt.method == http.MethodPost {
				body = chatBody(t)
			} else {
				body = &bytes.Buffer{}
			}

			req := httptest.NewRequest(tt.method, tt.path, body)
			req.Header.Set("Content-Type", "application/json")
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}

			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)

			if w.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d; body = %s",
					w.Code, tt.wantStatus, w.Body.String())
			}

			if tt.wantRouteHdr != "" {
				got := w.Header().Get("X-Gateway-Route")
				if got != tt.wantRouteHdr {
					t.Errorf("X-Gateway-Route = %q, want %q", got, tt.wantRouteHdr)
				}
			}

			if tt.noRouteHdr {
				if got := w.Header().Get("X-Gateway-Route"); got != "" {
					t.Errorf("X-Gateway-Route should be absent on error response, got %q", got)
				}
			}
		})
	}
}

func TestIntegration_StreamSuccess(t *testing.T) {
	recorder := &audit.RecordingLogger{}
	router := newTestRouterWithAudit(t, &integrationProvider{}, recorder)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q, want text/event-stream", ct)
	}
	if !strings.Contains(w.Body.String(), "data:") {
		t.Fatalf("expected SSE payload, got %q", w.Body.String())
	}

	eventTypes := make([]audit.EventType, len(recorder.Events))
	for i, event := range recorder.Events {
		eventTypes[i] = event.EventType
	}
	want := []audit.EventType{
		audit.EventRequestStarted,
		audit.EventProviderRequestStarted,
		audit.EventUsageReconciled,
		audit.EventStreamCompleted,
	}
	if len(eventTypes) != len(want) {
		t.Fatalf("audit events = %v, want %v", eventTypes, want)
	}
	for i := range want {
		if eventTypes[i] != want[i] {
			t.Fatalf("audit events = %v, want %v", eventTypes, want)
		}
	}
}

func TestIntegration_StreamToolsRejected(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true,"tools":[{"type":"function","function":{"name":"get_weather"}}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestIntegration_NonStreamingAuditEvents(t *testing.T) {
	recorder := &audit.RecordingLogger{}
	router := newTestRouterWithAudit(t, &integrationProvider{}, recorder)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	eventTypes := make([]audit.EventType, len(recorder.Events))
	for i, event := range recorder.Events {
		eventTypes[i] = event.EventType
	}
	want := []audit.EventType{
		audit.EventRequestStarted,
		audit.EventProviderRequestStarted,
		audit.EventRequestCompleted,
		audit.EventUsageReconciled,
	}
	if len(eventTypes) != len(want) {
		t.Fatalf("audit events = %v, want %v", eventTypes, want)
	}
	for i := range want {
		if eventTypes[i] != want[i] {
			t.Fatalf("audit events = %v, want %v", eventTypes, want)
		}
	}
}

func TestIntegration_ValidationError(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":2.0}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestIntegration_ProviderError(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{err: &provider.ProviderError{Provider: "openai", StatusCode: 502, Message: "upstream"}})

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", w.Code)
	}
}

func TestIntegration_SuccessWithUsage(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "premium")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d; body=%s", w.Code, w.Body.String())
	}

	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	usage, ok := payload["usage"].(map[string]any)
	if !ok || int(usage["total_tokens"].(float64)) != 5 {
		t.Fatalf("expected usage in response, got %v", payload["usage"])
	}
	if w.Header().Get("X-Gateway-Route") != "premium" {
		t.Fatalf("expected route header, got %q", w.Header().Get("X-Gateway-Route"))
	}
}
