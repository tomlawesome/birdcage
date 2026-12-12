package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 2b, follow-up after the review (rules D6, D12, D13, D15
// of /tmp/49-slice2b-addendum.md), written from the specification alone.
//
// THE SEAM the builder must add to internal/store/protected_delete.go:
//
//	var protectedDeleteHook func(stage string, c db.Conn)
//
// An unexported package-level variable, nil in production (a nil check
// before each call, nothing else). DeleteProtectedAlerts calls it, when
// non-nil, at two fixed stages:
//
//	"batch-selected"  in every batch, after the batch has read its candidate
//	                  ids and BEFORE its DELETE statement runs. c is that
//	                  batch's own open transaction, so a test can UPDATE a
//	                  row inside it (no lock clash on either engine) and
//	                  only the guard in the DELETE itself can save the row.
//	"batch-committed" after each batch's transaction has committed
//	                  successfully (the last one included). c is nil.
//
// The hook is called on the goroutine running DeleteProtectedAlerts and
// must not be given a failing return: it returns nothing.
//
// Names the specification does not spell out and these tests pin:
//
//	audit action "alerts.protected_delete_started" (the start row; its
//	Reason is the same JSON object as the closing row's, with "mode" and
//	"ids" or "before", and triggered_by is the actor);
//	the closing row stays "alerts.protected_deleted" (pdAction).

const pdStartAction = "alerts.protected_delete_started"

// setPDHook installs fn as the seam for the test's lifetime.
func setPDHook(t *testing.T, fn func(stage string, c db.Conn)) {
	t.Helper()
	protectedDeleteHook = fn
	t.Cleanup(func() { protectedDeleteHook = nil })
}

type pdLogRow struct {
	action string
	reason string
	by     string
}

// pdLog is every row of either action, oldest first.
func pdLog(t *testing.T, database *db.DB) []pdLogRow {
	t.Helper()
	rs, err := database.Query(`SELECT action, reason, triggered_by FROM audit_log WHERE action IN (?, ?) ORDER BY id`, pdStartAction, pdAction)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer func() { _ = rs.Close() }()
	var out []pdLogRow
	for rs.Next() {
		var r pdLogRow
		if err := rs.Scan(&r.action, &r.reason, &r.by); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		out = append(out, r)
	}
	return out
}

func pdActions(rows []pdLogRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.action)
	}
	return out
}

// --- D13: a start row when the delete needs more than one batch ------------

func TestProtectedDelete_D13_UnderOneBatchWritesOnlyTheClosingRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 499)
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err != nil || res.Deleted != 499 {
			t.Fatalf("Deleted = %d, err = %v; want 499, nil", res.Deleted, err)
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdAction}) {
			t.Fatalf("audit actions = %v, want only the closing row for 499 rows", pdActions(rows))
		}
		if d, _ := pdDecode(t, rows[0].reason); d.Rows != 499 {
			t.Errorf("closing rows = %d, want 499", d.Rows)
		}
	})
}

func TestProtectedDelete_D13_ZeroRowsWritesOnlyTheClosingRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err != nil || res.Deleted != 0 {
			t.Fatalf("Deleted = %d, err = %v; want 0, nil", res.Deleted, err)
		}
		if got := pdActions(pdLog(t, database)); fmt.Sprint(got) != fmt.Sprint([]string{pdAction}) {
			t.Errorf("audit actions = %v, want only the closing row", got)
		}
	})
}

// A first batch of exactly 500 counts as "more may follow": the start row
// goes with it and the closing row with the next (empty) batch.
func TestProtectedDelete_D13_ExactlyOneFullBatchWritesStartAndClosingRows(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 500)
		cutoff := pdNow(t).Add(-48 * time.Hour)
		res, err := pdDelete(database, ProtectedDelete{Before: cutoff, Actor: "erebus-admin"}, pdNow(t))
		if err != nil || res.Deleted != 500 {
			t.Fatalf("Deleted = %d, err = %v; want 500, nil", res.Deleted, err)
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdStartAction, pdAction}) {
			t.Fatalf("audit actions = %v, want start row then closing row", pdActions(rows))
		}
		for _, r := range rows {
			if r.by != "erebus-admin" {
				t.Errorf("%s triggered_by = %q, want the actor", r.action, r.by)
			}
		}
		start, _ := pdDecode(t, rows[0].reason)
		if start.Mode != "before" {
			t.Errorf("start row mode = %q, want before", start.Mode)
		}
		pdSameTime(t, "start row before", start.Before, cutoff)
		if d, _ := pdDecode(t, rows[1].reason); d.Rows != 500 || d.Incomplete {
			t.Errorf("closing rows = %d, incomplete = %v; want 500, false", d.Rows, d.Incomplete)
		}
	})
}

