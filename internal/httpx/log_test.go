package httpx

import "testing"

func TestSafeURLHost(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://api.openai.com/v1/chat/completions", "api.openai.com"},
		{"not-a-url", "unknown"},
		{"", "unknown"},
		{"file:///local/path", "unknown"},
	}
	for _, tt := range tests {
		if got := safeURLHost(tt.url); got != tt.want {
			t.Errorf("safeURLHost(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}
