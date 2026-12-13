package retentionsched

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 3a additions, S13: the server recounts alert_storage once
// per start, on the Scheduler's first Tick, before any clean-up. If the
// recount changed anything it logs exactly one WARN line carrying both sets of
// numbers (before and after, as decimal numbers); if not, no WARN. A second
// Tick does not recount. A failed recount logs an ERROR whose text contains
// "recount" and does not stop the age-based clean-up.
//
// No test seam is defined: the failing recount is made by triggers the test
// plants on alert_storage that refuse to let its four totals be rewritten
// (an UPDATE that changes protected_rows, or any INSERT or DELETE of the row),
// while the alerts-delete triggers, which never change protected_rows when an
// unprotected alert goes, still work.

func counted(t *testing.T, database *db.DB) store.AlertStorageTotals {
	t.Helper()
	lenExpr := `LENGTH(CAST(raw AS BLOB))`
	if database.Engine == db.Postgres {
		lenExpr = `octet_length(raw)`
	}
	var w store.AlertStorageTotals
	for _, prot := range []int{0, 1} {
		var n, b int64
		if err := database.QueryRow(`SELECT COUNT(*), COALESCE(SUM(`+lenExpr+`), 0) FROM alerts WHERE protected = ?`, prot).Scan(&n, &b); err != nil {
			t.Fatal(err)
		}
		if prot == 0 {
			w.Rows, w.RawBytes = n, b
		} else {
			w.ProtectedRows, w.ProtectedRawBytes = n, b
		}
	}
	return w
}

func totals(t *testing.T, database *db.DB) store.AlertStorageTotals {
	t.Helper()
	got, err := store.AlertStorage(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func plant(t *testing.T, database *db.DB, w store.AlertStorageTotals) {
	t.Helper()
	if _, err := database.Exec(`UPDATE alert_storage SET rows = ?, raw_bytes = ?, protected_rows = ?, protected_raw_bytes = ?`,
		w.Rows, w.RawBytes, w.ProtectedRows, w.ProtectedRawBytes); err != nil {
		t.Fatal(err)
	}
}

func lines(buf *bytes.Buffer, level string) []string {
	var out []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level="+level) {
			out = append(out, l)
		}
	}
	return out
}

// seedYoung stores three young alerts (two unprotected, one protected) that
// the clean-up leaves alone; raw is the 3-byte "hit".
func seedYoung(t *testing.T, database *db.DB) {
	t.Helper()
	seedAlert(t, database, "y1", base.AddDate(0, 0, -2), false)
	seedAlert(t, database, "y2", base.AddDate(0, 0, -3), false)
	seedAlert(t, database, "y3", base.AddDate(0, 0, -4), true)
}

func TestS13_FirstTickCorrectsWrongTotalsAndLogsOneWarnWithBothSets(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedYoung(t, database)
		right := counted(t, database)
		wrong := store.AlertStorageTotals{Rows: 777, RawBytes: 88888, ProtectedRows: 6666, ProtectedRawBytes: 55555}
		plant(t, database, wrong)

		var buf bytes.Buffer
		New(database, policy, func() time.Time { return base }, logger(&buf)).Tick(context.Background())

		if got := totals(t, database); got != right {
			t.Errorf("totals after the first Tick = %+v, want a fresh count %+v", got, right)
		}
		warns := lines(&buf, "WARN")
		if len(warns) != 1 {
			t.Fatalf("WARN lines = %d, want exactly 1; log:\n%s", len(warns), buf.String())
		}
		for k, n := range map[string]int64{"old_rows": 777, "old_raw_bytes": 88888, "old_protected_rows": 6666, "old_protected_raw_bytes": 55555,
			"new_rows": right.Rows, "new_raw_bytes": right.RawBytes, "new_protected_rows": right.ProtectedRows, "new_protected_raw_bytes": right.ProtectedRawBytes} {
			if !hasField(warns[0], k, n) {
				t.Errorf("WARN line lacks field %s=%d: %s", k, n, warns[0])
			}
		}
		if e := lines(&buf, "ERROR"); len(e) != 0 {
			t.Errorf("unexpected ERROR lines: %v", e)
		}
	})
}

