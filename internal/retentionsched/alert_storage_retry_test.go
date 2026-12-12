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

// Issue #49 slice 3a addendum 2, S15 and S16. No seam is needed.
//
// S15: a recount that fails is tried again on the next Tick, until one
// succeeds; after a success it is not repeated (TestS13_SecondTickDoesNotRecount).
//
// S16 (Postgres only): RecountAlertStorage runs under SET LOCAL
// statement_timeout of 10 minutes. Observed, with no seam, by a trigger the
// test plants on alert_storage that copies current_setting('statement_timeout')
// into a scratch table when the recount's UPDATE fires it.

func plantBlock(t *testing.T, database *db.DB) {
	t.Helper()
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
}

func unplantBlock(t *testing.T, database *db.DB) {
	t.Helper()
	var stmts []string
	if database.Engine == db.Postgres {
		stmts = []string{`DROP TRIGGER block_recount_test ON alert_storage`}
	} else {
		stmts = []string{`DROP TRIGGER block_recount_upd`, `DROP TRIGGER block_recount_del`, `DROP TRIGGER block_recount_ins`}
	}
	for _, s := range stmts {
		if _, err := database.Exec(s); err != nil {
			t.Fatalf("remove failure: %v", err)
		}
	}
}

func TestS15_FailedRecountIsRetriedOnNextTickThenNotRepeated(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedYoung(t, database)
		right := counted(t, database)
		wrong := right
		wrong.ProtectedRows += 555
		plant(t, database, wrong)
		plantBlock(t, database)

		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.Tick(context.Background())
		if e := lines(&buf, "ERROR"); len(e) != 1 || !strings.Contains(strings.ToLower(e[0]), "recount") {
			t.Fatalf("first Tick: want one ERROR naming the recount; log:\n%s", buf.String())
		}
		if got := totals(t, database); got != wrong {
			t.Fatalf("first Tick changed the totals despite the block: %+v", got)
		}

		unplantBlock(t, database)
		buf.Reset()
		s.Tick(context.Background())
		if got := totals(t, database); got != right {
			t.Errorf("second Tick did not retry the recount: totals %+v, want %+v", got, right)
		}
		if w := lines(&buf, "WARN"); len(w) != 1 {
			t.Errorf("second Tick: WARN lines = %d, want 1; log:\n%s", len(w), buf.String())
		}
		if e := lines(&buf, "ERROR"); len(e) != 0 {
			t.Errorf("second Tick: unexpected ERROR lines: %v", e)
		}

		// After the success, no more recounts.
		buf.Reset()
		drifted := right
		drifted.Rows += 5
		plant(t, database, drifted)
		s.Tick(context.Background())
		if got := totals(t, database); got != drifted {
			t.Errorf("third Tick recounted again: %+v -> %+v", drifted, got)
		}
		if w := lines(&buf, "WARN"); len(w) != 0 {
			t.Errorf("third Tick logged WARN lines: %v", w)
		}
	})
}

func TestS16_RecountRunsUnderTenMinuteStatementTimeout(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.Postgres {
			t.Skip("statement_timeout is Postgres only")
		}
		seedYoung(t, database)
		for _, s := range []string{
			`CREATE TABLE recount_timeout_probe (v text)`,
			`CREATE FUNCTION recount_timeout_probe() RETURNS trigger AS $$ BEGIN
			   INSERT INTO recount_timeout_probe VALUES (current_setting('statement_timeout')); RETURN NEW; END $$ LANGUAGE plpgsql`,
			`CREATE TRIGGER recount_timeout_probe BEFORE UPDATE ON alert_storage FOR EACH ROW EXECUTE FUNCTION recount_timeout_probe()`,
		} {
			if _, err := database.Exec(s); err != nil {
				t.Fatalf("plant probe: %v", err)
			}
		}
		t.Cleanup(func() {
			for _, s := range []string{
				`DROP TRIGGER recount_timeout_probe ON alert_storage`,
				`DROP FUNCTION recount_timeout_probe()`,
				`DROP TABLE recount_timeout_probe`,
			} {
				if _, err := database.Exec(s); err != nil {
					t.Logf("remove probe: %v", err)
				}
			}
		})
		if _, _, err := store.RecountAlertStorage(context.Background(), database); err != nil {
			t.Fatal(err)
		}
		var v string
		if err := database.QueryRow(`SELECT v FROM recount_timeout_probe LIMIT 1`).Scan(&v); err != nil {
			t.Fatalf("the recount's UPDATE did not reach the probe: %v", err)
		}
		if v != "10min" {
			t.Errorf("statement_timeout inside the recount = %q, want 10min", v)
		}
	})
}
