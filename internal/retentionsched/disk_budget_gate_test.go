package retentionsched

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 3b addendum B34: the budget check does nothing, and writes
// nothing, until the totals recount has succeeded in this process; the flag
// is safe for two goroutines (Tick and BudgetTick run on different timers).

func untouched(t *testing.T, database *db.DB) {
	t.Helper()
	if !eventPresent(t, database, "syn") {
		t.Error("the budget check removed a row before the recount succeeded")
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d audit rows written before the recount succeeded, want none", n)
	}
	var at string
	if err := database.QueryRow(`SELECT last_run_at FROM alert_prune_state WHERE id = 1`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	if at != "" {
		t.Errorf("the state row was written before the recount succeeded: last_run_at = %q", at)
	}
}

func TestB34_BudgetTickBeforeAnyTickDoesNothingAndAfterATickRuns(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedBudgetRow(t, database, "syn", 1, base.Add(-72*time.Hour))
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.SetDiskBudget(store.DiskBudgetPolicy{MaxBytes: 1})
		s.BudgetTick(context.Background())
		untouched(t, database)
		s.Tick(context.Background())
		s.BudgetTick(context.Background())
		if eventPresent(t, database, "syn") {
			t.Error("BudgetTick did not run after a Tick had recounted")
		}
	})
}

func TestB34_WithTheRecountFailingTheBudgetCheckStillDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedYoung(t, database)
		wrong := counted(t, database)
		wrong.ProtectedRows += 555
		plant(t, database, wrong)
		plantBlock(t, database)
		seedBudgetRow(t, database, "syn", 1, base.Add(-72*time.Hour))
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.SetDiskBudget(store.DiskBudgetPolicy{MaxBytes: 1})
		s.Tick(context.Background()) // the recount fails (planted block)
		if e := lines(&buf, "ERROR"); len(e) != 1 {
			t.Fatalf("want one ERROR for the failed recount; log:\n%s", buf.String())
		}
		s.BudgetTick(context.Background())
		untouched(t, database)

		unplantBlock(t, database)
		s.Tick(context.Background()) // the retry succeeds
		s.BudgetTick(context.Background())
		if eventPresent(t, database, "syn") {
			t.Error("BudgetTick did not run after the recount had succeeded")
		}
	})
}

// Run with the race detector: Tick sets the recount flag while BudgetTick reads it.
func TestB34_TickAndBudgetTickAtOnceShareTheRecountFlagSafely(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedBudgetRow(t, database, "syn", 1, base.Add(-72*time.Hour))
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.SetDiskBudget(store.DiskBudgetPolicy{MaxBytes: 1})
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(2)
			go func() { defer wg.Done(); s.Tick(context.Background()) }()
			go func() { defer wg.Done(); s.BudgetTick(context.Background()) }()
		}
		wg.Wait()
	})
}
