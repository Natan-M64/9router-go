package media

import (
	"context"
	"strings"
	"testing"
)

// A model-issued fetch is still a fetch on the caller's behalf. Without the
// preflight, a prompt-injected model could reach loopback, link-local metadata
// or a file:// URL while ALLOW_PRIVATE_NETWORKING is on and the socket guard is
// skipped. Each case must be refused before dispatch.
func TestRunWebFetchRejectsUnsafeTargetsBeforeDispatch(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_NETWORKING", "false")

	cases := []struct {
		name string
		url  string
	}{
		{"empty", "  "},
		{"loopback", "http://127.0.0.1:20130/api/settings"},
		{"localhost name", "http://localhost:20130/dashboard"},
		{"cloud metadata", "http://169.254.169.254/latest/meta-data/"},
		{"non-http scheme", "file:///etc/passwd"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &MediaHandler{}
			if _, err := h.RunWebFetch(context.Background(), tc.url); err == nil {
				t.Fatalf("RunWebFetch(%q) returned no error; the request would have been dispatched", tc.url)
			} else if !strings.Contains(err.Error(), "web fetch") {
				t.Fatalf("RunWebFetch(%q) error = %v, want a web fetch refusal", tc.url, err)
			}
		})
	}
}
