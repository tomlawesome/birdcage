package store

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 3a (the running total of what alerts take), written from
// the specification rules S1..S10 alone.
//
// Names these tests pin (the builder follows them or changes them here):
//
//	table alert_storage(rows, raw_bytes, protected_rows, protected_raw_bytes), one row
//	AlertStorage(ctx, database *db.DB) (AlertStorageTotals, error)   // the style of the neighbouring store functions
//	AlertStorageTotals{Rows, RawBytes, ProtectedRows, ProtectedRawBytes int64}
//	(AlertStorageTotals).Bytes() int64          // Rows*400 + RawBytes
//	(AlertStorageTotals).ProtectedBytes() int64 // ProtectedRows*400 + ProtectedRawBytes
//	const AlertRowOverheadBytes = 400
//
// The caller of the counted size multiplies by the constant, so the tests
// read the constant, not a literal 400, apart from one check that it is 400.
//
// S9 (backup and restore) has no test: the repository has no backup or
// restore code path that touches alerts (only the CA and auth-store
// guards), so there is nothing to run it through.

// wantCounted is what S8 says the four numbers must equal: a fresh count of
// alerts, by protected. Bytes are the encoded length of raw, not characters.
func wantCounted(t *testing.T, database *db.DB) AlertStorageTotals {
	t.Helper()
	lenExpr := `LENGTH(CAST(raw AS BLOB))`
	if database.Engine == db.Postgres {
		lenExpr = `octet_length(raw)`
	}
	var w AlertStorageTotals
	for _, prot := range []int{0, 1} {
		var n, b int64
		q := `SELECT COUNT(*), COALESCE(SUM(` + lenExpr + `), 0) FROM alerts WHERE protected = ?`
		if err := database.QueryRow(q, prot).Scan(&n, &b); err != nil {
			t.Fatalf("fresh count of alerts (protected=%d): %v", prot, err)
		}
		if prot == 0 {
			w.Rows, w.RawBytes = n, b
		} else {
			w.ProtectedRows, w.ProtectedRawBytes = n, b
		}
	}
	return w
}

// assertAlertStorage is the S8 invariant: the stored row equals a fresh
// count of alerts. step says which operation it follows.
func assertAlertStorage(t *testing.T, database *db.DB, step string) AlertStorageTotals {
	t.Helper()
	got, err := AlertStorage(context.Background(), database)
	if err != nil {
		t.Fatalf("%s: AlertStorage: %v", step, err)
	}
	want := wantCounted(t, database)
	if got != want {
		t.Fatalf("%s: alert_storage = %+v, fresh count of alerts = %+v", step, got, want)
	}
	return got
}

func execOK(t *testing.T, database *db.DB, q string, args ...any) {
	t.Helper()
	if _, err := database.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// storageSeed puts a few alerts of different sizes and marks in place.
func storageSeed(t *testing.T, database *db.DB) {
	t.Helper()
	at := ts(keepAgo(t, 1, 0))
	seedAlert(t, database, keepAlert{label: "s-a", raw: "x", at: at})
	seedAlert(t, database, keepAlert{label: "s-b", raw: rawCreds, at: at})
	seedAlert(t, database, keepAlert{label: "s-c", raw: rawRedisCmd, at: at, protected: true})
	seedAlert(t, database, keepAlert{label: "s-d", raw: rawNoTry, at: at, protected: true, synthetic: true})
}

// S1: an empty database has one all-zero row, and a second row cannot be added.
func TestAlertStorageS1_EmptyDatabaseOneZeroRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		got := assertAlertStorage(t, database, "empty database")
		if got != (AlertStorageTotals{}) {
			t.Errorf("totals on an empty database = %+v, want all zero", got)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alert_storage`); n != 1 {
			t.Errorf("alert_storage rows = %d, want exactly 1", n)
		}
		if _, err := database.Exec(`INSERT INTO alert_storage (rows, raw_bytes, protected_rows, protected_raw_bytes) VALUES (0, 0, 0, 0)`); err == nil {
			t.Error("a second alert_storage row was accepted, want it refused")
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alert_storage`); n != 1 {
			t.Errorf("alert_storage rows after the refused insert = %d, want 1", n)
		}
	})
}

