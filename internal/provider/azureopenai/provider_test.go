package azureopenai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/agent-smith/internal/provider"
	azure "github.com/agent-smith/internal/provider/azureopenai"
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

	azureProvider := azure.New(nil)
	temp := 0.7
	resp, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		BaseURL:  server.URL,
		APIKey:   "test-key",
		Params: provider.ValidatedParams{
			Temperature: &temp,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "hello" || resp.Usage.TotalTokens != 15 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestComplete_ApiKeyHeader(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("api-key"); got != "test-key" {
			t.Fatalf("api-key header = %q, want test-key", got)
		}
		if r.Header.Get("Authorization") != "" {
			t.Fatal("Authorization header should not be set")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		BaseURL:  server.URL,
		APIKey:   "test-key",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestComplete_URLConstruction(t *testing.T) {
	var gotPath, gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:      "gpt-4o",
		BaseURL:    server.URL,
		APIKey:     "test-key",
		APIVersion: "2024-08-01-preview",
		Messages:   []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantPath := "/openai/deployments/gpt-4o/chat/completions"
	if gotPath != wantPath {
		t.Fatalf("path = %q, want %q", gotPath, wantPath)
	}
	q, err := url.ParseQuery(gotQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	if q.Get("api-version") != "2024-08-01-preview" {
		t.Fatalf("api-version = %q, want 2024-08-01-preview", q.Get("api-version"))
	}
}

func TestComplete_ModelOmittedFromBody(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		BaseURL:  server.URL,
		APIKey:   "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := body["model"]; ok {
		t.Fatalf("model should not be in request body, got %v", body["model"])
	}
}

func TestComplete_TopKDropped(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"model":"gpt-4o","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer server.Close()

	topK := 50
	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		BaseURL:  server.URL,
		APIKey:   "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
		Params: provider.ValidatedParams{
			TopK: &topK,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := body["top_k"]; ok {
		t.Fatal("top_k should not be sent to Azure OpenAI")
	}
}

func TestComplete_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited","type":"rate_limit"}}`))
	}))
	defer server.Close()

	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		BaseURL:  server.URL,
		APIKey:   "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	var providerErr *provider.ProviderError
	if err == nil || !asProvider(err, &providerErr) || providerErr.StatusCode != 429 {
		t.Fatalf("expected provider error 429, got %v", err)
	}
	if !strings.Contains(providerErr.Message, "rate limited") {
		t.Fatalf("unexpected message: %s", providerErr.Message)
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

	azureProvider := azure.New(nil)
	resp, err := azureProvider.Stream(context.Background(), provider.CompletionRequest{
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
}

func TestStream_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited","type":"rate_limit"}}`))
	}))
	defer server.Close()

	azureProvider := azure.New(nil)
	_, err := azureProvider.Stream(context.Background(), provider.CompletionRequest{
		Model:    "gpt-4o",
		BaseURL:  server.URL,
		APIKey:   "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	var providerErr *provider.ProviderError
	if err == nil || !asProvider(err, &providerErr) || providerErr.StatusCode != 429 {
		t.Fatalf("expected provider error 429, got %v", err)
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
	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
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
}

func TestComplete_ParsesToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"model":"gpt-4o",
			"choices":[{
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
			"usage":{}
		}`))
	}))
	defer server.Close()

	azureProvider := azure.New(nil)
	resp, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "weather?"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ToolCalls[0].Function.Arguments != `{"location":"Boston"}` {
		t.Fatalf("arguments = %q", resp.ToolCalls[0].Function.Arguments)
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

	azureProvider := azure.New(nil)
	_, err := azureProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gpt-4o", BaseURL: server.URL, APIKey: "k",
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
	toolMsg := messages[1].(map[string]any)
	if toolMsg["tool_call_id"] != "call_1" {
		t.Fatalf("tool message = %+v", toolMsg)
	}
}
