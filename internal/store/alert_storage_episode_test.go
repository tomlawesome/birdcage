package store

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 3c-1, server side: the clean-up episode and the display
// state, written from the slice 3c specification (C1 to C13) alone.
//
// Names these tests pin (the builder follows them or changes them here):
//
//	alert_prune_state.episode_started_at  TEXT, '' = no episode open
//	alert_prune_state.episode_removed     64-bit integer, default 0
//	alert_prune_state.episode_max_step    integer, default 0
//	AlertBudgetStatus.EpisodeStartedAt time.Time  (zero = no episode open)
//	AlertBudgetStatus.EpisodeRemoved   int64
//	AlertBudgetStatus.EpisodeMaxStep   int
//	DeriveStorageState(AlertBudgetStatus) StorageState   // C12, C13, pure
//	StorageState{Show, Storage, Protected string}        // Show "" = null (C11)
//
// Used and limit for the state function are st.Totals.Bytes() and st.MaxBytes;
// the protected pair is st.Totals.ProtectedBytes() and st.ProtectedMaxBytes.

func resRemoved(res DiskBudgetResult) int64 {
	var n int64
	for _, v := range res.Removed {
		n += v
	}
	return n
}

func sumPruned(rows []sizePrunedDetail) int64 {
	var n int64
	for _, r := range rows {
		for _, v := range r.Removed {
			n += v
		}
	}
	return n
}

func ledgerTotal(t *testing.T, database *db.DB) int64 {
	t.Helper()
	got, _ := ledgerOf(t, database)
	var n int64
	for _, v := range got {
		n += v
	}
	return n
}

// assertEpisodeInvariant is C6: while an episode is open, episode_removed is
// what the size_pruned rows written since it began report, plus the ledger.
// fromRow is how many size_pruned rows existed when the episode opened.
func assertEpisodeInvariant(t *testing.T, database *db.DB, p DiskBudgetPolicy, fromRow int, why string) AlertBudgetStatus {
	t.Helper()
	st := bStatus(t, database, p)
	if st.EpisodeStartedAt.IsZero() {
		t.Fatalf("%s: no episode is open", why)
	}
	rows := sizePruned(t, database)
	if fromRow > len(rows) {
		t.Fatalf("%s: %d size_pruned rows, fewer than the %d before the episode", why, len(rows), fromRow)
	}
	want := sumPruned(rows[fromRow:]) + ledgerTotal(t, database)
	if st.EpisodeRemoved != want {
		t.Errorf("%s: episode_removed = %d, want size_pruned rows since the start (%d) + ledger (%d) = %d",
			why, st.EpisodeRemoved, sumPruned(rows[fromRow:]), ledgerTotal(t, database), want)
	}
	return st
}

