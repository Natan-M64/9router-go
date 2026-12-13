package db

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// The dashboard's health reset advertised "health state and rate-limit locks
// reset", but only cleared modelLock_*: a connection parked by
// LockConnectionRateLimit kept its rateLimitedUntil, so the selector still
// skipped it and the next request answered "all in cooldown" until the
// original window expired. The reset must clear that park too.
func TestResetProviderHealth_ClearsAccountCooldown(t *testing.T) {
	repo, cleanup := setupHealthConnTestDB(t)
	defer cleanup()
	insertTestConn(t, repo)

	ctx := context.Background()
	until := time.Now().UTC().Add(40 * time.Minute).Truncate(time.Second)
	if err := repo.LockConnectionRateLimit(ctx, "conn-1", until, 2, 429, "hourly ceiling"); err != nil {
		t.Fatalf("LockConnectionRateLimit: %v", err)
	}
	if _, ok := ConnectionCooldownUntil(readConnData(t, repo, "conn-1")); !ok {
		t.Fatal("precondition: the connection must carry a cooldown before the reset")
	}

	if err := repo.ResetProviderHealth(ctx, "openai", ""); err != nil {
		t.Fatalf("ResetProviderHealth: %v", err)
	}
	if got, ok := ConnectionCooldownUntil(readConnData(t, repo, "conn-1")); ok {
		t.Errorf("cooldown survived the reset: %s", got.Format(time.RFC3339))
	}
	if got := repo.GetConnectionBackoffLevel(ctx, "conn-1"); got != 0 {
		t.Errorf("backoffLevel = %d, want 0", got)
	}
}

func TestResetProviderHealth_ModelKeepsAccountCooldown(t *testing.T) {
	repo, cleanup := setupHealthConnTestDB(t)
	defer cleanup()
	insertTestConn(t, repo)
	ctx := context.Background()
	until := time.Now().UTC().Add(40 * time.Minute).Truncate(time.Second)
	if err := repo.LockConnectionRateLimit(ctx, "conn-1", until, 2, 429, "hourly ceiling"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec(`UPDATE providerConnections SET data = json_set(data, ?, ?, ?, ?) WHERE id = ?`,
		modelLockDataKey("gpt-4"), until.Format(time.RFC3339), modelLockDataKey("gpt-5"), until.Format(time.RFC3339), "conn-1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.ResetProviderHealth(ctx, "openai", "gpt-4"); err != nil {
		t.Fatal(err)
	}
	data := readConnData(t, repo, "conn-1")
	if checkConnectionModelLock(data, "gpt-4") || !checkConnectionModelLock(data, "gpt-5") {
		t.Errorf("model locks after scoped reset: %s", data)
	}
	if got, ok := ConnectionCooldownUntil(data); !ok || !got.Equal(until) {
		t.Errorf("account cooldown = %v, %t; want %v", got, ok, until)
	}
	if got := repo.GetConnectionBackoffLevel(ctx, "conn-1"); got != 2 {
		t.Errorf("backoffLevel = %d, want 2", got)
	}
}

func TestResetProviderHealth_ModelClearsBackoffWithoutAccountCooldown(t *testing.T) {
	repo, cleanup := setupHealthConnTestDB(t)
	defer cleanup()
	insertTestConn(t, repo)
	ctx := context.Background()
	if err := repo.LockConnectionModel(ctx, "conn-1", "gpt-4", 600, 2); err != nil {
		t.Fatal(err)
	}
	if err := repo.ResetProviderHealth(ctx, "openai", "gpt-4"); err != nil {
		t.Fatal(err)
	}
	if got := repo.GetConnectionBackoffLevel(ctx, "conn-1"); got != 0 {
		t.Errorf("backoffLevel = %d, want 0", got)
	}
}

// TestResetProviderHealthModelDifferential executes the production reset on both engines.
func TestResetProviderHealthModelDifferential(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var repo *Repo
			if engine == "postgres" {
				repo = pgProbeRepo(t)
			} else {
				var cleanup func()
				repo, cleanup = setupHealthConnTestDB(t)
				t.Cleanup(cleanup)
			}
			const id = "pgprobe-reset-model"
			const provider = "pgprobe-reset-provider"
			t.Cleanup(func() { _, _ = repo.db.Exec(`DELETE FROM providerConnections WHERE id = ?`, id) })
			ctx := context.Background()
			future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
			past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
			cases := []struct {
				name, data  string
				wantBackoff int
			}{
				{"sole dotted model", `{"modelLock_vendor/model.v1":"` + future + `","backoffLevel":3,"other":"keep"}`, 0},
				{"another active model", `{"modelLock_vendor/model.v1":"` + future + `","modelLock_other":"` + future + `","backoffLevel":3}`, 3},
				{"expired model", `{"modelLock_vendor/model.v1":"` + future + `","modelLock_other":"` + past + `","backoffLevel":3}`, 0},
				{"account cooldown", `{"modelLock_vendor/model.v1":"` + future + `","rateLimitedUntil":"` + future + `","backoffLevel":3}`, 3},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					_, err := repo.db.Exec(`DELETE FROM providerConnections WHERE id = ?`, id)
					if err != nil {
						t.Fatal(err)
					}
					_, err = repo.db.Exec(`INSERT INTO providerConnections (id, provider, authType, data, createdAt, updatedAt) VALUES (?, ?, 'apikey', ?, ?, ?)`, id, provider, tc.data, future, future)
					if err != nil {
						t.Fatal(err)
					}
					if err := repo.ResetProviderHealth(ctx, provider, "vendor/model.v1"); err != nil {
						t.Fatal(err)
					}
					data := readConnData(t, repo, id)
					var fields map[string]any
					if err := json.Unmarshal([]byte(data), &fields); err != nil {
						t.Fatal(err)
					}
					if value, ok := fields["modelLock_vendor/model.v1"]; !ok || value != nil {
						t.Fatalf("target not cleared to null: %s", data)
					}
					if tc.name == "sole dotted model" && fields["other"] != "keep" {
						t.Errorf("unrelated field changed: %s", data)
					}
					if got := repo.GetConnectionBackoffLevel(ctx, id); got != tc.wantBackoff {
						t.Errorf("backoff = %d, want %d; data=%s", got, tc.wantBackoff, data)
					}
					if tc.name == "another active model" && !checkConnectionModelLock(data, "other") {
						t.Errorf("other lock lost: %s", data)
					}
					if tc.name == "account cooldown" {
						if until, ok := ConnectionCooldownUntil(data); !ok || until.Format(time.RFC3339) != future {
							t.Errorf("account cooldown lost: %s", data)
						}
					}
				})
			}
		})
	}
}

