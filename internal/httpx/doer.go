package httpx

import (
	"context"
	"net/http"
)

// Doer executes outbound HTTP requests. Implemented by *Client; inject a mock in tests.
type Doer interface {
	Do(ctx context.Context, req Request) (*Response, error)
	DoStream(ctx context.Context, req Request) (*http.Response, error)
}
