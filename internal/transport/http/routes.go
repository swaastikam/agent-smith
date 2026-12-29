package httptransport

import (
	"github.com/agent-smith/internal/audit"
	"github.com/agent-smith/internal/config"
	"github.com/agent-smith/internal/gateway"
	"github.com/gin-gonic/gin"
)

// NewRouter builds and returns the Gin engine with:
//   - Global middleware: RequestID → AccessLog → Recovery (all routes)
//   - Health endpoint: GET /v1/check/health (no tenant / route middleware)
//   - v1 API group:     TenantAuth → RouteResolution → handlers
//     POST /v1/chat/completions
//     POST /v1/responses
func NewRouter(cfg config.Config, gatewayService *gateway.Service, auditLogger audit.Logger) *gin.Engine {
	if cfg.Server.Mode == "release" || cfg.Server.Mode == "prod" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	router := gin.New()

	// Global middleware — run on every request.
	router.Use(RequestID())
	router.Use(AccessLog())
	router.Use(Recovery())

	handler := NewHandler(gatewayService, auditLogger)

	// Health is open: no tenant or route headers required.
	router.GET("v1/check/health", Health(cfg.App.Name))

	// OpenAI-compatible endpoints require a valid tenant and a resolved route.
	v1 := router.Group("v1")
	v1.Use(TenantAuth(cfg))
	v1.Use(RouteResolution(cfg))
	{
		v1.POST("/chat/completions", handler.ChatCompletions)
		v1.POST("/responses", handler.Responses)
		v1.GET("/responses/:id", handler.GetResponse)
		v1.DELETE("/responses/:id", handler.DeleteResponse)
	}

	return router
}