func TestResetProviderHealthBroadDifferential(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var repo *Repo
			if engine == "postgres" {
				repo = pgProbeRepo(t)
				repo.db.SetMaxOpenConns(1)
				_, err := repo.db.Exec(`CREATE TEMP TABLE providerConnections (id TEXT PRIMARY KEY, provider TEXT, authType TEXT, data TEXT, createdAt TEXT, updatedAt TEXT)`)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var cleanup func()
				repo, cleanup = setupHealthConnTestDB(t)
				t.Cleanup(cleanup)
			}
			future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
			data := `{"modelLock_vendor/model.v1":"` + future + `","modelLock_other.v2":"` + future + `","rateLimitedUntil":"` + future + `","backoffLevel":4,"accountLockedUntil":"` + future + `","other":{"x":1}}`
			for _, id := range []string{"broad-a", "broad-b"} {
				provider := id
				_, err := repo.db.Exec(`INSERT INTO providerConnections (id, provider, authType, data, createdAt, updatedAt) VALUES (?, ?, 'apikey', ?, ?, ?)`, id, provider, data, future, future)
				if err != nil {
					t.Fatal(err)
				}
			}
			assertRow := func(id string, reset bool) {
				t.Helper()
				raw := readConnData(t, repo, id)
				var fields map[string]any
				if err := json.Unmarshal([]byte(raw), &fields); err != nil {
					t.Fatal(err)
				}
				for _, key := range []string{"modelLock_vendor/model.v1", "modelLock_other.v2", "rateLimitedUntil"} {
					v, ok := fields[key]
					if !ok || (reset && v != nil) || (!reset && v != future) {
						t.Errorf("%s: %s = %v; reset %v", id, key, v, reset)
					}
				}
				want := float64(4)
				if reset {
					want = 0
				}
				if fields["backoffLevel"] != want || fields["accountLockedUntil"] != future {
					t.Errorf("%s: unexpected fields: %s", id, raw)
				}
				if other, ok := fields["other"].(map[string]any); !ok || other["x"] != float64(1) {
					t.Errorf("%s: unrelated field lost: %s", id, raw)
				}
			}
			if err := repo.ResetProviderHealth(context.Background(), "broad-a", ""); err != nil {
				t.Fatal(err)
			}
			assertRow("broad-a", true)
			assertRow("broad-b", false)
			if err := repo.ResetProviderHealth(context.Background(), "", ""); err != nil {
				t.Fatal(err)
			}
			assertRow("broad-a", true)
			assertRow("broad-b", true)
		})
	}
}

