package httpx

import (
	"net/url"
	"time"

	"github.com/agent-smith/internal/logger"
	"go.uber.org/zap"
)

func safeURLHost(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "unknown"
	}
	return u.Host
}

func logOutbound(req Request, status int, duration time.Duration, err error, attempt int, willRetry bool, retryAfterMs int64) {
	l := logger.L()
	if !l.Core().Enabled(zap.DebugLevel) {
		return
	}
	method := req.Method
	if method == "" {
		method = "GET"
	}
	fields := []zap.Field{
		zap.String("method", method),
		zap.String("url_host", safeURLHost(req.URL)),
		zap.Int("status", status),
		zap.Int64("duration_ms", duration.Milliseconds()),
	}
	if attempt > 0 {
		fields = append(fields, zap.Int("attempt", attempt))
	}
	if willRetry {
		fields = append(fields, zap.Bool("will_retry", true), zap.Int64("retry_after_ms", retryAfterMs))
	}
	if req.Meta.Provider != "" {
		fields = append(fields, zap.String("provider", req.Meta.Provider))
	}
	if req.Meta.RequestID != "" {
		fields = append(fields, zap.String("request_id", req.Meta.RequestID))
	}
	if err != nil {
		fields = append(fields, zap.Error(err))
	}
	l.Debug("outbound http", fields...)
}
