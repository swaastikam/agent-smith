package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const DefaultConfigPath = "configs/dev.yaml"

type Config struct {
	App        AppConfig               `yaml:"app"`
	Server     ServerConfig            `yaml:"server"`
	Logger     LoggerConfig            `yaml:"logger"`
	Gateway    GatewayConfig           `yaml:"gateway"`
	HTTPClient HTTPClientConfig        `yaml:"http_client"`
	Tenants    map[string]TenantConfig `yaml:"tenants"`
}

type AppConfig struct {
	Name string `yaml:"name"`
}

type ServerConfig struct {
	Addr string `yaml:"addr"`
	Mode string `yaml:"mode"`
}

type LoggerConfig struct {
	Environment string `yaml:"environment"`
	Level       string `yaml:"level"`
}

// GatewayConfig holds gateway-level defaults that apply across all tenants.
type GatewayConfig struct {
	DefaultRoute string `yaml:"default_route"`
}

// HTTPClientConfig holds outbound HTTP defaults for provider upstream calls.
type HTTPClientConfig struct {
	Timeout             string `yaml:"timeout"`
	MaxIdleConns        int    `yaml:"max_idle_conns"`
	MaxIdleConnsPerHost int    `yaml:"max_idle_conns_per_host"`
	IdleConnTimeout     string `yaml:"idle_conn_timeout"`
	MaxResponseBytes    int64  `yaml:"max_response_bytes"`
}

// Validate checks http_client duration strings at startup.
func (c HTTPClientConfig) Validate() error {
	if c.Timeout != "" {
		if _, err := time.ParseDuration(c.Timeout); err != nil {
			return fmt.Errorf("http_client.timeout: %w", err)
		}
	}
	if c.IdleConnTimeout != "" {
		if _, err := time.ParseDuration(c.IdleConnTimeout); err != nil {
			return fmt.Errorf("http_client.idle_conn_timeout: %w", err)
		}
	}
	return nil
}

// Resolved parses http_client duration strings. Zero values mean unset;
// defaults are applied by httpx.Config.withDefaults via NewFromConfig.
// Call Validate first; invalid duration strings must not reach this path after validation.
func (c HTTPClientConfig) Resolved() (timeout, idleConnTimeout time.Duration, maxIdleConns, maxIdleConnsPerHost int) {
	if c.Timeout != "" {
		timeout, _ = time.ParseDuration(c.Timeout)
	}
	if c.IdleConnTimeout != "" {
		idleConnTimeout, _ = time.ParseDuration(c.IdleConnTimeout)
	}
	maxIdleConns = c.MaxIdleConns
	maxIdleConnsPerHost = c.MaxIdleConnsPerHost
	return timeout, idleConnTimeout, maxIdleConns, maxIdleConnsPerHost
}

// TenantConfig represents a single tenant's configuration entry.
type TenantConfig struct {
	Enabled      bool                         `yaml:"enabled"`
	DefaultRoute string                       `yaml:"default_route"`
	Routes       map[string]RouteConfig       `yaml:"routes"`
	ProviderKeys map[string]ProviderKeyConfig `yaml:"provider_keys"`
}

type ProviderKeyConfig struct {
	APIKeyEnv  string `yaml:"api_key_env"`
	BaseURL    string `yaml:"base_url"`
	APIVersion string `yaml:"api_version"`
}

// RouteConfig carries per-route model and behaviour settings.
type RouteConfig struct {
	Provider         string            `yaml:"provider"`
	Primary          string            `yaml:"primary"`
	Fallback         string            `yaml:"fallback"`
	MaxTokens        *IntParamConfig   `yaml:"max_tokens"`
	Temperature      *FloatParamConfig `yaml:"temperature"`
	TopP             *FloatParamConfig `yaml:"top_p"`
	TopK             *IntParamConfig   `yaml:"top_k"`
	PresencePenalty  *FloatParamConfig `yaml:"presence_penalty"`
	FrequencyPenalty *FloatParamConfig `yaml:"frequency_penalty"`
	ReasoningEffort  string            `yaml:"reasoning_effort"`
	StopSequences    []string          `yaml:"stop_sequences"`
	Cache            bool              `yaml:"cache"`
}

// FloatParamConfig defines default value and optional min/max bounds.
// Min/Max of 0 means no bound on that side (ambiguous when valid min is literally 0).
type FloatParamConfig struct {
	Default float64 `yaml:"default"`
	Min     float64 `yaml:"min"`
	Max     float64 `yaml:"max"`
}

type IntParamConfig struct {
	Default int `yaml:"default"`
	Min     int `yaml:"min"`
	Max     int `yaml:"max"`
}

type ResolvedProviderKey struct {
	APIKey     string
	BaseURL    string
	APIVersion string
}

func (r ResolvedProviderKey) String() string { return "[REDACTED]" }

type ResolvedTenantConfig struct {
	Enabled      bool
	DefaultRoute string
	Routes       map[string]RouteConfig
	ProviderKeys map[string]ResolvedProviderKey
}

type ResolvedConfig struct {
	App        AppConfig
	Server     ServerConfig
	Logger     LoggerConfig
	Gateway    GatewayConfig
	HTTPClient HTTPClientConfig
	Tenants    map[string]ResolvedTenantConfig
}

func defaultConfig() Config {
	return Config{
		App: AppConfig{
			Name: "agent-smith",
		},
		Server: ServerConfig{
			Addr: ":8081",
			Mode: "debug",
		},
		Logger: LoggerConfig{
			Environment: "dev",
			Level:       "debug",
		},
	}
}

