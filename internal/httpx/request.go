package httpx

import (
	"net/http"
	"time"
)

// Request describes a single outbound HTTP call.
type Request struct {
	Method  string
	URL     string
	Headers http.Header
	Body    []byte
	Meta    Meta
	// Timeout overrides the client default for this Do call when the parent ctx has no deadline.
	Timeout time.Duration
	// Retry overrides the client default retry policy for this call.
	Retry RetryPolicy
}
