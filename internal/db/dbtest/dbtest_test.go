package dbtest

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points the temporary directory at a folder of its own for the
// whole test binary and, once every test has finished, fails the binary if
// anything is left in it (issue #172): the SQLite template must not
// outlive the tests that used it.
func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	dir, err := os.MkdirTemp("", "dbtest-leak-check-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "dbtest: make leak-check folder: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.Setenv("TMPDIR", dir); err != nil {
		fmt.Fprintf(os.Stderr, "dbtest: set TMPDIR: %v\n", err)
		return 1
	}

	code := m.Run()

	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dbtest: list leak-check folder: %v\n", err)
		return 1
	}
	for _, e := range entries {
		fmt.Fprintf(os.Stderr, "dbtest: left in the temporary directory: %s\n", e.Name())
	}
	if len(entries) > 0 && code == 0 {
		code = 1
	}
	return code
}

func sqliteOf(t *testing.T) Target {
	t.Helper()
	for _, tgt := range Targets(t) {
		if tgt.Name == "sqlite" {
			return tgt
		}
	}
	t.Fatal("no sqlite target")
	return Target{}
}

// TestSQLiteTemplateBuilt makes sure the template is built in this binary,
// so the leak check in TestMain has something to catch.
func TestSQLiteTemplateBuilt(t *testing.T) {
	tgt := sqliteOf(t)
	if err := tgt.DB.QueryRow(`SELECT 1`).Scan(new(int)); err != nil {
		t.Fatalf("query sqlite database: %v", err)
	}
}

func TestSQLiteDatabasesAreIndependent(t *testing.T) {
	a := sqliteOf(t)
	b := sqliteOf(t)
	if _, err := a.DB.Exec(`CREATE TABLE probe (n INTEGER)`); err != nil {
		t.Fatalf("create table in first database: %v", err)
	}
	if _, err := a.DB.Exec(`INSERT INTO probe (n) VALUES (1)`); err != nil {
		t.Fatalf("write to first database: %v", err)
	}
	var na, nb int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM probe`).Scan(&na); err != nil {
		t.Fatalf("count in first database: %v", err)
	}
	if err := b.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'probe'`).Scan(&nb); err != nil {
		t.Fatalf("look up table in second database: %v", err)
	}
	if na != 1 || nb != 0 {
		t.Fatalf("rows in first = %d, probe tables in second = %d; want 1, 0", na, nb)
	}
}

// TestSQLiteDatabaseIsFullyMigrated looks for a table created by the newest
// migration that creates one (0039_alert_disk_budget).
func TestSQLiteDatabaseIsFullyMigrated(t *testing.T) {
	tgt := sqliteOf(t)
	var n int
	err := tgt.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='alert_prune_state'`).Scan(&n)
	if err != nil {
		t.Fatalf("look up table: %v", err)
	}
	if n != 1 {
		t.Fatal("table alert_prune_state (migration 0039) is missing")
	}
}
