package openai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/provider"
	oai "github.com/agent-smith/internal/provider/openai"
)

func TestComplete_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-1", "model": "gpt-4o",
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]string{"role": "assistant", "content": "hello"},
				"finish_reason": "stop",
			}},
			"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	temp := 0.7
	topK := 50
	resp, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		BaseURL:  server.URL,
		APIKey:   "test-key",
		Params: provider.ValidatedParams{
			Temperature: &temp,
			TopK:        &topK,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello" || resp.Usage.TotalTokens != 15 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestComplete_ModelInRequestBody(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if body["model"] != "gpt-4o" {
		t.Fatalf("expected model in body, got %v", body["model"])
	}
	if _, ok := body["top_k"]; ok {
		t.Fatal("top_k should not be sent to OpenAI")
	}
}

func TestComplete_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited","type":"rate_limit"}}`))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	var providerErr *provider.ProviderError
	if err == nil || !asProvider(err, &providerErr) || providerErr.StatusCode != 429 {
		t.Fatalf("expected provider error 429, got %v", err)
	}
}

func TestComplete_MalformedSuccessBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not-json"))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected decode error")
	}
}

func TestComplete_NoChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"c1","model":"gpt-4o","choices":[],"usage":{}}`))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected no-choices error")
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
			"id": "chatcmpl-1", "model": "gpt-4o",
			"choices": []map[string]any{{
				"message":       map[string]string{"role": "assistant", "content": "recovered"},
				"finish_reason": "stop",
			}},
			"usage": map[string]int{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
		})
	}))
	defer server.Close()

	openaiProvider := oai.New(nil, oai.WithRetryPolicy(httpx.NewLLMRetryPolicy(httpx.RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
	})))
	resp, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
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

func asProvider(err error, target **provider.ProviderError) bool {
	providerErr, ok := err.(*provider.ProviderError)
	if !ok {
		return false
	}
	*target = providerErr
	return true
}

func TestStream_Success(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[]}\n\n"))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	resp, err := openaiProvider.Stream(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		BaseURL:  server.URL,
		APIKey:   "test-key",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if body["stream"] != true {
		t.Fatalf("expected stream=true, got %v", body["stream"])
	}
	opts, ok := body["stream_options"].(map[string]any)
	if !ok || opts["include_usage"] != true {
		t.Fatalf("expected stream_options.include_usage=true, got %v", body["stream_options"])
	}
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected header: %v", resp.Header)
	}
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
}

func TestStream_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited","type":"rate_limit"}}`))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Stream(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	var providerErr *provider.ProviderError
	if err == nil || !asProvider(err, &providerErr) || providerErr.StatusCode != 429 {
		t.Fatalf("expected provider error 429, got %v", err)
	}
}

func TestStream_ContextCancellation(t *testing.T) {
	cancelled := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("expected flusher")
		}
		_, _ = w.Write([]byte("data: {\"choices\":[]}\n\n"))
		flusher.Flush()
		<-r.Context().Done()
		cancelled <- struct{}{}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	openaiProvider := oai.New(nil)
	resp, err := openaiProvider.Stream(ctx, provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	cancel()
	_, _ = io.ReadAll(resp.Body)
	resp.Body.Close()

	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream request was not cancelled")
	}
}

func TestComplete_MarshalsTools(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	parallel := true
	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		Tools: []provider.Tool{{
			Type: "function",
			Function: provider.Function{
				Name:        "get_weather",
				Description: "Get weather",
				Parameters:  []byte(`{"type":"object"}`),
			},
		}},
		ToolChoice:        []byte(`"auto"`),
		ParallelToolCalls: &parallel,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := body["tools"]; !ok {
		t.Fatalf("expected tools in body, got %v", body)
	}
	if body["tool_choice"] != "auto" {
		t.Fatalf("tool_choice = %v", body["tool_choice"])
	}
	if body["parallel_tool_calls"] != true {
		t.Fatalf("parallel_tool_calls = %v", body["parallel_tool_calls"])
	}
}

func TestComplete_ParsesToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"chatcmpl-1","model":"gpt-4o",
			"choices":[{
				"index":0,
				"message":{
					"role":"assistant",
					"content":null,
					"tool_calls":[{
						"id":"call_weather_001",
						"type":"function",
						"function":{"name":"get_weather","arguments":"{\"location\":\"Boston\"}"}
					}]
				},
				"finish_reason":"tool_calls"
			}],
			"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}
		}`))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	resp, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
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
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	openaiProvider := oai.New(nil)
	_, err := openaiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{
			{Role: "user", Content: "hi"},
			{
				Role: "assistant",
				ToolCalls: []provider.ToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: provider.FunctionCall{
						Name:      "get_weather",
						Arguments: `{"location":"Boston"}`,
					},
				}},
			},
			{Role: "tool", ToolCallID: "call_1", Content: `{"temp":72}`},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	messages, ok := body["messages"].([]any)
	if !ok || len(messages) != 3 {
		t.Fatalf("messages = %v", body["messages"])
	}
	assistant := messages[1].(map[string]any)
	toolCalls, ok := assistant["tool_calls"].([]any)
	if !ok || len(toolCalls) != 1 {
		t.Fatalf("assistant tool_calls = %v", assistant["tool_calls"])
	}
	tc := toolCalls[0].(map[string]any)
	fn := tc["function"].(map[string]any)
	if tc["id"] != "call_1" || fn["name"] != "get_weather" || fn["arguments"] != `{"location":"Boston"}` {
		t.Fatalf("tool_call = %+v", tc)
	}
	toolMsg := messages[2].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_1" {
		t.Fatalf("tool message = %+v", toolMsg)
	}
}
