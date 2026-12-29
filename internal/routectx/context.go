// Package routectx provides typed getters and setters for route data stored on
// a Gin request context. The route middleware writes these values; handlers and
// the access-log middleware read them.
package routectx

import (
	"github.com/agent-smith/internal/config"
	"github.com/gin-gonic/gin"
)

const (
	routeIDKey  = "route_id"
	routeCfgKey = "route_config"
	// RouteErrorKey holds a stable machine-readable reason string set by the
	// route middleware before aborting with a 400. The access-log middleware
	// reads this to emit structured failure fields.
	RouteErrorKey = "route_resolution_error"
)

// SetRouteID stores the resolved route ID on the context.
func SetRouteID(c *gin.Context, id string) {
	c.Set(routeIDKey, id)
}

// GetRouteID retrieves the resolved route ID. Returns ("", false) when route
// resolution has not succeeded (middleware not run or aborted with error).
func GetRouteID(c *gin.Context) (string, bool) {
	v, ok := c.Get(routeIDKey)
	if !ok {
		return "", false
	}
	id, ok := v.(string)
	return id, ok
}

// SetRouteConfig stores a copy of the resolved RouteConfig snapshot.
// Value semantics ensure downstream code cannot mutate the shared config map.
func SetRouteConfig(c *gin.Context, cfg config.RouteConfig) {
	c.Set(routeCfgKey, cfg)
}

// GetRouteConfig retrieves the RouteConfig snapshot. Returns (zero, false)
// when not present.
func GetRouteConfig(c *gin.Context) (config.RouteConfig, bool) {
	v, ok := c.Get(routeCfgKey)
	if !ok {
		return config.RouteConfig{}, false
	}
	cfg, ok := v.(config.RouteConfig)
	return cfg, ok
}

// SetRouteError stores a stable machine-readable reason string for a route
// resolution failure. Called by the route middleware before aborting so that
// the access-log middleware can emit a structured field without string matching.
func SetRouteError(c *gin.Context, reason string) {
	c.Set(RouteErrorKey, reason)
}

// GetRouteError retrieves the route resolution failure reason. Returns
// ("", false) on success (no error was recorded).
func GetRouteError(c *gin.Context) (string, bool) {
	v, ok := c.Get(RouteErrorKey)
	if !ok {
		return "", false
	}
	reason, ok := v.(string)
	return reason, ok
}
