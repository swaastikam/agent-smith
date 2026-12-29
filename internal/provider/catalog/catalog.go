package catalog

import (
	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/provider"
	anthropicprovider "github.com/agent-smith/internal/provider/anthropic"
	azureopenaiprovider "github.com/agent-smith/internal/provider/azureopenai"
	geminiprovider "github.com/agent-smith/internal/provider/gemini"
	openaiprovider "github.com/agent-smith/internal/provider/openai"
)

// Dependencies holds shared infrastructure injected into all registered providers.
type Dependencies struct {
	HTTP httpx.Doer
}

// NewRegistry constructs and registers all built-in provider implementations.
// deps.HTTP must not be nil; callers should pass a configured httpx.Client from app startup.
func NewRegistry(deps Dependencies) *provider.Registry {
	if deps.HTTP == nil {
		panic("catalog.NewRegistry: Dependencies.HTTP is nil — pass the shared httpx.Client from app.New")
	}
	registry := provider.NewRegistry()
	registry.Register(openaiprovider.New(deps.HTTP, openaiprovider.WithRetryPolicy(httpx.DefaultLLMRetry())))
	registry.Register(anthropicprovider.New(deps.HTTP, anthropicprovider.WithRetryPolicy(httpx.DefaultLLMRetry())))
	registry.Register(azureopenaiprovider.New(deps.HTTP, azureopenaiprovider.WithRetryPolicy(httpx.DefaultLLMRetry())))
	registry.Register(geminiprovider.New(deps.HTTP, geminiprovider.WithRetryPolicy(httpx.DefaultLLMRetry())))
	return registry
}
