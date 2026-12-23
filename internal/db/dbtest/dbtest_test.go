package dbtest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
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

func TestCopySQLiteTemplate(t *testing.T) {
	dir := t.TempDir()
	pa := filepath.Join(dir, "a.db")
	pb := filepath.Join(dir, "b.db")
	CopySQLiteTemplate(t, pa)
	CopySQLiteTemplate(t, pb)

	a, err := db.Open(pa)
	if err != nil {
		t.Fatalf("open copy a: %v", err)
	}
	defer func() { _ = a.Close() }()
	b, err := db.Open(pb)
	if err != nil {
		t.Fatalf("open copy b: %v", err)
	}
	defer func() { _ = b.Close() }()

	// Fully migrated: the newest table exists, and Migrate finds nothing
	// left to apply.
	var n int
	if err := a.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='alert_prune_state'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("alert_prune_state in copy: n=%d err=%v; want 1, nil", n, err)
	}
	var before, after int
	if err := a.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&before); err != nil {
		t.Fatalf("count schema objects: %v", err)
	}
	if err := db.Migrate(context.Background(), a); err != nil {
		t.Fatalf("migrate copy: %v", err)
	}
	if err := a.QueryRow(`SELECT COUNT(*) FROM sqlite_master`).Scan(&after); err != nil || before != after {
		t.Fatalf("schema objects before/after Migrate = %d/%d (err %v); want equal", before, after, err)
	}

	// Independent: a write to one copy is not seen in the other.
	if _, err := a.Exec(`CREATE TABLE probe (n INTEGER)`); err != nil {
		t.Fatalf("create table in copy a: %v", err)
	}
	if err := b.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'probe'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("probe tables in copy b: n=%d err=%v; want 0, nil", n, err)
	}

	// Permissions: the same as a database SQLite creates itself.
	real := filepath.Join(dir, "real.db")
	r, err := db.Open(real)
	if err != nil {
		t.Fatalf("open new database: %v", err)
	}
	if err := db.Migrate(context.Background(), r); err != nil {
		t.Fatalf("migrate new database: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close new database: %v", err)
	}
	want, err := os.Stat(real)
	if err != nil {
		t.Fatalf("stat new database: %v", err)
	}
	got, err := os.Stat(pb)
	if err != nil {
		t.Fatalf("stat copy: %v", err)
	}
	if got.Mode().Perm() != want.Mode().Perm() {
		t.Fatalf("copy mode = %v, a new database gets %v", got.Mode().Perm(), want.Mode().Perm())
	}
}