func TestResetProviderHealthBroadCASConflict(t *testing.T) {
	repo, cleanup := setupHealthConnTestDB(t)
	defer cleanup()
	insertTestConn(t, repo)
	future := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	snapshot := `{"modelLock_old":"` + future + `","backoffLevel":2,"other":"before"}`
	current := `{"modelLock_old":"` + future + `","modelLock_new.v1":"` + future + `","backoffLevel":7,"other":"after"}`
	if _, err := repo.db.Exec(`UPDATE providerConnections SET data = ? WHERE id = ?`, current, "conn-1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.clearBroadConnectionHealth(context.Background(), "conn-1", "openai", snapshot); err != nil {
		t.Fatal(err)
	}
	raw := readConnData(t, repo, "conn-1")
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	if fields["modelLock_old"] != nil || fields["modelLock_new.v1"] != future || fields["backoffLevel"] != float64(7) || fields["other"] != "after" {
		t.Fatalf("conflict lost concurrent update: %s", raw)
	}
}

func TestResetProviderHealthSpecificSnapshotAndCancellation(t *testing.T) {
	for _, engine := range []string{"sqlite", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var repo *Repo
			if engine == "postgres" {
				repo = pgProbeRepo(t)
			} else {
				var cleanup func()
				repo, cleanup = setupHealthConnTestDB(t)
				t.Cleanup(cleanup)
			}
			const id, provider, model = "pgprobe-specific-snapshot", "pgprobe-specific-provider", "model.v1"
			t.Cleanup(func() { _, _ = repo.db.Exec(`DELETE FROM providerConnections WHERE id = ?`, id) })
			old := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
			renewed := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
			snapshot := `{"modelLock_model.v1":"` + old + `","backoffLevel":2}`
			current := `{"modelLock_model.v1":"` + renewed + `","backoffLevel":7,"other":"keep"}`
			_, err := repo.db.Exec(`INSERT INTO providerConnections (id, provider, authType, data, createdAt, updatedAt) VALUES (?, ?, 'apikey', ?, ?, ?)`, id, provider, current, old, old)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.clearSpecificConnectionModelLock(context.Background(), id, provider, model, snapshot); err != nil {
				t.Fatal(err)
			}
			if got := readConnData(t, repo, id); got != current {
				t.Fatalf("renewed lock changed: %s", got)
			}
			for _, scope := range []struct{ provider, model string }{{"", ""}, {provider, ""}, {provider, model}} {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				if err := repo.ResetProviderHealth(ctx, scope.provider, scope.model); !errors.Is(err, context.Canceled) {
					t.Errorf("scope %+v: got %v, want context canceled", scope, err)
				}
			}
			if got := readConnData(t, repo, id); got != current {
				t.Fatalf("canceled reset changed data: %s", got)
			}
			unchangedLock := `{"modelLock_model.v1":"` + old + `","backoffLevel":2,"other":"changed"}`
			if _, err := repo.db.Exec(`UPDATE providerConnections SET data = ? WHERE id = ?`, unchangedLock, id); err != nil {
				t.Fatal(err)
			}
			if err := repo.clearSpecificConnectionModelLock(context.Background(), id, provider, model, snapshot); err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal([]byte(readConnData(t, repo, id)), &fields); err != nil {
				t.Fatal(err)
			}
			if fields["modelLock_model.v1"] != nil || fields["other"] != "changed" || fields["backoffLevel"] != float64(0) {
				t.Fatalf("unchanged lock not reset safely: %v", fields)
			}
		})
	}
}

// A ban park is a different verdict from a spent quota window: it climbs an
// escalating ladder and is released by a successful request or a repaired
// account, not by an operator's rate-limit reset.
func TestResetProviderHealth_KeepsAccountBanPark(t *testing.T) {
	repo, cleanup := setupHealthConnTestDB(t)
	defer cleanup()
	insertTestConn(t, repo)

	ctx := context.Background()
	if _, _, err := repo.RecordConnectionAccountBanFailure("conn-1"); err != nil {
		t.Fatalf("RecordConnectionAccountBanFailure: %v", err)
	}
	if err := repo.ResetProviderHealth(ctx, "openai", ""); err != nil {
		t.Fatalf("ResetProviderHealth: %v", err)
	}
	if until, ok := ConnectionAccountLockUntil(readConnData(t, repo, "conn-1")); !ok || !until.After(time.Now()) {
		t.Errorf("ban park was cleared by the rate-limit reset (until=%v, ok=%v)", until, ok)
	}
}
