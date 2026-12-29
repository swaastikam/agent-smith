package httpx

// Meta carries observability labels for outbound calls. It is never sent on the wire
// and must not alter request behavior (timeout, routing, retries).
type Meta struct {
	Provider  string
	RequestID string
}