func TestProtectedDelete_D13_TwelveHundredRowsWriteOneStartAndOneClosingRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err != nil || res.Deleted != 1200 {
			t.Fatalf("Deleted = %d, err = %v; want 1200, nil", res.Deleted, err)
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdStartAction, pdAction}) {
			t.Fatalf("audit actions = %v, want one start row then one closing row", pdActions(rows))
		}
		if d, _ := pdDecode(t, rows[1].reason); d.Rows != 1200 {
			t.Errorf("closing rows = %d, want 1200", d.Rows)
		}
	})
}

// The start row of an ids request holds the mode and the ids.
func TestProtectedDelete_D13_TheStartRowOfAnIDsRequestHoldsTheIDs(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 600)
		var ids []int64
		for i := 0; i < 520; i++ {
			ids = append(ids, pdID(t, database, fmt.Sprintf("bulk-%d", i)))
		}
		res, err := pdDelete(database, ProtectedDelete{IDs: ids}, pdNow(t))
		if err != nil || res.Deleted != 520 {
			t.Fatalf("Deleted = %d, err = %v; want 520, nil", res.Deleted, err)
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdStartAction, pdAction}) {
			t.Fatalf("audit actions = %v, want start then closing", pdActions(rows))
		}
		start, _ := pdDecode(t, rows[0].reason)
		if start.Mode != "ids" || fmt.Sprint(pdSorted(start.IDs)) != fmt.Sprint(pdSorted(ids)) {
			t.Errorf("start row mode = %q, %d ids; want ids, the %d requested", start.Mode, len(start.IDs), len(ids))
		}
	})
}

// The start row and the first batch commit together: if the first batch's
// delete fails, neither exists.
func TestProtectedDelete_D13_StartRowAndFirstBatchCommitTogether(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		remove := failDeleteOf(t, database, "bulk-10") // inside the first batch
		defer remove()
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err == nil {
			t.Fatalf("DeleteProtectedAlerts succeeded although the first batch must fail")
		}
		if res.Deleted != 0 {
			t.Errorf("Deleted = %d, want 0", res.Deleted)
		}
		if got := pdTotal(t, database); got != 1200 {
			t.Errorf("rows left = %d, want all 1200", got)
		}
		if rows := pdLog(t, database); len(rows) != 0 {
			t.Errorf("audit actions = %v after a failed first batch, want none (nothing was deleted, no start row without its batch)", pdActions(rows))
		}
	})
}

// And the other way round: if the start row cannot be written, the first
// batch is rolled back with it, so nothing is deleted without a record.
func TestProtectedDelete_D13_NoRowIsDeletedWhenTheStartRowCannotBeWritten(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		remove := failStatements(t, database, "audit_log", "INSERT")
		_, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		remove()
		if err == nil {
			t.Fatalf("DeleteProtectedAlerts succeeded although no audit row can be written")
		}
		if got := pdTotal(t, database); got != 1200 {
			t.Errorf("rows left = %d, want all 1200 (nothing deleted unrecorded)", got)
		}
	})
}

// --- D15: a failed later batch ----------------------------------------------

func TestProtectedDelete_D15_AFailedSecondBatchLeavesStartRowAndAnIncompleteClosingRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		remove := failDeleteOf(t, database, "bulk-700") // second batch
		defer remove()
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err == nil {
			t.Fatalf("DeleteProtectedAlerts succeeded although batch two must fail")
		}
		if res.Deleted != 500 || pdTotal(t, database) != 700 {
			t.Errorf("Deleted = %d, rows left = %d; want 500, 700", res.Deleted, pdTotal(t, database))
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdStartAction, pdAction}) {
			t.Fatalf("audit actions = %v, want the start row then the closing row", pdActions(rows))
		}
		d, _ := pdDecode(t, rows[1].reason)
		if d.Rows != 500 || !d.Incomplete {
			t.Errorf("closing rows = %d, incomplete = %v; want 500, true", d.Rows, d.Incomplete)
		}
	})
}

// If the incomplete record cannot be written either, the start row stands
// and the call still errors; the 500 rows stay gone.
func TestProtectedDelete_D15_IfTheClosingWriteFailsToo_TheStartRowStands(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		removeDelete := failDeleteOf(t, database, "bulk-700")
		defer removeDelete()
		var removeAudit func()
		setPDHook(t, func(stage string, _ db.Conn) {
			// After the first batch (and its start row) has committed, make
			// every further audit write fail.
			if stage == "batch-committed" && removeAudit == nil {
				removeAudit = failStatements(t, database, "audit_log", "INSERT")
			}
		})
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if removeAudit != nil {
			removeAudit()
		}
		if err == nil {
			t.Fatalf("DeleteProtectedAlerts succeeded although batch two and the closing write must fail")
		}
		if res.Deleted != 500 || pdTotal(t, database) != 700 {
			t.Errorf("Deleted = %d, rows left = %d; want 500, 700", res.Deleted, pdTotal(t, database))
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdStartAction}) {
			t.Errorf("audit actions = %v, want just the start row", pdActions(rows))
		}
	})
}

// --- D12: the delete does not depend on the caller staying connected ------

