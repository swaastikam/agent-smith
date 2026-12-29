package openai_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-smith/internal/provider"
	oai "github.com/agent-smith/internal/provider/openai"
)

func TestRespond_UsesResponsesEndpoint(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "resp_abc", "object": "response", "status": "completed", "model": "gpt-4o",
			"output": []map[string]any{{
				"type": "message", "role": "assistant",
				"content": []map[string]string{{"type": "output_text", "text": "hello"}},
			}},
			"usage": map[string]int{"input_tokens": 3, "output_tokens": 2, "total_tokens": 5},
		})
	}))
	defer server.Close()

	p := oai.New(nil)
	input, _ := json.Marshal("hi")
	resp, err := p.Respond(context.Background(), provider.ResponseRequest{
		Model:   "gpt-4o",
		BaseURL: server.URL,
		APIKey:  "test-key",
		Input:   input,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasSuffix(path, "/responses") {
		t.Fatalf("path = %q, want /responses", path)
	}
	if resp.ID != "resp_abc" {
		t.Fatalf("id = %q", resp.ID)
	}
	if len(resp.Output) != 1 || resp.Output[0].Content[0].Text != "hello" {
		t.Fatalf("output = %+v", resp.Output)
	}
}

func TestRespondStream_Passthrough(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(`event: response.output_text.delta` + "\n" + `data: {"delta":"hi"}` + "\n\n"))
	}))
	defer server.Close()

	p := oai.New(nil)
	stream, err := p.RespondStream(context.Background(), provider.ResponseRequest{
		Model:   "gpt-4o",
		BaseURL: server.URL,
		APIKey:  "k",
		Input:   []byte(`"hi"`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer stream.Body.Close()
	body, _ := io.ReadAll(stream.Body)
	if !strings.Contains(string(body), "response.output_text.delta") {
		t.Fatalf("body = %q", body)
	}
}

func TestGetResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s", r.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "resp_abc", "status": "completed", "model": "gpt-4o",
			"output": []map[string]any{},
		})
	}))
	defer server.Close()

	p := oai.New(nil)
	resp, err := p.GetResponse(context.Background(), provider.ResponseLifecycleRequest{
		RequestID:  "r1",
		ResponseID: "resp_abc",
		BaseURL:    server.URL,
		APIKey:     "k",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.ID != "resp_abc" {
		t.Fatalf("id = %q", resp.ID)
	}
}
