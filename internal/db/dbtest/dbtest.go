// Package dbtest gives internal/db's and internal/store's own tests a
// way to run against every database engine birdcage supports, per issue
// #7: SQLite always, and Postgres too when a real instance is available
// via BIRDCAGE_TEST_DATABASE_URL.
package dbtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// EnvPostgresURL is the environment variable that, when set to a
// Postgres DATABASE_URL, adds a Postgres target to Targets. Unset (the
// default on a machine without a Postgres instance handy), only SQLite
// runs.
const EnvPostgresURL = "BIRDCAGE_TEST_DATABASE_URL"

// Target is one database engine a test runs against.
type Target struct {
	Name string
	DB   *db.DB
}

// Targets returns the database engines the calling test should run
// against: always a fresh, migrated SQLite temp-file database, and
// additionally a freshly created, migrated Postgres database (against
// BIRDCAGE_TEST_DATABASE_URL, whose own database name is treated as the
// admin connection this creates a throwaway database alongside, one per
// call -- see openPostgres) when that variable is set. When it is
// unset, logs one line saying Postgres was skipped.
//
// Every call gets its own database, isolated from every other test:
// each engine below clones a template that is migrated once per test
// binary (issue #138) rather than running every migration again per
// call -- SQLite by writing a copy of an in-memory template, Postgres with
// CREATE DATABASE ... TEMPLATE, which Postgres itself implements as a
// file-level copy rather than a migration replay. A fresh Postgres
// *database*, not merely truncated tables in a shared one, is what each
// call gets: go test runs different packages' tests concurrently by
// default, and internal/db's own tests and internal/store's both open
// Postgres targets against the same BIRDCAGE_TEST_DATABASE_URL, so
// anything less than full isolation lets one package's rows or
// truncation land mid-test in another's (observed directly: a table
// this function's caller had just populated came back with one row
// instead of ten, right after a concurrent package's dbtest.Targets
// call truncated it).
//
// Callers loop over the result with t.Run so a Postgres-only failure
// doesn't hide behind (or get masked by) the SQLite result:
//
//	for _, tgt := range dbtest.Targets(t) {
//	    t.Run(tgt.Name, func(t *testing.T) { ... use tgt.DB ... })
//	}
func Targets(t *testing.T) []Target {
	t.Helper()
	targets := []Target{{Name: "sqlite", DB: SQLite(t)}}

	adminURL := os.Getenv(EnvPostgresURL)
	if adminURL == "" {
		t.Log("dbtest: BIRDCAGE_TEST_DATABASE_URL not set, skipping Postgres")
		return targets
	}
	targets = append(targets, Target{Name: "postgres", DB: openPostgres(t, adminURL)})
	return targets
}

// sqliteTemplateOnce, sqliteTemplateBytes and sqliteTemplateErr hold the
// migrated SQLite template, kept in memory, built once per test binary
// process -- see sqliteTemplate.
var (
	sqliteTemplateOnce  sync.Once
	sqliteTemplateBytes []byte
	sqliteTemplateErr   error
)

// sqliteTemplate returns the bytes of a fully migrated SQLite database,
// building them on the first call and reusing them for every later call
// in this process. SQLite writes a private copy per test instead of
// migrating from scratch each time, which is what made internal/store's
// suite slow (issue #138): with ~25 migrations and 183 call sites in that
// package alone, migrating twice per call (SQLite and Postgres) dominated
// the package's runtime.
//
// The build happens in a directory of its own, which is removed before
// this returns, whether the build worked or not, so nothing is left in
// the temporary directory (issue #172).
func sqliteTemplate(t *testing.T) []byte {
	t.Helper()
	sqliteTemplateOnce.Do(func() {
		sqliteTemplateBytes, sqliteTemplateErr = buildSQLiteTemplate()
	})
	if sqliteTemplateErr != nil {
		t.Fatalf("dbtest: %v", sqliteTemplateErr)
	}
	return sqliteTemplateBytes
}

// buildSQLiteTemplate migrates a new SQLite file in a private temporary
// directory, closes it, and returns the file's bytes.
func buildSQLiteTemplate() ([]byte, error) {
	dir, err := os.MkdirTemp("", "birdcage-dbtest-")
	if err != nil {
		return nil, fmt.Errorf("make sqlite template dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	path := filepath.Join(dir, "template.db")
	database, err := db.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite template: %w", err)
	}
	if err := db.Migrate(context.Background(), database); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("migrate sqlite template: %w", err)
	}
	if err := database.Close(); err != nil {
		return nil, fmt.Errorf("close sqlite template: %w", err)
	}

	// db.Open's SQLite driver uses the default rollback-journal mode (see
	// internal/db's openSQLite), which leaves no -wal/-shm sidecar file
	// once a connection has cleanly closed, so the single file's bytes
	// are a complete database and a byte-for-byte copy is an independent
	// clone.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read sqlite template: %w", err)
	}
	return data, nil
}