// TS1 (C2 to C4).
func TestTS1_AnEpisodeOpensCountsAndClosesAfterADayWithNoRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		p := DiskBudgetPolicy{MaxBytes: bCounted(t, database) / 2}

		if st := bStatus(t, database, p); !st.EpisodeStartedAt.IsZero() || st.EpisodeRemoved != 0 || st.EpisodeMaxStep != 0 {
			t.Fatalf("before any run the episode = (%v, %d, %d), want empty", st.EpisodeStartedAt, st.EpisodeRemoved, st.EpisodeMaxStep)
		}
		res1 := bRun(t, database, p, now)
		r1 := resRemoved(res1)
		if r1 == 0 {
			t.Fatal("the first run removed nothing; the fixture is wrong")
		}
		st := assertEpisodeInvariant(t, database, p, 0, "after the first run")
		if !st.EpisodeStartedAt.Equal(now) {
			t.Errorf("episode started at %v, want the run's now %v", st.EpisodeStartedAt, now)
		}
		if st.EpisodeRemoved != r1 {
			t.Errorf("episode_removed = %d, want the rows the run removed, %d", st.EpisodeRemoved, r1)
		}
		if st.EpisodeMaxStep != res1.LastStep || st.EpisodeMaxStep != 1 {
			t.Errorf("episode_max_step = %d, want the run's last step %d (1)", st.EpisodeMaxStep, res1.LastStep)
		}

		// A second run adds to the same episode and keeps its start.
		now2 := now.Add(time.Hour)
		p2 := DiskBudgetPolicy{MaxBytes: bCounted(t, database) / 2}
		res2 := bRun(t, database, p2, now2)
		r2 := resRemoved(res2)
		if r2 == 0 {
			t.Fatal("the second run removed nothing; the fixture is wrong")
		}
		st = assertEpisodeInvariant(t, database, p2, 0, "after the second run")
		if !st.EpisodeStartedAt.Equal(now) {
			t.Errorf("after the second run the episode started at %v, want still %v", st.EpisodeStartedAt, now)
		}
		if st.EpisodeRemoved != r1+r2 {
			t.Errorf("episode_removed = %d, want both runs' rows, %d", st.EpisodeRemoved, r1+r2)
		}

		// A day with no run needed, then a check: the episode closes (C4),
		// its counts are left as they were.
		roomy := DiskBudgetPolicy{MaxBytes: 1 << 40}
		bRun(t, database, roomy, now2.Add(time.Hour))
		if st := bStatus(t, database, roomy); st.EpisodeStartedAt.IsZero() {
			t.Error("the episode closed an hour after the last run")
		}
		bRun(t, database, roomy, now2.Add(24*time.Hour+time.Minute))
		st = bStatus(t, database, roomy)
		if !st.EpisodeStartedAt.IsZero() {
			t.Errorf("episode started at %v 24 hours after the last run, want closed", st.EpisodeStartedAt)
		}
		if st.State != BudgetStateOK {
			t.Errorf("state = %q, want %q", st.State, BudgetStateOK)
		}
		if st.EpisodeRemoved != r1+r2 {
			t.Errorf("closing changed episode_removed to %d, want it left at %d", st.EpisodeRemoved, r1+r2)
		}

		// The next run opens a new episode counted from 0.
		bSeedMany(t, database, 1200, "synB", keepAgo(t, 10, 0), true)
		before := len(sizePruned(t, database))
		now3 := now2.Add(26 * time.Hour)
		p3 := DiskBudgetPolicy{MaxBytes: bCounted(t, database) / 2}
		res3 := bRun(t, database, p3, now3)
		st = assertEpisodeInvariant(t, database, p3, before, "after the third run")
		if !st.EpisodeStartedAt.Equal(now3) {
			t.Errorf("new episode started at %v, want %v", st.EpisodeStartedAt, now3)
		}
		if st.EpisodeRemoved != resRemoved(res3) {
			t.Errorf("new episode_removed = %d, want only the new run's %d", st.EpisodeRemoved, resRemoved(res3))
		}
		if st.EpisodeMaxStep != res3.LastStep {
			t.Errorf("new episode_max_step = %d, want %d", st.EpisodeMaxStep, res3.LastStep)
		}
	})
}

// TS2 (C3, B20): a failure in the second batch, and a kill after one batch,
// leave the first batch's count in the episode.
func TestTS2_AFailedSecondBatchAndAKillLeaveTheFirstBatchCounted(t *testing.T) {
	t.Run("failure in the second batch", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			now := keepClock(t)
			bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
			rec := recordBudget(t)
			var remove func()
			rec.after = func(int, []int64) {
				if remove == nil {
					remove = failStatements(t, database, "alerts", "DELETE")
				}
			}
			p := DiskBudgetPolicy{MaxBytes: 1}
			if _, err := RunDiskBudget(context.Background(), database, p, now); err == nil {
				t.Fatal("RunDiskBudget = nil error although the second batch failed")
			}
			if remove == nil {
				t.Fatal("the first batch never committed")
			}
			remove()
			st := assertEpisodeInvariant(t, database, p, 0, "after the failed run")
			if st.EpisodeRemoved != 500 {
				t.Errorf("episode_removed = %d, want the first batch's 500", st.EpisodeRemoved)
			}
			if !st.EpisodeStartedAt.Equal(now) || st.EpisodeMaxStep != 1 {
				t.Errorf("episode = (%v, step %d), want (%v, step 1)", st.EpisodeStartedAt, st.EpisodeMaxStep, now)
			}
			// The resumed run adds the rest to the same episode.
			rec.after = nil
			bRun(t, database, p, now.Add(time.Minute))
			st = assertEpisodeInvariant(t, database, p, 0, "after the resumed run")
			if st.EpisodeRemoved != 1200 || !st.EpisodeStartedAt.Equal(now) {
				t.Errorf("after the resumed run episode = (%v, %d), want (%v, 1200)", st.EpisodeStartedAt, st.EpisodeRemoved, now)
			}
		})
	})
	t.Run("kill after one batch", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			now := keepClock(t)
			bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
			ctx, kill := context.WithCancel(context.Background())
			defer kill()
			rec := recordBudget(t)
			rec.after = func(int, []int64) { kill() }
			p := DiskBudgetPolicy{MaxBytes: 1}
			if _, err := RunDiskBudget(ctx, database, p, now); err == nil {
				t.Fatal("RunDiskBudget = nil error after its context was cancelled mid-run")
			}
			left := rowCount(t, database, "alerts", "instance_id", "node-1")
			st := assertEpisodeInvariant(t, database, p, 0, "after the kill")
			if st.EpisodeRemoved != int64(1200-left) || st.EpisodeRemoved == 0 {
				t.Errorf("episode_removed = %d, want the %d rows the batches removed", st.EpisodeRemoved, 1200-left)
			}
			if !st.EpisodeStartedAt.Equal(now) {
				t.Errorf("episode started at %v, want %v", st.EpisodeStartedAt, now)
			}
		})
	})
}

