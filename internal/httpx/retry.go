package httpx

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"net/http"
	"strconv"
	"time"
)

// RetryPolicy decides whether another attempt should run after a failed attempt.
type RetryPolicy interface {
	// MaxAttempts includes the first try (1 = no retries).
	MaxAttempts() int
	// Retryable inspects transport err and/or HTTP response (status + headers).
	// delay is advisory; httpx may cap it before sleeping.
	Retryable(attempt int, resp *Response, err error) (retry bool, delay time.Duration)
}

type noRetryPolicy struct{}

func (noRetryPolicy) MaxAttempts() int { return 1 }

func (noRetryPolicy) Retryable(int, *Response, error) (bool, time.Duration) {
	return false, 0
}

// NoRetry disables automatic retries (single attempt).
func NoRetry() RetryPolicy { return noRetryPolicy{} }

// RetryConfig tunes the built-in LLM retry policy.
type RetryConfig struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
	// JitterRand optional; nil uses the global math/rand source.
	JitterRand *rand.Rand
}

// DefaultRetryConfig returns conservative defaults for LLM upstream calls.
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   500 * time.Millisecond,
		MaxDelay:    30 * time.Second,
	}
}

// DefaultLLMRetry returns a policy that retries transport errors and 429/502/503/504.
func DefaultLLMRetry() RetryPolicy {
	return NewLLMRetryPolicy(DefaultRetryConfig())
}

// NewLLMRetryPolicy builds a retry policy from cfg.
func NewLLMRetryPolicy(cfg RetryConfig) RetryPolicy {
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = DefaultRetryConfig().MaxAttempts
	}
	if cfg.BaseDelay <= 0 {
		cfg.BaseDelay = DefaultRetryConfig().BaseDelay
	}
	if cfg.MaxDelay <= 0 {
		cfg.MaxDelay = DefaultRetryConfig().MaxDelay
	}
	return &llmRetryPolicy{cfg: cfg}
}

type llmRetryPolicy struct {
	cfg RetryConfig
}

func (p *llmRetryPolicy) MaxAttempts() int { return p.cfg.MaxAttempts }

func (p *llmRetryPolicy) Retryable(attempt int, resp *Response, err error) (bool, time.Duration) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false, 0
	}
	if err != nil {
		if resp != nil {
			return false, 0
		}
		return true, p.jitteredBackoff(attempt)
	}
	if resp == nil {
		return false, 0
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		delay := parseRetryAfter(resp.Header)
		if delay <= 0 {
			delay = p.jitteredBackoff(attempt)
		}
		return true, capDelay(delay, p.cfg.MaxDelay)
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true, p.jitteredBackoff(attempt)
	default:
		return false, 0
	}
}

func (p *llmRetryPolicy) jitteredBackoff(attempt int) time.Duration {
	exp := math.Min(
		float64(p.cfg.MaxDelay),
		float64(p.cfg.BaseDelay)*math.Pow(2, float64(attempt-1)),
	)
	max := time.Duration(exp)
	if max <= 0 {
		return 0
	}
	if p.cfg.JitterRand != nil {
		return time.Duration(p.cfg.JitterRand.Int63n(int64(max) + 1))
	}
	return time.Duration(rand.Int63n(int64(max) + 1))
}

func capDelay(d, max time.Duration) time.Duration {
	if d > max {
		return max
	}
	return d
}

// parseRetryAfter interprets Retry-After as seconds or HTTP-date.
func parseRetryAfter(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(v); err == nil {
		if seconds < 0 {
			return 0
		}
		return time.Duration(seconds) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d < 0 {
			return 0
		}
		return d
	}
	return 0
}
