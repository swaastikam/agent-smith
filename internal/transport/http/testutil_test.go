package httptransport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/gateway"
	"github.com/agent-smith/internal/logger"
	"github.com/agent-smith/internal/provider"
	httptransport "github.com/agent-smith/internal/transport/http"
	"github.com/gin-gonic/gin"
)

type integrationProvider struct {
	err        error
	streamBody string
}

func (m *integrationProvider) Name() string              { return "openai" }
func (m *integrationProvider) SupportedModels() []string { return nil }
func (m *integrationProvider) Stream(_ context.Context, req provider.CompletionRequest) (*provider.StreamResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	body := m.streamBody
	if body == "" {
		body = "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n" +
			"data: {\"usage\":{\"prompt_tokens\":3,\"completion_tokens\":2}}\n\n" +
			"data: [DONE]\n\n"
	}
	return &provider.StreamResponse{
		Body:     io.NopCloser(strings.NewReader(body)),
		Header:   http.Header{"Content-Type": []string{"text/event-stream"}},
		Provider: "openai",
		Model:    req.Model,
	}, nil
}
func (m *integrationProvider) Complete(_ context.Context, req provider.CompletionRequest) (*provider.CompletionResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	if len(req.Tools) > 0 {
		return toolCompletionResponse(req), nil
	}
	return &provider.CompletionResponse{
		Model: req.Model, Content: "hello", StopReason: "stop",
		Usage:        provider.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5},
		UsagePresent: true,
	}, nil
}

func toolCompletionResponse(req provider.CompletionRequest) *provider.CompletionResponse {
	if req.ParallelToolCalls != nil && *req.ParallelToolCalls {
		return &provider.CompletionResponse{
			Model:      req.Model,
			StopReason: "tool_calls",
			ToolCalls: []provider.ToolCall{
				{
					ID:   "call_parallel_001",
					Type: "function",
					Function: provider.FunctionCall{
						Name:      "get_weather",
						Arguments: `{"location":"Boston"}`,
					},
				},
				{
					ID:   "call_parallel_002",
					Type: "function",
					Function: provider.FunctionCall{
						Name:      "get_time",
						Arguments: `{"timezone":"America/New_York"}`,
					},
				},
			},
			Usage:        provider.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5},
			UsagePresent: true,
		}
	}
	return &provider.CompletionResponse{
		Model:      req.Model,
		StopReason: "tool_calls",
		ToolCalls: []provider.ToolCall{
			{
				ID:   "call_weather_001",
				Type: "function",
				Function: provider.FunctionCall{
					Name:      "get_weather",
					Arguments: `{"location":"Boston"}`,
				},
			},
		},
		Usage:        provider.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5},
		UsagePresent: true,
	}
}

func (m *integrationProvider) Respond(_ context.Context, req provider.ResponseRequest) (*provider.ResponseResult, error) {
	if m.err != nil {
		return nil, m.err
	}
	if len(req.Tools) > 0 {
		return &provider.ResponseResult{
			RequestID: req.RequestID,
			ID:        "resp_tool_001",
			Status:    "completed",
			Model:     req.Model,
			Output: []provider.ResponseOutputItem{{
				Type:      "function_call",
				CallID:    "call_weather_001",
				Name:      "get_weather",
				Arguments: `{"location":"Boston"}`,
			}},
			UsagePresent: true,
			Usage:        provider.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5},
		}, nil
	}
	return &provider.ResponseResult{
		RequestID: req.RequestID,
		ID:        "resp_test_001",
		Status:    "completed",
		Model:     req.Model,
		Output: []provider.ResponseOutputItem{{
			Type: "message",
			Role: "assistant",
			Content: []provider.ResponseContentPart{{
				Type: "output_text",
				Text: "hello",
			}},
		}},
		UsagePresent: true,
		Usage:        provider.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5},
	}, nil
}

func (m *integrationProvider) RespondStream(_ context.Context, req provider.ResponseRequest) (*provider.StreamResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	body := m.streamBody
	if body == "" {
		body = "event: response.output_text.delta\n" +
			`data: {"type":"response.output_text.delta","delta":"hello"}` + "\n\n"
	}
	return &provider.StreamResponse{
		Body:     io.NopCloser(strings.NewReader(body)),
		Header:   http.Header{"Content-Type": []string{"text/event-stream"}},
		Provider: "openai",
		Model:    req.Model,
	}, nil
}