// TS3 (C6): the invariant after B31's cases, where the ledger is left behind.
func TestTS3_TheInvariantHoldsWithTheLedgerLeftAndAfterTheRowIsWritten(t *testing.T) {
	for _, c := range []struct {
		name   string
		kill   bool
		wantFr int64
	}{
		{"audit blocked", false, 1000},
		{"kill after one batch", true, 500},
	} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				_, unblock := strandLedger(t, database, c.kill)
				p := DiskBudgetPolicy{MaxBytes: 1 << 40}
				st := assertEpisodeInvariant(t, database, p, 0, "with the ledger left")
				if st.EpisodeRemoved != c.wantFr || ledgerTotal(t, database) != c.wantFr {
					t.Errorf("episode_removed = %d, ledger = %d, want both %d", st.EpisodeRemoved, ledgerTotal(t, database), c.wantFr)
				}
				unblock()
				bRun(t, database, p, keepClock(t).Add(time.Minute))
				st = assertEpisodeInvariant(t, database, p, 0, "after the incomplete row is written")
				if st.EpisodeRemoved != c.wantFr || ledgerTotal(t, database) != 0 || sumPruned(sizePruned(t, database)) != c.wantFr {
					t.Errorf("episode_removed = %d, ledger = %d, audit = %d, want %d, 0, %d",
						st.EpisodeRemoved, ledgerTotal(t, database), sumPruned(sizePruned(t, database)), c.wantFr, c.wantFr)
				}
			})
		})
	}
}

// TS4 (C2): a run that removes nothing and ends over budget opens an episode.
func TestTS4_ARunThatRemovesNothingAndEndsOverBudgetOpensAnEpisode(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		bSeed(t, database, bRow{label: "young", src: "203.0.113.9", raw: rawCreds, at: ts(now.Add(-time.Hour))})
		p := DiskBudgetPolicy{MaxBytes: 1}
		bRun(t, database, p, now)
		st := bStatus(t, database, p)
		if st.State != BudgetStateOver {
			t.Fatalf("state = %q, want %q", st.State, BudgetStateOver)
		}
		if !st.EpisodeStartedAt.Equal(now) {
			t.Errorf("episode started at %v, want %v", st.EpisodeStartedAt, now)
		}
		if st.EpisodeRemoved != 0 {
			t.Errorf("episode_removed = %d, want 0", st.EpisodeRemoved)
		}
		if st.EpisodeMaxStep != st.LastStep || st.LastStep == 0 {
			t.Errorf("episode_max_step = %d, want the run's last step %d (not 0)", st.EpisodeMaxStep, st.LastStep)
		}
		assertEpisodeInvariant(t, database, p, 0, "after the run")
	})
}

// --- TS6 (C12, C13) ---------------------------------------------------------

func stateStatus(used, limit int64, stored string, episode bool, maxStep int, pUsed, pLimit int64) AlertBudgetStatus {
	st := AlertBudgetStatus{
		Totals:            AlertStorageTotals{RawBytes: used, ProtectedRawBytes: pUsed},
		MaxBytes:          limit,
		ProtectedMaxBytes: pLimit,
		State:             stored,
		EpisodeMaxStep:    maxStep,
	}
	if episode {
		st.EpisodeStartedAt = time.Date(2026, 12, 5, 14, 2, 0, 0, time.UTC)
	}
	return st
}

