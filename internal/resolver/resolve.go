// Package resolver contains the pure route-resolution logic for agent-smith.
// It has no HTTP or Gin dependencies — input is a header string and config
// values; output is a resolved route ID, its config snapshot, or a typed error.
package resolver

import (
	"errors"
	"strings"

	"github.com/agent-smith/internal/config"
)

// ErrUnknownRoute is returned when X-Gateway-Route names a route that is not
// present in the resolved tenant's routes map. The caller should respond 400.
var ErrUnknownRoute = errors.New("unknown route: route ID not found in tenant routes")

// ErrNoRouteResolvable is returned when the header is absent or empty and
// neither the tenant nor the gateway carries a default route that exists in the
// tenant's routes map. The caller should respond 400.
var ErrNoRouteResolvable = errors.New("no route resolvable: no explicit route, no tenant default, no gateway default")

// ResolveRoute determines the effective route for a request.
//
// Resolution order:
//  1. Trim whitespace from header. If non-empty, look it up in tenant.Routes.
//     Hit → return it. Miss → ErrUnknownRoute (no silent fallback).
//  2. Header absent/empty: try tenant.DefaultRoute (looked up in tenant.Routes).
//  3. Still unresolved: try gateway.DefaultRoute (also looked up in tenant.Routes).
//  4. Nothing found → ErrNoRouteResolvable.
//
// The returned RouteConfig is a value copy from the map so callers cannot
// mutate shared config state.
func ResolveRoute(header string, tenant config.TenantConfig, gatewayCfg config.GatewayConfig) (string, config.RouteConfig, error) {
	routeID := strings.TrimSpace(header)

	// --- Explicit route header ---
	if routeID != "" {
		routeCfg, ok := tenant.Routes[routeID]
		if !ok {
			return "", config.RouteConfig{}, ErrUnknownRoute
		}
		return routeID, routeCfg, nil
	}

	// --- Absent header: tenant default ---
	if tenant.DefaultRoute != "" {
		routeCfg, ok := tenant.Routes[tenant.DefaultRoute]
		if ok {
			return tenant.DefaultRoute, routeCfg, nil
		}
		// default_route key absent from routes: misconfiguration (Validate should
		// have caught this), but guard defensively at runtime too.
		return "", config.RouteConfig{}, ErrNoRouteResolvable
	}

	// --- Absent tenant default: gateway default ---
	if gatewayCfg.DefaultRoute != "" {
		routeCfg, ok := tenant.Routes[gatewayCfg.DefaultRoute]
		if ok {
			return gatewayCfg.DefaultRoute, routeCfg, nil
		}
		return "", config.RouteConfig{}, ErrNoRouteResolvable
	}

	return "", config.RouteConfig{}, ErrNoRouteResolvable
}
