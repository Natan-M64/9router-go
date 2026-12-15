package dashboard

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestHandleReorderConnection_TargetID covers the provider page's tab filter:
// the row above a visible entry can be hidden in another tab, so the page sends
// the visible neighbour's id. A non-adjacent target is the case an ignored
// targetId cannot pass, and a target-only body proves the field works alone.
func TestHandleReorderConnection_TargetID(t *testing.T) {
	tests := []struct {
		name     string
		id       string
		body     map[string]string
		wantCode int
		want     []string
	}{
		{
			name:     "adjacent visible neighbour",
			id:       "ag-b",
			body:     map[string]string{"direction": "down", "targetId": "ag-c"},
			wantCode: http.StatusOK,
			want:     []string{"ag-a", "ag-c", "ag-b", "ag-d", "ag-e"},
		},
		{
			name:     "non-adjacent visible neighbour",
			id:       "ag-b",
			body:     map[string]string{"direction": "down", "targetId": "ag-e"},
			wantCode: http.StatusOK,
			want:     []string{"ag-a", "ag-c", "ag-d", "ag-e", "ag-b"},
		},
		{
			name:     "target only, no direction",
			id:       "ag-e",
			body:     map[string]string{"targetId": "ag-b"},
			wantCode: http.StatusOK,
			want:     []string{"ag-a", "ag-e", "ag-b", "ag-c", "ag-d"},
		},
		{
			name:     "unknown target is a client error",
			id:       "ag-b",
			body:     map[string]string{"direction": "down", "targetId": "does-not-exist"},
			wantCode: http.StatusBadRequest,
			want:     []string{"ag-a", "ag-b", "ag-c", "ag-d", "ag-e"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, cleanup := setupTestDB(t)
			defer cleanup()
			router := setupTestRouter(repo)

			ctx := context.Background()
			for i, id := range []string{"ag-a", "ag-b", "ag-c", "ag-d", "ag-e"} {
				if err := repo.CreateProviderConnection(ctx, id, "antigravity", "oauth", id, `{"accessToken":"t"}`); err != nil {
					t.Fatalf("seed %s: %v", id, err)
				}
				if err := repo.SetConnectionPriority(id, i+1); err != nil {
					t.Fatalf("priority %s: %v", id, err)
				}
			}

			body, err := json.Marshal(tt.body)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/connections/"+tt.id+"/reorder", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.wantCode, rec.Body.String())
			}

			conns, err := repo.GetProviderConnections("antigravity", false)
			if err != nil {
				t.Fatalf("read pool: %v", err)
			}
			got := make([]string, 0, len(conns))
			for _, c := range conns {
				got = append(got, c.ID)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("pool = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("pool = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestReorderConnectionResponseAndErrors(t *testing.T) {
	for _, tt := range []struct {
		name, path, body string
		code             int
	}{
		{"direction", "/api/connections/a/reorder", `{"direction":"down"}`, http.StatusOK},
		{"provider alias", "/api/providers/a/reorder", `{"direction":"down"}`, http.StatusOK},
		{"foreign target", "/api/connections/a/reorder", `{"targetId":"foreign"}`, http.StatusBadRequest},
		{"invalid direction", "/api/connections/a/reorder", `{"direction":"sideways","targetId":"b"}`, http.StatusBadRequest},
		{"missing direction", "/api/connections/a/reorder", `{}`, http.StatusBadRequest},
		{"missing source", "/api/connections/missing/reorder", `{"direction":"up"}`, http.StatusNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, cleanup := setupTestDB(t)
			defer cleanup()
			for _, seed := range []struct{ id, provider string }{{"a", "antigravity"}, {"b", "antigravity"}, {"foreign", "opencode"}} {
				if err := repo.CreateProviderConnection(context.Background(), seed.id, seed.provider, "oauth", seed.id, `{}`); err != nil {
					t.Fatal(err)
				}
			}
			rec := httptest.NewRecorder()
			setupTestRouter(repo).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, tt.path, bytes.NewBufferString(tt.body)))
			if rec.Code != tt.code {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.code, rec.Body.String())
			}
			if tt.code == http.StatusOK {
				var result struct {
					Status      string           `json:"status"`
					ID          string           `json:"id"`
					Connections []map[string]any `json:"connections"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				if result.Status != "ok" || result.ID != "a" || len(result.Connections) != 2 {
					t.Fatalf("response = %s", rec.Body.String())
				}
			}
		})
	}
}

func TestReorderResponseRedactsCredentials(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	const secret = "unique-secret-never-return-this"
	if err := repo.CreateProviderConnection(context.Background(), "secret-a", "antigravity", "oauth", "account", `{"apiKey":"`+secret+`","accessToken":"`+secret+`","refreshToken":"`+secret+`","providerSpecificData":{"controlKey":"`+secret+`"}}`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	setupTestRouter(repo).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/connections/secret-a/reorder", bytes.NewBufferString(`{"direction":"up"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(secret)) {
		t.Fatal("response leaked provider credentials")
	}
	var response struct {
		Connections []map[string]any `json:"connections"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Connections) != 1 || response.Connections[0]["id"] != "secret-a" {
		t.Fatalf("missing connection envelope: %s", rec.Body.String())
	}
}

func TestReorderDirectionTargetReplay(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	for i, id := range []string{"a", "b", "c"} {
		if err := repo.CreateProviderConnection(context.Background(), id, "antigravity", "oauth", id, `{}`); err != nil {
			t.Fatal(err)
		}
		if err := repo.SetConnectionPriority(id, i+1); err != nil {
			t.Fatal(err)
		}
	}
	router := setupTestRouter(repo)
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/connections/a/reorder", bytes.NewBufferString(`{"direction":"down","targetId":"c"}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d", i, rec.Code)
		}
	}
	conns, err := repo.GetProviderConnections("antigravity", false)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"b", "c", "a"} {
		if conns[i].ID != id {
			t.Fatalf("after replay: %s,%s,%s", conns[0].ID, conns[1].ID, conns[2].ID)
		}
	}
}