func TestTS6_TheStorageStateIsDerivedFromTheStoredFacts(t *testing.T) {
	const L = 1000
	// Protected totals add AlertRowOverheadBytes per row, so the tests give
	// raw bytes only (Rows 0) and the figures below are the counted sizes.
	type c struct {
		name                          string
		st                            AlertBudgetStatus
		show, storage, protectedLevel string
	}
	ok, over := BudgetStateOK, BudgetStateOver
	cases := []c{
		// storage, C12
		{"room under 80%", stateStatus(799, L, ok, false, 0, 0, 0), "", "room", "ok"},
		{"close at exactly 80%", stateStatus(800, L, ok, false, 0, 0, 0), "close", "close", "ok"},
		{"close at the limit", stateStatus(L, L, ok, false, 0, 0, 0), "close", "close", "ok"},
		{"close one over with no run yet", stateStatus(L+1, L, ok, false, 0, 0, 0), "close", "close", "ok"},
		{"stored over, used at the limit, no episode", stateStatus(L, L, over, false, 0, 0, 0), "close", "close", "ok"},
		{"over: stored over and used one over", stateStatus(L+1, L, over, false, 0, 0, 0), "over", "over", "ok"},
		{"over with an open episode", stateStatus(L+1, L, over, true, 6, 0, 0), "over", "over", "ok"},
		{"stored over, used under the limit, under 80%", stateStatus(500, L, over, false, 0, 0, 0), "", "room", "ok"},
		{"stored over, used under the limit, 80% or more, no episode", stateStatus(900, L, over, false, 0, 0, 0), "close", "close", "ok"},
		{"stored over, used under the limit, episode open", stateStatus(900, L, over, true, 6, 0, 0), "keep-broken", "keep-broken", "ok"},
		{"no limit", stateStatus(5000, 0, over, true, 6, 0, 0), "", "no-limit", "ok"},
		{"no limit, nothing used", stateStatus(0, 0, ok, false, 0, 0, 0), "", "no-limit", "ok"},
		{"episode open, under 80%", stateStatus(799, L, BudgetStateTrimming, true, 6, 0, 0), "", "room", "ok"},
		{"episode open, 80%, step 3", stateStatus(800, L, BudgetStateTrimming, true, 3, 0, 0), "removed", "removed", "ok"},
		{"episode open, 80%, step 4", stateStatus(800, L, BudgetStateTrimming, true, 4, 0, 0), "keep-broken", "keep-broken", "ok"},
		{"episode open, step 5", stateStatus(950, L, BudgetStateTrimming, true, 5, 0, 0), "keep-broken", "keep-broken", "ok"},
		{"episode open, step 0 (nothing removed)", stateStatus(950, L, BudgetStateTrimming, true, 0, 0, 0), "removed", "removed", "ok"},
		{"keep period not held", stateStatus(900, L, BudgetStateKeepNotHeld, true, 4, 0, 0), "keep-broken", "keep-broken", "ok"},
		{"trimming after keep period not held, max step kept", stateStatus(900, L, BudgetStateTrimming, true, 4, 0, 0), "keep-broken", "keep-broken", "ok"},
		{"episode closed, 80%", stateStatus(900, L, BudgetStateTrimming, false, 4, 0, 0), "close", "close", "ok"},
		// protected, C12
		{"protected under 80%", stateStatus(0, 0, ok, false, 0, 799, L), "", "no-limit", "ok"},
		{"protected at 80%", stateStatus(0, 0, ok, false, 0, 800, L), "protected", "no-limit", "protected"},
		{"protected one under the setting", stateStatus(0, 0, ok, false, 0, L-1, L), "protected", "no-limit", "protected"},
		{"protected at the setting", stateStatus(0, 0, ok, false, 0, L, L), "protected-full", "no-limit", "protected-full"},
		{"protected over the setting", stateStatus(0, 0, ok, false, 0, L+1, L), "protected-full", "no-limit", "protected-full"},
		{"protected setting 0 turns the words off", stateStatus(0, 0, ok, false, 0, 1<<30, 0), "", "no-limit", "ok"},
		{"protected on a room storage", stateStatus(100, L, ok, false, 0, 850, L), "protected", "room", "protected"},
		{"protected full on a room storage", stateStatus(100, L, ok, false, 0, L, L), "protected-full", "room", "protected-full"},
		// precedence, C13: over > keep-broken > removed > close > protected-full > protected
		{"over beats protected-full", stateStatus(L+1, L, over, false, 0, L, L), "over", "over", "protected-full"},
		{"over beats protected", stateStatus(L+1, L, over, false, 0, 800, L), "over", "over", "protected"},
		{"keep-broken beats protected-full", stateStatus(900, L, BudgetStateTrimming, true, 4, L, L), "keep-broken", "keep-broken", "protected-full"},
		{"keep-broken beats protected", stateStatus(900, L, BudgetStateTrimming, true, 4, 800, L), "keep-broken", "keep-broken", "protected"},
		{"removed beats protected-full", stateStatus(900, L, BudgetStateTrimming, true, 2, L, L), "removed", "removed", "protected-full"},
		{"removed beats protected", stateStatus(900, L, BudgetStateTrimming, true, 2, 800, L), "removed", "removed", "protected"},
		{"close beats protected-full", stateStatus(900, L, ok, false, 0, L, L), "close", "close", "protected-full"},
		{"close beats protected", stateStatus(900, L, ok, false, 0, 800, L), "close", "close", "protected"},
		{"protected-full on no limit", stateStatus(900, 0, ok, false, 0, L, L), "protected-full", "no-limit", "protected-full"},
		{"protected on no limit", stateStatus(900, 0, ok, false, 0, 800, L), "protected", "no-limit", "protected"},
	}
	for _, tc := range cases {
		got := DeriveStorageState(tc.st)
		if got.Show != tc.show || got.Storage != tc.storage || got.Protected != tc.protectedLevel {
			t.Errorf("%s: DeriveStorageState = {show %q, storage %q, protected %q}, want {%q, %q, %q}",
				tc.name, got.Show, got.Storage, got.Protected, tc.show, tc.storage, tc.protectedLevel)
		}
	}
}

