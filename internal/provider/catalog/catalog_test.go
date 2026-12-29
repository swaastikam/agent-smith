package catalog_test

import (
	"testing"

	"github.com/agent-smith/internal/httpx"
	"github.com/agent-smith/internal/provider/catalog"
)

func TestNewRegistry_RegistersBuiltInProviders(t *testing.T) {
	reg := catalog.NewRegistry(catalog.Dependencies{
		HTTP: httpx.New(),
	})

	for _, name := range []string{"openai", "anthropic", "azure_openai", "gemini"} {
		p, ok := reg.Get(name)
		if !ok {
			t.Fatalf("provider %q not registered", name)
		}
		if p.Name() != name {
			t.Fatalf("provider name = %q, want %q", p.Name(), name)
		}
	}
}
