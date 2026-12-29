// Package tenantctx provides typed getters and setters for tenant data stored
// on a Gin request context. The tenant middleware writes these values; handlers
// and downstream middleware read them.
package tenantctx

import (
	"github.com/agent-smith/internal/config"
	"github.com/gin-gonic/gin"
)

const (
	tenantIDKey     = "tenant_id"
	tenantConfigKey = "tenant_config"
)

// SetTenantID stores the resolved tenant ID on the context.
func SetTenantID(c *gin.Context, id string) {
	c.Set(tenantIDKey, id)
}

// GetTenantID retrieves the tenant ID previously set by SetTenantID.
// Returns ("", false) when the tenant middleware has not run or was aborted.
func GetTenantID(c *gin.Context) (string, bool) {
	v, ok := c.Get(tenantIDKey)
	if !ok {
		return "", false
	}
	id, ok := v.(string)
	return id, ok
}

// SetTenantConfig stores a copy of the resolved tenant's config snapshot on
// the context. Storing a value (not a pointer) ensures downstream code cannot
// mutate the shared config map.
func SetTenantConfig(c *gin.Context, cfg config.TenantConfig) {
	c.Set(tenantConfigKey, cfg)
}

// GetTenantConfig retrieves the tenant config snapshot previously set by
// SetTenantConfig. Returns (zero, false) when not present.
func GetTenantConfig(c *gin.Context) (config.TenantConfig, bool) {
	v, ok := c.Get(tenantConfigKey)
	if !ok {
		return config.TenantConfig{}, false
	}
	cfg, ok := v.(config.TenantConfig)
	return cfg, ok
}
