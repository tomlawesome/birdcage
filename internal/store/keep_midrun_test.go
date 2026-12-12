package store

import (
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
)

// P-R1, behavioural tests (batch b4 design-keep.md, R1-a..R1-g): a keep
// period saved while a run is under way stops that kind for the run. They
// use only seams that exist today (retentionBatchCommitted via hookBatches),
// so they run without the lock tests in keep_lock_test.go.

var keepPol = RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}

// onceOnAlerts runs fn on the first alerts batch only and counts the
// alerts batches seen.
func onceOnAlerts(t *testing.T, fn func()) *int {
	t.Helper()
	batches := 0
	hookBatches(t, func(kind string, rows int) {
		if kind != "alerts" {
			return
		}
		batches++
		if batches == 1 && fn != nil {
			fn()
		}
	})
	return &batches
}

// R1-a: a raise between batches stops the kind.
func TestR1a_RaiseBetweenBatchesStopsTheKind(t *testing.T) {
	for _, raised := range []string{"0", "3650"} {
		t.Run("raise to "+raised, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
				batches := onceOnAlerts(t, func() { saveKeep(t, database, SettingAlertsKeepDays, raised) })
				res := runKeep(t, database, keepPol)
				if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 700 {
					t.Errorf("rows left = %d, want 700 (one 500-row batch removed)", left)
				}
				if res.Alerts != 500 {
					t.Errorf("RetentionResult.Alerts = %d, want 500", res.Alerts)
				}
				if *batches != 1 {
					t.Errorf("alerts batches seen = %d, want 1", *batches)
				}
				rows := keepAuditRows(t, database, "alerts.retention_pruned")
				if len(rows) != 1 {
					t.Fatalf("alerts.retention_pruned rows = %d, want 1: %v", len(rows), rows)
				}
				if !strings.Contains(rows[0], "removed 500 rows") || !strings.Contains(rows[0], "older than 180 days") {
					t.Errorf("audit reason %q does not name 500 rows and 180 days", rows[0])
				}
				hookBatches(t, nil)
				runKeep(t, database, keepPol)
				if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 700 {
					t.Errorf("second run changed the rows left to %d, want 700", left)
				}
				if n := len(keepAuditRows(t, database, "alerts.retention_pruned")); n != 1 {
					t.Errorf("audit rows after the second run = %d, want still 1", n)
				}
			})
		})
	}
}

// R1-b: a raise between kinds: the later kinds delete nothing.
func TestR1b_RaiseBetweenKindsStopsTheLaterKinds(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlertAt(t, database, "old", keepAgo(t, 400, 0))
		seedMail(t, database, "sent-31", keepAgo(t, 31, 0), ptr(ts(keepAgo(t, 31, 0))))
		seedPeriod(t, database, "p-366", keepAgo(t, 400, 0), ptr(ts(keepAgo(t, 366, 0))))
		onceOnAlerts(t, func() {
			saveKeep(t, database, SettingMailKeepDays, "365")
			saveKeep(t, database, SettingHistoryKeepDays, "0")
		})
		res := runKeep(t, database, keepPol)
		if rowCount(t, database, "mail_outbox", "subject", "sent-31") != 1 {
			t.Error("sent mail was removed after its period was raised mid-run")
		}
		if rowCount(t, database, "agent_state_periods", "agent_id", "p-366") != 1 {
			t.Error("a state period was removed after its period was raised mid-run")
		}
		if res.Mail != 0 || historySum(res) != 0 {
			t.Errorf("result mail=%d history=%v, want nothing removed", res.Mail, res.History)
		}
		for _, a := range []string{"mail.retention_pruned", "history.retention_pruned"} {
			if rows := keepAuditRows(t, database, a); len(rows) != 0 {
				t.Errorf("%s rows = %v, want none", a, rows)
			}
		}
	})
}

