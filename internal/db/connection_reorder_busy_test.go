package db

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func TestReorderSQLiteBusyRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reorder.sqlite")
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(0)"
	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	reader, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err = writer.Exec(`CREATE TABLE providerConnections (id TEXT PRIMARY KEY, provider TEXT, priority INTEGER, updatedAt TEXT, createdAt TEXT); INSERT INTO providerConnections VALUES ('a', 'p', 1, '', ''), ('b', 'p', 2, '', ''), ('c', 'p', 3, '', '')`); err != nil {
		t.Fatal(err)
	}
	lock, err := writer.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.Exec(`UPDATE providerConnections SET priority = CASE id WHEN 'b' THEN 3 WHEN 'c' THEN 2 ELSE priority END`); err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(reader)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err = repo.ReorderProviderConnectionsContext(ctx, "p", "a", 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("reorder under persistent lock = %v, want deadline exceeded", err)
	}
	err = repo.ReorderProviderConnectionsContext(context.Background(), "p", "a", 1)
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != sqlite3.SQLITE_BUSY {
		t.Fatalf("persistent lock error = %v, want SQLite busy", err)
	}
	result := make(chan error, 1)
	go func() { result <- repo.ReorderProviderConnectionsContext(context.Background(), "p", "a", 1) }()
	select {
	case err = <-result:
		t.Fatalf("reorder returned while lock held: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	if err = lock.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reorder did not finish after contention was released")
	}
	rows, err := reader.Query(`SELECT id, priority FROM providerConnections ORDER BY priority`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	want := []string{"c", "a", "b"}
	count := 0
	for rows.Next() {
		var id string
		var priority int
		if err := rows.Scan(&id, &priority); err != nil {
			t.Fatal(err)
		}
		if count >= len(want) || id != want[count] || priority != count+1 {
			t.Fatalf("row %d = (%s, %d), want contiguous order %v", count, id, priority, want)
		}
		count++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if count != len(want) {
		t.Fatalf("got %d rows, want contiguous order %v", count, want)
	}
}
