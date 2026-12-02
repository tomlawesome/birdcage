package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 2b (an admin deletes protected alerts), written from
// the specification rules D4..D10 alone. Names these tests pin that the specification
// does not spell out (the builder matches them or changes them here):
//
//	DeleteProtectedAlerts(ctx, database, ProtectedDelete, now) (ProtectedDeleteResult, error)
//	ProtectedDelete{IDs []int64; Before time.Time; Actor string}
//	ProtectedDeleteResult{Deleted int}
//	*ProtectedDeleteRefusal{Missing, NotProtected, TooYoung []int64}  (the error for D4)
//	audit action "alerts.protected_deleted", TriggeredBy = Actor, and the
//	entry's Reason is one JSON object: {"rows":N,"mode":"ids"|"before",
//	"ids":[..] | "before":"<RFC 3339>","oldest":"<received_at>",
//	"newest":"<received_at>","incomplete":true (only when true)};
//	oldest and newest are left out when nothing was deleted.
//
// A request the store refuses for its shape (neither or both of IDs and
// Before) is not tested here: the API owns D2.

const pdAction = "alerts.protected_deleted"
const pdActor = "erebus-admin"

func pdNow(t *testing.T) time.Time { return keepClock(t) }

// pdSeed inserts one protected (or not) alert aged ago before now.
func pdSeed(t *testing.T, database *db.DB, label string, ago time.Duration, protected bool) {
	t.Helper()
	seedAlert(t, database, keepAlert{label: label, at: ts(pdNow(t).Add(-ago)), protected: protected})
}

func pdID(t *testing.T, database *db.DB, label string) int64 {
	t.Helper()
	var id int64
	if err := database.QueryRow(`SELECT id FROM alerts WHERE instance_id = ?`, label).Scan(&id); err != nil {
		t.Fatalf("id of %s: %v", label, err)
	}
	return id
}

func pdTotal(t *testing.T, database *db.DB) int {
	return count(t, database, `SELECT COUNT(*) FROM alerts`)
}

// pdSeedMany inserts n protected alerts, one minute apart, the first
// (label "bulk-0") the oldest, all older than 48 hours.
func pdSeedMany(t *testing.T, database *db.DB, n int) {
	t.Helper()
	tx, err := database.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	base := pdNow(t).Add(-30 * 24 * time.Hour)
	for i := 0; i < n; i++ {
		_, err := tx.ExecContext(context.Background(), `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected)
			VALUES (?, '203.0.113.9', 22, 'ssh', ?, ?, 0, 1)`, fmt.Sprintf("bulk-%d", i), rawCreds, ts(base.Add(time.Duration(i)*time.Minute)))
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed bulk-%d: %v", i, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
}

type pdAuditRow struct {
	reason string
	by     string
}

func pdAudit(t *testing.T, database *db.DB) []pdAuditRow {
	t.Helper()
	rs, err := database.Query(`SELECT reason, triggered_by FROM audit_log WHERE action = ? ORDER BY id`, pdAction)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer func() { _ = rs.Close() }()
	var out []pdAuditRow
	for rs.Next() {
		var r pdAuditRow
		if err := rs.Scan(&r.reason, &r.by); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		out = append(out, r)
	}
	return out
}

type pdDetail struct {
	Rows       int     `json:"rows"`
	Mode       string  `json:"mode"`
	IDs        []int64 `json:"ids"`
	Before     string  `json:"before"`
	Oldest     string  `json:"oldest"`
	Newest     string  `json:"newest"`
	Incomplete bool    `json:"incomplete"`
}

func pdDecode(t *testing.T, reason string) (pdDetail, map[string]json.RawMessage) {
	t.Helper()
	var d pdDetail
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(reason), &d); err != nil {
		t.Fatalf("audit reason is not a JSON object: %q (%v)", reason, err)
	}
	if err := json.Unmarshal([]byte(reason), &keys); err != nil {
		t.Fatalf("audit reason keys: %v", err)
	}
	return d, keys
}

func pdSameTime(t *testing.T, label, got string, want time.Time) {
	t.Helper()
	tm, err := time.Parse(time.RFC3339Nano, got)
	if err != nil || !tm.Equal(want) {
		t.Errorf("%s = %q (%v), want %s", label, got, err, want.UTC().Format(time.RFC3339Nano))
	}
}

