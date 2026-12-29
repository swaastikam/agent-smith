package httpx_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agent-smith/internal/httpx"
)

func TestDo_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected auth header: %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"ping":true}` {
			t.Errorf("unexpected body: %s", body)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"pong":true}`))
	}))
	defer server.Close()

	client := httpx.New()
	resp, err := client.Do(context.Background(), httpx.Request{
		Method: http.MethodPost,
		URL:    server.URL,
		Headers: http.Header{
			"Content-Type":  {"application/json"},
			"Authorization": {"Bearer secret"},
		},
		Body: []byte(`{"ping":true}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var parsed map[string]bool
	if err := httpx.DecodeJSON(resp, &parsed); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !parsed["pong"] {
		t.Fatalf("unexpected body: %s", resp.Body)
	}
}

func TestDo_Non200ReturnsBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
	}))
	defer server.Close()

	client := httpx.New()
	resp, err := client.Do(context.Background(), httpx.Request{
		Method: http.MethodPost,
		URL:    server.URL,
		Body:   []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	if !strings.Contains(string(resp.Body), "rate limited") {
		t.Fatalf("unexpected body: %s", resp.Body)
	}
}

func TestDo_ConnectionRefused(t *testing.T) {
	client := httpx.New(httpx.WithTimeout(2 * time.Second))
	_, err := client.Do(context.Background(), httpx.Request{
		Method: http.MethodGet,
		URL:    "http://127.0.0.1:1",
	})
	if err == nil {
		t.Fatal("expected transport error")
	}
}

func TestDo_ContextCanceled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(5 * time.Second):
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	client := httpx.New()
	_, err := client.Do(ctx, httpx.Request{
		Method: http.MethodGet,
		URL:    server.URL,
	})
	if err == nil {
		t.Fatal("expected error on canceled context")
	}
}

func TestDo_Timeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := httpx.New(httpx.WithTimeout(50 * time.Millisecond))
	_, err := client.Do(context.Background(), httpx.Request{
		Method: http.MethodGet,
		URL:    server.URL,
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestDoStream_ReturnsUnreadBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: hello\n\n"))
	}))
	defer server.Close()

	client := httpx.New()
	resp, err := client.DoStream(context.Background(), httpx.Request{
		Method: http.MethodPost,
		URL:    server.URL,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "data: hello\n\n" {
		t.Fatalf("unexpected body: %q", body)
	}
}

func TestDo_MetaDoesNotAffectHTTPBehavior(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("provider"); got != "" {
			t.Fatalf("meta provider must not be sent as header, got %q", got)
		}
		if got := r.Header.Get("request_id"); got != "" {
			t.Fatalf("meta request_id must not be sent as header, got %q", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	client := httpx.New()
	resp, err := client.Do(context.Background(), httpx.Request{
		Method: http.MethodPost,
		URL:    server.URL,
		Body:   []byte(`{}`),
		Meta: httpx.Meta{
			Provider:  "openai",
			RequestID: "req-123",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestNewFromConfig_ZeroValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	client := httpx.NewFromConfig(httpx.Config{})
	resp, err := client.Do(context.Background(), httpx.Request{URL: server.URL})
	if err != nil {
		t.Fatalf("unexpected error with zero-value NewFromConfig: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestNewFromConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"ok": "true"})
	}))
	defer server.Close()

	client := httpx.NewFromConfig(httpx.Config{
		Timeout:             30 * time.Second,
		MaxIdleConns:        50,
		MaxIdleConnsPerHost: 5,
		IdleConnTimeout:     60 * time.Second,
	})
	resp, err := client.Do(context.Background(), httpx.Request{URL: server.URL})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestDefaultConfig_TransportDefaults(t *testing.T) {
	cfg := httpx.DefaultConfig()
	if cfg.TLSHandshakeTimeout != 10*time.Second {
		t.Fatalf("TLSHandshakeTimeout = %s, want 10s", cfg.TLSHandshakeTimeout)
	}
	if cfg.DialTimeout != 30*time.Second {
		t.Fatalf("DialTimeout = %s, want 30s", cfg.DialTimeout)
	}
	if cfg.MaxResponseBytes != 16<<20 {
		t.Fatalf("MaxResponseBytes = %d, want 16 MiB", cfg.MaxResponseBytes)
	}
}

func TestDo_ResponseTooLarge(t *testing.T) {
	const maxBytes = 1024
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, maxBytes+1))
	}))
	defer server.Close()

	client := httpx.NewFromConfig(httpx.Config{MaxResponseBytes: maxBytes})
	_, err := client.Do(context.Background(), httpx.Request{URL: server.URL})
	if err == nil {
		t.Fatal("expected ErrResponseTooLarge")
	}
	if !errors.Is(err, httpx.ErrResponseTooLarge) {
		t.Fatalf("error = %v, want ErrResponseTooLarge", err)
	}
}

func TestDo_RequestTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := httpx.New(httpx.WithTimeout(5 * time.Second))
	_, err := client.Do(context.Background(), httpx.Request{
		Method:  http.MethodGet,
		URL:     server.URL,
		Timeout: 50 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestConfigFromValues(t *testing.T) {
	cfg := httpx.ConfigFromValues(30*time.Second, 45*time.Second, 50, 5, 8<<20)
	if cfg.Timeout != 30*time.Second {
		t.Fatalf("timeout = %s, want 30s", cfg.Timeout)
	}
	if cfg.MaxResponseBytes != 8<<20 {
		t.Fatalf("MaxResponseBytes = %d, want 8 MiB", cfg.MaxResponseBytes)
	}
}