// hasField reports whether the log line carries key=value as a whole field
// (space-delimited), so a digit elsewhere in the line cannot satisfy it.
func hasField(line, key string, value int64) bool {
	for _, f := range strings.Fields(line) {
		if f == key+"="+itoa(value) {
			return true
		}
	}
	return false
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func TestS13_RightTotalsProduceNoWarn(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedYoung(t, database)
		right := counted(t, database)
		var buf bytes.Buffer
		New(database, policy, func() time.Time { return base }, logger(&buf)).Tick(context.Background())
		if w := lines(&buf, "WARN"); len(w) != 0 {
			t.Errorf("right totals logged WARN lines: %v", w)
		}
		if got := totals(t, database); got != right {
			t.Errorf("totals = %+v, want %+v", got, right)
		}
	})
}

// A second Tick of the same Scheduler does not recount: totals that went
// wrong between the ticks stay as they were, and nothing is logged about them.
func TestS13_SecondTickDoesNotRecount(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedYoung(t, database)
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.Tick(context.Background())
		buf.Reset()

		wrong := counted(t, database)
		wrong.Rows += 5
		wrong.RawBytes += 50
		plant(t, database, wrong)
		s.Tick(context.Background())
		if got := totals(t, database); got != wrong {
			t.Errorf("a second Tick changed the totals: %+v -> %+v, want them left alone", wrong, got)
		}
		if w := lines(&buf, "WARN"); len(w) != 0 {
			t.Errorf("a second Tick logged WARN lines: %v", w)
		}
	})
}

// A recount that fails is logged as ERROR and the age-based clean-up still
// runs (alerts and mail).
func TestS13_FailedRecountLogsErrorAndCleanUpStillRuns(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlert(t, database, "old", base.AddDate(0, 0, -400), false)
		seedYoung(t, database)
		if _, err := database.Exec(`INSERT INTO mail_outbox (kind, subject, body, created_at, next_attempt_at, sent_at)
			VALUES ('alert', 'old', 'b', ?, ?, ?)`, base.AddDate(0, 0, -300).Format(time.RFC3339Nano), base.Format(time.RFC3339Nano), base.AddDate(0, 0, -300).Format(time.RFC3339Nano)); err != nil {
			t.Fatalf("seed mail: %v", err)
		}
		// Wrong protected_rows, so a recount must rewrite that column.
		right := counted(t, database)
		wrong := right
		wrong.ProtectedRows += 555
		plant(t, database, wrong)

		var stmts []string
		if database.Engine == db.Postgres {
			stmts = []string{
				`CREATE FUNCTION block_recount_test() RETURNS trigger AS $$ BEGIN
				   IF TG_OP = 'UPDATE' AND NEW.protected_rows = OLD.protected_rows THEN RETURN NEW; END IF;
				   RAISE EXCEPTION 'blocked by test'; END $$ LANGUAGE plpgsql`,
				`CREATE TRIGGER block_recount_test BEFORE INSERT OR UPDATE OR DELETE ON alert_storage FOR EACH ROW EXECUTE FUNCTION block_recount_test()`,
			}
		} else {
			stmts = []string{
				`CREATE TRIGGER block_recount_upd BEFORE UPDATE ON alert_storage WHEN NEW.protected_rows <> OLD.protected_rows BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`,
				`CREATE TRIGGER block_recount_del BEFORE DELETE ON alert_storage BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`,
				`CREATE TRIGGER block_recount_ins BEFORE INSERT ON alert_storage BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`,
			}
		}
		for _, s := range stmts {
			if _, err := database.Exec(s); err != nil {
				t.Fatalf("plant failure: %v", err)
			}
		}

		var buf bytes.Buffer
		New(database, policy, func() time.Time { return base }, logger(&buf)).Tick(context.Background())

		if present(t, database, "old") {
			t.Error("the age-based clean-up did not run after the recount failed")
		}
		if !present(t, database, "y1") {
			t.Error("a young alert was removed")
		}
		var n int
		if err := database.QueryRow(`SELECT COUNT(*) FROM mail_outbox WHERE subject = 'old'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("old sent mail left = %d (err %v), want the mail clean-up to have run", n, err)
		}
		found := false
		for _, l := range lines(&buf, "ERROR") {
			found = found || strings.Contains(strings.ToLower(l), "recount")
		}
		if !found {
			t.Errorf("want an ERROR line naming the recount; log:\n%s", buf.String())
		}
		if w := lines(&buf, "WARN"); len(w) != 0 {
			t.Errorf("a failed recount logged WARN lines: %v", w)
		}
	})
}
