package httptransport_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponsesHandlerReturns501ForAnthropicRoute(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	router := newAnthropicTestRouter(t, upstream.URL)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_basic.json"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "haiku")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501; body = %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "does not support Responses API") {
		t.Fatalf("body = %s", w.Body.String())
	}
}

func TestGetResponseHandler(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodGet, "/v1/responses/resp_test_001", nil)
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}

	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["id"] != "resp_test_001" {
		t.Fatalf("id = %v", body["id"])
	}
}

func TestDeleteResponseHandler(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodDelete, "/v1/responses/resp_test_001", nil)
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
}
