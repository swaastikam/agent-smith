package httpx

import (
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/agent-smith/internal/config"
)

const defaultMaxResponseBytes = 16 << 20 // 16 MiB

// ErrResponseTooLarge is returned when a buffered Do response exceeds MaxResponseBytes.
var ErrResponseTooLarge = errors.New("httpx: response body exceeds max size")

// Config holds outbound HTTP client defaults for transport, timeouts, and body limits.
type Config struct {
	Timeout               time.Duration
	MaxIdleConns          int
	MaxIdleConnsPerHost   int
	IdleConnTimeout       time.Duration
	DialTimeout           time.Duration
	TLSHandshakeTimeout   time.Duration
	ExpectContinueTimeout time.Duration
	MaxResponseBytes      int64
	DefaultRetry          RetryPolicy
}

// DefaultConfig returns production-safe defaults for outbound HTTP.
func DefaultConfig() Config {
	return Config{
		Timeout:               60 * time.Second,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       90 * time.Second,
		DialTimeout:           30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		MaxResponseBytes:      defaultMaxResponseBytes,
	}
}

func (cfg Config) withDefaults() Config {
	d := DefaultConfig()
	if cfg.Timeout <= 0 {
		cfg.Timeout = d.Timeout
	}
	if cfg.MaxIdleConns <= 0 {
		cfg.MaxIdleConns = d.MaxIdleConns
	}
	if cfg.MaxIdleConnsPerHost <= 0 {
		cfg.MaxIdleConnsPerHost = d.MaxIdleConnsPerHost
	}
	if cfg.IdleConnTimeout <= 0 {
		cfg.IdleConnTimeout = d.IdleConnTimeout
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = d.DialTimeout
	}
	if cfg.TLSHandshakeTimeout <= 0 {
		cfg.TLSHandshakeTimeout = d.TLSHandshakeTimeout
	}
	if cfg.ExpectContinueTimeout <= 0 {
		cfg.ExpectContinueTimeout = d.ExpectContinueTimeout
	}
	if cfg.MaxResponseBytes <= 0 {
		cfg.MaxResponseBytes = d.MaxResponseBytes
	}
	return cfg
}

// ConfigFromValues copies parsed http_client values into httpx.Config without applying defaults.
func ConfigFromValues(timeout, idleConnTimeout time.Duration, maxIdleConns, maxIdleConnsPerHost int, maxResponseBytes int64) Config {
	cfg := Config{
		Timeout:             timeout,
		MaxIdleConns:        maxIdleConns,
		MaxIdleConnsPerHost: maxIdleConnsPerHost,
		IdleConnTimeout:     idleConnTimeout,
	}
	if maxResponseBytes > 0 {
		cfg.MaxResponseBytes = maxResponseBytes
	}
	return cfg
}

// HTTPXConfig maps validated http_client YAML settings to httpx.Config.
// Defaults are not applied here; use NewFromConfig to apply withDefaults at runtime.
// Call HTTPClientConfig.Validate before use; invalid duration strings must not reach this path.
func HTTPXConfig(httpClient config.HTTPClientConfig) Config {
	timeout, idleConnTimeout, maxIdleConns, maxIdleConnsPerHost := httpClient.Resolved()
	return ConfigFromValues(
		timeout, idleConnTimeout, maxIdleConns, maxIdleConnsPerHost, httpClient.MaxResponseBytes,
	)
}

func (c Config) buildTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   c.DialTimeout,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          c.MaxIdleConns,
		MaxIdleConnsPerHost:   c.MaxIdleConnsPerHost,
		IdleConnTimeout:       c.IdleConnTimeout,
		TLSHandshakeTimeout:   c.TLSHandshakeTimeout,
		ExpectContinueTimeout: c.ExpectContinueTimeout,
	}
}
