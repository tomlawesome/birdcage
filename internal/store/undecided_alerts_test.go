package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #235: alerts an older version stored carry no decision on whether they
// are protected (protected_decided = 0). Marking decides them at the start of
// every retention run; until then the disk budget must neither remove them nor
// walk past them. seedAlert is the older version's INSERT (undecided), bSeed
// this version's (decided).

var undecidedBudget = DiskBudgetPolicy{MaxBytes: 1} // always over

// keepAllAlerts decides the undecided alerts and prunes none by age.
var keepAllAlerts = RetentionPolicy{AlertsDays: 0, MailDays: 30, HistoryDays: 365}

func undecidedCount(t *testing.T, database *db.DB) int {
	t.Helper()
	return count(t, database, `SELECT COUNT(*) FROM alerts WHERE protected_decided = 0`)
}

// Marking works through more than one batch, oldest first; alerts that share
// one received_at across the edge of a batch must all be decided.
func TestPF1F1_MarkingLosesNoAlertTiedAcrossABatchEdge(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		const total = 1200
		start := keepAgo(t, 10, 0)
		tx, err := database.Begin(context.Background())
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		// 250 of their own times, 700 on one time, 250 of their own times.
		insertChunked(t, tx, `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic) VALUES `,
			`('older', ?, 22, 'ssh', ?, ?, 0)`, total, func(i int) []any {
				at := start.Add(time.Duration(min(i, 250)) * time.Second)
				if i >= 950 {
					at = start.Add(time.Duration(i) * time.Second)
				}
				return []any{addrLAN, rawCreds, ts(at)}
			})
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit: %v", err)
		}
		if n := undecidedCount(t, database); n != total {
			t.Fatalf("precondition: %d alerts undecided, want %d", n, total)
		}

		runKeep(t, database, keepAllAlerts)

		if n := undecidedCount(t, database); n != 0 {
			t.Errorf("%d of %d alerts are still undecided after one run", n, total)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alerts WHERE protected = 1`); n != total {
			t.Errorf("%d alerts are protected, want all %d", n, total)
		}
	})
}

// The rollback case: an inside alert with credentials, stored by the older
// version, survives a clean-up that comes before marking and one that comes
// after it. The running totals follow the mark.
func TestPF1F1_BudgetKeepsAnAlertThatShouldBeProtected(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		seedAlert(t, database, keepAlert{label: "inside", src: addrLAN, raw: rawCreds, at: ts(now.Add(-72 * time.Hour))})
		older := []string{"older-1", "older-2"}
		bSeed(t, database, bRow{label: older[0], at: ts(now.Add(-100 * time.Hour))})
		bSeed(t, database, bRow{label: older[1], raw: rawCreds, at: ts(now.Add(-99 * time.Hour))})

		size := bCounted(t, database)
		assertHeld(t, bRun(t, database, undecidedBudget, now), size)
		if !alertPresent(t, database, "inside") {
			t.Fatal("the budget removed an inside alert before anything had decided whether it is protected")
		}
		for _, l := range older {
			if !bPresent(t, database, l) {
				t.Errorf("%s: removed while an older version's alert was still undecided", l)
			}
		}

		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if res := bRun(t, database, undecidedBudget, now); !res.Ran || res.Held {
			t.Errorf("after marking: Ran = %v, Held = %v; want a normal clean-up", res.Ran, res.Held)
		}
		for _, l := range older {
			if bPresent(t, database, l) {
				t.Errorf("%s: a decided, unprotected alert was not removed after marking", l)
			}
		}
		if !alertPresent(t, database, "inside") {
			t.Fatal("the budget removed the inside alert after marking")
		}
		if got := alertMark(t, database, "inside"); got != 1 {
			t.Errorf("inside alert: protected = %d, want 1", got)
		}

		before, after, err := RecountAlertStorage(context.Background(), database)
		if err != nil {
			t.Fatalf("RecountAlertStorage: %v", err)
		}
		if before != after {
			t.Errorf("alert_storage = %+v, a fresh count gives %+v", before, after)
		}
		if after.ProtectedRows != 1 || after.ProtectedRawBytes != int64(len(rawCreds)) {
			t.Errorf("protected totals = %d rows, %d raw bytes; want 1 and %d", after.ProtectedRows, after.ProtectedRawBytes, len(rawCreds))
		}
	})
}

// seedAroundUndecided stores an internet alert 72 hours old that is undecided,
// and decided unprotected ones on both sides of it, all over 24 hours old. It
// returns the undecided alert's received_at.
func seedAroundUndecided(t *testing.T, database *db.DB) (at string, older, newer []string) {
	t.Helper()
	now := keepClock(t)
	at = ts(now.Add(-72 * time.Hour))
	seedAlert(t, database, keepAlert{label: "undecided", src: "203.0.113.9", raw: rawCreds, at: at})
	add := func(label string, ago time.Duration, r bRow) string {
		r.label, r.at = label, ts(now.Add(-ago))
		bSeed(t, database, r)
		return label
	}
	older = []string{
		add("older-synthetic", 100*time.Hour, bRow{synthetic: true}),
		add("older-no-try", 99*time.Hour, bRow{}),
		add("older-tried", 98*time.Hour, bRow{raw: rawCreds}),
	}
	newer = []string{
		add("newer-synthetic", 50*time.Hour, bRow{synthetic: true}),
		add("newer-no-try", 49*time.Hour, bRow{}),
		add("newer-tried", 48*time.Hour, bRow{raw: rawCreds}),
	}
	return at, older, newer
}

// The budget's cursors are stored and only move forward, so a clean-up that
// walked past an undecided alert could never come back for it. It starts no run
// while one is undecided: no removal, no cursor, no address marked. It takes
// everything once that one is decided.
func TestPF1F1_BudgetHoldsWhileAnAlertIsUndecidedAndStrandsNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		_, older, newer := seedAroundUndecided(t, database)
		size := bCounted(t, database)

		assertHeld(t, bRun(t, database, undecidedBudget, now), size)
		assertAroundPresent(t, database, older, newer)
		if n := count(t, database, `SELECT COUNT(*) FROM alert_prune_cursors`); n != 0 {
			t.Errorf("%d cursors were stored, want 0", n)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alert_source_marks`); n != 0 {
			t.Errorf("%d addresses were marked, want 0", n)
		}

		runKeep(t, database, keepAllAlerts)
		if !alertPresent(t, database, "undecided") {
			t.Fatal("precondition: a keep period of 0 should prune nothing")
		}
		bRun(t, database, undecidedBudget, now)
		if alertPresent(t, database, "undecided") {
			t.Error("the alert, now decided unprotected, was left behind by the budget")
		}
		for _, l := range slices.Concat(older, newer) {
			if bPresent(t, database, l) {
				t.Errorf("%s was left behind by the budget after marking", l)
			}
		}
	})
}

