package httptransport_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-smith/internal/protocol/openai"
)

func TestHandlerValidBasicChat(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", loadFixture(t, "basic_chat.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp openai.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Object != "chat.completion" {
		t.Fatalf("object = %q", resp.Object)
	}
	if !strings.HasPrefix(resp.Id, "chatcmpl_") {
		t.Fatalf("id = %q, want chatcmpl_ prefix", resp.Id)
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header")
	}
}

func TestHandlerInvalidJSON(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}

	var errResp openai.ErrorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errResp.Error.Type != "invalid_request_error" {
		t.Fatalf("error type = %q", errResp.Error.Type)
	}
}

func TestHandlerInvalidChatFixture(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", loadFixture(t, "invalid_chat.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", w.Code, w.Body.String())
	}
}

func TestHandlerToolCallRequestRoundTrip(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", loadFixture(t, "tool_call_request.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp openai.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	golden := loadGoldenResponse(t, "tool_call_response.json")
	gotCalls := resp.Choices[0].Message.ToolCalls
	wantCalls := golden.Choices[0].Message.ToolCalls

	if len(gotCalls) != len(wantCalls) {
		t.Fatalf("tool_calls len = %d, want %d", len(gotCalls), len(wantCalls))
	}
	if gotCalls[0].ID != wantCalls[0].ID {
		t.Fatalf("tool call id = %q, want %q", gotCalls[0].ID, wantCalls[0].ID)
	}
	if gotCalls[0].Function.Name != wantCalls[0].Function.Name {
		t.Fatalf("function name = %q, want %q", gotCalls[0].Function.Name, wantCalls[0].Function.Name)
	}
	if gotCalls[0].Function.Arguments != wantCalls[0].Function.Arguments {
		t.Fatalf("arguments = %q, want %q", gotCalls[0].Function.Arguments, wantCalls[0].Function.Arguments)
	}
	if resp.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("finish_reason = %q, want tool_calls", resp.Choices[0].FinishReason)
	}
}

func TestHandlerParallelToolCalls(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", loadFixture(t, "parallel_tool_call_request.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	var resp openai.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	golden := loadGoldenResponse(t, "parallel_tool_calls_response.json")
	gotCalls := resp.Choices[0].Message.ToolCalls
	wantCalls := golden.Choices[0].Message.ToolCalls

	if len(gotCalls) != 2 {
		t.Fatalf("tool_calls len = %d, want 2", len(gotCalls))
	}
	if gotCalls[0].ID == gotCalls[1].ID {
		t.Fatal("expected unique tool call ids")
	}
	if gotCalls[0].Function.Arguments != wantCalls[0].Function.Arguments {
		t.Fatalf("first arguments = %q, want %q", gotCalls[0].Function.Arguments, wantCalls[0].Function.Arguments)
	}
	if gotCalls[1].Function.Arguments != wantCalls[1].Function.Arguments {
		t.Fatalf("second arguments = %q, want %q", gotCalls[1].Function.Arguments, wantCalls[1].Function.Arguments)
	}
}

func TestHandlerArgumentsNotDoubleEncoded(t *testing.T) {
	router := newTestRouter(t, &integrationProvider{})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", loadFixture(t, "tool_call_request.json"))
	applyChatHeaders(req)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	var resp openai.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	args := resp.Choices[0].Message.ToolCalls[0].Function.Arguments
	if strings.Contains(args, `\"`) {
		t.Fatalf("arguments appear double-encoded: %q", args)
	}
	if args != `{"location":"Boston"}` {
		t.Fatalf("arguments = %q", args)
	}
}

func loadGoldenResponse(t *testing.T, name string) openai.ChatCompletionResponse {
	t.Helper()
	var golden openai.ChatCompletionResponse
	if err := json.Unmarshal(loadFixture(t, name).Bytes(), &golden); err != nil {
		t.Fatalf("decode golden %s: %v", name, err)
	}
	return golden
}