func (m *integrationProvider) GetResponse(_ context.Context, req provider.ResponseLifecycleRequest) (*provider.ResponseResult, error) {
	return &provider.ResponseResult{
		RequestID: req.RequestID,
		ID:        req.ResponseID,
		Status:    "completed",
		Output: []provider.ResponseOutputItem{{
			Type: "message",
			Role: "assistant",
			Content: []provider.ResponseContentPart{{
				Type: "output_text",
				Text: "stored hello",
			}},
		}},
	}, nil
}

func (m *integrationProvider) DeleteResponse(_ context.Context, _ provider.ResponseLifecycleRequest) error {
	return nil
}

// testConfig returns a minimal but realistic config used across HTTP tests.
func testConfig() config.Config {
	return config.Config{
		App:     config.AppConfig{Name: "agent-smith-test"},
		Server:  config.ServerConfig{Addr: ":0", Mode: "debug"},
		Logger:  config.LoggerConfig{Environment: "dev", Level: "debug"},
		Gateway: config.GatewayConfig{DefaultRoute: "standard"},
		Tenants: map[string]config.TenantConfig{
			"acme": {
				Enabled:      true,
				DefaultRoute: "premium",
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"openai": {APIKeyEnv: "TEST_OPENAI_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"premium": {
						Provider: "openai", Primary: "gpt-4o",
						Temperature: &config.FloatParamConfig{Max: 1.0},
					},
					"standard": {Provider: "openai", Primary: "gpt-4o-mini"},
				},
			},
			"demo": {
				Enabled: true,
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"openai": {APIKeyEnv: "TEST_OPENAI_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"standard": {Provider: "openai", Primary: "gpt-4o-mini"},
				},
			},
		},
	}
}

func testResolved() config.ResolvedConfig {
	return config.ResolvedConfig{
		Tenants: map[string]config.ResolvedTenantConfig{
			"acme": {
				Enabled:      true,
				DefaultRoute: "premium",
				Routes: map[string]config.RouteConfig{
					"premium": {
						Provider: "openai", Primary: "gpt-4o",
						Temperature: &config.FloatParamConfig{Max: 1.0},
					},
					"standard": {Provider: "openai", Primary: "gpt-4o-mini"},
				},
				ProviderKeys: map[string]config.ResolvedProviderKey{
					"openai": {APIKey: "sk-test"},
				},
			},
			"demo": {
				Enabled: true,
				Routes: map[string]config.RouteConfig{
					"standard": {Provider: "openai", Primary: "gpt-4o-mini"},
				},
				ProviderKeys: map[string]config.ResolvedProviderKey{
					"openai": {APIKey: "sk-test"},
				},
			},
		},
	}
}

func newTestRouter(t *testing.T, testProvider provider.Provider) *gin.Engine {
	return newTestRouterWithAudit(t, testProvider, audit.NopLogger{})
}

func newTestRouterWithAudit(t *testing.T, testProvider provider.Provider, auditLogger audit.Logger) *gin.Engine {
	t.Helper()
	_ = logger.InitializeLogging(config.LoggerConfig{Environment: "dev", Level: "error"})
	reg := provider.NewRegistry()
	reg.Register(testProvider)
	gw := gateway.New(reg, testResolved(), auditLogger)
	return httptransport.NewRouter(testConfig(), gw, auditLogger)
}

func chatBody(t *testing.T) *bytes.Buffer {
	t.Helper()
	b, _ := json.Marshal(map[string]interface{}{
		"model":    "stub",
		"messages": []map[string]string{{"role": "user", "content": "hello"}},
	})
	return bytes.NewBuffer(b)
}

func loadFixture(t *testing.T, name string) *bytes.Buffer {
	t.Helper()
	path := filepath.Join("..", "..", "..", "testdata", "openai", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return bytes.NewBuffer(data)
}

func applyChatHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tenant-ID", "acme")
}
