package db_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// F11 (issue #49 slice 2): migration 0037 applies, on both engines, to a
// database that already has alerts in it; old rows read as repeats 1 with no
// last_received_at.
//
// dbtest databases arrive fully migrated, so the test rewinds: it drops the
// two columns, forgets the 0037 record, loads old-shaped rows, and runs
// db.Migrate again. The 0037 file must exist in both engine directories.
func TestFoldF11_MigrationAppliesToADatabaseWithAlerts(t *testing.T) {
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
				if strings.HasPrefix(n, "0037_") {
					name = n
				}
			}
			if name == "" {
				t.Fatalf("no 0037_ migration in the %s directory (names: %v)", database.Engine, names)
			}

			for _, col := range []string{"last_received_at", "repeats"} {
				if _, err := database.Exec(`ALTER TABLE alerts DROP COLUMN ` + col); err != nil {
					t.Fatalf("rewind: drop alerts.%s: %v", col, err)
				}
			}
			if _, err := database.Exec(`DELETE FROM schema_migrations WHERE version = ?`, name); err != nil {
				t.Fatalf("rewind: forget %s: %v", name, err)
			}
			for i, at := range []string{"2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"} {
				if _, err := database.Exec(
					`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, event_id)
					 VALUES (?, ?, ?, ?, ?, ?, ?)`,
					"node-1", "203.0.113.9", 22, "ssh", "raw", at, strings.Repeat(string(rune('a'+i)), 64)); err != nil {
					t.Fatalf("insert old-shaped alert: %v", err)
				}
			}

			if err := db.Migrate(ctx, database); err != nil {
				t.Fatalf("Migrate over a database with alerts: %v", err)
			}

			rows, err := database.Query(`SELECT repeats, last_received_at FROM alerts ORDER BY id`)
			if err != nil {
				t.Fatalf("read the new columns: %v", err)
			}
			defer func() { _ = rows.Close() }()
			n := 0
			for rows.Next() {
				var repeats int
				var last sql.NullString
				if err := rows.Scan(&repeats, &last); err != nil {
					t.Fatalf("scan: %v", err)
				}
				n++
				if repeats != 1 {
					t.Errorf("old row %d repeats = %d, want 1", n, repeats)
				}
				if last.Valid {
					t.Errorf("old row %d last_received_at = %q, want NULL", n, last.String)
				}
			}
			if err := rows.Err(); err != nil {
				t.Fatalf("iterate: %v", err)
			}
			if n != 2 {
				t.Errorf("alerts after migrating = %d, want 2", n)
			}

			// The column is NOT NULL DEFAULT 1: a plain insert must read back 1.
			if _, err := database.Exec(
				`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at)
				 VALUES ('node-1', '203.0.113.9', 22, 'ssh', 'raw', '2026-01-03T00:00:00Z')`); err != nil {
				t.Fatalf("insert without repeats: %v", err)
			}
			var repeats int
			if err := database.QueryRow(`SELECT repeats FROM alerts ORDER BY id DESC LIMIT 1`).Scan(&repeats); err != nil || repeats != 1 {
				t.Errorf("new row without repeats = %d (err %v), want 1", repeats, err)
			}
		})
	}
}