// SQLite returns a fresh, migrated SQLite database for the calling test,
// for tests that need only that engine: a copy of the template, so the
// migrations are not run again. It is closed when the test ends. It runs
// with synchronous=OFF (see openNoSyncSQLite), so a test of what survives a
// power cut must open its own database with db.Open instead.
func SQLite(t *testing.T) *db.DB {
	t.Helper()
	template := sqliteTemplate(t)

	path := filepath.Join(t.TempDir(), "birdcage-test.db")
	if err := os.WriteFile(path, template, 0o600); err != nil {
		t.Fatalf("dbtest: clone sqlite template: %v", err)
	}

	database, err := openNoSyncSQLite(path)
	if err != nil {
		t.Fatalf("dbtest: open sqlite: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("dbtest: close sqlite: %v", err)
		}
	})
	return database
}

// openNoSyncSQLite opens the SQLite file at path the way db.Open does (same
// driver, same busy_timeout, one pooled connection) with one addition:
// PRAGMA synchronous=OFF, passed in the DSN so every connection the pool
// makes gets it. A test database does not need to survive a power cut, and
// waiting for the disk on every write made internal/store's suite hit its CI
// time limit on a busy host (issue #347). The server's own opener is not
// touched. If db.openSQLite changes, change this to match.
func openNoSyncSQLite(path string) (*db.DB, error) {
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(OFF)")
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	return &db.DB{DB: sqlDB, Engine: db.SQLite}, nil
}

// newDatabaseFileMode is the permission bits SQLite itself gives a database
// file it creates (0644 before the process umask), which is what a real
// new database gets; the copy made by CopySQLiteTemplate matches it.
const newDatabaseFileMode os.FileMode = 0o644

// CopySQLiteTemplate writes a copy of the already migrated SQLite template
// to path, for tests that hand a path to code that opens the database
// itself (a CLI command reading BIRDCAGE_DB_PATH, say) and only need it
// ready, so that code finds nothing left to migrate. The file gets the
// permissions SQLite gives a new database. Tests about migrating, or about
// a missing or empty database, should not call it.
func CopySQLiteTemplate(t *testing.T, path string) {
	t.Helper()
	template := sqliteTemplate(t)
	if err := os.WriteFile(path, template, newDatabaseFileMode); err != nil {
		t.Fatalf("dbtest: copy sqlite template to %s: %v", path, err)
	}
}

// pgTemplateOnce, pgTemplateName and pgTemplateErr hold the name of the
// Postgres template database migrated once per test binary process --
// see pgTemplate. The template mirrors sqliteTemplate's tradeoff: it is
// never dropped by a t.Cleanup, for the same reason (no hook fires once
// per binary), and for the same reason it is harmless -- CI's Postgres
// service container is discarded with the job, and a database left
// behind against a persistent local Postgres is one throwaway database
// per test-binary run, named by pid.
var (
	pgTemplateOnce sync.Once
	pgTemplateName string
	pgTemplateErr  error
)

