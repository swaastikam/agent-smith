package httpx

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Client is a shared outbound HTTP client with configurable transport and timeout defaults.
type Client struct {
	client           *http.Client
	defaultTimeout   time.Duration
	maxResponseBytes int64
	defaultRetry     RetryPolicy
}

type Option func(*Client)

func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.defaultTimeout = d
		}
	}
}

func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) {
		if rt != nil {
			c.client.Transport = rt
		}
	}
}

func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.client = hc
		}
	}
}

// WithDefaultRetryPolicy sets the client-level retry policy when Request.Retry is nil.
func WithDefaultRetryPolicy(p RetryPolicy) Option {
	return func(c *Client) {
		c.defaultRetry = p
	}
}

// New constructs a Client with optional overrides. Uses the same transport defaults as production.
func New(opts ...Option) *Client {
	c := NewFromConfig(DefaultConfig())
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// NewFromConfig builds a Client from transport pool settings, timeout, and response body cap.
func NewFromConfig(cfg Config) *Client {
	cfg = cfg.withDefaults()
	defaultRetry := cfg.DefaultRetry
	if defaultRetry == nil {
		defaultRetry = NoRetry()
	}
	return &Client{
		defaultTimeout:   cfg.Timeout,
		maxResponseBytes: cfg.MaxResponseBytes,
		defaultRetry:     defaultRetry,
		client: &http.Client{
			Transport: cfg.buildTransport(),
		},
	}
}

// Do executes a request, reads the full response body, and returns status + bytes for all HTTP status codes.
// Transport failures return (nil, error). Retries are governed by Request.Retry, then the client default, else NoRetry.
func (c *Client) Do(ctx context.Context, req Request) (*Response, error) {
	start := time.Now()
	ctx, cancel := c.withTimeout(ctx, req)
	defer cancel()

	policy := c.resolveRetryPolicy(req)
	maxAttempts := policy.MaxAttempts()
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	var lastResp *Response
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		resp, err := c.doOnce(ctx, req)
		lastResp, lastErr = resp, err

		retry, delay := policy.Retryable(attempt, resp, err)

		if !retry || attempt >= maxAttempts {
			status := statusFromResponse(resp)
			logOutbound(req, status, time.Since(start), err, attempt, false, 0)
			if err != nil {
				return nil, err
			}
			return resp, nil
		}

		logOutbound(req, statusFromResponse(resp), time.Since(start), err, attempt, true, delay.Milliseconds())
		if err := sleepWithContext(ctx, delay); err != nil {
			return nil, err
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return lastResp, nil
}

// DoStream executes a request and returns the raw response. The caller must close resp.Body.
// The body is not read; suitable for future SSE streaming.
// No timeout is applied — the caller owns the context lifetime for the stream.
// Retries only occur on transport errors before a response is obtained.
func (c *Client) DoStream(ctx context.Context, req Request) (*http.Response, error) {
	start := time.Now()
	policy := c.resolveRetryPolicy(req)
	maxAttempts := policy.MaxAttempts()
	if maxAttempts < 1 {
		maxAttempts = 1
	}

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		resp, err := c.doStreamOnce(ctx, req)
		if err == nil {
			logOutbound(req, resp.StatusCode, time.Since(start), nil, attempt, false, 0)
			return resp, nil
		}

		retry, delay := policy.Retryable(attempt, nil, err)
		if !retry || attempt >= maxAttempts {
			logOutbound(req, 0, time.Since(start), err, attempt, false, 0)
			return nil, fmt.Errorf("http do: %w", err)
		}

		logOutbound(req, 0, time.Since(start), err, attempt, true, delay.Milliseconds())
		if err := sleepWithContext(ctx, delay); err != nil {
			return nil, err
		}
	}

	return nil, fmt.Errorf("http do: exhausted retries")
}

func (c *Client) doOnce(ctx context.Context, req Request) (*Response, error) {
	httpReq, err := c.buildRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("http do: %w", err)
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, c.maxResponseBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return &Response{StatusCode: resp.StatusCode, Header: resp.Header.Clone()}, fmt.Errorf("read response body: %w", err)
	}
	if int64(len(body)) > c.maxResponseBytes {
		return &Response{StatusCode: resp.StatusCode, Header: resp.Header.Clone()}, ErrResponseTooLarge
	}

	return &Response{
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       body,
	}, nil
}

func (c *Client) doStreamOnce(ctx context.Context, req Request) (*http.Response, error) {
	httpReq, err := c.buildRequest(ctx, req)
	if err != nil {
		return nil, err
	}
	return c.client.Do(httpReq)
}

func (c *Client) resolveRetryPolicy(req Request) RetryPolicy {
	if req.Retry != nil {
		return req.Retry
	}
	if c.defaultRetry != nil {
		return c.defaultRetry
	}
	return NoRetry()
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func statusFromResponse(resp *Response) int {
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

func (c *Client) buildRequest(ctx context.Context, req Request) (*http.Request, error) {
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}

	var body io.Reader
	if len(req.Body) > 0 {
		body = bytes.NewReader(req.Body)
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, req.URL, body)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	for key, values := range req.Headers {
		for _, v := range values {
			httpReq.Header.Add(key, v)
		}
	}

	return httpReq, nil
}

func (c *Client) withTimeout(ctx context.Context, req Request) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	timeout := c.defaultTimeout
	if req.Timeout > 0 {
		timeout = req.Timeout
	}
	if timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}
