package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #235, the ruling after the review: while an alert older than 24 hours
// is undecided, a check that finds the size over the budget starts no clean-up
// (it holds) and says so in the audit log and the log, at once and once a day.

// heldText is in the reason of every audit row that reports a hold.
const heldText = "have not all been checked for protection"

func heldReason(size, budget int64) string {
	return fmt.Sprintf("counted size %d bytes is over the budget of %d bytes (BIRDCAGE_ALERTS_MAX_BYTES) and nothing is being removed: "+
		"alerts stored by an older version have not all been checked for protection yet, and the clean-up waits until the hourly run has checked them; "+
		"alerts are still being stored", size, budget)
}

// assertHeld checks the whole result of a held check.
func assertHeld(t *testing.T, got DiskBudgetResult, size int64) {
	t.Helper()
	if want := (DiskBudgetResult{Held: true, Before: size, After: size}); got != want {
		t.Errorf("result = %+v, want a held check: %+v", got, want)
	}
}

// assertAroundPresent checks that every alert seedAroundUndecided stored is
// still there.
func assertAroundPresent(t *testing.T, database *db.DB, older, newer []string) {
	t.Helper()
	if !alertPresent(t, database, "undecided") {
		t.Error("the undecided alert was removed")
	}
	for _, l := range slices.Concat(older, newer) {
		if !bPresent(t, database, l) {
			t.Errorf("%s was removed while an alert was undecided", l)
		}
	}
}

// budgetStateRow is the part of alert_prune_state a hold must not touch.
type budgetStateRow struct {
	lastRunAt      string
	lastStep       int
	episodeStarted string
	episodeRemoved int64
	episodeMaxStep int
}

func readBudgetStateRow(t *testing.T, database *db.DB) (r budgetStateRow, lastExceededAt string) {
	t.Helper()
	if err := database.QueryRow(`SELECT last_run_at, last_step, episode_started_at, episode_removed, episode_max_step, last_exceeded_at
		FROM alert_prune_state WHERE id = 1`).Scan(&r.lastRunAt, &r.lastStep, &r.episodeStarted, &r.episodeRemoved, &r.episodeMaxStep, &lastExceededAt); err != nil {
		t.Fatalf("read alert_prune_state: %v", err)
	}
	return r, lastExceededAt
}

// The review's case: the least valuable alerts are newer than the undecided
// one and the most valuable older. Whatever is undecided, the self-test rows
// go first and the real hits stay.
func TestPF1F1_BudgetTakesTheLeastValuableFirstAroundAnUndecidedAlert(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		const hits, synthetic = 20, 200
		for i := range hits {
			bSeed(t, database, bRow{label: fmt.Sprintf("hit-%d", i), src: addrLAN, at: ts(now.Add(-100*time.Hour + time.Duration(i)*time.Second))})
		}
		bSeedMany(t, database, synthetic, "synthetic", now.Add(-50*time.Hour), true)
		seedAlert(t, database, keepAlert{label: "undecided", at: ts(now.Add(-72 * time.Hour))})
		hitsLeft := func() int {
			return count(t, database, `SELECT COUNT(*) FROM alerts WHERE event_id LIKE 'hit-%'`)
		}

		size := bCounted(t, database)
		policy := DiskBudgetPolicy{MaxBytes: size - 1}
		assertHeld(t, bRun(t, database, policy, now), size)
		if n := count(t, database, `SELECT COUNT(*) FROM alerts`); n != hits+synthetic+1 {
			t.Errorf("%d alerts are left after the first check, want all %d", n, hits+synthetic+1)
		}
		if n := hitsLeft(); n != hits {
			t.Fatalf("%d of %d real hits are left after the first check, with every synthetic alert still stored", n, hits)
		}

		runKeep(t, database, keepAllAlerts)
		res := bRun(t, database, policy, now)
		if !res.Ran || res.Held || !res.UnderTarget {
			t.Errorf("after marking: result = %+v, want a run that got under the target", res)
		}
		if res.Removed[1] == 0 {
			t.Error("after marking: step 1 removed nothing")
		}
		for step := 2; step <= 6; step++ {
			if res.Removed[step] != 0 {
				t.Errorf("after marking: step %d removed %d alerts, want 0", step, res.Removed[step])
			}
		}
		if n := hitsLeft(); n != hits {
			t.Errorf("after marking: %d of %d real hits are left", n, hits)
		}
		if !alertPresent(t, database, "undecided") {
			t.Error("after marking: the internet alert was removed before the synthetic ones ran out")
		}
	})
}

