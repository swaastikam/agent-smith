package config_test

import (
	"os"
	"testing"
	"time"

	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/httpx"
)

func TestValidate(t *testing.T) {
	baseRoutes := map[string]config.RouteConfig{
		"fast": {Provider: "openai", Primary: "gpt-4o"},
		"slow": {Provider: "openai", Primary: "gpt-4o-mini"},
	}
	baseProviderKeys := map[string]config.ProviderKeyConfig{
		"openai": {APIKeyEnv: "TEST_OPENAI_KEY"},
	}

	tests := []struct {
		name    string
		cfg     config.Config
		wantErr bool
	}{
		{
			name:    "empty config (no tenants) is valid",
			cfg:     config.Config{},
			wantErr: false,
		},
		{
			name: "tenant with valid default_route",
			cfg: config.Config{
				Tenants: map[string]config.TenantConfig{
					"acme": {
						Enabled: true, DefaultRoute: "fast", Routes: baseRoutes,
						ProviderKeys: baseProviderKeys,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "tenant default_route missing from routes",
			cfg: config.Config{
				Tenants: map[string]config.TenantConfig{
					"acme": {
						Enabled: true, DefaultRoute: "nonexistent", Routes: baseRoutes,
						ProviderKeys: baseProviderKeys,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "gateway default_route present in tenant routes when tenant has no default",
			cfg: config.Config{
				Gateway: config.GatewayConfig{DefaultRoute: "fast"},
				Tenants: map[string]config.TenantConfig{
					"demo": {Enabled: true, Routes: baseRoutes, ProviderKeys: baseProviderKeys},
				},
			},
			wantErr: false,
		},
		{
			name: "gateway default_route absent from tenant routes when tenant has no default",
			cfg: config.Config{
				Gateway: config.GatewayConfig{DefaultRoute: "fast"},
				Tenants: map[string]config.TenantConfig{
					"demo": {
						Enabled: true,
						Routes: map[string]config.RouteConfig{
							"slow": {Provider: "openai", Primary: "gpt-4o-mini"},
						},
						ProviderKeys: baseProviderKeys,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "disabled tenant skipped even if misconfigured",
			cfg: config.Config{
				Tenants: map[string]config.TenantConfig{
					"bad": {Enabled: false, DefaultRoute: "nonexistent", Routes: baseRoutes},
				},
			},
			wantErr: false,
		},
		{
			name: "tenant with own default_route: gateway default not checked for that tenant",
			cfg: config.Config{
				Gateway: config.GatewayConfig{DefaultRoute: "missing-from-tenant"},
				Tenants: map[string]config.TenantConfig{
					"acme": {
						Enabled: true, DefaultRoute: "fast", Routes: baseRoutes,
						ProviderKeys: baseProviderKeys,
					},
				},
			},
			wantErr: false,
		},
		{
			name: "multiple tenants: one valid, one invalid",
			cfg: config.Config{
				Tenants: map[string]config.TenantConfig{
					"good": {
						Enabled: true, DefaultRoute: "fast", Routes: baseRoutes,
						ProviderKeys: baseProviderKeys,
					},
					"bad": {
						Enabled: true, DefaultRoute: "missing", Routes: baseRoutes,
						ProviderKeys: baseProviderKeys,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "route missing provider",
			cfg: config.Config{
				Tenants: map[string]config.TenantConfig{
					"acme": {
						Enabled: true,
						Routes: map[string]config.RouteConfig{
							"fast": {Primary: "gpt-4o"},
						},
						ProviderKeys: baseProviderKeys,
					},
				},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if tt.wantErr && err == nil {
				t.Error("expected error but got nil")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestResolveKeys_AllSet(t *testing.T) {
	t.Setenv("TEST_OPENAI_KEY", "sk-test")
	t.Setenv("TEST_ANTHROPIC_KEY", "ant-test")

	cfg := config.Config{
		Tenants: map[string]config.TenantConfig{
			"acme": {
				Enabled: true,
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"openai":    {APIKeyEnv: "TEST_OPENAI_KEY", BaseURL: "https://api.openai.com/v1"},
					"anthropic": {APIKeyEnv: "TEST_ANTHROPIC_KEY"},
				},
				Routes: map[string]config.RouteConfig{
					"premium": {Provider: "openai", Primary: "gpt-4o"},
				},
			},
		},
	}

	resolved, err := config.ResolveKeys(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	key := resolved.Tenants["acme"].ProviderKeys["openai"]
	if key.APIKey != "sk-test" || key.BaseURL != "https://api.openai.com/v1" {
		t.Fatalf("unexpected key: %+v", key)
	}
}

func TestResolveKeys_MissingEnv(t *testing.T) {
	os.Unsetenv("MISSING_KEY")

	cfg := config.Config{
		Tenants: map[string]config.TenantConfig{
			"acme": {
				Enabled: true,
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"openai": {APIKeyEnv: "MISSING_KEY"},
				},
			},
		},
	}

	_, err := config.ResolveKeys(cfg)
	if err == nil {
		t.Fatal("expected error for missing env var")
	}
}

func TestHTTPClientConfig_Resolved(t *testing.T) {
	tests := []struct {
		name                string
		cfg                 config.HTTPClientConfig
		wantTimeout         string
		wantIdleConnTimeout string
		wantMaxIdleConns    int
		wantPerHost         int
	}{
		{
			name:                "empty struct returns zero values",
			cfg:                 config.HTTPClientConfig{},
			wantTimeout:         "0s",
			wantIdleConnTimeout: "0s",
			wantMaxIdleConns:    0,
			wantPerHost:         0,
		},
		{
			name:                "valid duration strings parsed",
			cfg:                 config.HTTPClientConfig{Timeout: "30s", IdleConnTimeout: "45s", MaxIdleConns: 50, MaxIdleConnsPerHost: 5},
			wantTimeout:         "30s",
			wantIdleConnTimeout: "45s",
			wantMaxIdleConns:    50,
			wantPerHost:         5,
		},
		{
			name:                "zero int fields remain zero when unset in yaml",
			cfg:                 config.HTTPClientConfig{Timeout: "10s", MaxIdleConns: 0, MaxIdleConnsPerHost: 0},
			wantTimeout:         "10s",
			wantIdleConnTimeout: "0s",
			wantMaxIdleConns:    0,
			wantPerHost:         0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timeout, idleConnTimeout, maxIdleConns, maxIdleConnsPerHost := tt.cfg.Resolved()
			if timeout.String() != tt.wantTimeout {
				t.Errorf("timeout = %s, want %s", timeout, tt.wantTimeout)
			}
			if idleConnTimeout.String() != tt.wantIdleConnTimeout {
				t.Errorf("idleConnTimeout = %s, want %s", idleConnTimeout, tt.wantIdleConnTimeout)
			}
			if maxIdleConns != tt.wantMaxIdleConns {
				t.Errorf("maxIdleConns = %d, want %d", maxIdleConns, tt.wantMaxIdleConns)
			}
			if maxIdleConnsPerHost != tt.wantPerHost {
				t.Errorf("maxIdleConnsPerHost = %d, want %d", maxIdleConnsPerHost, tt.wantPerHost)
			}
		})
	}
}

func TestHTTPClientConfig_HTTPXConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  config.HTTPClientConfig
		want struct {
			timeout             time.Duration
			idleConnTimeout     time.Duration
			maxIdleConns        int
			maxIdleConnsPerHost int
			maxResponseBytes    int64
		}
	}{
		{
			name: "maps explicit yaml values",
			cfg: config.HTTPClientConfig{
				Timeout:             "30s",
				IdleConnTimeout:     "45s",
				MaxIdleConns:        50,
				MaxIdleConnsPerHost: 5,
				MaxResponseBytes:    8 << 20,
			},
			want: struct {
				timeout             time.Duration
				idleConnTimeout     time.Duration
				maxIdleConns        int
				maxIdleConnsPerHost int
				maxResponseBytes    int64
			}{
				timeout:             30 * time.Second,
				idleConnTimeout:     45 * time.Second,
				maxIdleConns:        50,
				maxIdleConnsPerHost: 5,
				maxResponseBytes:    8 << 20,
			},
		},
		{
			name: "empty config returns zeros without defaults",
			cfg:  config.HTTPClientConfig{},
			want: struct {
				timeout             time.Duration
				idleConnTimeout     time.Duration
				maxIdleConns        int
				maxIdleConnsPerHost int
				maxResponseBytes    int64
			}{
				timeout:             0,
				idleConnTimeout:     0,
				maxIdleConns:        0,
				maxIdleConnsPerHost: 0,
				maxResponseBytes:    0,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := httpx.HTTPXConfig(tt.cfg)
			if got.Timeout != tt.want.timeout {
				t.Errorf("Timeout = %s, want %s", got.Timeout, tt.want.timeout)
			}
			if got.IdleConnTimeout != tt.want.idleConnTimeout {
				t.Errorf("IdleConnTimeout = %s, want %s", got.IdleConnTimeout, tt.want.idleConnTimeout)
			}
			if got.MaxIdleConns != tt.want.maxIdleConns {
				t.Errorf("MaxIdleConns = %d, want %d", got.MaxIdleConns, tt.want.maxIdleConns)
			}
			if got.MaxIdleConnsPerHost != tt.want.maxIdleConnsPerHost {
				t.Errorf("MaxIdleConnsPerHost = %d, want %d", got.MaxIdleConnsPerHost, tt.want.maxIdleConnsPerHost)
			}
			if got.MaxResponseBytes != tt.want.maxResponseBytes {
				t.Errorf("MaxResponseBytes = %d, want %d", got.MaxResponseBytes, tt.want.maxResponseBytes)
			}
		})
	}
}

func TestHTTPClientConfig_Validate_InvalidDuration(t *testing.T) {
	tests := []struct {
		name string
		cfg  config.HTTPClientConfig
	}{
		{
			name: "invalid timeout",
			cfg:  config.HTTPClientConfig{Timeout: "not-a-duration"},
		},
		{
			name: "invalid idle_conn_timeout",
			cfg:  config.HTTPClientConfig{IdleConnTimeout: "2 minutes"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.cfg.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestConfig_Validate_InvalidHTTPClient(t *testing.T) {
	cfg := config.Config{
		HTTPClient: config.HTTPClientConfig{Timeout: "bad"},
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected validation error for invalid http_client.timeout")
	}
}

func TestResolveKeys_DisabledTenantSkipped(t *testing.T) {
	os.Unsetenv("DISABLED_KEY")

	cfg := config.Config{
		Tenants: map[string]config.TenantConfig{
			"off": {
				Enabled: false,
				ProviderKeys: map[string]config.ProviderKeyConfig{
					"openai": {APIKeyEnv: "DISABLED_KEY"},
				},
			},
		},
	}

	resolved, err := config.ResolveKeys(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resolved.Tenants["off"].ProviderKeys) != 0 {
		t.Fatal("disabled tenant should not resolve keys")
	}
}
