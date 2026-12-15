//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"9router/proxy/internal/auth"
)

func TestConnectionReorderProductionAuthAndRedaction(t *testing.T) {
	env := newEnv(t)
	if err := env.Repo.UpdateSettingsRaw(map[string]any{"requireLogin": true}); err != nil {
		t.Fatal(err)
	}
	const secret = "test-reorder-secret-never-return"
	if err := env.Repo.CreateProviderConnection(context.Background(), "reorder-real", "antigravity", "oauth", "test", `{"accessToken":"`+secret+`","refreshToken":"`+secret+`"}`); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"direction": "up"}
	for _, path := range []string{"/api/connections/reorder-real/reorder", "/api/providers/reorder-real/reorder"} {
		t.Run(path, func(t *testing.T) {
			denied := env.Post(t, path, body, WithoutAPIKey())
			if denied.Status != http.StatusUnauthorized {
				t.Fatalf("anonymous status = %d, want 401", denied.Status)
			}
			// Reordering already accepts engine keys. Pin the existing access
			// contract while ensuring it never exposes provider credentials.
			engine := env.Post(t, path, body)
			if engine.Status != http.StatusOK || strings.Contains(string(engine.Body), secret) {
				t.Fatalf("engine key response status = %d, leaked credential = %v", engine.Status, strings.Contains(string(engine.Body), secret))
			}
			allowed := env.Post(t, path, body, WithoutAPIKey(), WithHeader(auth.CLITokenHeader, auth.CLIToken()))
			if allowed.Status != http.StatusOK {
				t.Fatalf("operator status = %d, body = %s", allowed.Status, allowed.Body)
			}
			if strings.Contains(string(allowed.Body), secret) {
				t.Fatal("response leaked credential")
			}
			var response struct {
				Connections []struct {
					ID string `json:"id"`
				} `json:"connections"`
			}
			allowed.Decode(t, &response)
			if len(response.Connections) != 1 || response.Connections[0].ID != "reorder-real" {
				t.Fatalf("unexpected response: %s", allowed.Body)
			}
		})
	}
}
