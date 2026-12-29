package httpx

import (
	"encoding/json"
	"net/http"
)

// Response holds the result of a buffered HTTP call (Do).
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// DecodeJSON unmarshals the response body into dest.
func DecodeJSON[T any](resp *Response, dest *T) error {
	return json.Unmarshal(resp.Body, dest)
}