// A run killed after a non-final batch leaves an episode open while the state
// is still 'ok'. A later check under the budget, with no run needed for 24
// hours, must close it (C4) although the state needs no change; the counts
// are left.
func TestTS5_ACheckUnderBudgetClosesAnEpisodeLeftOpenWhileTheStateIsOK(t *testing.T) {
	for _, c := range []struct {
		name    string
		lastRun func(now time.Time) string
	}{
		{"last run a day ago", func(now time.Time) string { return formatBudgetTime(now.Add(-24*time.Hour - time.Minute)) }},
		{"no run recorded", func(time.Time) string { return "" }},
	} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				now := keepClock(t)
				started := now.Add(-48 * time.Hour)
				if _, err := database.ExecContext(context.Background(),
					`UPDATE alert_prune_state SET state = ?, last_run_at = ?, episode_started_at = ?, episode_removed = ?, episode_max_step = ? WHERE id = 1`,
					BudgetStateOK, c.lastRun(now), formatBudgetTime(started), int64(500), 3); err != nil {
					t.Fatalf("set up the state row: %v", err)
				}
				roomy := DiskBudgetPolicy{MaxBytes: 1 << 40}
				if st := bStatus(t, database, roomy); st.EpisodeStartedAt.IsZero() || st.State != BudgetStateOK {
					t.Fatalf("set-up: state %q, episode started at %v, want ok with an open episode", st.State, st.EpisodeStartedAt)
				}
				bRun(t, database, roomy, now)
				st := bStatus(t, database, roomy)
				if !st.EpisodeStartedAt.IsZero() {
					t.Errorf("episode started at %v after a check under the budget with no run for 24 hours and state already ok, want closed", st.EpisodeStartedAt)
				}
				if st.State != BudgetStateOK {
					t.Errorf("state = %q, want %q", st.State, BudgetStateOK)
				}
				if st.EpisodeRemoved != 500 || st.EpisodeMaxStep != 3 {
					t.Errorf("episode counts = (%d, step %d), want left at (500, step 3)", st.EpisodeRemoved, st.EpisodeMaxStep)
				}
			})
		})
	}
}