// S7: the numbers and the two counted sizes.
func TestAlertStorageS7_NumbersAndCountedSizes(t *testing.T) {
	if AlertRowOverheadBytes != 400 {
		t.Fatalf("AlertRowOverheadBytes = %d, want 400", AlertRowOverheadBytes)
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		storageSeed(t, database)
		got := assertAlertStorage(t, database, "seeded")
		want := AlertStorageTotals{
			Rows:              2,
			RawBytes:          int64(len("x") + len(rawCreds)),
			ProtectedRows:     2,
			ProtectedRawBytes: int64(len(rawRedisCmd) + len(rawNoTry)),
		}
		if got != want {
			t.Errorf("totals = %+v, want %+v", got, want)
		}
		if b, w := got.Bytes(), got.Rows*400+got.RawBytes; b != w {
			t.Errorf("Bytes() = %d, want rows x 400 + raw bytes = %d", b, w)
		}
		if b, w := got.ProtectedBytes(), got.ProtectedRows*400+got.ProtectedRawBytes; b != w {
			t.Errorf("ProtectedBytes() = %d, want %d", b, w)
		}
	})
}

// S8 after a stored insert, a duplicate event (S4) and a fold (S4).
func TestAlertStorageS8_InsertDuplicateAndFold(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		a := AlertInsert{InstanceID: "n1", SourceIP: "203.0.113.9", DestPort: 22, Service: "ssh", Raw: rawCreds, ReceivedAt: keepAgo(t, 1, 0), EventID: "ev-1"}
		b := a
		b.EventID, b.Raw, b.Protected = "ev-2", rawRedisCmd, true
		for _, x := range []AlertInsert{a, b} {
			stored, err := InsertAlertIfNew(ctx, database, x)
			if err != nil || !stored {
				t.Fatalf("InsertAlertIfNew %s: stored=%v err=%v", x.EventID, stored, err)
			}
		}
		after := assertAlertStorage(t, database, "two inserts")
		if after.Rows != 1 || after.ProtectedRows != 1 {
			t.Fatalf("after two inserts totals = %+v, want one row in each pair", after)
		}

		dup := a
		dup.Raw = "a different, longer detail line that must not be counted"
		stored, err := InsertAlertIfNew(ctx, database, dup)
		if err != nil || stored {
			t.Fatalf("duplicate: stored=%v err=%v, want stored=false", stored, err)
		}
		if got := assertAlertStorage(t, database, "duplicate event"); got != after {
			t.Errorf("a duplicate event moved the totals: %+v -> %+v", after, got)
		}

		for i := 0; i < 5; i++ {
			folded, err := FoldAlert(ctx, database, "n1", "ev-1", keepAgo(t, 0, 0))
			if err != nil || !folded {
				t.Fatalf("FoldAlert: folded=%v err=%v", folded, err)
			}
		}
		if got := assertAlertStorage(t, database, "five folds"); got != after {
			t.Errorf("a fold moved the totals: %+v -> %+v", after, got)
		}
	})
}

// S3, S4: direct SQL. A delete takes away; a change of raw adjusts bytes; a
// change of protected moves the count between pairs, both ways; a change of
// another column moves nothing.
func TestAlertStorageS3_DirectSQL(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		storageSeed(t, database)
		base := assertAlertStorage(t, database, "seeded")

		execOK(t, database, `UPDATE alerts SET dest_port = 2222, source_ip = '198.51.100.7', synthetic = 1, service = 'ftp', received_at = ? WHERE instance_id = 's-a'`, ts(keepAgo(t, 2, 0)))
		if got := assertAlertStorage(t, database, "other columns"); got != base {
			t.Errorf("changing other columns moved the totals: %+v -> %+v", base, got)
		}

		execOK(t, database, `UPDATE alerts SET raw = ? WHERE instance_id = 's-a'`, "a much longer detail line than before, in the unprotected pair")
		g := assertAlertStorage(t, database, "raw grows, unprotected")
		if g.RawBytes <= base.RawBytes || g.Rows != base.Rows {
			t.Errorf("after raw grew: %+v from %+v", g, base)
		}
		execOK(t, database, `UPDATE alerts SET raw = ? WHERE instance_id = 's-c'`, "p")
		g = assertAlertStorage(t, database, "raw shrinks, protected")
		if g.ProtectedRawBytes >= base.ProtectedRawBytes {
			t.Errorf("after protected raw shrank: %+v from %+v", g, base)
		}

		execOK(t, database, `UPDATE alerts SET protected = 1 WHERE instance_id = 's-b'`)
		g = assertAlertStorage(t, database, "unprotected to protected")
		if g.Rows != 1 || g.ProtectedRows != 3 {
			t.Errorf("after marking one protected: %+v", g)
		}
		execOK(t, database, `UPDATE alerts SET protected = 0 WHERE instance_id = 's-d'`)
		g = assertAlertStorage(t, database, "protected to unprotected")
		if g.Rows != 2 || g.ProtectedRows != 2 {
			t.Errorf("after unmarking one: %+v", g)
		}

		execOK(t, database, `UPDATE alerts SET protected = 1, raw = ? WHERE instance_id = 's-a'`, "both at once")
		assertAlertStorage(t, database, "protected and raw in one statement")

		execOK(t, database, `DELETE FROM alerts WHERE instance_id IN ('s-a', 's-c')`)
		assertAlertStorage(t, database, "delete of two rows")
		execOK(t, database, `DELETE FROM alerts`)
		if got := assertAlertStorage(t, database, "delete of everything"); got != (AlertStorageTotals{}) {
			t.Errorf("after deleting every alert totals = %+v, want zero", got)
		}
	})
}