func LoadConfig(path string) (Config, error) {
	cfg := defaultConfig()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}

	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}

	applyDefaults(&cfg)

	if err := cfg.Validate(); err != nil {
		return cfg, err
	}

	return cfg, nil
}

// Validate checks per-tenant route consistency rules at startup.
func (c Config) Validate() error {
	if err := c.HTTPClient.Validate(); err != nil {
		return err
	}

	for tenantID, tenant := range c.Tenants {
		if !tenant.Enabled {
			continue
		}

		if tenant.DefaultRoute != "" {
			if _, ok := tenant.Routes[tenant.DefaultRoute]; !ok {
				return fmt.Errorf(
					"tenant %q: default_route %q not found in routes",
					tenantID, tenant.DefaultRoute,
				)
			}
		}
		if c.Gateway.DefaultRoute != "" && tenant.DefaultRoute == "" {
			if _, ok := tenant.Routes[c.Gateway.DefaultRoute]; !ok {
				return fmt.Errorf(
					"tenant %q: gateway.default_route %q not found in tenant routes (tenant has no default_route of its own)",
					tenantID, c.Gateway.DefaultRoute,
				)
			}
		}

		for routeID, route := range tenant.Routes {
			if err := validateRoute(tenantID, routeID, route, tenant); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRoute(tenantID, routeID string, route RouteConfig, tenant TenantConfig) error {
	if route.Provider == "" {
		return fmt.Errorf("tenant %q route %q: provider must be set", tenantID, routeID)
	}
	if route.Primary == "" {
		return fmt.Errorf("tenant %q route %q: primary must be set", tenantID, routeID)
	}
	if tenant.ProviderKeys == nil {
		return fmt.Errorf("tenant %q route %q: provider_keys must be defined", tenantID, routeID)
	}
	if _, ok := tenant.ProviderKeys[route.Provider]; !ok {
		return fmt.Errorf("tenant %q route %q: provider %q not found in provider_keys", tenantID, routeID, route.Provider)
	}

	if route.MaxTokens != nil {
		if route.MaxTokens.Max > 0 && route.MaxTokens.Min > route.MaxTokens.Max {
			return fmt.Errorf("tenant %q route %q: max_tokens min exceeds max", tenantID, routeID)
		}
	}
	if route.Temperature != nil {
		if route.Temperature.Max != 0 && route.Temperature.Min > route.Temperature.Max {
			return fmt.Errorf("tenant %q route %q: temperature min exceeds max", tenantID, routeID)
		}
	}
	if route.TopP != nil {
		if route.TopP.Max != 0 && route.TopP.Min > route.TopP.Max {
			return fmt.Errorf("tenant %q route %q: top_p min exceeds max", tenantID, routeID)
		}
	}
	if route.TopK != nil {
		if route.TopK.Max > 0 && route.TopK.Min > route.TopK.Max {
			return fmt.Errorf("tenant %q route %q: top_k min exceeds max", tenantID, routeID)
		}
	}
	if route.ReasoningEffort != "" {
		switch route.ReasoningEffort {
		case "low", "medium", "high":
		default:
			return fmt.Errorf("tenant %q route %q: reasoning_effort must be low, medium, or high", tenantID, routeID)
		}
	}
	return nil
}

// ResolveKeys reads API keys from environment variables for enabled tenants.
// Missing env vars cause startup to fail. Keys are never logged.
func ResolveKeys(cfg Config) (ResolvedConfig, error) {
	resolved := ResolvedConfig{
		App:        cfg.App,
		Server:     cfg.Server,
		Logger:     cfg.Logger,
		Gateway:    cfg.Gateway,
		HTTPClient: cfg.HTTPClient,
		Tenants:    make(map[string]ResolvedTenantConfig, len(cfg.Tenants)),
	}

	for tenantID, tenant := range cfg.Tenants {
		resolvedTenant := ResolvedTenantConfig{
			Enabled:      tenant.Enabled,
			DefaultRoute: tenant.DefaultRoute,
			Routes:       tenant.Routes,
			ProviderKeys: make(map[string]ResolvedProviderKey, len(tenant.ProviderKeys)),
		}

		if !tenant.Enabled {
			resolved.Tenants[tenantID] = resolvedTenant
			continue
		}

		for providerName, keyCfg := range tenant.ProviderKeys {
			apiKey := strings.TrimSpace(os.Getenv(keyCfg.APIKeyEnv))
			if apiKey == "" {
				return ResolvedConfig{}, fmt.Errorf(
					"tenant %q: provider %q: env var %q is not set",
					tenantID, providerName, keyCfg.APIKeyEnv,
				)
			}
			resolvedTenant.ProviderKeys[providerName] = ResolvedProviderKey{
				APIKey:     apiKey,
				BaseURL:    keyCfg.BaseURL,
				APIVersion: keyCfg.APIVersion,
			}
		}

		resolved.Tenants[tenantID] = resolvedTenant
	}

	return resolved, nil
}

func applyDefaults(cfg *Config) {
	defaults := defaultConfig()
	if cfg.App.Name == "" {
		cfg.App.Name = defaults.App.Name
	}
	if cfg.Server.Addr == "" {
		cfg.Server.Addr = defaults.Server.Addr
	}
	if cfg.Server.Mode == "" {
		cfg.Server.Mode = defaults.Server.Mode
	}
	if cfg.Logger.Environment == "" {
		cfg.Logger.Environment = defaults.Logger.Environment
	}
	if cfg.Logger.Level == "" {
		cfg.Logger.Level = defaults.Logger.Level
	}
}
