package httptransport

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/logger"
	"github.com/agent-smith/internal/protocol/openai"
	"github.com/agent-smith/internal/resolver"
	"github.com/agent-smith/internal/routectx"
	"github.com/agent-smith/internal/tenantctx"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const RequestIDKey = "request_id"

// RequestID generates or propagates X-Request-ID and stores the value on the
// Gin context so later middleware and handlers can reference it.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestId := c.GetHeader("X-Request-Id")
		if requestId == "" {
			requestId = uuid.NewString()
		}
		c.Set(RequestIDKey, requestId)
		c.Writer.Header().Set("X-Request-ID", requestId)
		c.Next()
	}
}

// AccessLog emits a structured log line after every request. It includes
// tenant_id and route_id when they have been resolved by downstream middleware,
// or a stable failure reason when route resolution failed.
func AccessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()

		c.Next()

		requestId, _ := c.Get(RequestIDKey)

		fields := []zap.Field{
			zap.Any("request_id", requestId),
			zap.String("method", c.Request.Method),
			zap.String("path", c.Request.URL.Path),
			zap.Int("status", c.Writer.Status()),
			zap.Duration("latency", time.Since(start)),
			zap.String("client_ip", c.ClientIP()),
		}

		// tenant_id is set by TenantAuth on success.
		if tenantID, ok := tenantctx.GetTenantID(c); ok {
			fields = append(fields, zap.String("tenant_id", tenantID))
		}

		// route_id is set by RouteResolution on success; RouteErrorKey is set on
		// failure before aborting so the log always carries route context.
		if reason, ok := routectx.GetRouteError(c); ok {
			fields = append(fields,
				zap.String("route_id", "unresolved"),
				zap.String("route_resolution_error", reason),
			)
		} else if routeID, ok := routectx.GetRouteID(c); ok {
			fields = append(fields, zap.String("route_id", routeID))
		}

		logger.L().Info("http_request", fields...)
	}
}

// Recovery catches panics, logs them, and returns a 500 JSON response.
func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(context *gin.Context, recovered interface{}) {
		requestId, _ := context.Get(RequestIDKey)

		logger.L().Error("panic_recovered",
			zap.Any("request_id", requestId),
			zap.Any("panic", recovered),
			zap.String("method", context.Request.Method),
			zap.String("path", context.Request.URL.Path),
		)
		context.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "Internal Server Error",
				"type":    "internal_error",
			},
		})
	})
}

// TenantAuth reads X-Tenant-ID, validates it against config, and stores the
// resolved tenant ID and config snapshot on the context.
//
//   - Missing or empty header   → 400 invalid_request_error
//   - Unknown or disabled tenant → 403 invalid_request_error
//
// Registered only on the chat route group; health endpoint is unaffected.
func TenantAuth(cfg config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenantID := strings.TrimSpace(c.GetHeader("X-Tenant-ID"))
		if tenantID == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, openai.ErrorResponse{
				Error: openai.ErrorBody{
					Message: "X-Tenant-ID header is required",
					Type:    "invalid_request_error",
				},
			})
			return
		}

		tenant, ok := cfg.Tenants[tenantID]
		if !ok || !tenant.Enabled {
			c.AbortWithStatusJSON(http.StatusForbidden, openai.ErrorResponse{
				Error: openai.ErrorBody{
					Message: "tenant not found or not enabled",
					Type:    "invalid_request_error",
				},
			})
			return
		}

		tenantctx.SetTenantID(c, tenantID)
		tenantctx.SetTenantConfig(c, tenant)
		c.Next()
	}
}

// RouteResolution reads X-Gateway-Route, resolves it against the tenant's
// routes map (with gateway default fallback), and stores the result on the
// context. Must run after TenantAuth.
//
//   - Unknown explicit route (not in tenant.routes)  → 400, reason: "unknown_route"
//   - No route resolvable (no default anywhere)      → 400, reason: "no_default_route"
//
// On success sets X-Gateway-Route response header. Header is never set on error.
func RouteResolution(cfg config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		tenant, ok := tenantctx.GetTenantConfig(c)
		if !ok {
			// Programmer error: TenantAuth must run before RouteResolution.
			c.AbortWithStatusJSON(http.StatusInternalServerError, openai.ErrorResponse{
				Error: openai.ErrorBody{
					Message: "Internal Server Error",
					Type:    "internal_error",
				},
			})
			return
		}

		header := c.GetHeader("X-Gateway-Route")
		routeID, routeCfg, err := resolver.ResolveRoute(header, tenant, cfg.Gateway)
		if err != nil {
			reason := "no_default_route"
			if errors.Is(err, resolver.ErrUnknownRoute) {
				reason = "unknown_route"
			}
			routectx.SetRouteError(c, reason)
			c.AbortWithStatusJSON(http.StatusBadRequest, openai.ErrorResponse{
				Error: openai.ErrorBody{
					Message: err.Error(),
					Type:    "invalid_request_error",
				},
			})
			return
		}

		routectx.SetRouteID(c, routeID)
		routectx.SetRouteConfig(c, routeCfg)
		c.Writer.Header().Set("X-Gateway-Route", routeID)
		c.Next()
	}
}
