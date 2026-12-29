package httpx

import (
	"net/http"
	"testing"
	"time"
)

func TestParseRetryAfter_HTTPDate(t *testing.T) {
	future := time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat)
	h := make(http.Header)
	h.Set("Retry-After", future)

	parsed, parseErr := http.ParseTime(h.Get("Retry-After"))
	until := time.Until(parsed)
	d := parseRetryAfter(h)
	if parseErr != nil {
		t.Fatalf("http.ParseTime: %v", parseErr)
	}
	if until <= 0 {
		t.Fatalf("time.Until = %v (future=%q parsed=%v)", until, future, parsed)
	}
	if d <= 0 {
		t.Fatalf("parseRetryAfter = %v, until = %v", d, until)
	}
}

func TestParseRetryAfter_Seconds(t *testing.T) {
	h := http.Header{}
	h.Set("Retry-After", "2")

	d := parseRetryAfter(h)
	if d != 2*time.Second {
		t.Fatalf("parseRetryAfter = %v, want 2s", d)
	}
}