// R1-c: a period that does not change during the run prunes as before.
func TestR1c_UnchangedSavedPeriodStillPrunesInThreeBatches(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		saveKeep(t, database, SettingAlertsKeepDays, "30")
		seedManyAlerts(t, database, 1200, "old", keepAgo(t, 40, 0))
		batches := onceOnAlerts(t, nil)
		runKeep(t, database, keepPol)
		if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 0 {
			t.Errorf("rows left = %d, want 0", left)
		}
		if *batches != 3 {
			t.Errorf("alerts batches = %d, want 3", *batches)
		}
		rows := keepAuditRows(t, database, "alerts.retention_pruned")
		if len(rows) != 1 || !strings.Contains(rows[0], "removed 1200 rows") || !strings.Contains(rows[0], "alerts_keep_days") {
			t.Errorf("audit rows = %v, want one naming 1200 rows and alerts_keep_days", rows)
		}
	})
}

// R1-d: a lowering also stops the kind; the lower period applies next run.
func TestR1d_LoweringMidRunStopsTheKindAndAppliesNextRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		saveKeep(t, database, SettingAlertsKeepDays, "365")
		seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
		seedManyAlerts(t, database, 10, "mid", keepAgo(t, 100, 0))
		onceOnAlerts(t, func() { saveKeep(t, database, SettingAlertsKeepDays, "30") })
		res := runKeep(t, database, keepPol)
		if res.Alerts != 500 {
			t.Errorf("first run removed %d, want 500", res.Alerts)
		}
		if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 700 {
			t.Errorf("old rows left = %d, want 700", left)
		}
		rows := keepAuditRows(t, database, "alerts.retention_pruned")
		if len(rows) != 1 || !strings.Contains(rows[0], "older than 365 days") {
			t.Fatalf("audit rows after the first run = %v, want one naming 365 days", rows)
		}
		hookBatches(t, nil)
		runKeep(t, database, keepPol)
		if left := rowCount(t, database, "alerts", "instance_id", "old") + rowCount(t, database, "alerts", "instance_id", "mid"); left != 0 {
			t.Errorf("rows left after the second run = %d, want 0", left)
		}
		rows = keepAuditRows(t, database, "alerts.retention_pruned")
		if len(rows) != 2 || !strings.Contains(rows[1], "older than 30 days") {
			t.Errorf("audit rows after the second run = %v, want a second naming 30 days", rows)
		}
	})
}

// R1-e: a save for another kind does not stop this one.
func TestR1e_SaveForAnotherKindDoesNotStopAlerts(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
		onceOnAlerts(t, func() { saveKeep(t, database, SettingMailKeepDays, "365") })
		runKeep(t, database, keepPol)
		if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 0 {
			t.Errorf("rows left = %d, want 0", left)
		}
	})
}

// R1-f: a host-set kind is unaffected by a row written mid-run (K5).
func TestR1f_HostSetKindIgnoresARowWrittenMidRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
		onceOnAlerts(t, func() { putKeepRow(t, database, "alerts_keep_days", "0") })
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, AlertsFromHost: true, MailDays: 30, HistoryDays: 365})
		if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 0 {
			t.Errorf("rows left = %d, want 0 (the host sets the period)", left)
		}
	})
}

// R1-g (with P-S2): a row damaged mid-run stops the kind.
func TestR1g_RowDamagedMidRunStopsTheKind(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		buf := captureDefaultLog(t)
		seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
		onceOnAlerts(t, func() { putKeepRow(t, database, "alerts_keep_days", "abc") })
		runKeep(t, database, keepPol)
		if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 700 {
			t.Errorf("rows left = %d, want 700", left)
		}
		hookBatches(t, nil)
		buf.Reset()
		runKeep(t, database, keepPol)
		if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 700 {
			t.Errorf("rows left after the next run = %d, want 700", left)
		}
		if n := errLinesNaming(buf, "alerts_keep_days"); n != 1 {
			t.Errorf("next run ERROR lines naming alerts_keep_days = %d, want 1\n%s", n, buf.String())
		}
	})
}