// An undecided alert under 24 hours old is out of the clean-up's reach anyway:
// holding for it would stop the budget each time an older version runs beside
// this one.
func TestPF1F1_BudgetDoesNotHoldForAYoungUndecidedAlert(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		seedAlert(t, database, keepAlert{label: "young", synthetic: true, at: ts(now.Add(-23 * time.Hour))})
		bSeed(t, database, bRow{label: "decided", synthetic: true, at: ts(now.Add(-72 * time.Hour))})

		if res := bRun(t, database, undecidedBudget, now); !res.Ran || res.Held {
			t.Errorf("Ran = %v, Held = %v; want a normal clean-up", res.Ran, res.Held)
		}
		if bPresent(t, database, "decided") {
			t.Error("the decided alert was not removed")
		}
		if !alertPresent(t, database, "young") {
			t.Error("the young undecided alert was removed")
		}
		for _, row := range keepAuditRows(t, database, AuditBudgetExceeded) {
			if strings.Contains(row, heldText) {
				t.Errorf("an audit row reports a hold: %s", row)
			}
		}
	})
}

// With the size not over the budget, or the budget off, an undecided alert is
// no reason to report anything.
func TestPF1F1_NoHoldWhenNotOverTheBudget(t *testing.T) {
	for _, tc := range []struct {
		name string
		max  int64
	}{
		{"far under the budget", 1 << 40},
		{"budget off", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				now := keepClock(t)
				seedAlert(t, database, keepAlert{label: "undecided", at: ts(now.Add(-72 * time.Hour))})
				policy := DiskBudgetPolicy{MaxBytes: tc.max}

				if res := bRun(t, database, policy, now); res.Ran || res.Held {
					t.Errorf("Ran = %v, Held = %v; want neither", res.Ran, res.Held)
				}
				if n := count(t, database, `SELECT COUNT(*) FROM audit_log`); n != 0 {
					t.Errorf("%d audit rows were written, want 0", n)
				}
				if st := bStatus(t, database, policy); st.State != BudgetStateOK {
					t.Errorf("state = %q, want %q", st.State, BudgetStateOK)
				}
			})
		})
	}
}

// The hold is reported at once and then once a day, in the audit log and as a
// WARN line. The record of the last clean-up stays as it was: none ran.
func TestPF1F1_BudgetReportsAHoldOnceADay(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		logged := captureDefaultLog(t)
		now := keepClock(t)
		at, older, newer := seedAroundUndecided(t, database)
		size := bCounted(t, database)
		want := heldReason(size, undecidedBudget.MaxBytes)
		before, _ := readBudgetStateRow(t, database)

		var versions string
		for _, c := range []struct {
			after    time.Duration
			reports  int
			reported time.Time
		}{
			{0, 1, now},
			{time.Minute, 1, now},
			{23*time.Hour + 59*time.Minute, 1, now},
			{24 * time.Hour, 2, now.Add(24 * time.Hour)},
		} {
			assertHeld(t, bRun(t, database, undecidedBudget, now.Add(c.after)), size)
			assertAroundPresent(t, database, older, newer)
			rows := keepAuditRows(t, database, AuditBudgetExceeded)
			if len(rows) != c.reports {
				t.Errorf("after %s: %d %s audit rows, want %d", c.after, len(rows), AuditBudgetExceeded, c.reports)
			}
			for _, row := range rows {
				if row != want {
					t.Errorf("after %s: reason =\n%s\nwant\n%s", c.after, row, want)
				}
			}
			if st := bStatus(t, database, undecidedBudget); st.State != BudgetStateOver {
				t.Errorf("after %s: state = %q, want %q", c.after, st.State, BudgetStateOver)
			}
			got, exceeded := readBudgetStateRow(t, database)
			if got != before {
				t.Errorf("after %s: state row = %+v, want it unchanged: %+v", c.after, got, before)
			}
			if exceeded != formatBudgetTime(c.reported) {
				t.Errorf("after %s: last_exceeded_at = %q, want %q", c.after, exceeded, formatBudgetTime(c.reported))
			}
			v := budgetRowVersions(t, database)
			if c.after > 0 && c.reports == 1 && v != versions {
				t.Errorf("after %s: a check with nothing new to report wrote something", c.after)
			}
			versions = v
		}

		warned := 0
		for _, l := range budgetLines(logged, "WARN") {
			if !strings.Contains(l, "the clean-up is waiting for alerts stored by an older version to be checked for protection") {
				continue
			}
			warned++
			for _, part := range []string{fmt.Sprintf("counted_bytes=%d", size), "budget_bytes=1", "setting=BIRDCAGE_ALERTS_MAX_BYTES", "oldest_unchecked=" + at} {
				if !strings.Contains(l, part) {
					t.Errorf("the WARN line lacks %q: %s", part, l)
				}
			}
		}
		if warned != 2 {
			t.Errorf("%d WARN lines say the clean-up is waiting, want 2", warned)
		}
	})
}

