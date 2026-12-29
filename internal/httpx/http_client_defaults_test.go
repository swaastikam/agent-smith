package httpx

import (
	"net/http"
	"testing"

	"github.com/agent-smith/internal/config"
)

func TestNewFromConfig_HTTPXConfigEmptyUsesDefaults(t *testing.T) {
	fromEmpty := NewFromConfig(HTTPXConfig(config.HTTPClientConfig{}))
	fromDefaults := NewFromConfig(DefaultConfig())

	if fromEmpty.defaultTimeout != fromDefaults.defaultTimeout {
		t.Errorf("defaultTimeout = %s, want %s", fromEmpty.defaultTimeout, fromDefaults.defaultTimeout)
	}
	if fromEmpty.maxResponseBytes != fromDefaults.maxResponseBytes {
		t.Errorf("maxResponseBytes = %d, want %d", fromEmpty.maxResponseBytes, fromDefaults.maxResponseBytes)
	}

	emptyTransport, ok := fromEmpty.client.Transport.(*http.Transport)
	if !ok {
		t.Fatal("expected *http.Transport from empty config client")
	}
	defaultTransport, ok := fromDefaults.client.Transport.(*http.Transport)
	if !ok {
		t.Fatal("expected *http.Transport from default config client")
	}
	if emptyTransport.MaxIdleConns != defaultTransport.MaxIdleConns {
		t.Errorf("MaxIdleConns = %d, want %d", emptyTransport.MaxIdleConns, defaultTransport.MaxIdleConns)
	}
	if emptyTransport.MaxIdleConnsPerHost != defaultTransport.MaxIdleConnsPerHost {
		t.Errorf("MaxIdleConnsPerHost = %d, want %d", emptyTransport.MaxIdleConnsPerHost, defaultTransport.MaxIdleConnsPerHost)
	}
	if emptyTransport.IdleConnTimeout != defaultTransport.IdleConnTimeout {
		t.Errorf("IdleConnTimeout = %s, want %s", emptyTransport.IdleConnTimeout, defaultTransport.IdleConnTimeout)
	}
}