// S2: bytes, not characters.
func TestAlertStorageS2_NonASCIICountsEncodedBytes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		raw := "pässwörd ☃ 日本語 🐦"
		seedAlert(t, database, keepAlert{label: "u-1", raw: raw, at: ts(keepAgo(t, 1, 0))})
		seedAlert(t, database, keepAlert{label: "u-2", raw: raw, at: ts(keepAgo(t, 1, 0)), protected: true})
		got := assertAlertStorage(t, database, "non-ASCII")
		if want := int64(len(raw)); got.RawBytes != want || got.ProtectedRawBytes != want {
			t.Errorf("raw bytes = %d / protected %d, want %d (the UTF-8 length; %d characters)", got.RawBytes, got.ProtectedRawBytes, want, len([]rune(raw)))
		}
		execOK(t, database, `UPDATE alerts SET raw = ? WHERE instance_id = 'u-1'`, "é")
		got = assertAlertStorage(t, database, "non-ASCII update")
		if got.RawBytes != int64(len("é")) {
			t.Errorf("raw bytes after update = %d, want %d", got.RawBytes, len("é"))
		}
	})
}

// S8 after the age-based clean-up.
func TestAlertStorageS8_AgeBasedCleanUp(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		for i := 0; i < 30; i++ {
			seedAlert(t, database, keepAlert{label: fmt.Sprintf("old-%d", i), raw: fmt.Sprintf("old detail %d é", i), at: ts(keepAgo(t, 400, time.Duration(i)*time.Minute))})
		}
		for i := 0; i < 5; i++ {
			seedAlert(t, database, keepAlert{label: fmt.Sprintf("new-%d", i), at: ts(keepAgo(t, 3, 0))})
		}
		seedAlert(t, database, keepAlert{label: "old-protected", raw: rawRedisCmd, at: ts(keepAgo(t, 400, 0)), protected: true})
		before := assertAlertStorage(t, database, "seeded")
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		after := assertAlertStorage(t, database, "after RunRetention")
		if after.Rows >= before.Rows {
			t.Errorf("rows %d -> %d, want the clean-up to have lowered them", before.Rows, after.Rows)
		}
		if after.ProtectedRows != before.ProtectedRows {
			t.Errorf("protected rows %d -> %d, want unchanged", before.ProtectedRows, after.ProtectedRows)
		}
	})
}

// S8 after the one-off protected backfill re-marks old rows.
func TestAlertStorageS8_ProtectedBackfill(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		old := ts(keepAgo(t, 400, 0))
		seedAlert(t, database, keepAlert{label: "b-inside", src: addrLAN, raw: rawCreds, at: old})
		seedAlert(t, database, keepAlert{label: "b-poisoner", service: "poisoner", src: addrLL6a, raw: rawNoTry, at: old})
		seedAlert(t, database, keepAlert{label: "b-internet", src: "203.0.113.9", raw: rawCreds + " é", at: old})
		before := assertAlertStorage(t, database, "seeded unprotected")
		if before.ProtectedRows != 0 {
			t.Fatalf("precondition: protected rows = %d, want 0", before.ProtectedRows)
		}
		n, err := BackfillProtectedAlerts(context.Background(), database, nil)
		if err != nil || n == 0 {
			t.Fatalf("BackfillProtectedAlerts: marked=%d err=%v, want some rows marked", n, err)
		}
		after := assertAlertStorage(t, database, "after the backfill")
		if after.ProtectedRows != n {
			t.Errorf("protected rows = %d, want the %d the backfill marked", after.ProtectedRows, n)
		}
		if after.Rows+after.ProtectedRows != before.Rows {
			t.Errorf("rows %d + protected %d, want the total to stay %d", after.Rows, after.ProtectedRows, before.Rows)
		}
	})
}

