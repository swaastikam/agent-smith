package httptransport_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/gateway"
	"github.com/agent-smith/internal/logger"
	"github.com/agent-smith/internal/protocol/openai"
	"github.com/agent-smith/internal/provider"
	geminiprovider "github.com/agent-smith/internal/provider/gemini"
	httptransport "github.com/agent-smith/internal/transport/http"
)

func TestGeminiRouteEndToEnd(t *testing.T) {
	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("x-goog-api-key") != "gemini-test-key" {
			t.Fatalf("missing api key")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates": [{
				"content": {"parts": [{"text": "gemini hello"}]},
				"finishReason": "STOP"
			}],
			"usageMetadata": {"promptTokenCount": 2, "candidatesTokenCount": 1, "totalTokenCount": 3}
		}`))
	}))
	defer upstream.Close()

	_ = logger.InitializeLogging(config.LoggerConfig{Environment: "dev", Level: "error"})
	reg := provider.NewRegistry()
	reg.Register(geminiprovider.New(nil))

	resolved := config.ResolvedConfig{
		Tenants: map[string]config.ResolvedTenantConfig{
			"acme": {
				Enabled: true,
				Routes: map[string]config.RouteConfig{
					"flash": {Provider: "gemini", Primary: "gemini-2.0-flash"},
				},
				ProviderKeys: map[string]config.ResolvedProviderKey{
					"gemini": {APIKey: "gemini-test-key", BaseURL: upstream.URL},
				},
			},
		},
	}

	cfg := config.Config{
		Server: config.ServerConfig{Mode: "debug"},
		Tenants: map[string]config.TenantConfig{
			"acme": {
				Enabled: true,
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"gemini": {APIKeyEnv: "TEST_GEMINI_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"flash": {Provider: "gemini", Primary: "gemini-2.0-flash"},
				},
			},
		},
	}

	router := httptransport.NewRouter(cfg, gateway.New(reg, resolved, audit.NopLogger{}), audit.NopLogger{})

	body := `{"model":"gemini-2.0-flash","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "flash")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if !strings.Contains(gotPath, ":generateContent") {
		t.Fatalf("path = %q", gotPath)
	}

	var resp openai.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Choices[0].Message.Content == nil || *resp.Choices[0].Message.Content != "gemini hello" {
		t.Fatalf("content = %+v", resp.Choices[0].Message)
	}
}

func TestGeminiRouteResponsesReturns501(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
	}))
	defer upstream.Close()

	_ = logger.InitializeLogging(config.LoggerConfig{Environment: "dev", Level: "error"})
	reg := provider.NewRegistry()
	reg.Register(geminiprovider.New(nil))

	resolved := config.ResolvedConfig{
		Tenants: map[string]config.ResolvedTenantConfig{
			"acme": {
				Enabled: true,
				Routes: map[string]config.RouteConfig{
					"flash": {Provider: "gemini", Primary: "gemini-2.0-flash"},
				},
				ProviderKeys: map[string]config.ResolvedProviderKey{
					"gemini": {APIKey: "k", BaseURL: upstream.URL},
				},
			},
		},
	}

	cfg := config.Config{
		Server: config.ServerConfig{Mode: "debug"},
		Tenants: map[string]config.TenantConfig{
			"acme": {
				Enabled: true,
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"gemini": {APIKeyEnv: "TEST_GEMINI_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"flash": {Provider: "gemini", Primary: "gemini-2.0-flash"},
				},
			},
		},
	}

	router := httptransport.NewRouter(cfg, gateway.New(reg, resolved, audit.NopLogger{}), audit.NopLogger{})

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", loadFixture(t, "responses_basic.json"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "flash")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", w.Code)
	}
}