// While marking fails every time the budget removes nothing at all, and says
// every day that it is over and what it is waiting for.
func TestPF1F1_BudgetKeepsThemWhileMarkingKeepsFailing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		_, older, _ := seedAroundUndecided(t, database)
		seedAlert(t, database, keepAlert{label: "undecided-inside", src: addrLAN, raw: rawCreds, at: ts(now.Add(-60 * time.Hour))})
		failStatements(t, database, "alerts", "UPDATE")

		for day := 0; day < 2; day++ {
			at := now.AddDate(0, 0, day)
			if _, err := RunRetention(context.Background(), database, keepAllAlerts, at); err == nil {
				t.Fatalf("day %d: precondition: RunRetention should fail to mark", day)
			}
			if res := bRun(t, database, undecidedBudget, at); !res.Held {
				t.Errorf("day %d: Held = false, want true", day)
			}
			for _, l := range []string{"undecided", "undecided-inside"} {
				if !alertPresent(t, database, l) {
					t.Errorf("day %d: the budget removed %s although marking never succeeded", day, l)
				}
			}
			for _, l := range older {
				if !bPresent(t, database, l) {
					t.Errorf("day %d: %s: removed while alerts were undecided", day, l)
				}
			}
			if st := bStatus(t, database, undecidedBudget); st.State != BudgetStateOver {
				t.Errorf("day %d: state = %q, want %q", day, st.State, BudgetStateOver)
			}
			rows := keepAuditRows(t, database, AuditBudgetExceeded)
			if len(rows) != day+1 {
				t.Errorf("day %d: %d %s audit rows, want %d", day, len(rows), AuditBudgetExceeded, day+1)
			}
			for _, row := range rows {
				if !strings.Contains(row, heldText) || strings.Contains(row, "every clean-up step is exhausted") {
					t.Errorf("day %d: the audit row does not say the clean-up is waiting: %s", day, row)
				}
			}
		}
	})
}

// Two synthetic alerts, one undecided. The decided one is kept until the other
// is decided, whether it is older or of exactly the same time, and is removable
// then.
func TestPF1F1_BudgetRemovesNothingEitherSideOfAnUndecidedAlert(t *testing.T) {
	for _, tc := range []struct {
		name  string
		older time.Duration
	}{
		{"one second older", time.Second},
		{"exact tie", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				now := keepClock(t)
				at := now.Add(-72 * time.Hour)
				seedAlert(t, database, keepAlert{label: "undecided", synthetic: true, at: ts(at)})
				bSeed(t, database, bRow{label: "decided", synthetic: true, at: ts(at.Add(-tc.older))})

				size := bCounted(t, database)
				assertHeld(t, bRun(t, database, undecidedBudget, now), size)
				if !alertPresent(t, database, "undecided") {
					t.Fatal("the budget removed an undecided alert")
				}
				if !bPresent(t, database, "decided") {
					t.Error("the decided alert was removed while the other was undecided")
				}

				runKeep(t, database, keepAllAlerts)
				bRun(t, database, undecidedBudget, now)
				if alertPresent(t, database, "undecided") {
					t.Error("the alert, now decided unprotected, was not removed")
				}
				if bPresent(t, database, "decided") {
					t.Error("the decided alert was not removed once nothing was undecided")
				}
			})
		})
	}
}

// The DELETE itself refuses an undecided alert, whatever the clean-up read
// before it: here an alert is decided when read and undecided when deleted.
func TestPF1F1_BudgetDeleteRefusesAnAlertUndecidedSinceTheRead(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		at := now.Add(-72 * time.Hour)
		turned := bSeed(t, database, bRow{label: "turned", synthetic: true, at: ts(at)})
		bSeed(t, database, bRow{label: "decided", synthetic: true, at: ts(at.Add(time.Second))})

		named := false
		diskBudgetBeforeDelete = func(tx db.Conn, _ int, ids []int64) {
			if !slices.Contains(ids, turned) {
				return
			}
			named = true
			if _, err := tx.ExecContext(context.Background(), `UPDATE alerts SET protected_decided = 0 WHERE id = ?`, turned); err != nil {
				t.Errorf("make the alert undecided: %v", err)
			}
		}
		t.Cleanup(func() { diskBudgetBeforeDelete = nil })

		bRun(t, database, undecidedBudget, now)
		if !named {
			t.Fatal("precondition: the DELETE should name the alert")
		}
		if !bPresent(t, database, "turned") {
			t.Error("the DELETE removed an alert that was undecided by then")
		}
		if bPresent(t, database, "decided") {
			t.Error("the decided alert in the same clean-up was not removed")
		}
	})
}
