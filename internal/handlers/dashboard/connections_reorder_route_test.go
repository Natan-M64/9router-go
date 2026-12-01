package dashboard

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestHandleReorderConnection_RouteRegistered pins the route the dashboard's
// priority chevrons call. The handler and Repo.ReorderProviderConnections both
// existed while RegisterRoutes never mounted POST /api/connections/{id}/reorder,
// so every click on the provider page answered 404 and the pool never moved.
func TestHandleReorderConnection_RouteRegistered(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	router := setupTestRouter(repo)

	ctx := context.Background()
	seed := []string{"ag-one", "ag-two", "ag-three"}
	for i, id := range seed {
		if err := repo.CreateProviderConnection(ctx, id, "antigravity", "oauth", id, `{"accessToken":"tok-`+id+`"}`); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
		if err := repo.SetConnectionPriority(id, i+1); err != nil {
			t.Fatalf("priority %s: %v", id, err)
		}
	}

	tests := []struct {
		name      string
		id        string
		direction string
		wantCode  int
		wantOrder []string
	}{
		{
			name:      "down swaps the row with the next one",
			id:        "ag-one",
			direction: "down",
			wantCode:  http.StatusOK,
			wantOrder: []string{"ag-two", "ag-one", "ag-three"},
		},
		{
			name:      "up swaps the row with the previous one",
			id:        "ag-three",
			direction: "up",
			wantCode:  http.StatusOK,
			wantOrder: []string{"ag-two", "ag-three", "ag-one"},
		},
		{
			name:      "invalid direction is rejected",
			id:        "ag-two",
			direction: "sideways",
			wantCode:  http.StatusBadRequest,
			wantOrder: []string{"ag-two", "ag-three", "ag-one"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"direction": tt.direction})
			if err != nil {
				t.Fatalf("marshal body: %v", err)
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
			if len(got) != len(tt.wantOrder) {
				t.Fatalf("pool = %v, want %v", got, tt.wantOrder)
			}
			for i := range got {
				if got[i] != tt.wantOrder[i] {
					t.Fatalf("pool = %v, want %v", got, tt.wantOrder)
				}
			}
		})
	}
}

// TestHandleReorderConnection_MatchesVisibleOrder drives the endpoint the way
// the provider page does: take the list exactly as GET /api/connections renders
// it, click "down" on the row at a given visible index, and assert that the
// next render shows the two rows swapped. Rows created through the UI start
// with a NULL priority, which is the ordering the page actually meets.
func TestHandleReorderConnection_MatchesVisibleOrder(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	router := setupTestRouter(repo)

	ctx := context.Background()
	for _, id := range []string{"ag-a", "ag-b", "ag-c", "ag-d", "ag-e"} {
		if err := repo.CreateProviderConnection(ctx, id, "antigravity", "oauth", id, `{"accessToken":"t"}`); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}

	visible := func() []string {
		conns, err := repo.GetProviderConnections("antigravity", false)
		if err != nil {
			t.Fatalf("read pool: %v", err)
		}
		ids := make([]string, 0, len(conns))
		for _, c := range conns {
			ids = append(ids, c.ID)
		}
		return ids
	}

	before := visible()
	if len(before) != 5 {
		t.Fatalf("pool = %v, want 5 rows", before)
	}

	// Click "down" on the first visible row, as the page does.
	body, err := json.Marshal(map[string]string{"direction": "down"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/connections/"+before[0]+"/reorder", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	after := visible()
	if after[0] != before[1] || after[1] != before[0] {
		t.Fatalf("after = %v, want %v with the first two swapped", after, before)
	}
	for i := 2; i < len(before); i++ {
		if after[i] != before[i] {
			t.Fatalf("after = %v, want %v with only the first two swapped", after, before)
		}
	}
}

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

// TestHandleReorderConnection_ResponseCarriesNoCredentials pins the response
// shape: the pool rows are hydrated with upstream credentials, so the reorder
// endpoint must not return them. Both dashboard callers refresh through
// GET /api/connections instead.
func TestHandleReorderConnection_ResponseCarriesNoCredentials(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	router := setupTestRouter(repo)

	ctx := context.Background()
	for i, id := range []string{"ag-a", "ag-b"} {
		if err := repo.CreateProviderConnection(ctx, id, "antigravity", "oauth", id, `{"accessToken":"secret-`+id+`"}`); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
		if err := repo.SetConnectionPriority(id, i+1); err != nil {
			t.Fatalf("priority %s: %v", id, err)
		}
	}

	body, err := json.Marshal(map[string]string{"direction": "down"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/connections/ag-a/reorder", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); strings.Contains(got, "secret-") || strings.Contains(got, `"connections"`) {
		t.Fatalf("response leaks pool rows: %s", got)
	}
}
