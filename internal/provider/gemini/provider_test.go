package gemini_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-smith/internal/provider"
	geminiprovider "github.com/agent-smith/internal/provider/gemini"
)

func TestComplete_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":generateContent") {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Fatalf("missing api key header")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{
					"role":  "model",
					"parts": []map[string]string{{"text": "gemini hello"}},
				},
				"finishReason": "STOP",
			}},
			"usageMetadata": map[string]int{
				"promptTokenCount": 4, "candidatesTokenCount": 2, "totalTokenCount": 6,
			},
		})
	}))
	defer server.Close()

	geminiProvider := geminiprovider.New(nil)
	resp, err := geminiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model:    "gemini-2.0-flash",
		BaseURL:  server.URL,
		APIKey:   "test-key",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Content != "gemini hello" || resp.Usage.TotalTokens != 6 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestComplete_SystemInstruction(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}]}`))
	}))
	defer server.Close()

	geminiProvider := geminiprovider.New(nil)
	_, err := geminiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gemini-2.0-flash", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{
			{Role: "system", Content: "be helpful"},
			{Role: "user", Content: "hi"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	sys, ok := body["systemInstruction"].(map[string]any)
	if !ok {
		t.Fatalf("expected systemInstruction, got %v", body["systemInstruction"])
	}
	parts := sys["parts"].([]any)
	part := parts[0].(map[string]any)
	if part["text"] != "be helpful" {
		t.Fatalf("system text = %v", part["text"])
	}
}

func TestComplete_Non200(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"bad request"}}`))
	}))
	defer server.Close()

	geminiProvider := geminiprovider.New(nil)
	_, err := geminiProvider.Complete(context.Background(), provider.CompletionRequest{
		Model: "gemini-2.0-flash", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	pe, ok := err.(*provider.ProviderError)
	if !ok || pe.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected ProviderError 400, got %T %v", err, err)
	}
}

func TestStream_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":streamGenerateContent") {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hi\"}]}}]}\n\n"))
	}))
	defer server.Close()

	geminiProvider := geminiprovider.New(nil)
	resp, err := geminiProvider.Stream(context.Background(), provider.CompletionRequest{
		Model: "gemini-2.0-flash", BaseURL: server.URL, APIKey: "k",
		Messages: []provider.Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(payload), "hi") {
		t.Fatalf("unexpected stream payload: %s", payload)
	}
}
