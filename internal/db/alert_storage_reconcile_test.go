package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// S11 (issue #49 slice 3a additions): the migration's fill overwrites. The
// rewind is the one alert_storage_migration_test.go uses, except that the
// alert_storage table is LEFT IN PLACE holding wrong numbers (a restored
// older backup leaves exactly this). After db.Migrate the totals equal a
// fresh count of alerts, whatever the table held, and the triggers are live.
func TestAlertStorageS11_MigrationOverwritesStaleTotals(t *testing.T) {
	stale := []struct {
		name         string
		r, b, pr, pb int64
	}{
		{"too high", 900, 90000, 800, 80000},
		{"too low", 1, 1, 0, 0},
		{"zero", 0, 0, 0, 0},
	}
	for _, tgt := range dbtest.Targets(t) {
		for _, st := range stale {
			t.Run(tgt.Name+"/"+st.name, func(t *testing.T) {
				database := tgt.DB
				ctx := context.Background()
				// Targets share nothing between sub-tests of one engine only if
				// the harness gives a fresh database per target; clear what the
				// previous scenario left.
				names, err := db.MigrationNames(database.Engine)
				if err != nil {
					t.Fatal(err)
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
				var trigQ string
				if database.Engine == db.Postgres {
					trigQ = `SELECT tgname FROM pg_trigger WHERE tgrelid = 'alerts'::regclass AND NOT tgisinternal`
				} else {
					trigQ = `SELECT name FROM sqlite_master WHERE type = 'trigger' AND tbl_name = 'alerts'`
				}
				rows, err := database.Query(trigQ)
				if err != nil {
					t.Fatal(err)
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
					q := `DROP TRIGGER "` + n + `"`
					if database.Engine == db.Postgres {
						q += ` ON alerts`
					}
					if _, err := database.Exec(q); err != nil {
						t.Fatalf("rewind: %s: %v", q, err)
					}
				}
				if _, err := database.Exec(`DELETE FROM alerts`); err != nil {
					t.Fatal(err)
				}
				if _, err := database.Exec(`DELETE FROM schema_migrations WHERE version = ?`, name); err != nil {
					t.Fatalf("rewind: forget %s: %v", name, err)
				}
				// The table stays, holding wrong numbers.
				if _, err := database.Exec(`UPDATE alert_storage SET rows = ?, raw_bytes = ?, protected_rows = ?, protected_raw_bytes = ?`, st.r, st.b, st.pr, st.pb); err != nil {
					t.Fatalf("plant stale totals: %v", err)
				}

				seeds := []struct {
					raw       string
					protected int
				}{{"abc", 0}, {"détail ☃", 0}, {strings.Repeat("z", 300), 1}, {"é", 1}, {"", 1}}
				var wr, wb, wpr, wpb int64
				for i, s := range seeds {
					if _, err := database.Exec(
						`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, event_id, protected)
						 VALUES ('node-1', '203.0.113.9', 22, 'ssh', ?, '2026-01-01T00:00:00Z', ?, ?)`,
						s.raw, strings.Repeat(string(rune('a'+i)), 64), s.protected); err != nil {
						t.Fatal(err)
					}
					if s.protected == 1 {
						wpr++
						wpb += int64(len(s.raw))
					} else {
						wr++
						wb += int64(len(s.raw))
					}
				}

				if err := db.Migrate(ctx, database); err != nil {
					t.Fatalf("Migrate over an existing alert_storage holding %s numbers: %v", st.name, err)
				}
				var n int
				if err := database.QueryRow(`SELECT COUNT(*) FROM alert_storage`).Scan(&n); err != nil || n != 1 {
					t.Fatalf("alert_storage rows = %d (err %v), want 1", n, err)
				}
				var r, b, pr, pb int64
				if err := database.QueryRow(`SELECT rows, raw_bytes, protected_rows, protected_raw_bytes FROM alert_storage`).Scan(&r, &b, &pr, &pb); err != nil {
					t.Fatal(err)
				}
				if r != wr || b != wb || pr != wpr || pb != wpb {
					t.Errorf("after migrating = (%d, %d, %d, %d), want a fresh count (%d, %d, %d, %d)", r, b, pr, pb, wr, wb, wpr, wpb)
				}
				// Triggers are live again.
				if _, err := database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, event_id)
					VALUES ('node-1', '203.0.113.9', 22, 'ssh', 'new!', '2026-01-02T00:00:00Z', ?)`, strings.Repeat("q", 64)); err != nil {
					t.Fatal(err)
				}
				if err := database.QueryRow(`SELECT rows, raw_bytes FROM alert_storage`).Scan(&r, &b); err != nil {
					t.Fatal(err)
				}
				if r != wr+1 || b != wb+4 {
					t.Errorf("after one more alert = (%d, %d), want (%d, %d)", r, b, wr+1, wb+4)
				}
			})
		}
	}
}
