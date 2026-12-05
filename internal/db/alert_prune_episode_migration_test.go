package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// TS5 (issue #49 slice 3c-1, C1 and C7): migration 0040 adds the episode
// fields to alert_prune_state on both engines and backfills them from a state
// that is not ok. As alert_storage_migration_test.go does, the test rewinds a
// migrated database: it drops the three columns, forgets 0040, sets the row
// as an older database held it and runs db.Migrate again.
func TestTS5_Migration0040AddsAndBackfillsTheEpisodeFields(t *testing.T) {
	for _, engine := range []db.Engine{db.SQLite, db.Postgres} {
		names, err := db.MigrationNames(engine)
		if err != nil {
			t.Fatalf("MigrationNames(%s): %v", engine, err)
		}
		found := false
		for _, n := range names {
			found = found || strings.HasPrefix(n, "0040_")
		}
		if !found {
			t.Errorf("no 0040_ migration in the %s directory (names: %v)", engine, names)
		}
	}

	cases := []struct {
		name        string
		state       string
		wantStarted string
		wantRemoved int64
		wantStep    int64
		checkCounts bool
	}{
		{"trimming is backfilled", "trimming", "2026-05-30T10:00:00Z", 257, 3, true},
		{"keep period not held is backfilled", "keep period not held", "2026-05-30T10:00:00Z", 257, 3, true},
		{"ok is left empty", "ok", "", 0, 0, false},
	}
	for _, tc := range cases {
		tc := tc
		for _, tgt := range dbtest.Targets(t) {
			t.Run(tc.name+"/"+tgt.Name, func(t *testing.T) {
				database := tgt.DB
				ctx := context.Background()
				names, err := db.MigrationNames(database.Engine)
				if err != nil {
					t.Fatal(err)
				}
				var name string
				for _, n := range names {
					if strings.HasPrefix(n, "0040_") {
						name = n
					}
				}
				if name == "" {
					t.Fatalf("no 0040_ migration (names: %v)", names)
				}
				for _, col := range []string{"episode_started_at", "episode_removed", "episode_max_step"} {
					if _, err := database.Exec(`ALTER TABLE alert_prune_state DROP COLUMN ` + col); err != nil {
						t.Fatalf("rewind: drop %s: %v", col, err)
					}
				}
				if _, err := database.Exec(`DELETE FROM schema_migrations WHERE version = ?`, name); err != nil {
					t.Fatalf("rewind: forget %s: %v", name, err)
				}
				if _, err := database.Exec(`UPDATE alert_prune_state SET state = ?, last_run_at = '2026-05-30T10:00:00Z', last_step = 3,
					unreported_removed = '{"1":250,"2":7}', unreported_before = 12345 WHERE id = 1`, tc.state); err != nil {
					t.Fatalf("set the old-shaped state row: %v", err)
				}

				if err := db.Migrate(ctx, database); err != nil {
					t.Fatalf("Migrate over a database with a state row: %v", err)
				}

				var started string
				var removed, step int64
				if err := database.QueryRow(`SELECT episode_started_at, episode_removed, episode_max_step FROM alert_prune_state WHERE id = 1`).Scan(&started, &removed, &step); err != nil {
					t.Fatalf("read the episode fields: %v", err)
				}
				if started != tc.wantStarted {
					t.Errorf("episode_started_at = %q, want %q", started, tc.wantStarted)
				}
				if tc.checkCounts && (removed != tc.wantRemoved || step != tc.wantStep) {
					t.Errorf("episode_removed, episode_max_step = %d, %d, want the ledger total %d and last_step %d", removed, step, tc.wantRemoved, tc.wantStep)
				}

				// A fresh row has the defaults, and Migrate again is a no-op.
				if err := db.Migrate(ctx, database); err != nil {
					t.Fatalf("second Migrate: %v", err)
				}
				var started2 string
				if err := database.QueryRow(`SELECT episode_started_at FROM alert_prune_state WHERE id = 1`).Scan(&started2); err != nil || started2 != tc.wantStarted {
					t.Errorf("after a second Migrate episode_started_at = %q (err %v), want %q", started2, err, tc.wantStarted)
				}
			})
		}
	}
}