// pgTemplate returns the name of a fully migrated Postgres database,
// creating and migrating it on the first call in this process and
// reusing that same database (as a CREATE DATABASE ... TEMPLATE source,
// never written to again) for every later call. openPostgres clones it
// per test with CREATE DATABASE ... TEMPLATE, which Postgres itself
// implements as a file-level copy of the template's data directory
// entries rather than a migration replay -- see sqliteTemplate's doc
// comment for why this matters (issue #138).
func pgTemplate(t *testing.T, adminURL string) string {
	t.Helper()
	pgTemplateOnce.Do(func() {
		ctx := context.Background()

		admin, err := sql.Open("pgx", adminURL)
		if err != nil {
			pgTemplateErr = fmt.Errorf("open postgres admin connection: %w", err)
			return
		}
		defer func() { _ = admin.Close() }()

		name := fmt.Sprintf("birdcage_test_template_%d", os.Getpid())
		if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+quoteIdent(name)); err != nil {
			pgTemplateErr = fmt.Errorf("create template database %s: %w", name, err)
			return
		}

		dbURL, err := withDatabaseName(adminURL, name)
		if err != nil {
			pgTemplateErr = fmt.Errorf("build URL for template database %s: %w", name, err)
			return
		}
		database, err := db.Open(dbURL)
		if err != nil {
			pgTemplateErr = fmt.Errorf("open template database %s: %w", name, err)
			return
		}
		migrateErr := db.Migrate(ctx, database)
		closeErr := database.Close()
		switch {
		case migrateErr != nil:
			pgTemplateErr = fmt.Errorf("migrate template database %s: %w", name, migrateErr)
			return
		case closeErr != nil:
			// CREATE DATABASE ... TEMPLATE refuses while any session is
			// connected to the template, so this connection must be
			// fully closed -- not merely idle in a pool -- before the
			// first clone below can succeed.
			pgTemplateErr = fmt.Errorf("close template database %s: %w", name, closeErr)
			return
		}
		pgTemplateName = name
	})
	if pgTemplateErr != nil {
		t.Fatalf("dbtest: %v", pgTemplateErr)
	}
	return pgTemplateName
}

// openPostgres connects to adminURL (whatever database
// BIRDCAGE_TEST_DATABASE_URL names -- typically the server's default
// "postgres" database), creates a throwaway database with a unique
// name as a clone of the migrated template (see pgTemplate), connects
// to that instead, and registers a cleanup that drops it. Each call is
// therefore fully isolated from every other test or package using the
// same admin URL, rather than sharing one set of tables that concurrent
// test binaries could truncate out from under each other.
func openPostgres(t *testing.T, adminURL string) *db.DB {
	t.Helper()
	ctx := context.Background()
	template := pgTemplate(t, adminURL)

	admin, err := sql.Open("pgx", adminURL)
	if err != nil {
		t.Fatalf("dbtest: open postgres admin connection: %v", err)
	}
	// One Cleanup, not two: admin must stay open for the drop below,
	// which only t.Cleanup (not a plain defer, which would run and close
	// it before the test itself finishes) can order correctly -- and
	// registering "drop" and "close" as separate Cleanups would run
	// them last-registered-first, closing admin before the drop.
	closeAdmin := true
	defer func() {
		if closeAdmin {
			_ = admin.Close() // t.Fatalf already fired; nothing left to report
		}
	}()

	name := fmt.Sprintf("birdcage_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	// CREATE/DROP DATABASE can't run inside a transaction block; a bare
	// Exec on *sql.DB is autocommit, so this is fine as-is.
	if _, err := admin.ExecContext(ctx,
		`CREATE DATABASE `+quoteIdent(name)+` TEMPLATE `+quoteIdent(template)); err != nil {
		t.Fatalf("dbtest: create database %s from template %s: %v", name, template, err)
	}
	closeAdmin = false // ownership moves to the Cleanup below
	t.Cleanup(func() {
		defer func() {
			if err := admin.Close(); err != nil {
				t.Errorf("dbtest: close admin connection: %v", err)
			}
		}()
		// -- FORCE (Postgres 13+) drops even if something is still
		// connected, so a test's own leftover connections (closed by an
		// earlier t.Cleanup, but the server can lag) never leave the
		// throwaway database stranded.
		if _, err := admin.ExecContext(context.Background(),
			`DROP DATABASE IF EXISTS `+quoteIdent(name)+` WITH (FORCE)`); err != nil {
			t.Errorf("dbtest: drop database %s: %v", name, err)
		}
	})

	dbURL, err := withDatabaseName(adminURL, name)
	if err != nil {
		t.Fatalf("dbtest: build URL for database %s: %v", name, err)
	}

	database, err := db.Open(dbURL)
	if err != nil {
		t.Fatalf("dbtest: open postgres database %s: %v", name, err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("dbtest: close postgres: %v", err)
		}
	})
	// database is already migrated: it was cloned from pgTemplate above,
	// not created fresh, so there is nothing left to apply here.
	return database
}

// withDatabaseName returns rawURL with its path (the database name)
// replaced by name.
func withDatabaseName(rawURL, name string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

// quoteIdent double-quotes a Postgres identifier for use in DDL where a
// bound parameter isn't allowed (CREATE/DROP DATABASE takes no
// placeholders). Every name this package builds is its own generated
// "birdcage_test_..." string -- never external input -- so the only
// thing quoting needs to defend against is a literal `"` in that name,
// which doubling handles per standard SQL identifier escaping.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