func TestProtectedDelete_D12_ACancelledRequestAfterTheFirstBatchStillFinishesAndRecords(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		committed := 0
		setPDHook(t, func(stage string, _ db.Conn) {
			if stage == "batch-committed" {
				committed++
				if committed == 1 {
					cancel() // the admin's browser goes away
				}
			}
		})
		res, err := DeleteProtectedAlerts(ctx, database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour), Actor: pdActor}, pdNow(t))
		if committed == 0 {
			t.Fatalf("the hook never saw a committed batch (is the seam wired?)")
		}
		if err != nil || res.Deleted != 1200 {
			t.Fatalf("Deleted = %d, err = %v after the request was cancelled; want 1200, nil", res.Deleted, err)
		}
		if got := pdTotal(t, database); got != 0 {
			t.Errorf("rows left = %d, want 0", got)
		}
		rows := pdLog(t, database)
		if fmt.Sprint(pdActions(rows)) != fmt.Sprint([]string{pdStartAction, pdAction}) {
			t.Fatalf("audit actions = %v, want start then closing row", pdActions(rows))
		}
		if d, _ := pdDecode(t, rows[1].reason); d.Rows != 1200 || d.Incomplete {
			t.Errorf("closing rows = %d, incomplete = %v; want 1200, false", d.Rows, d.Incomplete)
		}
	})
}

// The checks before the delete still stop when the caller has gone.
func TestProtectedDelete_D12_AnIDsCheckStillStopsOnACancelledRequest(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "a", 48*time.Hour, true)
		a := pdID(t, database, "a")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := DeleteProtectedAlerts(ctx, database, ProtectedDelete{IDs: []int64{a}, Actor: pdActor}, pdNow(t))
		if err == nil {
			t.Errorf("DeleteProtectedAlerts succeeded on an already cancelled request")
		}
		if !alertPresent(t, database, "a") || len(pdLog(t, database)) != 0 {
			t.Errorf("a cancelled request deleted or recorded something")
		}
	})
}

// --- D6: the guard lives in the DELETE itself -------------------------------

// A row that stops being eligible after the batch has chosen its candidates
// and before its DELETE runs is skipped and not counted. The hook changes
// the row inside the batch's own transaction, so only a guard in the DELETE
// statement can keep it. Take either guard out and a subtest fails.
func TestProtectedDelete_D6_ARowThatStopsBeingEligibleBetweenCheckAndDeleteIsSkipped(t *testing.T) {
	changes := []struct {
		name   string
		update func(victimTS string) string
	}{
		{"no longer protected", func(string) string {
			return `UPDATE alerts SET protected = 0 WHERE instance_id = 'victim'`
		}},
		{"now under 24 hours old", func(string) string {
			return `UPDATE alerts SET received_at = ? WHERE instance_id = 'victim'`
		}},
	}
	for _, ch := range changes {
		for _, mode := range []string{"before", "ids"} {
			t.Run(ch.name+"/"+mode, func(t *testing.T) {
				forEachEngine(t, func(t *testing.T, database *db.DB) {
					pdSeed(t, database, "first", 72*time.Hour, true)
					pdSeed(t, database, "victim", 71*time.Hour, true)
					pdSeed(t, database, "last", 70*time.Hour, true)
					req := ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}
					if mode == "ids" {
						req = ProtectedDelete{IDs: []int64{pdID(t, database, "first"), pdID(t, database, "victim"), pdID(t, database, "last")}}
					}
					young := ts(pdNow(t).Add(-time.Hour))
					fired := 0
					setPDHook(t, func(stage string, c db.Conn) {
						if stage != "batch-selected" {
							return
						}
						fired++
						var err error
						if ch.name == "no longer protected" {
							_, err = c.ExecContext(context.Background(), ch.update(""))
						} else {
							_, err = c.ExecContext(context.Background(), ch.update(young), young)
						}
						if err != nil {
							t.Errorf("hook update: %v", err)
						}
					})
					res, err := pdDelete(database, req, pdNow(t))
					if err != nil {
						t.Fatalf("DeleteProtectedAlerts: %v", err)
					}
					if fired == 0 {
						t.Fatalf("the hook never ran at stage batch-selected (is the seam wired?)")
					}
					if res.Deleted != 2 {
						t.Errorf("Deleted = %d, want 2 (the changed row is skipped, not counted)", res.Deleted)
					}
					if !alertPresent(t, database, "victim") {
						t.Errorf("a row that stopped being eligible was deleted: the DELETE itself must carry the guard")
					}
					if alertPresent(t, database, "first") || alertPresent(t, database, "last") {
						t.Errorf("an eligible row survived")
					}
					rows := pdLog(t, database)
					if len(rows) == 0 {
						t.Fatalf("no audit row written")
					}
					if d, _ := pdDecode(t, rows[len(rows)-1].reason); d.Rows != 2 {
						t.Errorf("closing rows = %d, want 2", d.Rows)
					}
				})
			})
		}
	}
}
