package anthropic_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/provider"
	anthropicprovider "github.com/agent-smith/internal/provider/anthropic"
)

func TestComplete_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "model": "claude-3-haiku",
			"content":     []map[string]string{{"type": "text", "text": "hello"}},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 8, "output_tokens": 4},
		})
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	resp, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "claude-3-haiku",
		BaseURL:  server.URL,
		APIKey:   "test-key",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello" || resp.Usage.InputTokens != 8 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestComplete_SystemExtracted(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"model":"claude","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{}}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{
			{Role: "system", Content: "be helpful"},
			{Role: "user", Content: "hi"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["system"] != "be helpful" {
		t.Fatalf("expected system prompt, got %v", body["system"])
	}
}

func TestComplete_MaxTokensDefault(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"model":"claude","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{}}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if int(body["max_tokens"].(float64)) != 1024 {
		t.Fatalf("expected default max_tokens 1024, got %v", body["max_tokens"])
	}
}

func TestComplete_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid api key"}}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude-3-haiku", BaseURL: server.URL, APIKey: "bad-key",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	var providerErr *provider.ProviderError
	if err == nil {
		t.Fatal("expected error for 401")
	}
	if pe, ok := err.(*provider.ProviderError); ok {
		providerErr = pe
	} else {
		t.Fatalf("expected *provider.ProviderError, got %T: %v", err, err)
	}
	if providerErr.StatusCode != 401 {
		t.Errorf("status = %d, want 401", providerErr.StatusCode)
	}
	if providerErr.Message != "invalid api key" {
		t.Errorf("message = %q, want 'invalid api key'", providerErr.Message)
	}
}

func TestComplete_MalformedSuccessBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not-json"))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude-3-haiku", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected decode error")
	}
}

func TestComplete_Retries503(t *testing.T) {
	var attempts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "model": "claude-3-haiku",
			"content":     []map[string]string{{"type": "text", "text": "recovered"}},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 1, "output_tokens": 1},
		})
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil, anthropicprovider.WithRetryPolicy(httpx.NewLLMRetryPolicy(httpx.RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
	})))
	resp, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "claude-3-haiku",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		BaseURL:  server.URL,
		APIKey:   "test-key",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "recovered" || attempts < 2 {
		t.Fatalf("content = %q attempts = %d", resp.Content, attempts)
	}
}

func intPtr(v int) *int { return &v }

func TestStream_Success(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\"}\n\n"))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	resp, err := anthropicProvider.Stream(context.Background(), provider.CompletionRequest{
		Model:    "claude-3-haiku",
		BaseURL:  server.URL,
		APIKey:   "test-key",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if body["stream"] != true {
		t.Fatalf("expected stream=true, got %v", body["stream"])
	}
	payload, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(payload), "message_start") {
		t.Fatalf("expected anthropic-native SSE, got %q", payload)
	}
}

func TestStream_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"rate_limit","message":"rate limited"}}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Stream(context.Background(), provider.CompletionRequest{
		Model: "claude-3-haiku", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	var providerErr *provider.ProviderError
	if err == nil || !asProvider(err, &providerErr) || providerErr.StatusCode != 429 {
		t.Fatalf("expected provider error 429, got %v", err)
	}
}

func asProvider(err error, target **provider.ProviderError) bool {
	providerErr, ok := err.(*provider.ProviderError)
	if !ok {
		return false
	}
	*target = providerErr
	return true
}

func TestComplete_MarshalsTools(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg_1","model":"claude-3-haiku","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude-3-haiku", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		Tools: []provider.Tool{{
			Type: "function",
			Function: provider.Function{
				Name:        "get_weather",
				Description: "Get weather",
				Parameters:  []byte(`{"type":"object","properties":{"location":{"type":"string"}}}`),
			},
		}},
		ToolChoice: []byte(`"auto"`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %v", body["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["name"] != "get_weather" {
		t.Fatalf("tool name = %v", tool["name"])
	}
	choice, ok := body["tool_choice"].(map[string]any)
	if !ok || choice["type"] != "auto" {
		t.Fatalf("tool_choice = %v", body["tool_choice"])
	}
}

func TestComplete_ParsesToolUse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"msg_1","model":"claude-3-haiku",
			"content":[{"type":"tool_use","id":"call_weather_001","name":"get_weather","input":{"location":"Boston"}}],
			"stop_reason":"tool_use",
			"usage":{"input_tokens":10,"output_tokens":5}
		}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	resp, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude-3-haiku", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "weather?"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool_calls len = %d", len(resp.ToolCalls))
	}
	if resp.ToolCalls[0].Function.Arguments != `{"location":"Boston"}` {
		t.Fatalf("arguments = %q", resp.ToolCalls[0].Function.Arguments)
	}
	if resp.StopReason != "tool_calls" {
		t.Fatalf("stop_reason = %q", resp.StopReason)
	}
}

func TestComplete_RoundTripMessages(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"msg_1","model":"claude-3-haiku","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer server.Close()

	anthropicProvider := anthropicprovider.New(nil)
	_, err := anthropicProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "claude-3-haiku", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{
			{Role: "assistant", ToolCalls: []provider.ToolCall{{
				ID: "call_1", Type: "function",
				Function: provider.FunctionCall{Name: "get_weather", Arguments: `{"location":"Boston"}`},
			}}},
			{Role: "tool", ToolCallID: "call_1", Content: `{"temp":72}`},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	messages := body["messages"].([]any)
	assistant := messages[0].(map[string]any)
	blocks := assistant["content"].([]any)
	if blocks[0].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("expected tool_use block, got %v", blocks[0])
	}
	user := messages[1].(map[string]any)
	result := user["content"].([]any)[0].(map[string]any)
	if result["type"] != "tool_result" || result["tool_use_id"] != "call_1" {
		t.Fatalf("tool_result = %+v", result)
	}
}
