package provider

import (
	"encoding/json"
	"io"
	"net/http"
)

const maxStreamErrorBytes = 64 << 10 // 64 KiB

// ReadStreamErrorBody reads a bounded error body from a non-2xx streaming response.
func ReadStreamErrorBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	defer resp.Body.Close()
	limited := io.LimitReader(resp.Body, maxStreamErrorBytes+1)
	body, _ := io.ReadAll(limited)
	if int64(len(body)) > maxStreamErrorBytes {
		return body[:maxStreamErrorBytes]
	}
	return body
}

// StreamErrorMessage extracts a human-readable message from a provider error body.
func StreamErrorMessage(body []byte, parse func([]byte) string) string {
	if len(body) == 0 {
		return http.StatusText(http.StatusInternalServerError)
	}
	if parse != nil {
		if msg := parse(body); msg != "" {
			return msg
		}
	}
	return string(body)
}

// JSONErrorMessage parses a generic OpenAI-style {"error":{"message":"..."}} body.
func JSONErrorMessage(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Message != "" {
		return parsed.Error.Message
	}
	return ""
}