// S8 after the protected-alert delete, both modes.
func TestAlertStorageS8_ProtectedDelete(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		for i := 0; i < 6; i++ {
			pdSeed(t, database, fmt.Sprintf("pd-%d", i), time.Duration(100+i)*time.Hour, true)
		}
		pdSeed(t, database, "pd-plain", 100*time.Hour, false)
		seedAlert(t, database, keepAlert{label: "pd-wide", raw: "détail ☃", at: ts(pdNow(t).Add(-110 * time.Hour)), protected: true})
		assertAlertStorage(t, database, "seeded")

		res, err := pdDelete(database, ProtectedDelete{IDs: []int64{pdID(t, database, "pd-0"), pdID(t, database, "pd-wide")}}, pdNow(t))
		if err != nil || res.Deleted != 2 {
			t.Fatalf("delete by ids: %+v, %v", res, err)
		}
		mid := assertAlertStorage(t, database, "protected delete by ids")
		if mid.ProtectedRows != 4 || mid.Rows != 1 {
			t.Errorf("after delete by ids: %+v, want 4 protected and 1 unprotected", mid)
		}

		res, err = pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-102 * time.Hour)}, pdNow(t))
		if err != nil || res.Deleted == 0 {
			t.Fatalf("delete before: %+v, %v", res, err)
		}
		after := assertAlertStorage(t, database, "protected delete before")
		if after.ProtectedRows != mid.ProtectedRows-int64(res.Deleted) {
			t.Errorf("protected rows %d -> %d after deleting %d", mid.ProtectedRows, after.ProtectedRows, res.Deleted)
		}
		if after.Rows != 1 {
			t.Errorf("unprotected rows = %d, want 1 untouched", after.Rows)
		}
	})
}

// S5: a rolled-back insert and a rolled-back delete leave the totals alone;
// a committed one in the same shape counts.
func TestAlertStorageS5_RolledBackChangesAreNotCounted(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		storageSeed(t, database)
		base := assertAlertStorage(t, database, "seeded")

		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, protected)
			VALUES ('rb-1', '203.0.113.9', 22, 'ssh', 'rolled back detail', ?, 0), ('rb-2', '203.0.113.9', 22, 'ssh', 'rolled back too', ?, 1)`, ts(keepAgo(t, 1, 0)), ts(keepAgo(t, 1, 0))); err != nil {
			t.Fatalf("insert in tx: %v", err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if got := assertAlertStorage(t, database, "rolled-back insert"); got != base {
			t.Errorf("a rolled-back insert moved the totals: %+v -> %+v", base, got)
		}

		tx, err = database.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM alerts`); err != nil {
			t.Fatalf("delete in tx: %v", err)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		if got := assertAlertStorage(t, database, "rolled-back delete"); got != base {
			t.Errorf("a rolled-back delete moved the totals: %+v -> %+v", base, got)
		}
	})
}

// S6: no total goes below zero. With the row forced to zero, deleting an
// alert fails the statement, and the alert is still there.
func TestAlertStorageS6_NeverBelowZero(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		storageSeed(t, database)
		execOK(t, database, `UPDATE alert_storage SET rows = 0, raw_bytes = 0, protected_rows = 0, protected_raw_bytes = 0`)
		if _, err := database.Exec(`DELETE FROM alerts WHERE instance_id = 's-a'`); err == nil {
			t.Error("deleting an unprotected alert with the totals at zero succeeded, want the statement to fail")
		}
		if _, err := database.Exec(`DELETE FROM alerts WHERE instance_id = 's-c'`); err == nil {
			t.Error("deleting a protected alert with the totals at zero succeeded, want the statement to fail")
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alerts`); n != 4 {
			t.Errorf("alerts after the refused deletes = %d, want 4", n)
		}
		got, err := AlertStorage(context.Background(), database)
		if err != nil {
			t.Fatal(err)
		}
		if got != (AlertStorageTotals{}) {
			t.Errorf("totals after the refused deletes = %+v, want still zero", got)
		}
		if _, err := database.Exec(`UPDATE alert_storage SET rows = -1`); err == nil {
			t.Error("setting rows to -1 succeeded, want the table's constraint to refuse it")
		}
	})
}

// Postgres only: eight writers inserting at once end with exact totals.
func TestAlertStorageS8_EightConcurrentWritersPostgres(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.Postgres {
			t.Skip("Postgres only")
		}
		const writers, each = 8, 40
		var wg sync.WaitGroup
		start := make(chan struct{})
		for w := 0; w < writers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				<-start
				for i := 0; i < each; i++ {
					_, err := InsertAlertIfNew(context.Background(), database, AlertInsert{
						InstanceID: fmt.Sprintf("w%d", w), SourceIP: "203.0.113.9", DestPort: 22, Service: "ssh",
						Raw: fmt.Sprintf("detail %d-%d é", w, i), ReceivedAt: keepAgo(t, 1, 0),
						EventID: fmt.Sprintf("%d-%d", w, i), Protected: i%3 == 0,
					})
					if err != nil {
						t.Errorf("writer %d insert %d: %v", w, i, err)
					}
				}
			}(w)
		}
		close(start)
		wg.Wait()
		got := assertAlertStorage(t, database, "eight writers")
		if got.Rows+got.ProtectedRows != writers*each {
			t.Errorf("rows %d + protected %d, want %d", got.Rows, got.ProtectedRows, writers*each)
		}
	})
}
