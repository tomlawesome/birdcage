package retentionsched

import (
	"bytes"
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 3b, B3 and B20 at the scheduler: the budget check runs once
// a minute (BudgetInterval), BudgetTick runs it with the scheduler's clock,
// and a failed batch is logged as an ERROR naming the step without touching
// the age-based clean-up. Pinned: BudgetInterval, (*Scheduler).SetDiskBudget,
// (*Scheduler).BudgetTick.

func seedBudgetRow(t *testing.T, database *db.DB, label string, synthetic int, at time.Time) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, event_id, protected_decided)
		VALUES ('node-1', '203.0.113.9', 22, 'ssh', 'hit', ?, ?, ?, 1)`, at.UTC().Format(time.RFC3339Nano), synthetic, label); err != nil {
		t.Fatalf("seed %s: %v", label, err)
	}
}

func eventPresent(t *testing.T, database *db.DB, label string) bool {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM alerts WHERE event_id = ?`, label).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

func TestBudgetInterval_IsOneMinute(t *testing.T) {
	if BudgetInterval != time.Minute {
		t.Errorf("BudgetInterval = %s, want 1m", BudgetInterval)
	}
}

func TestBudgetTick_RunsTheCleanUpWhenOverTheBudget(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedBudgetRow(t, database, "syn", 1, base.Add(-72*time.Hour))
		seedBudgetRow(t, database, "keep", 0, base.Add(-time.Hour))
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.SetDiskBudget(store.DiskBudgetPolicy{MaxBytes: 1})
		s.Tick(context.Background()) // B34: the budget check waits for the totals recount
		s.BudgetTick(context.Background())
		if eventPresent(t, database, "syn") {
			t.Error("BudgetTick did not remove the old synthetic row")
		}
		if !eventPresent(t, database, "keep") {
			t.Error("BudgetTick removed a row under 24 hours old")
		}
	})
}

// plantSyntheticBlock makes every DELETE of a synthetic alert fail.
func plantSyntheticBlock(t *testing.T, database *db.DB) {
	t.Helper()
	var stmts []string
	if database.Engine == db.Postgres {
		stmts = []string{
			`CREATE FUNCTION block_syn_test() RETURNS trigger AS $$ BEGIN
			   IF OLD.synthetic = 1 THEN RAISE EXCEPTION 'blocked by test'; END IF; RETURN OLD; END $$ LANGUAGE plpgsql`,
			`CREATE TRIGGER block_syn_test BEFORE DELETE ON alerts FOR EACH ROW EXECUTE FUNCTION block_syn_test()`,
		}
	} else {
		stmts = []string{`CREATE TRIGGER block_syn_test BEFORE DELETE ON alerts WHEN OLD.synthetic = 1 BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`}
	}
	for _, s := range stmts {
		if _, err := database.Exec(s); err != nil {
			t.Fatalf("plant failure: %v", err)
		}
	}
}

func TestBudgetTick_AFailedBatchLogsAnErrorNamingTheStepAndTheAgeCleanUpStillRuns(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedBudgetRow(t, database, "syn", 1, base.Add(-72*time.Hour))
		plantSyntheticBlock(t, database)
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.SetDiskBudget(store.DiskBudgetPolicy{MaxBytes: 1})
		s.Tick(context.Background()) // B34: the recount must have succeeded before the budget check acts
		seedBudgetRow(t, database, "aged", 0, base.AddDate(0, 0, -300))
		buf.Reset()

		s.BudgetTick(context.Background())
		errs := lines(&buf, "ERROR")
		if len(errs) != 1 || !regexp.MustCompile(`(?i)step[ =:]*1\b`).MatchString(errs[0]) {
			t.Fatalf("want one ERROR line naming step 1; log:\n%s", buf.String())
		}
		if !eventPresent(t, database, "syn") {
			t.Error("the blocked row was removed")
		}

		buf.Reset()
		s.Tick(context.Background())
		if eventPresent(t, database, "aged") {
			t.Error("the age-based clean-up did not run after the budget check failed")
		}
		if e := lines(&buf, "ERROR"); len(e) != 0 {
			t.Errorf("the age-based clean-up logged errors: %v", e)
		}
	})
}
