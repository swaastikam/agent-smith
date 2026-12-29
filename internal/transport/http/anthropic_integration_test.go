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
	anthropicprovider "github.com/agent-smith/internal/provider/anthropic"
	httptransport "github.com/agent-smith/internal/transport/http"
	"github.com/gin-gonic/gin"
)

func TestAnthropicRouteEndToEnd(t *testing.T) {
	var gotPath string
	var gotAPIKey string
	var gotVersion string
	var gotBody map[string]any

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "msg_test",
			"model": "claude-3-haiku-20240307",
			"content": [{"type": "text", "text": "anthropic hello"}],
			"stop_reason": "end_turn",
			"usage": {"input_tokens": 5, "output_tokens": 3}
		}`))
	}))
	defer upstream.Close()

	_ = logger.InitializeLogging(config.LoggerConfig{Environment: "dev", Level: "error"})
	reg := provider.NewRegistry()
	reg.Register(anthropicprovider.New(nil))

	resolved := config.ResolvedConfig{
		Tenants: map[string]config.ResolvedTenantConfig{
			"acme": {
				Enabled:      true,
				DefaultRoute: "premium",
				Routes: map[string]config.RouteConfig{
					"haiku": {
						Provider: "anthropic",
						Primary:  "claude-3-haiku-20240307",
						MaxTokens: &config.IntParamConfig{
							Default: 1024,
							Max:     2048,
						},
					},
				},
				ProviderKeys: map[string]config.ResolvedProviderKey{
					"anthropic": {APIKey: "sk-ant-test", BaseURL: upstream.URL},
				},
			},
		},
	}

	cfg := config.Config{
		App:    config.AppConfig{Name: "agent-smith-test"},
		Server: config.ServerConfig{Mode: "debug"},
		Gateway: config.GatewayConfig{
			DefaultRoute: "standard",
		},
		Tenants: map[string]config.TenantConfig{
			"acme": {
				Enabled:      true,
				DefaultRoute: "premium",
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"anthropic": {APIKeyEnv: "TEST_ANTHROPIC_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"haiku": {
						Provider: "anthropic",
						Primary:  "claude-3-haiku-20240307",
						MaxTokens: &config.IntParamConfig{
							Default: 1024,
							Max:     2048,
						},
					},
				},
			},
		},
	}

	gw := gateway.New(reg, resolved, audit.NopLogger{})
	router := httptransport.NewRouter(cfg, gw, audit.NopLogger{})

	body := `{"model":"claude-3-haiku-20240307","messages":[{"role":"system","content":"be brief"},{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
	req.Header.Set("X-Gateway-Route", "haiku")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
	}

	if gotPath != "/v1/messages" {
		t.Fatalf("upstream path = %q, want /v1/messages", gotPath)
	}
	if gotAPIKey != "sk-ant-test" {
		t.Fatalf("x-api-key = %q", gotAPIKey)
	}
	if gotVersion == "" {
		t.Fatal("expected anthropic-version header")
	}
	if gotBody["system"] != "be brief" {
		t.Fatalf("system = %v, want be brief", gotBody["system"])
	}
	if gotBody["model"] != "claude-3-haiku-20240307" {
		t.Fatalf("model = %v", gotBody["model"])
	}

	var resp openai.ChatCompletionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Choices[0].Message.Content == nil || *resp.Choices[0].Message.Content != "anthropic hello" {
		t.Fatalf("content = %+v", resp.Choices[0].Message)
	}
}

func newAnthropicTestRouter(t *testing.T, upstreamURL string) *gin.Engine {
	t.Helper()
	_ = logger.InitializeLogging(config.LoggerConfig{Environment: "dev", Level: "error"})
	reg := provider.NewRegistry()
	reg.Register(anthropicprovider.New(nil))

	resolved := config.ResolvedConfig{
		Tenants: map[string]config.ResolvedTenantConfig{
			"acme": {
				Enabled: true,
				Routes: map[string]config.RouteConfig{
					"haiku": {Provider: "anthropic", Primary: "claude-3-haiku-20240307"},
				},
				ProviderKeys: map[string]config.ResolvedProviderKey{
					"anthropic": {APIKey: "sk-ant-test", BaseURL: upstreamURL},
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
					"anthropic": {APIKeyEnv: "TEST_ANTHROPIC_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"haiku": {Provider: "anthropic", Primary: "claude-3-haiku-20240307"},
				},
			},
		},
	}

	gw := gateway.New(reg, resolved, audit.NopLogger{})
	return httptransport.NewRouter(cfg, gw, audit.NopLogger{})
}
