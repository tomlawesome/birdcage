package ingest

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 3a, S8 through the real ingest path. Pins the names listed
// in internal/store/alert_storage_test.go (store.AlertStorage and
// store.AlertStorageTotals); nothing else is assumed.

// assertStorageMatches is the S8 invariant: the four numbers equal a fresh
// count of alerts, by protected, with bytes as the encoded length of raw.
func assertStorageMatches(t *testing.T, database *db.DB, step string) store.AlertStorageTotals {
	t.Helper()
	lenExpr := `LENGTH(CAST(raw AS BLOB))`
	if database.Engine == db.Postgres {
		lenExpr = `octet_length(raw)`
	}
	var want store.AlertStorageTotals
	for _, prot := range []int{0, 1} {
		var n, b int64
		q := `SELECT COUNT(*), COALESCE(SUM(` + lenExpr + `), 0) FROM alerts WHERE protected = ?`
		if err := database.QueryRow(q, prot).Scan(&n, &b); err != nil {
			t.Fatalf("%s: fresh count: %v", step, err)
		}
		if prot == 0 {
			want.Rows, want.RawBytes = n, b
		} else {
			want.ProtectedRows, want.ProtectedRawBytes = n, b
		}
	}
	got, err := store.AlertStorage(context.Background(), database)
	if err != nil {
		t.Fatalf("%s: AlertStorage: %v", step, err)
	}
	if got != want {
		t.Fatalf("%s: alert_storage = %+v, fresh count = %+v", step, got, want)
	}
	return got
}

// New alerts through the ingest handler (unprotected and protected, one with
// non-ASCII detail), then the same events again (duplicates).
func TestAlertStorageIngest_NewAlertsAndDuplicates(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)

		f.send(h, token,
			foldEv{id: 1, src: "203.0.113.9", raw: protRawCreds},
			foldEv{id: 2, src: "203.0.113.10", raw: "détail ☃ 日本"},
			foldEv{id: 3, src: addrLAN, raw: protRawCreds}, // inside: stored protected
			foldEv{id: 4, src: addrLL6a, service: "poisoner", raw: protRawNoTry},
		)
		after := assertStorageMatches(t, database, "new alerts through ingest")
		if after.Rows+after.ProtectedRows != 4 {
			t.Fatalf("rows %d + protected %d, want 4 stored", after.Rows, after.ProtectedRows)
		}
		if after.ProtectedRows == 0 {
			t.Errorf("no protected alert counted; the inside-address events should be stored protected")
		}

		f.send(h, token,
			foldEv{id: 1, src: "203.0.113.9", raw: protRawCreds},
			foldEv{id: 2, src: "203.0.113.10", raw: "détail ☃ 日本"},
		)
		if got := assertStorageMatches(t, database, "duplicate events"); got != after {
			t.Errorf("duplicate events moved the totals: %+v -> %+v", after, got)
		}
	})
}

// A burst that folds: 15,000 events from one address in 150 batches. Five are
// stored whole and the rest are counted into the last of them, so the totals
// stand at five rows and do not move with the rest.
//
// The SQLite database here does not wait for the disk on each write
// (synchronous=OFF, set through the DSN so every pooled connection gets it):
// 15,000 events in 150 batches is otherwise dominated by fsync, and nothing
// in the test depends on surviving a crash.
func TestAlertStorageIngest_BurstThatFolds(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine == db.SQLite {
			database = noSyncSQLite(t)
		}
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)

		const batches, perBatch = 150, 100
		for b := 0; b < batches; b++ {
			evs := make([]foldEv, perBatch)
			for i := range evs {
				evs[i] = foldEv{src: foldSrc}
			}
			f.clock.set(foldT0.Add(time.Duration(b) * 100 * time.Millisecond)) // all inside one 60 s window
			f.send(h, token, evs...)
		}
		got := assertStorageMatches(t, database, "after a 15,000-event burst")
		if got.Rows+got.ProtectedRows != int64(store.FoldWhole) {
			t.Errorf("rows %d + protected %d, want %d (the events stored whole)", got.Rows, got.ProtectedRows, store.FoldWhole)
		}
		var sum int64
		if err := database.QueryRow(`SELECT COALESCE(SUM(repeats), 0) FROM alerts`).Scan(&sum); err != nil {
			t.Fatal(err)
		}
		if sum != batches*perBatch {
			t.Errorf("SUM(repeats) = %d, want %d: the burst was not folded as expected", sum, batches*perBatch)
		}
	})
}

// noSyncSQLite returns a copy of the migrated SQLite template opened with
// PRAGMA synchronous=OFF on every connection the pool makes. It mirrors
// db.Open's SQLite settings (one connection, busy timeout) and differs
// only in that pragma.
func noSyncSQLite(t *testing.T) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "birdcage-nosync.db")
	dbtest.CopySQLiteTemplate(t, path)
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=synchronous(OFF)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("close sqlite: %v", err)
		}
	})
	return &db.DB{DB: sqlDB, Engine: db.SQLite}
}
