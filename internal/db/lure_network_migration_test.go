package db_test

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// #334: one migration per engine, after 0041, adds a nullable lure_network
// to agents and enrolment_sessions. As in fold_migration_test.go, dbtest
// databases arrive migrated, so the test rewinds: it drops the two columns,
// forgets every migration after 0041, holds a row the old way, and runs
// db.Migrate again. On Postgres this runs when BIRDCAGE_TEST_DATABASE_URL is
// set, as for every other migration test.
func TestLureNetworkMigrationAddsNullableColumns(t *testing.T) {
	for _, tgt := range dbtest.Targets(t) {
		t.Run(tgt.Name, func(t *testing.T) {
			database := tgt.DB
			ctx := context.Background()

			names, err := db.MigrationNames(database.Engine)
			if err != nil {
				t.Fatalf("MigrationNames: %v", err)
			}
			sort.Strings(names)
			var added []string
			for _, n := range names {
				if n > "0041_agent_snmp_port.sql" {
					added = append(added, n)
				}
			}
			if len(added) != 1 {
				t.Fatalf("migrations after 0041 in the %s directory = %v, want exactly one (the lure_network migration)", database.Engine, added)
			}

			for _, table := range []string{"agents", "enrolment_sessions"} {
				if _, err := database.Exec(`ALTER TABLE ` + table + ` DROP COLUMN lure_network`); err != nil {
					t.Fatalf("rewind: drop %s.lure_network: %v", table, err)
				}
			}
			if _, err := database.Exec(`DELETE FROM schema_migrations WHERE version = ?`, added[0]); err != nil {
				t.Fatalf("rewind: forget %s: %v", added[0], err)
			}
			if _, err := database.Exec(`INSERT INTO agents (id, name, lane, ports, enrolled_at) VALUES ('old-agent', 'old', 'lane', '22', '2026-01-01T00:00:00Z')`); err != nil {
				t.Fatalf("insert an old-shaped agent: %v", err)
			}

			if err := db.Migrate(ctx, database); err != nil {
				t.Fatalf("Migrate over a database with an agent: %v", err)
			}

			var got *string
			if err := database.QueryRow(`SELECT lure_network FROM agents WHERE id = 'old-agent'`).Scan(&got); err != nil {
				t.Fatalf("read agents.lure_network: %v", err)
			}
			if got != nil {
				t.Errorf("old row lure_network = %q, want NULL", *got)
			}
			if _, err := database.Exec(`UPDATE agents SET lure_network = ? WHERE id = 'old-agent'`, "canary-lan"); err != nil {
				t.Errorf("write agents.lure_network: %v", err)
			}
			var n int
			if err := database.QueryRow(`SELECT COUNT(*) FROM enrolment_sessions WHERE lure_network IS NULL`).Scan(&n); err != nil {
				t.Errorf("enrolment_sessions.lure_network is missing: %v", err)
			}
			if strings.TrimSpace(added[0]) == "" {
				t.Errorf("empty migration name")
			}
		})
	}
}
