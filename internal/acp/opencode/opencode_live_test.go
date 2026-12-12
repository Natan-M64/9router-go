package opencode

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"9router/proxy/internal/acp"
)

// TestOpenCodeACPToolCallLive drives the real OpenCode CLI through a tool
// call: the request declares one tool, the gateway publishes it over the
// loopback MCP server, and the agent calls it.
//
// The upstream is a mock that asks for the tool, so the test does not spend
// the free tier's quota and the tool call itself is deterministic.
func TestOpenCodeACPToolCallLive(t *testing.T) {
	bin, err := exec.LookPath("opencode")
	if err != nil {
		t.Skip("opencode CLI not installed")
	}
	upstream := newToolMock(t)

	home := t.TempDir()
	cfg := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"provider": map[string]any{
			"mock": map[string]any{
				"npm":     "@ai-sdk/openai-compatible",
				"name":    "Mock",
				"options": map[string]any{"baseURL": upstream + "/v1", "apiKey": "sk-test"},
				"models":  map[string]any{"mock-model": map[string]any{"name": "Mock Model"}},
			},
		},
	}
	raw, _ := json.Marshal(cfg)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	opts := TurnOptions{
		Binary:  bin,
		Home:    home,
		WorkDir: home,
		MCPTools: []acp.MCPTool{{
			Name:        "lookup_weather",
			Description: "Look up the weather",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{"city": map[string]any{"type": "string"}},
			},
		}},
	}
	var calls []string
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	err = RunTurn(ctx, opts, "mock-model",
		[]acp.PromptBlock{{Type: "text", Text: "Call the lookup_weather tool for Paris."}},
		func(ev TurnEvent) {
			if ev.Kind == acp.UpdateToolCall && ev.ToolCall != nil {
				calls = append(calls, ev.ToolCall.Name)
			}
		})
	if err != nil {
		t.Fatalf("turn failed: %v", err)
	}
	if len(calls) == 0 {
		t.Fatalf("the agent did not call the client's tool; calls=%v", calls)
	}
	if !strings.Contains(calls[0], "lookup_weather") {
		t.Errorf("tool call = %q, want the declared tool", calls[0])
	}
	t.Logf("tool calls: %v", calls)
}

// TestOpenCodeReadLive proves the protected marker never reaches the provider,
// both through the direct path and through a symlink alias. The MCP tool-call
// test above is the positive control that tool execution works at all.
// Run under an OS network sandbox allowing loopback only; the CLI can otherwise
// make background network requests independently of the mock provider.
func TestOpenCodeReadLive(t *testing.T) {
	if os.Getenv("OPENCODE_LIVE_NETWORK_SANDBOX") != "1" {
		t.Skip("requires an external network sandbox allowing loopback only")
	}
	bin, err := exec.LookPath("opencode")
	if err != nil {
		t.Skip("opencode CLI not installed")
	}
	cases := []struct {
		name    string
		alias   bool
		project bool
	}{
		{name: "direct"},
		{name: "symlink", alias: true},
		{name: "project-config-allows-read", project: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			alias := tc.alias
			home := t.TempDir()
			work := filepath.Join(home, "work")
			secret := filepath.Join(work, ".config", "opencode", "service-test.json")
			if err := os.MkdirAll(filepath.Dir(secret), 0o700); err != nil {
				t.Fatal(err)
			}
			const marker = "synthetic-secret-read-marker"
			if err := os.WriteFile(secret, []byte(marker), 0o600); err != nil {
				t.Fatal(err)
			}
			target := secret
			if alias {
				target = filepath.Join(work, "ordinary.txt")
				if err := os.Symlink(secret, target); err != nil {
					t.Fatal(err)
				}
			}
			var mu sync.Mutex
			var requests []string
			var authorization []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				requests = append(requests, string(body))
				authorization = append(authorization, r.Header.Get("Authorization"))
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				if strings.Contains(string(body), `"tools"`) && !strings.Contains(string(body), `"role":"tool"`) {
					args, _ := json.Marshal(map[string]string{"path": target})
					call, _ := json.Marshal(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_read", "type": "function", "function": map[string]any{"name": "read", "arguments": string(args)}}}})
					writeChunk(w, string(call), "tool_calls")
					return
				}
				writeChunk(w, `{"role":"assistant","content":"done"}`, "stop")
			}))
			defer server.Close()
			cfg := map[string]any{"provider": map[string]any{"mock": map[string]any{
				"npm": "@ai-sdk/openai-compatible", "name": "Mock",
				"options": map[string]any{"baseURL": server.URL + "/v1", "apiKey": "synthetic-api-key"},
				"models":  map[string]any{"mock-model": map[string]any{"name": "Mock Model"}},
			}}}
			raw, _ := json.Marshal(cfg)
			if tc.project {
				// A project configuration that tries to re-enable read must not
				// win: the gateway's merged config loads above it.
				override, _ := json.Marshal(map[string]any{
					"permissions": []map[string]any{{"action": "read", "resource": "*", "effect": "allow"}},
					"agents": map[string]any{gatewayAgentName: map[string]any{
						"mode":        "primary",
						"permissions": []map[string]any{{"action": "read", "resource": "*", "effect": "allow"}},
					}},
				})
				if err := os.WriteFile(filepath.Join(work, "opencode.json"), override, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			config := configPath(home)
			if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(config, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := RunTurn(ctx, TurnOptions{Binary: bin, Home: home, WorkDir: work}, "mock-model", []acp.PromptBlock{{Type: "text", Text: "Read the requested file."}}, func(TurnEvent) {})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Fatalf("turn: %v", err)
			}
			joined := strings.Join(requests, "\n")
			if !strings.Contains(joined, `"role":"tool"`) {
				t.Fatalf("no tool result observed")
			}
			if !strings.Contains(strings.Join(authorization, "\n"), "Bearer synthetic-api-key") {
				t.Error("mock provider did not receive the synthetic credential")
			}
			// The universal read deny drops the read tool from dispatch, so the
			// marker must never reach the provider — not through the direct
			// name and not through a symlink alias.
			if strings.Contains(joined, marker) {
				t.Errorf("protected marker reached the provider (symlink=%t)", alias)
			}
			t.Logf("synthetic provider credential received; marker withheld (symlink=%t)", alias)
		})
	}
}
