package resolver_test

import (
	"errors"
	"testing"

	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/resolver"
)

// sharedRoutes is reused across most test cases.
var sharedRoutes = map[string]config.RouteConfig{
	"premium":  {Provider: "openai", Primary: "gpt-4o"},
	"standard": {Provider: "openai", Primary: "gpt-4o-mini"},
}

func TestResolveRoute(t *testing.T) {
	tenantWithDefault := config.TenantConfig{
		Enabled:      true,
		DefaultRoute: "premium",
		Routes:       sharedRoutes,
	}
	tenantNoDefault := config.TenantConfig{
		Enabled: true,
		Routes:  sharedRoutes,
	}
	tenantEmptyRoutes := config.TenantConfig{
		Enabled: true,
		Routes:  map[string]config.RouteConfig{},
	}

	gwWithDefault := config.GatewayConfig{DefaultRoute: "standard"}
	gwEmpty := config.GatewayConfig{}

	tests := []struct {
		name    string
		header  string
		tenant  config.TenantConfig
		gw      config.GatewayConfig
		wantID  string
		wantErr error
	}{
		// --- Explicit header ---
		{
			name:   "explicit valid route returned as-is",
			header: "premium",
			tenant: tenantWithDefault,
			gw:     gwWithDefault,
			wantID: "premium",
		},
		{
			name:   "explicit valid non-default route",
			header: "standard",
			tenant: tenantWithDefault,
			gw:     gwWithDefault,
			wantID: "standard",
		},
		{
			name:    "explicit unknown route returns ErrUnknownRoute",
			header:  "nonexistent",
			tenant:  tenantWithDefault,
			gw:      gwWithDefault,
			wantErr: resolver.ErrUnknownRoute,
		},
		// --- Whitespace handling ---
		{
			name:   "whitespace-only header treated as absent, falls to tenant default",
			header: "   ",
			tenant: tenantWithDefault,
			gw:     gwWithDefault,
			wantID: "premium",
		},
		{
			name:   "header with surrounding spaces trimmed before lookup",
			header: "  standard  ",
			tenant: tenantWithDefault,
			gw:     gwWithDefault,
			wantID: "standard",
		},
		// --- Fallback chain ---
		{
			name:   "absent header uses tenant default_route",
			header: "",
			tenant: tenantWithDefault,
			gw:     gwWithDefault,
			wantID: "premium",
		},
		{
			name:   "absent header no tenant default uses gateway default_route",
			header: "",
			tenant: tenantNoDefault,
			gw:     gwWithDefault,
			wantID: "standard",
		},
		{
			name:    "absent header no tenant default no gateway default returns error",
			header:  "",
			tenant:  tenantNoDefault,
			gw:      gwEmpty,
			wantErr: resolver.ErrNoRouteResolvable,
		},
		{
			name:    "absent header gateway default not in tenant routes returns error",
			header:  "",
			tenant:  tenantEmptyRoutes,
			gw:      gwWithDefault,
			wantErr: resolver.ErrNoRouteResolvable,
		},
		{
			name:    "absent header tenant default not in routes returns error",
			header:  "",
			tenant:  config.TenantConfig{Enabled: true, DefaultRoute: "missing", Routes: sharedRoutes},
			gw:      gwEmpty,
			wantErr: resolver.ErrNoRouteResolvable,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotID, gotCfg, err := resolver.ResolveRoute(tt.header, tt.tenant, tt.gw)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotID != tt.wantID {
				t.Errorf("route ID = %q, want %q", gotID, tt.wantID)
			}
			// Config snapshot must match what the map holds.
			if wantCfg := sharedRoutes[tt.wantID]; gotCfg.Primary != wantCfg.Primary {
				t.Errorf("RouteConfig primary = %q, want %q", gotCfg.Primary, wantCfg.Primary)
			}
		})
	}
}