// Right after an upgrade every alert is undecided. The audit log must not say
// the clean-up has tried everything and only protected and young alerts are
// left.
func TestPF1F1_BudgetNeverSaysExhaustedWhileAlertsAreUndecided(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		for i, hours := range []time.Duration{72, 86, 100} {
			seedAlert(t, database, keepAlert{label: fmt.Sprintf("undecided-%d", i), at: ts(now.Add(-hours * time.Hour))})
		}

		bRun(t, database, undecidedBudget, now)
		if rows := keepAuditRows(t, database, AuditBudgetExceeded); len(rows) != 1 {
			t.Errorf("%d %s audit rows, want 1", len(rows), AuditBudgetExceeded)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM audit_log WHERE reason LIKE ?`, "%only protected alerts and the last 24 hours are left%"); n != 0 {
			t.Errorf("%d audit rows say only protected and young alerts are left, with three unchecked ones stored", n)
		}
	})
}

// A hold report and a report that every step is exhausted share one clock: at
// most one a day, whichever came first.
func TestPF1F1_HoldAndExhaustedReportsShareOneDay(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		seedAlert(t, database, keepAlert{label: "undecided", at: ts(now.Add(-72 * time.Hour))})
		// Never removed, and it counts as unprotected: the size stays over.
		bSeed(t, database, bRow{label: "no-timestamp", at: "not-a-time"})
		wantRows := func(when string, n int) []string {
			t.Helper()
			rows := keepAuditRows(t, database, AuditBudgetExceeded)
			if len(rows) != n {
				t.Fatalf("%s: %d %s audit rows, want %d: %v", when, len(rows), AuditBudgetExceeded, n, rows)
			}
			if st := bStatus(t, database, undecidedBudget); st.State != BudgetStateOver {
				t.Errorf("%s: state = %q, want %q", when, st.State, BudgetStateOver)
			}
			return rows
		}

		size := bCounted(t, database)
		assertHeld(t, bRun(t, database, undecidedBudget, now), size)
		if rows := wantRows("held", 1); rows[0] != heldReason(size, 1) {
			t.Errorf("held: reason =\n%s\nwant\n%s", rows[0], heldReason(size, 1))
		}

		runKeep(t, database, keepAllAlerts)
		bRun(t, database, undecidedBudget, now.Add(time.Hour))
		if alertPresent(t, database, "undecided") {
			t.Error("an hour later: the alert, now decided unprotected, was not removed")
		}
		if !bPresent(t, database, "no-timestamp") {
			t.Fatal("precondition: an alert whose received_at is not a timestamp is never removed")
		}
		wantRows("an hour later", 1)

		bRun(t, database, undecidedBudget, now.Add(25*time.Hour))
		exhausted := fmt.Sprintf("counted size %d bytes is over the budget of 1 bytes (BIRDCAGE_ALERTS_MAX_BYTES) and every clean-up step is exhausted; "+
			"only protected alerts and the last 24 hours are left; alerts are still being stored", bCounted(t, database))
		if rows := wantRows("a day later", 2); rows[1] != exhausted {
			t.Errorf("a day later: reason =\n%s\nwant\n%s", rows[1], exhausted)
		}
	})
}

// What a killed clean-up removed is still reported while the next ones hold.
func TestPF1F1_AHoldReportsWhatAKilledRunRemoved(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		_, older, newer := seedAroundUndecided(t, database)
		if _, err := database.Exec(`UPDATE alert_prune_state SET unreported_removed = '{"1":3}', unreported_before = 5000 WHERE id = 1`); err != nil {
			t.Fatalf("leave a ledger behind: %v", err)
		}
		size := bCounted(t, database)

		assertHeld(t, bRun(t, database, undecidedBudget, now), size)
		assertAroundPresent(t, database, older, newer)
		rows := keepAuditRows(t, database, AuditSizePruned)
		if len(rows) != 1 {
			t.Fatalf("%d %s audit rows, want 1: %v", len(rows), AuditSizePruned, rows)
		}
		for _, part := range []string{`"incomplete":true`, `"removed":{"1":3}`} {
			if !strings.Contains(rows[0], part) {
				t.Errorf("the audit row lacks %s: %s", part, rows[0])
			}
		}
		var removed string
		var before int64
		if err := database.QueryRow(`SELECT unreported_removed, unreported_before FROM alert_prune_state WHERE id = 1`).Scan(&removed, &before); err != nil {
			t.Fatalf("read the ledger: %v", err)
		}
		if removed != "" || before != 0 {
			t.Errorf("ledger = %q, %d; want it empty", removed, before)
		}
	})
}

// The warning about the protected alerts' own size does not wait for marking.
func TestPF1F1_AHoldStillWarnsAboutTheProtectedStore(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		seedAroundUndecided(t, database)
		for i := range 3 {
			bSeed(t, database, bRow{label: fmt.Sprintf("protected-%d", i), src: addrLAN, raw: rawCreds, protected: true, at: ts(now.Add(-80 * time.Hour))})
		}
		size := bCounted(t, database)

		assertHeld(t, bRun(t, database, DiskBudgetPolicy{MaxBytes: 1, ProtectedMaxBytes: 1}, now), size)
		if rows := keepAuditRows(t, database, AuditProtectedStoreWarning); len(rows) != 1 {
			t.Errorf("%d %s audit rows, want 1", len(rows), AuditProtectedStoreWarning)
		}
	})
}

// Two server processes check the same database: one report between them.
func TestPF1F1_TwoHeldChecksReportOnce(t *testing.T) {
	assertOneReport := func(t *testing.T, database *db.DB) {
		t.Helper()
		if rows := keepAuditRows(t, database, AuditBudgetExceeded); len(rows) != 1 || !strings.Contains(rows[0], heldText) {
			t.Errorf("%s audit rows = %v, want one that reports the hold", AuditBudgetExceeded, rows)
		}
	}
	t.Run("one after the other", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			seedAroundUndecided(t, database)
			size := bCounted(t, database)
			for range 2 {
				assertHeld(t, bRun(t, database, undecidedBudget, keepClock(t)), size)
			}
			assertOneReport(t, database)
		})
	})
	t.Run("together", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			if database.Engine != db.Postgres {
				t.Skip("two processes share one database only on Postgres")
			}
			now := keepClock(t)
			seedAroundUndecided(t, database)
			size := bCounted(t, database)

			// Hold the budget's lock until both checks wait for it, so both
			// have found the report due before either writes it.
			ctx := context.Background()
			gate, err := database.Begin(ctx)
			if err != nil {
				t.Fatalf("begin: %v", err)
			}
			defer func() { _ = gate.Rollback() }()
			if err := lockBudget(ctx, database, gate); err != nil {
				t.Fatalf("take the budget lock: %v", err)
			}
			type outcome struct {
				res DiskBudgetResult
				err error
			}
			done := make(chan outcome, 2)
			for range 2 {
				go func() {
					res, err := RunDiskBudget(ctx, database, undecidedBudget, now)
					done <- outcome{res, err}
				}()
			}
			waiting := 0
			for end := time.Now().Add(3 * time.Second); waiting < 2 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
				waiting = count(t, database, `SELECT COUNT(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
					AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`)
			}
			if waiting != 2 {
				t.Errorf("%d checks wait for the budget lock, want 2", waiting)
			}
			if err := gate.Rollback(); err != nil {
				t.Errorf("release the budget lock: %v", err)
			}
			for range 2 {
				o := <-done
				if o.err != nil {
					t.Errorf("RunDiskBudget: %v", o.err)
				}
				assertHeld(t, o.res, size)
			}
			assertOneReport(t, database)
		})
	})
}

// A check that fails before it can tell reports the failure and nothing else.
func TestPF1F1_ACancelledCheckWritesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		_, older, newer := seedAroundUndecided(t, database)
		before, exceededBefore := readBudgetStateRow(t, database)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := RunDiskBudget(ctx, database, undecidedBudget, keepClock(t))
		if !errors.Is(err, context.Canceled) || !strings.HasPrefix(err.Error(), "disk budget:") {
			t.Errorf("error = %v, want the cancellation as a disk budget error", err)
		}
		assertAroundPresent(t, database, older, newer)
		if n := count(t, database, `SELECT COUNT(*) FROM audit_log`); n != 0 {
			t.Errorf("%d audit rows were written, want 0", n)
		}
		if after, exceeded := readBudgetStateRow(t, database); after != before || exceeded != exceededBefore {
			t.Errorf("state row = %+v, %q; want it unchanged: %+v, %q", after, exceeded, before, exceededBefore)
		}
		if st := bStatus(t, database, undecidedBudget); st.State != BudgetStateOK {
			t.Errorf("state = %q, want %q", st.State, BudgetStateOK)
		}
	})
}
