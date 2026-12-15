package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// A filtered view can show b and e as neighbours while c and d are hidden.
// Moving b down must place it after e, not after the hidden c.
func TestFilteredConnectionReorder(t *testing.T) {
	for _, endpoint := range []string{"registered route table", "handler"} {
		t.Run(endpoint, func(t *testing.T) {
			repo, cleanup := setupTestDB(t)
			defer cleanup()
			for i, id := range []string{"ag-a", "ag-b", "ag-c", "ag-d", "ag-e"} {
				if err := repo.CreateProviderConnection(context.Background(), id, "antigravity", "oauth", id, `{}`); err != nil {
					t.Fatalf("seed %s: %v", id, err)
				}
				if err := repo.SetConnectionPriority(id, i+1); err != nil {
					t.Fatalf("priority %s: %v", id, err)
				}
			}
			router := setupTestRouter(repo)
			if endpoint == "handler" {
				// Mount the handler separately to expose its behavior even when the
				// production route has not been registered.
				router = chi.NewRouter()
				router.Post("/api/connections/{id}/reorder", NewDashboardHandler(repo).HandleReorderConnection)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/connections/ag-b/reorder", strings.NewReader(`{"direction":"down","targetId":"ag-e"}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			conns, err := repo.GetProviderConnections("antigravity", false)
			if err != nil {
				t.Fatalf("read pool: %v", err)
			}
			var got []string
			for _, conn := range conns {
				got = append(got, conn.ID)
			}
			want := []string{"ag-a", "ag-c", "ag-d", "ag-e", "ag-b"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("pool = %v, want %v", got, want)
			}
		})
	}
}