func pdSorted(in []int64) []int64 {
	out := append([]int64(nil), in...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func pdRefusal(t *testing.T, err error) *ProtectedDeleteRefusal {
	t.Helper()
	var ref *ProtectedDeleteRefusal
	if !errors.As(err, &ref) {
		t.Fatalf("error = %v, want a *ProtectedDeleteRefusal", err)
	}
	return ref
}

func pdDelete(database *db.DB, req ProtectedDelete, now time.Time) (ProtectedDeleteResult, error) {
	if req.Actor == "" {
		req.Actor = pdActor
	}
	return DeleteProtectedAlerts(context.Background(), database, req, now)
}

// failDeleteOf makes deleting the alert labelled label fail, on either
// engine, so a later batch can be made to break.
func failDeleteOf(t *testing.T, database *db.DB, label string) (remove func()) {
	t.Helper()
	name := "t49_pd_block_" + "alerts"
	if database.Engine == db.Postgres {
		stmts := []string{
			`CREATE OR REPLACE FUNCTION ` + name + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'blocked by test'; END $$`,
			`CREATE TRIGGER ` + name + ` BEFORE DELETE ON alerts FOR EACH ROW WHEN (OLD.instance_id = '` + label + `') EXECUTE FUNCTION ` + name + `()`,
		}
		for _, s := range stmts {
			if _, err := database.Exec(s); err != nil {
				t.Fatalf("install trigger: %v", err)
			}
		}
		return func() {
			if _, err := database.Exec(`DROP TRIGGER ` + name + ` ON alerts`); err != nil {
				t.Fatalf("remove trigger: %v", err)
			}
		}
	}
	if _, err := database.Exec(`CREATE TRIGGER ` + name + ` BEFORE DELETE ON alerts WHEN OLD.instance_id = '` + label + `' BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`); err != nil {
		t.Fatalf("install trigger: %v", err)
	}
	return func() {
		if _, err := database.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatalf("remove trigger: %v", err)
		}
	}
}

// --- D5: by cutoff -------------------------------------------------------

func TestProtectedDelete_D5_BeforeTakesOnlyProtectedRowsBeforeTheCutoff(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "prot-old", 72*time.Hour, true)
		pdSeed(t, database, "prot-newer", 36*time.Hour, true)
		pdSeed(t, database, "unprot-old", 100*time.Hour, false)
		pdSeed(t, database, "unprot-older", 200*24*time.Hour, false)
		cutoff := pdNow(t).Add(-48 * time.Hour)

		res, err := pdDelete(database, ProtectedDelete{Before: cutoff}, pdNow(t))
		if err != nil {
			t.Fatalf("DeleteProtectedAlerts: %v", err)
		}
		if res.Deleted != 1 {
			t.Errorf("Deleted = %d, want 1", res.Deleted)
		}
		if alertPresent(t, database, "prot-old") {
			t.Errorf("protected row before the cutoff survived")
		}
		for _, keep := range []string{"prot-newer", "unprot-old", "unprot-older"} {
			if !alertPresent(t, database, keep) {
				t.Errorf("%s was deleted; this route takes only protected rows before the cutoff", keep)
			}
		}
	})
}

func TestProtectedDelete_D5_BeforeAtExactly24HoursIsAllowed(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "prot-25h", 25*time.Hour, true)
		pdSeed(t, database, "prot-exact", 24*time.Hour, true)
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-24 * time.Hour)}, pdNow(t))
		if err != nil {
			t.Fatalf("DeleteProtectedAlerts: %v", err)
		}
		// "before" is strict: the row at exactly the cutoff stays.
		if res.Deleted != 1 || alertPresent(t, database, "prot-25h") || !alertPresent(t, database, "prot-exact") {
			t.Errorf("Deleted = %d, prot-25h present=%v, prot-exact present=%v; want 1, false, true",
				res.Deleted, alertPresent(t, database, "prot-25h"), alertPresent(t, database, "prot-exact"))
		}
	})
}

// D6/D2 at the store: whatever Before says, a row under 24 hours old is
// never taken (the DELETE carries the bound itself).
func TestProtectedDelete_D6_BeforeNeverTakesARowUnder24HoursOld(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "prot-30h", 30*time.Hour, true)
		pdSeed(t, database, "prot-2h", 2*time.Hour, true)
		_, _ = pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-time.Hour)}, pdNow(t))
		if !alertPresent(t, database, "prot-2h") {
			t.Errorf("a protected row 2 hours old was deleted")
		}
	})
}

// --- D4: ids, all or nothing ---------------------------------------------

func TestProtectedDelete_D4_IDsDeletesTheListedProtectedRows(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "a", 48*time.Hour, true)
		pdSeed(t, database, "b", 50*time.Hour, true)
		pdSeed(t, database, "c", 60*time.Hour, true)
		a, b := pdID(t, database, "a"), pdID(t, database, "b")
		// a repeated id counts once
		res, err := pdDelete(database, ProtectedDelete{IDs: []int64{a, b, a}}, pdNow(t))
		if err != nil {
			t.Fatalf("DeleteProtectedAlerts: %v", err)
		}
		if res.Deleted != 2 || pdTotal(t, database) != 1 || !alertPresent(t, database, "c") {
			t.Errorf("Deleted = %d, rows left = %d, c present = %v; want 2, 1, true", res.Deleted, pdTotal(t, database), alertPresent(t, database, "c"))
		}
	})
}

func TestProtectedDelete_D4_EachReasonAloneRefusesAndDeletesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "ok", 48*time.Hour, true)
		pdSeed(t, database, "plain", 48*time.Hour, false)
		pdSeed(t, database, "young", 2*time.Hour, true)
		ok, plain, young := pdID(t, database, "ok"), pdID(t, database, "plain"), pdID(t, database, "young")
		const missing = int64(987654)
		total := pdTotal(t, database)

		cases := []struct {
			name             string
			ids              []int64
			miss, notP, tooY []int64
		}{
			{"missing", []int64{ok, missing}, []int64{missing}, nil, nil},
			{"not protected", []int64{ok, plain}, nil, []int64{plain}, nil},
			{"too young", []int64{ok, young}, nil, nil, []int64{young}},
			{"mixed", []int64{ok, missing, plain, young}, []int64{missing}, []int64{plain}, []int64{young}},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				res, err := pdDelete(database, ProtectedDelete{IDs: c.ids}, pdNow(t))
				ref := pdRefusal(t, err)
				if res.Deleted != 0 {
					t.Errorf("Deleted = %d on a refusal, want 0", res.Deleted)
				}
				for _, p := range []struct {
					what      string
					got, want []int64
				}{{"Missing", ref.Missing, c.miss}, {"NotProtected", ref.NotProtected, c.notP}, {"TooYoung", ref.TooYoung, c.tooY}} {
					if fmt.Sprint(pdSorted(p.got)) != fmt.Sprint(pdSorted(p.want)) {
						t.Errorf("%s = %v, want %v", p.what, p.got, p.want)
					}
				}
				if got := pdTotal(t, database); got != total {
					t.Errorf("rows after a refused request = %d, want %d (nothing deleted)", got, total)
				}
			})
		}
	})
}

// The refusal carries the full lists; the API caps them when it answers.
func TestProtectedDelete_D4_RefusalListsAreNotCapped(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "ok", 48*time.Hour, true)
		ids := []int64{pdID(t, database, "ok")}
		for i := 0; i < 60; i++ {
			ids = append(ids, int64(900000+i))
		}
		_, err := pdDelete(database, ProtectedDelete{IDs: ids}, pdNow(t))
		if ref := pdRefusal(t, err); len(ref.Missing) != 60 {
			t.Errorf("len(Missing) = %d, want 60", len(ref.Missing))
		}
	})
}

// D4: at least 24 hours old: exactly 24 hours is allowed, one second less
// is refused (the clock is the now parameter).
func TestProtectedDelete_D4_TwentyFourHourBoundary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "exact", 24*time.Hour, true)
		pdSeed(t, database, "short", 24*time.Hour-time.Second, true)

		exact := pdID(t, database, "exact")
		res, err := pdDelete(database, ProtectedDelete{IDs: []int64{exact}}, pdNow(t))
		if err != nil || res.Deleted != 1 {
			t.Fatalf("exactly 24 h old: Deleted = %d, err = %v; want 1, nil", res.Deleted, err)
		}
		short := pdID(t, database, "short")
		_, err = pdDelete(database, ProtectedDelete{IDs: []int64{short}}, pdNow(t))
		ref := pdRefusal(t, err)
		if len(ref.TooYoung) != 1 || ref.TooYoung[0] != short {
			t.Errorf("TooYoung = %v, want [%d]", ref.TooYoung, short)
		}
		if !alertPresent(t, database, "short") {
			t.Errorf("a row one second short of 24 h was deleted")
		}
	})
}

// --- D6: batches ---------------------------------------------------------

func TestProtectedDelete_D6_TwelveHundredRowsByCutoffAreAllDeleted(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		pdSeed(t, database, "kept-unprot", 40*24*time.Hour, false)
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err != nil {
			t.Fatalf("DeleteProtectedAlerts: %v", err)
		}
		if res.Deleted != 1200 {
			t.Errorf("Deleted = %d, want 1200", res.Deleted)
		}
		if got := pdTotal(t, database); got != 1 {
			t.Errorf("rows left = %d, want only the unprotected one", got)
		}
		if rows := pdAudit(t, database); len(rows) != 1 {
			t.Fatalf("audit rows = %d after three batches, want exactly 1", len(rows))
		} else if d, _ := pdDecode(t, rows[0].reason); d.Rows != 1200 {
			t.Errorf("audit rows = %d, want 1200", d.Rows)
		}
	})
}

// --- D7: the record ------------------------------------------------------

func TestProtectedDelete_D7_OneAuditRowWithItsFieldsForCutoff(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "oldest", 90*time.Hour, true)
		pdSeed(t, database, "mid", 70*time.Hour, true)
		pdSeed(t, database, "newest", 50*time.Hour, true)
		pdSeed(t, database, "after", 10*time.Hour, true)
		cutoff := pdNow(t).Add(-48 * time.Hour)
		if _, err := pdDelete(database, ProtectedDelete{Before: cutoff, Actor: "erebus-admin"}, pdNow(t)); err != nil {
			t.Fatalf("DeleteProtectedAlerts: %v", err)
		}
		rows := pdAudit(t, database)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1", len(rows))
		}
		if rows[0].by != "erebus-admin" {
			t.Errorf("triggered_by = %q, want the actor", rows[0].by)
		}
		d, keys := pdDecode(t, rows[0].reason)
		if d.Rows != 3 || d.Mode != "before" {
			t.Errorf("rows = %d, mode = %q; want 3, before", d.Rows, d.Mode)
		}
		pdSameTime(t, "before", d.Before, cutoff)
		pdSameTime(t, "oldest", d.Oldest, pdNow(t).Add(-90*time.Hour))
		pdSameTime(t, "newest", d.Newest, pdNow(t).Add(-50*time.Hour))
		if _, has := keys["incomplete"]; has {
			t.Errorf("incomplete key present on a complete run: %s", rows[0].reason)
		}
		if _, has := keys["ids"]; has {
			t.Errorf("ids key present in before mode: %s", rows[0].reason)
		}
	})
}

func TestProtectedDelete_D7_OneAuditRowWithItsFieldsForIDs(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "x", 90*time.Hour, true)
		pdSeed(t, database, "y", 50*time.Hour, true)
		x, y := pdID(t, database, "x"), pdID(t, database, "y")
		if _, err := pdDelete(database, ProtectedDelete{IDs: []int64{y, x}, Actor: "someone-else"}, pdNow(t)); err != nil {
			t.Fatalf("DeleteProtectedAlerts: %v", err)
		}
		rows := pdAudit(t, database)
		if len(rows) != 1 || rows[0].by != "someone-else" {
			t.Fatalf("audit rows = %+v, want one by someone-else", rows)
		}
		d, keys := pdDecode(t, rows[0].reason)
		if d.Rows != 2 || d.Mode != "ids" || fmt.Sprint(pdSorted(d.IDs)) != fmt.Sprint(pdSorted([]int64{x, y})) {
			t.Errorf("rows = %d, mode = %q, ids = %v; want 2, ids, [%d %d]", d.Rows, d.Mode, d.IDs, x, y)
		}
		pdSameTime(t, "oldest", d.Oldest, pdNow(t).Add(-90*time.Hour))
		pdSameTime(t, "newest", d.Newest, pdNow(t).Add(-50*time.Hour))
		if _, has := keys["before"]; has {
			t.Errorf("before key present in ids mode: %s", rows[0].reason)
		}
	})
}

func TestProtectedDelete_D7_ACutoffThatMatchesNothingStillWritesTheRowWithCountZero(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "prot-new", 30*time.Hour, true)
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err != nil || res.Deleted != 0 {
			t.Fatalf("Deleted = %d, err = %v; want 0, nil", res.Deleted, err)
		}
		rows := pdAudit(t, database)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1 even for count 0", len(rows))
		}
		if d, _ := pdDecode(t, rows[0].reason); d.Rows != 0 || d.Mode != "before" {
			t.Errorf("rows = %d, mode = %q; want 0, before", d.Rows, d.Mode)
		}
	})
}

// D7: the audit row commits with the last batch. If it cannot be written
// the last batch is rolled back with it: nothing is deleted unrecorded.
func TestProtectedDelete_D7_AuditRowAndLastBatchCommitTogether(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		for i := 0; i < 10; i++ {
			pdSeed(t, database, fmt.Sprintf("p%d", i), 72*time.Hour, true)
		}
		remove := failStatements(t, database, "audit_log", "INSERT")
		_, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		remove()
		if err == nil {
			t.Fatalf("DeleteProtectedAlerts succeeded although the audit row could not be written")
		}
		if got := pdTotal(t, database); got != 10 {
			t.Errorf("rows after a failed audit write = %d, want all 10 kept", got)
		}
	})
}

// D7: a later batch fails: the rows already gone stay gone, the row is
// written with the count so far and incomplete true, and the call errors.
func TestProtectedDelete_D7_AFailedLaterBatchLeavesAnIncompleteRecord(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeedMany(t, database, 1200)
		// bulk-700 is in the second batch of 500 (oldest first).
		remove := failDeleteOf(t, database, "bulk-700")
		defer remove()
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err == nil {
			t.Fatalf("DeleteProtectedAlerts succeeded although batch two must fail")
		}
		if res.Deleted != 500 {
			t.Errorf("Deleted = %d, want 500 (the first batch)", res.Deleted)
		}
		if got := pdTotal(t, database); got != 700 {
			t.Errorf("rows left = %d, want 700", got)
		}
		if alertPresent(t, database, "bulk-0") || alertPresent(t, database, "bulk-499") || !alertPresent(t, database, "bulk-500") {
			t.Errorf("the first batch was not the 500 oldest rows")
		}
		rows := pdAudit(t, database)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1 incomplete record", len(rows))
		}
		d, _ := pdDecode(t, rows[0].reason)
		if d.Rows != 500 || !d.Incomplete {
			t.Errorf("rows = %d, incomplete = %v; want 500, true", d.Rows, d.Incomplete)
		}
	})
}

// --- D9, D10 -------------------------------------------------------------

func TestProtectedDelete_D9_AFoldRowCountsAsOneRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "folded", 72*time.Hour, true)
		if _, err := database.Exec(`UPDATE alerts SET repeats = 40, last_received_at = ? WHERE instance_id = 'folded'`, ts(pdNow(t).Add(-71*time.Hour))); err != nil {
			t.Fatalf("fold: %v", err)
		}
		res, err := pdDelete(database, ProtectedDelete{Before: pdNow(t).Add(-48 * time.Hour)}, pdNow(t))
		if err != nil || res.Deleted != 1 {
			t.Fatalf("Deleted = %d, err = %v; want 1 (repeats are not added), nil", res.Deleted, err)
		}
		rows := pdAudit(t, database)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1", len(rows))
		}
		if d, _ := pdDecode(t, rows[0].reason); d.Rows != 1 {
			t.Errorf("audit rows = %d, want 1 (a count of rows, not events)", d.Rows)
		}
	})
}

// D10: the age-based cleanup is unchanged: it still skips protected rows
// and still takes unprotected ones, before and after this route has run.
func TestProtectedDelete_D10_AgeBasedCleanupIsUnchanged(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pdSeed(t, database, "prot", 400*24*time.Hour, true)
		pdSeed(t, database, "plain", 400*24*time.Hour, false)
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if !alertPresent(t, database, "prot") || alertPresent(t, database, "plain") {
			t.Errorf("cleanup: prot present=%v plain present=%v; want true, false", alertPresent(t, database, "prot"), alertPresent(t, database, "plain"))
		}
		if rows := pdAudit(t, database); len(rows) != 0 {
			t.Errorf("the age-based cleanup wrote %d alerts.protected_deleted rows, want 0", len(rows))
		}
	})
}
