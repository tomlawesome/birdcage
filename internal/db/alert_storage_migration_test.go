package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// S1 (issue #49 slice 3a): migration 0038 creates alert_storage on both
// engines and fills it from the alerts already there.
//
// dbtest databases arrive fully migrated and the harness cannot stop at
// 0037, so (as fold_migration_test.go does) the test rewinds: it drops every
// trigger on alerts and the alert_storage table, forgets the 0038 record,
// loads alerts as an older database would hold them, and runs db.Migrate
// again. The Postgres trigger functions the builder defines are left in place,
// so the migration must create them with CREATE OR REPLACE.
func TestAlertStorageS1_MigrationFillsFromExistingAlerts(t *testing.T) {
	for _, engine := range []db.Engine{db.SQLite, db.Postgres} {
		names, err := db.MigrationNames(engine)
		if err != nil {
			t.Fatalf("MigrationNames(%s): %v", engine, err)
		}
		found := false
		for _, n := range names {
			found = found || strings.HasPrefix(n, "0038_")
		}
		if !found {
			t.Errorf("no 0038_ migration in the %s directory (names: %v)", engine, names)
		}
	}

	for _, tgt := range dbtest.Targets(t) {
		t.Run(tgt.Name, func(t *testing.T) {
			database := tgt.DB
			ctx := context.Background()

			names, err := db.MigrationNames(database.Engine)
			if err != nil {
				t.Fatalf("MigrationNames: %v", err)
			}
			var name string
			for _, n := range names {
				if strings.HasPrefix(n, "0038_") {
					name = n
				}
			}
			if name == "" {
				t.Fatalf("no 0038_ migration (names: %v)", names)
			}

			// Rewind: no triggers on alerts, no alert_storage, 0038 forgotten.
			var trigQ string
			if database.Engine == db.Postgres {
				trigQ = `SELECT tgname FROM pg_trigger WHERE tgrelid = 'alerts'::regclass AND NOT tgisinternal`
			} else {
				trigQ = `SELECT name FROM sqlite_master WHERE type = 'trigger' AND tbl_name = 'alerts'`
			}
			rows, err := database.Query(trigQ)
			if err != nil {
				t.Fatalf("list triggers: %v", err)
			}
			var trigs []string
			for rows.Next() {
				var n string
				if err := rows.Scan(&n); err != nil {
					t.Fatal(err)
				}
				trigs = append(trigs, n)
			}
			_ = rows.Close()
			if len(trigs) == 0 {
				t.Fatal("no trigger on alerts: the migration must keep alert_storage current with triggers")
			}
			for _, n := range trigs {
				if _, err := database.Exec(`DROP TRIGGER "` + n + `" ON alerts`); err != nil && database.Engine == db.Postgres {
					t.Fatalf("rewind: drop trigger %s: %v", n, err)
				} else if err != nil {
					if _, err := database.Exec(`DROP TRIGGER "` + n + `"`); err != nil {
						t.Fatalf("rewind: drop trigger %s: %v", n, err)
					}
				}
			}
			if _, err := database.Exec(`DROP TABLE alert_storage`); err != nil {
				t.Fatalf("rewind: drop alert_storage: %v", err)
			}
			if _, err := database.Exec(`DELETE FROM schema_migrations WHERE version = ?`, name); err != nil {
				t.Fatalf("rewind: forget %s: %v", name, err)
			}

			type seed struct {
				raw       string
				protected int
			}
			seeds := []seed{{"abc", 0}, {"détail ☃ 日本", 0}, {"", 0}, {strings.Repeat("z", 700), 1}, {"é", 1}}
			var wantRows, wantBytes, wantPRows, wantPBytes int64
			for i, s := range seeds {
				if _, err := database.Exec(
					`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, event_id, protected)
					 VALUES (?, '203.0.113.9', 22, 'ssh', ?, '2026-01-01T00:00:00Z', ?, ?)`,
					"node-1", s.raw, strings.Repeat(string(rune('a'+i)), 64), s.protected); err != nil {
					t.Fatalf("insert old-shaped alert: %v", err)
				}
				if s.protected == 1 {
					wantPRows++
					wantPBytes += int64(len(s.raw))
				} else {
					wantRows++
					wantBytes += int64(len(s.raw))
				}
			}

			if err := db.Migrate(ctx, database); err != nil {
				t.Fatalf("Migrate over a database with alerts: %v", err)
			}

			read := func(step string) (r, b, pr, pb int64) {
				t.Helper()
				var n int
				if err := database.QueryRow(`SELECT COUNT(*) FROM alert_storage`).Scan(&n); err != nil || n != 1 {
					t.Fatalf("%s: alert_storage rows = %d (err %v), want 1", step, n, err)
				}
				if err := database.QueryRow(`SELECT rows, raw_bytes, protected_rows, protected_raw_bytes FROM alert_storage`).Scan(&r, &b, &pr, &pb); err != nil {
					t.Fatalf("%s: read alert_storage: %v", step, err)
				}
				return
			}
			r, b, pr, pb := read("after migrating")
			if r != wantRows || b != wantBytes || pr != wantPRows || pb != wantPBytes {
				t.Errorf("filled from existing alerts = (%d, %d, %d, %d), want (%d, %d, %d, %d)", r, b, pr, pb, wantRows, wantBytes, wantPRows, wantPBytes)
			}

			// The triggers are live after the migration, and Migrate again is a no-op.
			if _, err := database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, event_id)
				VALUES ('node-1', '203.0.113.9', 22, 'ssh', 'new!', '2026-01-02T00:00:00Z', ?)`, strings.Repeat("q", 64)); err != nil {
				t.Fatal(err)
			}
			if err := db.Migrate(ctx, database); err != nil {
				t.Fatalf("Migrate again: %v", err)
			}
			r, b, pr, pb = read("after a new alert")
			if r != wantRows+1 || b != wantBytes+4 || pr != wantPRows || pb != wantPBytes {
				t.Errorf("after one more alert = (%d, %d, %d, %d), want (%d, %d, %d, %d)", r, b, pr, pb, wantRows+1, wantBytes+4, wantPRows, wantPBytes)
			}
		})
	}
}
