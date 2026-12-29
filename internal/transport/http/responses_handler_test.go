package httptransport_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-smith/internal/protocol/openai"
)

func TestResponsesHandlerValidBasic(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_basic.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp openai.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Object != "response" {
		t.Fatalf("object = %q", resp.Object)
	}
	if resp.Status != "completed" {
		t.Fatalf("status = %q", resp.Status)
	}
	if len(resp.Output) != 1 || resp.Output[0].Type != "message" {
		t.Fatalf("output = %+v", resp.Output)
	}
	if !strings.HasPrefix(resp.Id, "resp_") {
		t.Fatalf("id = %q, want resp_ prefix", resp.Id)
	}
	if resp.Id != "resp_test_001" {
		t.Fatalf("id = %q, want upstream id", resp.Id)
	}
}

func TestResponsesHandlerInvalidJSON(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader("{"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestResponsesHandlerInvalidFixture(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_invalid.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

func TestResponsesHandlerToolRequest(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_tool_request.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp openai.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	golden := loadResponsesGolden(t, "responses_tool_response.json")
	if len(resp.Output) != 1 {
		t.Fatalf("output len = %d", len(resp.Output))
	}
	got := resp.Output[0]
	want := golden.Output[0]
	if got.Type != "function_call" {
		t.Fatalf("type = %q", got.Type)
	}
	if got.Arguments != want.Arguments {
		t.Fatalf("arguments = %q, want %q", got.Arguments, want.Arguments)
	}
}

func TestResponsesHandlerInputItems(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_input_items.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
}

func TestResponsesHandlerRejectsStream(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	body := loadFixture(t, "responses_basic.json")
	raw := body.Bytes()
	raw = []byte(strings.Replace(string(raw), "}", `,"stream":true}`, 1))

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(string(raw)))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "response.output_text.delta") {
		t.Fatalf("expected responses stream event, got %s", w.Body.String())
	}
}

func TestResponsesHandlerArgumentsNotDoubleEncoded(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_tool_request.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	var resp openai.Response
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	args := resp.Output[0].Arguments
	if strings.Contains(args, `\"`) {
		t.Fatalf("arguments appear double-encoded: %q", args)
	}
	if args != `{"location":"Boston"}` {
		t.Fatalf("arguments = %q", args)
	}
}

func loadResponsesGolden(t *testing.T, name string) openai.Response {
	t.Helper()
	var golden openai.Response
	if err := json.Unmarshal(loadFixture(t, name).Bytes(), &golden); err != nil {
		t.Fatalf("decode golden %s: %v", name, err)
	}
	return golden
}
