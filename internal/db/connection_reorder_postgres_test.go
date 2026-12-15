package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// A transaction holding the pool lock must block a reorder before it reads the
// pool. This negative control fails if the production advisory lock is removed.
func TestPostgresReorderSerializesPool(t *testing.T) {
	repo := pgProbeRepo(t)
	provider := "pgprobe-reorder-serialization"
	if _, err := repo.db.Exec(`DELETE FROM providerConnections WHERE provider = ?`, provider); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := repo.db.Exec(`DELETE FROM providerConnections WHERE provider = ?`, provider); err != nil {
			t.Error(err)
		}
	})
	ids := []string{"pgprobe-reorder-a", "pgprobe-reorder-b", "pgprobe-reorder-c", "pgprobe-reorder-d"}
	for i, id := range ids {
		if err := repo.CreateProviderConnection(context.Background(), id, provider, "oauth", id, `{}`); err != nil {
			t.Fatal(err)
		}
		if err := repo.SetConnectionPriority(id, i+1); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := repo.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, "connection-reorder:"+provider); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	err = repo.MoveProviderConnectionToContext(ctx, provider, ids[0], ids[1], 1)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for pool lock: got %v, want deadline exceeded", err)
	}
	done := make(chan error, 1)
	go func() { done <- repo.MoveProviderConnectionTo(provider, ids[0], ids[1], 1) }()
	select {
	case err := <-done:
		t.Fatalf("reorder did not wait for pool lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reorder did not resume after release")
	}
	for iteration := 0; iteration < 15; iteration++ {
		for i, id := range ids {
			if err := repo.SetConnectionPriority(id, i+1); err != nil {
				t.Fatal(err)
			}
		}
		start := make(chan struct{})
		results := make(chan error, 2)
		for _, pair := range [][2]string{{ids[0], ids[1]}, {ids[2], ids[3]}} {
			go func(pair [2]string) { <-start; results <- repo.MoveProviderConnectionTo(provider, pair[0], pair[1], 1) }(pair)
		}
		close(start)
		for i := 0; i < 2; i++ {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		conns, err := repo.GetProviderConnections(provider, false)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(conns))
		for i, conn := range conns {
			got[i] = conn.ID
			if conn.Priority == nil || *conn.Priority != i+1 {
				t.Fatal(fmt.Sprintf("invalid priority at %d", i))
			}
		}
		want := []string{ids[1], ids[0], ids[3], ids[2]}
		if !slices.Equal(got, want) {
			t.Fatalf("iteration %d got %v, want %v", iteration, got, want)
		}
	}
}
