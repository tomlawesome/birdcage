package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 3b, addendum rules B23 to B38 (/tmp/49-slice3b-addendum.md),
// store side. Written from the addendum alone.
//
// Names these tests pin (stubs for the compile-only ones are in
// disk_budget_stubs_for_tests.go):
//
//	diskBudgetStatementLimit time.Duration    (B23, default 5 s)
//	diskBudgetJudgePage func(ip string, rows int)   (B27)
//	judgePoints(hits []hitPoint) []hitPoint   (B28)
//	idx_alerts_source_day                      (B24)
//	alert_prune_state.unreported_removed       (B30) TEXT: a JSON object, step
//	    number to rows removed and not yet reported, e.g. {"1":500}; empty
//	    text (or "{}") when none. ASSUMED: the addendum does not name the format.
//	alert_prune_state.unreported_before        (B30) INTEGER, 0 when none
//	audit alerts.size_pruned reason JSON gains "incomplete": true (B31)

// --- helpers ----------------------------------------------------------------

// ledgerOf reads B30's ledger: rows removed per step and not yet in an audit
// row, and the counted size before the first of them.
func ledgerOf(t *testing.T, database *db.DB) (map[string]int64, int64) {
	t.Helper()
	var raw string
	var before int64
	if err := database.QueryRow(`SELECT unreported_removed, unreported_before FROM alert_prune_state WHERE id = 1`).Scan(&raw, &before); err != nil {
		t.Fatalf("read the ledger (alert_prune_state.unreported_removed, unreported_before): %v", err)
	}
	out := map[string]int64{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatalf("unreported_removed = %q is not a JSON object of step to rows: %v", raw, err)
		}
	}
	for k, v := range out {
		if v == 0 {
			delete(out, k)
		}
	}
	return out, before
}

func cursorOf(t *testing.T, database *db.DB, key string) (string, int64, bool) {
	t.Helper()
	var at string
	var id int64
	err := database.QueryRow(`SELECT last_received_at, last_id FROM alert_prune_cursors WHERE step = ?`, key).Scan(&at, &id)
	if err != nil {
		return "", 0, false
	}
	return at, id, true
}

// budgetRowVersions is a fingerprint of everything a clean-up check could
// write: row versions (xmin) on Postgres, the connection's change count on
// SQLite.
func budgetRowVersions(t *testing.T, database *db.DB) string {
	t.Helper()
	var s string
	if database.Engine == db.Postgres {
		err := database.QueryRow(`SELECT
			COALESCE((SELECT string_agg(xmin::text, ',') FROM alert_storage), '') || '|' ||
			COALESCE((SELECT string_agg(xmin::text, ',') FROM alert_prune_state), '') || '|' ||
			COALESCE((SELECT string_agg(xmin::text, ',') FROM alert_prune_cursors), '') || '|' ||
			COALESCE((SELECT string_agg(xmin::text, ',') FROM alert_source_marks), '') || '|' ||
			(SELECT COUNT(*) FROM audit_log)::text`).Scan(&s)
		if err != nil {
			t.Fatalf("row versions: %v", err)
		}
		return s
	}
	if err := database.QueryRow(`SELECT CAST(total_changes() AS TEXT)`).Scan(&s); err != nil {
		t.Fatalf("total_changes: %v", err)
	}
	return s
}

// bSeedSpread stores n old alerts of one address and canary, step apart from
// start, in one transaction, labelled prefix-0 .. prefix-(n-1).
func bSeedSpread(t *testing.T, database *db.DB, ip, canary, prefix string, start time.Time, n int, step time.Duration, raw string) {
	t.Helper()
	ctx := context.Background()
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < n; i++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, event_id, protected_decided)
			VALUES (?, ?, 22, 'ssh', ?, ?, 0, ?, 1)`, canary, ip, raw, ts(start.Add(time.Duration(i)*step)), fmt.Sprintf("%s-%d", prefix, i)); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed spread: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// The flood fixture (addendum): SQLite, one outside address, one canary, 5
// rows a minute, nothing tried, repeats 1. One INSERT ... SELECT builds it.
const floodSQL = `WITH RECURSIVE n(i) AS (SELECT 0 UNION ALL SELECT i + 1 FROM n WHERE i < ? - 1)
	INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected, repeats, event_id, protected_decided)
	SELECT ?, ?, 22, 'ssh', ?, strftime('%Y-%m-%dT%H:%M:%SZ', ? + i * 12, 'unixepoch'), 0, 0, 1, ? || i, 1 FROM n`

const (
	floodIP     = "203.0.113.7"
	floodCanary = "node-1"
)

func floodRowsAt(t *testing.T, database *db.DB, ip, canary string, n int, start time.Time, prefix string) {
	t.Helper()
	if database.Engine != db.SQLite {
		t.Skip("the flood fixture is SQLite's")
	}
	if testing.Short() && n > 50000 {
		t.Skip("the flood fixture takes more than 30 s to build; skipped under -short")
	}
	t0 := time.Now()
	// The running-total trigger would fire 216,000 times: take it off for the
	// bulk insert and recount once after, so the totals are still right.
	var trig string
	if err := database.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = 'alert_storage_insert'`).Scan(&trig); err != nil {
		t.Fatalf("read the insert trigger: %v", err)
	}
	if _, err := database.Exec(`DROP TRIGGER alert_storage_insert`); err != nil {
		t.Fatalf("drop the insert trigger: %v", err)
	}
	if _, err := database.Exec(floodSQL, n, canary, ip, rawNoTry, start.Unix(), prefix+"-"); err != nil {
		t.Fatalf("build the flood fixture: %v", err)
	}
	if _, err := database.Exec(trig); err != nil {
		t.Fatalf("restore the insert trigger: %v", err)
	}
	if _, _, err := RecountAlertStorage(context.Background(), database); err != nil {
		t.Fatalf("recount after the bulk insert: %v", err)
	}
	t.Logf("flood fixture of %d rows built in %s", n, time.Since(t0).Round(time.Millisecond))
}

// floodFixture is 30 days at 5 rows a minute ending 25 hours before keepClock.
func floodFixture(t *testing.T, database *db.DB) {
	t.Helper()
	const n = 216000
	end := keepClock(t).Add(-25 * time.Hour)
	floodRowsAt(t, database, floodIP, floodCanary, n, end.Add(-time.Duration(n-1)*12*time.Second), "flood")
	if got := count(t, database, `SELECT COUNT(*) FROM alerts WHERE source_ip = ?`, floodIP); got != n {
		t.Fatalf("flood fixture holds %d rows, want %d", got, n)
	}
}

// dayFirsts is the lowest id of each UTC day of an address.
func dayFirsts(t *testing.T, database *db.DB, ip string) map[int64]bool {
	t.Helper()
	rs, err := database.Query(`SELECT MIN(id) FROM alerts WHERE source_ip = ? GROUP BY substr(received_at, 1, 10)`, ip)
	if err != nil {
		t.Fatalf("day firsts: %v", err)
	}
	defer func() { _ = rs.Close() }()
	out := map[int64]bool{}
	for rs.Next() {
		var id int64
		if err := rs.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	return out
}

func floodIDs(t *testing.T, database *db.DB, ip string) map[int64]bool {
	t.Helper()
	rs, err := database.Query(`SELECT id FROM alerts WHERE source_ip = ?`, ip)
	if err != nil {
		t.Fatalf("ids: %v", err)
	}
	defer func() { _ = rs.Close() }()
	out := map[int64]bool{}
	for rs.Next() {
		var id int64
		if err := rs.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	return out
}

// setStatementLimit swaps diskBudgetStatementLimit for one test.
func setStatementLimit(t *testing.T, d time.Duration) {
	t.Helper()
	old := diskBudgetStatementLimit
	diskBudgetStatementLimit = d
	t.Cleanup(func() { diskBudgetStatementLimit = old })
}

// floodHang is the bound of the flood tests. They stop on state (rows
// removed, probes judged, the day firsts left), never on elapsed time, so it
// only keeps a hung test from running for ever (issue #312). The factor is
// bRaceScale, as before.
const floodHang = 10 * time.Minute

// unhurriedBudget lifts the two wall-clock limits of the clean-up run for one
// flood test: the run's 20 s work limit (B4), which stops a run early and so
// removes fewer rows on a slow host, and the 5 s statement limit (B23), which
// fails a batch on a slow host. Both are time limits tested on their own
// elsewhere (setStatementLimit and the B4 tests); the flood tests are about
// what the run does to the rows, not how fast the host is.
func unhurriedBudget(t *testing.T) {
	t.Helper()
	oldWork := diskBudgetWorkLimit
	diskBudgetWorkLimit = floodHang
	t.Cleanup(func() { diskBudgetWorkLimit = oldWork })
	setStatementLimit(t, floodHang)
}

// judgePages records the judge pages (B27) of one test.
type judgePages struct {
	mu    sync.Mutex
	pages map[string][]int
}

func recordJudgePages(t *testing.T) *judgePages {
	t.Helper()
	j := &judgePages{pages: map[string][]int{}}
	diskBudgetJudgePage = func(ip string, rows int) {
		j.mu.Lock()
		j.pages[ip] = append(j.pages[ip], rows)
		j.mu.Unlock()
	}
	t.Cleanup(func() { diskBudgetJudgePage = nil })
	return j
}

func (j *judgePages) of(ip string) []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]int(nil), j.pages[ip]...)
}

func sum(xs []int) int {
	n := 0
	for _, x := range xs {
		n += x
	}
	return n
}

func maxOf(xs []int) int {
	m := 0
	for _, x := range xs {
		if x > m {
			m = x
		}
	}
	return m
}

var stepNamed = regexp.MustCompile(`(?i)step[ =:]*\d`)

// --- B23 --------------------------------------------------------------------

func TestB23_TheStatementLimitDefaultsToFiveSeconds(t *testing.T) {
	if diskBudgetStatementLimit != 5*time.Second {
		t.Errorf("diskBudgetStatementLimit = %s, want 5s", diskBudgetStatementLimit)
	}
}

// B23, B27: no batch page or DELETE returns more than 500 rows, no judge page
// more than 1,000, and judging goes through pages at all.
func TestB23_NoStatementReturnsMoreThanItsLimitAndJudgingIsPaged(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		// 2,700 rows of one outside canary on three whole UTC days: a repeat.
		src := "198.51.100.61"
		bSeedSpread(t, database, src, "node-1", "rep", time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC), 2700, 96*time.Second, rawNoTry)
		pages := recordJudgePages(t)
		var mu sync.Mutex
		maxRead := 0
		rec := recordBudget(t)
		diskBudgetBatchRead = func(step, rows int) {
			mu.Lock()
			if rows > maxRead {
				maxRead = rows
			}
			mu.Unlock()
		}
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		if maxRead == 0 || maxRead > 500 {
			t.Errorf("largest page read = %d rows, want 1 to 500", maxRead)
		}
		for _, b := range rec.batches {
			if len(b.ids) > 500 {
				t.Errorf("a DELETE returned %d rows, want at most 500", len(b.ids))
			}
		}
		got := pages.of(src)
		if len(got) < 2 {
			t.Fatalf("judge pages of %s = %v, want at least 2 (the address has 2,700 rows)", src, got)
		}
		if maxOf(got) > 1000 || got[0] != 1000 {
			t.Errorf("judge pages of %s = %v, want a first page of 1000 and none above 1000", src, got)
		}
		if rule, ok := markRule(t, database, src); !ok || rule != "repeat" {
			t.Errorf("mark of %s = %q (stored %v), want repeat", src, rule, ok)
		}
	})
}

// B23: with the day index gone and a 200 ms limit, the run fails the batch
// that passes the limit, naming the step, and the failed batch removed nothing.
func TestB23_AStatementPastTheLimitFailsTheBatchAndRemovesNothing(t *testing.T) {
	if raceEnabled {
		t.Skip("slow real-disk test; run without -race by the test:go CI job (#49, owner 126a)")
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		floodFixture(t, database)
		if _, err := database.Exec(`DROP INDEX IF EXISTS idx_alerts_source_day`); err != nil {
			t.Fatalf("drop the index: %v", err)
		}
		setStatementLimit(t, 200*time.Millisecond)
		scale := time.Duration(bRaceScale)
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second*scale)
		defer cancel()
		t0 := time.Now()
		_, err := RunDiskBudget(ctx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		elapsed := time.Since(t0)
		if elapsed > 5*time.Second*scale {
			t.Errorf("the run took %s, want it to fail within 5 s: a statement past the 200 ms limit must be cancelled", elapsed)
		}
		if err == nil {
			t.Fatal("RunDiskBudget = nil error although a statement passed its limit")
		}
		if !stepNamed.MatchString(err.Error()) {
			t.Errorf("error %q does not name the step", err)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alerts WHERE source_ip = ?`, floodIP); n != 216000 {
			t.Errorf("%d flood rows left, want all 216000: the failed batch must remove nothing", n)
		}
	})
}

// B23, B24, B29, #49 criterion 11: while a run goes with a budget of 1 byte,
// an alert inserted meanwhile is stored and kept, and waits behind at most
// one clean-up batch; one run returns having removed a lot. A hung run is stopped by
// the floodHang context below, which fails the run's error check.
//
// The wait is checked as a count of batches, not as seconds (#290): a
// wall-clock bound on an insert failed on the busy shared runner while no
// insert waited behind more than one batch. Each check is a probe:
//
//  1. Inside a batch's transaction (diskBudgetBeforeDelete, before the
//     DELETE), the test hands one insert to the ingest goroutine and waits
//     until database/sql counts that insert as waiting for the connection
//     (DBStats.WaitCount goes up). So the probe is known to be blocked behind
//     this batch; a goroutine merely descheduled before it reached the
//     database is never counted as blocked, because the probe is not started
//     until it is waiting.
//  2. Inside the next batch's transaction (the same hook), the test reads the
//     probe's row through that transaction. Present means the insert was
//     admitted before the next batch: it waited behind one batch. Absent means
//     a second batch got the database first. The verdict is the database's
//     own order, so a goroutine descheduled after its insert committed cannot
//     fail it either.
//
// SQLite only. The flood fixture is SQLite's (floodRowsAt skips Postgres),
// and the probe's "now waiting" signal needs SQLite's single pooled
// connection (db.Open sets SetMaxOpenConns(1)): there an insert waits for
// the connection, which WaitCount sees. On Postgres the pool has spare
// connections, an insert is not serialised behind a batch the same way (it
// can wait only on a row lock inside the server, e.g. the alert_storage
// running total), and WaitCount sees none of that; a Postgres version would
// need the server's own wait state (pg_stat_activity), not this signal.
func TestB23_FloodIngestIsNotBlockedAndOneRunFinishes(t *testing.T) {
	if raceEnabled {
		t.Skip("slow real-disk test; run without -race by the test:go CI job (#49, owner 126a)")
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("the probe's waiting signal is SQLite's single connection; see the comment above")
		}
		floodFixture(t, database)
		unhurriedBudget(t)
		scale := time.Duration(bRaceScale)
		const ingestInstance = "ingest"
		insert := func(eventID string) (bool, error) {
			ctx, cancel := context.WithTimeout(context.Background(), floodHang*scale)
			defer cancel()
			return InsertAlertIfNew(ctx, database, AlertInsert{
				InstanceID: ingestInstance, SourceIP: "198.51.100.200", DestPort: 22, Service: "ssh", Raw: rawCreds,
				ReceivedAt: keepClock(t), EventID: eventID,
			})
		}

		// The ingest goroutine: an insert every 200 ms at whatever point of the
		// run it lands, and a probe insert whenever the hook hands it one.
		var mu sync.Mutex
		var stored []string
		var insertErr error
		record := func(id string, ok bool, err error) {
			mu.Lock()
			defer mu.Unlock()
			if err != nil && insertErr == nil {
				insertErr = fmt.Errorf("insert %s: %w", id, err)
			}
			if ok {
				stored = append(stored, id)
			}
		}
		probes := make(chan string) // unbuffered: a send succeeds only while the goroutine is idle
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			tick := time.NewTicker(200 * time.Millisecond)
			defer tick.Stop()
			for i := 0; ; i++ {
				var id string
				select {
				case <-stop:
					return
				case id = <-probes:
				case <-tick.C:
					id = fmt.Sprintf("during-%d", i)
				}
				ok, err := insert(id)
				record(id, ok, err)
			}
		}()

		// The probes, run by the budget run's own goroutine inside each batch's
		// transaction.
		var (
			pending   string // the probe started in the previous batch, not yet judged
			pendingAt int    // the batch it was started in
			batch     int
			next      int
			judged    int
			skipped   int
			overtaken []string
		)
		diskBudgetBeforeDelete = func(tx db.Conn, step int, ids []int64) {
			batch++
			if pending != "" {
				var n int
				if err := tx.QueryRowContext(context.Background(),
					`SELECT COUNT(*) FROM alerts WHERE instance_id = ? AND event_id = ?`,
					ingestInstance, pending).Scan(&n); err != nil {
					overtaken = append(overtaken, fmt.Sprintf("%s: read in batch %d: %v", pending, batch, err))
				} else if n == 0 {
					overtaken = append(overtaken, fmt.Sprintf(
						"%s was waiting while batch %d held the database and is not stored when batch %d runs (step %d)",
						pending, pendingAt, batch, step))
				}
				judged++
				pending = ""
			}
			// Hand over a probe only if the ingest goroutine is idle: if it is
			// in an insert, that insert is already waiting on this batch and
			// WaitCount could not tell the two apart.
			w0 := database.Stats().WaitCount
			id := fmt.Sprintf("probe-%d", next)
			select {
			case probes <- id:
			default:
				skipped++
				return
			}
			next++
			deadline := time.Now().Add(time.Minute * scale)
			for database.Stats().WaitCount == w0 {
				if time.Now().After(deadline) {
					// Never reached the database while this batch held it:
					// not blocked by it, so not judged.
					skipped++
					return
				}
				time.Sleep(100 * time.Microsecond)
			}
			pending, pendingAt = id, batch
		}
		t.Cleanup(func() { diskBudgetBeforeDelete = nil })

		ctx, cancel := context.WithTimeout(context.Background(), floodHang*scale)
		defer cancel()
		t0 := time.Now()
		res, err := RunDiskBudget(ctx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		elapsed := time.Since(t0)
		diskBudgetBeforeDelete = nil
		close(stop)
		wg.Wait()
		if err != nil {
			t.Errorf("RunDiskBudget: %v", err)
		}
		var removed int64
		for _, n := range res.Removed {
			removed += n
		}
		if removed < 20000 {
			t.Errorf("one run removed %d rows in %s, want at least 20000", removed, elapsed)
		}
		if insertErr != nil {
			t.Errorf("an insert during the run failed: %v", insertErr)
		}
		for _, o := range overtaken {
			t.Errorf("an insert waited behind more than one batch: %s", o)
		}
		// Fewer verdicts than this and the check above proved nothing. A run that
		// removes 20000 rows executes at least 40 deleting batches.
		if judged < 10 {
			t.Errorf("only %d probes were judged (%d skipped, %d batches); want at least 10; a skipped probe was busy or never seen waiting on the database", judged, skipped, batch)
		}
		t.Logf("%d batches, %d probes judged, %d skipped, %d inserts stored", batch, judged, skipped, len(stored))

		// Stored and kept: every insert that reported a stored row still has it.
		for _, id := range stored {
			if n := count(t, database, `SELECT COUNT(*) FROM alerts WHERE instance_id = ? AND event_id = ?`, ingestInstance, id); n != 1 {
				t.Errorf("alert %s was stored during the run, but %d rows of it are left after the run, want 1", id, n)
			}
		}
	})
}

// B24: after runs through the passes that leave day firsts, each UTC day's
// lowest-id row of the address is still stored, and every other row is gone.
func TestB24_FloodPassesOneAndTwoKeepEachDaysFirstRow(t *testing.T) {
	if raceEnabled {
		t.Skip("slow real-disk test; run without -race by the test:go CI job (#49, owner 126a)")
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		floodFixture(t, database)
		firsts := dayFirsts(t, database, floodIP)
		if len(firsts) < 30 {
			t.Fatalf("fixture: %d UTC days, want at least 30", len(firsts))
		}
		unhurriedBudget(t)
		scale := time.Duration(bRaceScale)
		ctx, cancel := context.WithTimeout(context.Background(), floodHang*scale)
		defer cancel()
		runCtx, stopRuns := context.WithCancel(ctx)
		defer stopRuns()
		rec := recordBudget(t)
		rec.after = func(step int, _ []int64) {
			if step == 5 && count(t, database, `SELECT COUNT(*) FROM alerts WHERE source_ip = ?`, floodIP) <= len(firsts) {
				stopRuns() // step 5's first two passes are exhausted: stop before the third takes the day firsts
			}
		}
		// Run until step 5's first two passes are exhausted, however many runs a
		// slow host needs; no count of slow runs ends the loop. It ends when the
		// hook stops it, when no flood row is left (used up), or at the deadline.
		// "now" moves at most 19 minutes, the range the test always used, so no
		// run can change what the keep rules take. The only expected error is the
		// cancel from the hook; any other fails the test at once.
		for i := 0; runCtx.Err() == nil &&
			count(t, database, `SELECT COUNT(*) FROM alerts WHERE source_ip = ?`, floodIP) > 0; i++ {
			if _, err := RunDiskBudget(runCtx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t).Add(time.Duration(min(i, 19))*time.Minute)); err != nil && runCtx.Err() == nil {
				t.Fatalf("RunDiskBudget: %v", err)
			}
		}
		left := floodIDs(t, database, floodIP)
		for id := range firsts {
			if !left[id] {
				t.Errorf("the lowest-id row (%d) of a UTC day was removed before the passes that may take it", id)
				break
			}
		}
		if len(left) != len(firsts) {
			t.Errorf("%d rows left, want only the %d day firsts", len(left), len(firsts))
		}
	})
}

// --- B24 --------------------------------------------------------------------

func TestB24_TheDayIndexExistsAndTheGuardSeeksThroughIt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		var n int
		if database.Engine == db.Postgres {
			n = count(t, database, `SELECT COUNT(*) FROM pg_indexes WHERE tablename = 'alerts' AND indexname = 'idx_alerts_source_day'`)
		} else {
			n = count(t, database, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_alerts_source_day'`)
		}
		if n != 1 {
			t.Fatal("index idx_alerts_source_day does not exist")
		}
		if database.Engine != db.SQLite {
			return
		}
		rs, err := database.Query(`EXPLAIN QUERY PLAN SELECT 1 FROM alerts b
			WHERE b.source_ip = ? AND substr(b.received_at, 1, 10) = ? AND b.id < ?`, "203.0.113.7", "2026-05-10", int64(1)<<40)
		if err != nil {
			t.Fatalf("explain: %v", err)
		}
		defer func() { _ = rs.Close() }()
		var plan []string
		for rs.Next() {
			var id, parent, notused int
			var detail string
			if err := rs.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		if !strings.Contains(strings.Join(plan, " | "), "idx_alerts_source_day") {
			t.Errorf("the first-of-day guard's plan does not use idx_alerts_source_day: %s", strings.Join(plan, " | "))
		}
	})
}

// B24: a row that becomes its address's first of the day between the page read
// and the DELETE survives passes 1 and 2 (the guard is in the DELETE).
func TestB24_ARowThatBecomesFirstOfItsDayBetweenReadAndDeleteSurvivesPassesOneAndTwo(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		src := "203.0.113.81"
		x1 := bSeed(t, database, bRow{label: "x1", src: src, at: bAt(t, "2026-05-20T10:00:00Z")})
		x2 := bSeed(t, database, bRow{label: "x2", src: src, at: bAt(t, "2026-05-20T10:01:00Z")})
		x3 := bSeed(t, database, bRow{label: "x3", src: src, at: bAt(t, "2026-05-20T10:02:00Z")})
		rec := recordBudget(t)
		fired := false
		diskBudgetBeforeDelete = func(tx db.Conn, step int, ids []int64) {
			if fired || step != 2 {
				return
			}
			fired = true
			if _, err := tx.ExecContext(context.Background(), `DELETE FROM alerts WHERE id = ?`, x1); err != nil {
				t.Errorf("delete the lower-id row: %v", err)
			}
		}
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		if !fired {
			t.Fatal("diskBudgetBeforeDelete was not called for step 2")
		}
		if got := rec.stepOf(x2); got != 4 {
			t.Errorf("the row that became first of its day was removed in step %d, want 4 (it survives passes 1 and 2)", got)
		}
		if got := rec.stepOf(x3); got != 2 {
			t.Errorf("the row after it was removed in step %d, want 2", got)
		}
		assertAlertStorage(t, database, "after the guarded delete")
	})
}

// --- B25 (Postgres) ---------------------------------------------------------

func TestB25_TwoRunsAtOnceDeleteNoRowTwiceAndTheCursorsEndAtTheLastRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.Postgres {
			t.Skip("two processes share one database only on Postgres")
		}
		const n = 3000
		bSeedMany(t, database, n, "syn", keepAgo(t, 10, 0), true)
		// The last row is the last in the cursor's own order, (received_at, id)
		// as text: RFC3339Nano drops trailing zeros, so a whole second ("02Z")
		// sorts after its milliseconds ("02.999Z") and MAX(id) is not last.
		var lastID int64
		if err := database.QueryRow(`SELECT id FROM alerts ORDER BY received_at DESC, id DESC LIMIT 1`).Scan(&lastID); err != nil {
			t.Fatal(err)
		}
		rec := recordBudget(t)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, errs[i] = RunDiskBudget(context.Background(), database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t).Add(time.Duration(i)*time.Second))
			}(i)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Errorf("run %d returned an error: %v", i, err)
			}
		}
		seen := map[int64]int{}
		for _, id := range rec.order() {
			seen[id]++
		}
		for id, c := range seen {
			if c > 1 {
				t.Errorf("row %d was deleted %d times", id, c)
			}
		}
		if len(seen) != n {
			t.Errorf("%d rows reported deleted, want %d", len(seen), n)
		}
		if _, id, ok := cursorOf(t, database, "1"); !ok || id != lastID {
			t.Errorf("step 1 cursor = (%d, stored %v), want the last row %d", id, ok, lastID)
		}
		var accounted int64
		for _, d := range sizePruned(t, database) {
			for _, v := range d.Removed {
				accounted += v
			}
		}
		if got, _ := ledgerOf(t, database); len(got) != 0 {
			for _, v := range got {
				accounted += v
			}
		}
		if accounted != n {
			t.Errorf("audit rows and the ledger account for %d rows, want %d", accounted, n)
		}
		before, after, err := RecountAlertStorage(context.Background(), database)
		if err != nil {
			t.Fatal(err)
		}
		if before != after {
			t.Errorf("running total %+v differs from a fresh count %+v", before, after)
		}
	})
}

// --- B26 --------------------------------------------------------------------

// B26: the page read does not filter on the marks table; inside rows ahead of
// the marked address's rows are read (and skipped), and no page passes 500.
func TestB26_StepFiveReadsEveryUnprotectedRowAndNoStatementJoinsTheMarks(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedSpread(t, database, addrLAN, "node-1", "in", keepAgo(t, 10, 0), 2000, time.Millisecond, rawNoTry)
		src := "198.51.100.50"
		m1 := bSeed(t, database, bRow{label: "m1", src: src, at: bAt(t, "2026-05-25T10:00:00Z")})
		m2 := bSeed(t, database, bRow{label: "m2", src: src, at: bAt(t, "2026-05-25T10:01:00Z")})
		m3 := bSeed(t, database, bRow{label: "m3", src: src, at: bAt(t, "2026-05-25T10:02:00Z")})
		if _, err := database.Exec(`INSERT INTO alert_source_marks (source_ip, rule, marked_at) VALUES (?, 'sweep', ?)`, src, bAt(t, "2026-05-25T10:03:00Z")); err != nil {
			t.Fatalf("mark: %v", err)
		}
		rec := recordBudget(t)
		var mu sync.Mutex
		maxRead := 0
		inStepFive := 0
		diskBudgetBatchRead = func(step, rows int) {
			mu.Lock()
			defer mu.Unlock()
			if rows > maxRead {
				maxRead = rows
			}
			if step == 5 {
				inStepFive += rows
			}
		}
		run := database
		var trace *queryTrace
		if database.Engine == db.SQLite {
			run, trace = tracedCopy(t, database)
			trace.mu.Lock()
			trace.on = true
			trace.mu.Unlock()
		}
		if _, err := RunDiskBudget(context.Background(), run, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t)); err != nil {
			t.Fatalf("RunDiskBudget: %v", err)
		}
		for l, id := range map[string]int64{"m1": m1, "m2": m2, "m3": m3} {
			if got := rec.stepOf(id); got != 5 {
				t.Errorf("%s of the marked address was removed in step %d, want 5", l, got)
			}
		}
		mu.Lock()
		if maxRead > 500 {
			t.Errorf("a page read returned %d rows, want at most 500", maxRead)
		}
		if inStepFive < 2000 {
			t.Errorf("step 5 read %d rows, want every unprotected row (at least the 2000 inside ones): rows it does not take are skipped in Go, not filtered in SQL", inStepFive)
		}
		mu.Unlock()
		if trace != nil {
			trace.mu.Lock()
			defer trace.mu.Unlock()
			for _, q := range trace.queries {
				s := strings.Join(strings.Fields(q.sql), " ")
				if regexp.MustCompile(`(?i)\balerts\b`).MatchString(s) && regexp.MustCompile(`(?i)alert_source_marks`).MatchString(s) {
					t.Errorf("a statement on alerts mentions alert_source_marks: %s", s)
					break
				}
			}
		}
	})
}

// --- B27, B28 ---------------------------------------------------------------

// B27, B28: on the flood the address is judged in pages of at most 1,000 rows,
// at most 20 pages, it is marked repeat, and a second run reads no judge page.
func TestB27_FloodIsJudgedInFewPagesMarkedAndNeverJudgedAgain(t *testing.T) {
	if raceEnabled {
		// Builds the 216,000-row flood fixture: under -race that alone takes
		// minutes and pushed the package past its limit (#296).
		t.Skip("slow flood-fixture test; run without -race by the test:go CI job (#296, as owner 126a for B23)")
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		floodFixture(t, database)
		pages := recordJudgePages(t)
		scale := time.Duration(bRaceScale)
		setStatementLimit(t, floodHang) // not about the limit (#312)
		runOnce := func(minutes int) {
			ctx, cancel := context.WithTimeout(context.Background(), floodHang*scale) // stops a hung test only
			defer cancel()
			rec := recordBudget(t)
			rec.after = func(int, []int64) { cancel() } // the first batch that deletes ends the run
			_, _ = RunDiskBudget(ctx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t).Add(time.Duration(minutes)*time.Minute))
		}
		runOnce(0)
		got := pages.of(floodIP)
		if len(got) == 0 {
			t.Fatal("no judge page was read for the flood address")
		}
		if len(got) > 20 {
			t.Errorf("%d judge pages read, want at most 20: judging stops at the first yes", len(got))
		}
		if maxOf(got) > 1000 {
			t.Errorf("a judge page returned %d rows, want at most 1000", maxOf(got))
		}
		if rule, ok := markRule(t, database, floodIP); !ok || rule != "repeat" {
			t.Errorf("mark = %q (stored %v), want repeat", rule, ok)
		}
		pages.mu.Lock()
		pages.pages = map[string][]int{}
		pages.mu.Unlock()
		runOnce(1)
		if got := pages.of(floodIP); len(got) != 0 {
			t.Errorf("the second run read %d judge pages for a marked address, want none", len(got))
		}
	})
}

// B28: an address with two UTC days on one canary is not marked, however many
// rows it has, and judging reads each row once in pages of at most 1,000.
func TestB28_TwoDaysOnOneCanaryAreNotMarked(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		src := "203.0.113.8"
		floodRowsAt(t, database, src, "node-1", 14400, time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC), "two")
		pages := recordJudgePages(t)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second*time.Duration(bRaceScale))
		defer cancel()
		rec := recordBudget(t)
		rec.after = func(int, []int64) { cancel() }
		_, _ = RunDiskBudget(ctx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		got := pages.of(src)
		if len(got) == 0 {
			t.Fatal("no judge page was read")
		}
		if maxOf(got) > 1000 {
			t.Errorf("a judge page returned %d rows, want at most 1000", maxOf(got))
		}
		if sum(got) != 14400 {
			t.Errorf("judge pages read %d rows in all, want each of the 14400 rows once", sum(got))
		}
		if rule, ok := markRule(t, database, src); ok {
			t.Errorf("an address with two days on one canary was marked %q", rule)
		}
	})
}

func TestB28_JudgePointsKeepOnlyTheFirstAndLastHitPerCanaryAndSpan(t *testing.T) {
	// Dense: one canary, a hit every 12 s for three days.
	start := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	var dense []hitPoint
	for i := 0; i < 21600; i++ {
		dense = append(dense, hitPoint{At: start.Add(time.Duration(i) * 12 * time.Second), CanaryID: "a"})
	}
	kept := judgePoints(dense)
	if len(kept) > 2*3*144 {
		t.Errorf("judgePoints kept %d of %d hits, want at most two per 10-minute span (%d)", len(kept), len(dense), 2*3*144)
	}
	if isRepeat(kept) != isRepeat(dense) || isSweep(kept) != isSweep(dense) {
		t.Error("the kept points do not answer isSweep and isRepeat as all the hits do")
	}
}

// B28, property: for random hit sets the kept points are a first-and-last
// reduction per canary and 10-minute UTC span, and isSweep and isRepeat agree
// between all hits and the kept points, including pairs exactly 15 minutes apart.
func TestB28_JudgePointsAgreeWithAllHitsOnSweepAndRepeat(t *testing.T) {
	rng := rand.New(rand.NewSource(49))
	base := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	span := func(h hitPoint) [2]string { return [2]string{h.CanaryID, fmt.Sprint(h.At.Unix() / 600)} }
	for iter := 0; iter < 3000; iter++ {
		var hits []hitPoint
		n := rng.Intn(40)
		for i := 0; i < n; i++ {
			at := base.Add(time.Duration(rng.Intn(5)) * 24 * time.Hour).Add(time.Duration(rng.Intn(1440)) * time.Minute)
			if rng.Intn(2) == 0 {
				at = at.Add(time.Duration(rng.Intn(60)) * time.Second)
			}
			c := fmt.Sprintf("c%d", rng.Intn(3))
			hits = append(hits, hitPoint{At: at, CanaryID: c})
			if rng.Intn(5) == 0 { // a partner on another canary exactly 15 minutes later (or a second more)
				d := 15 * time.Minute
				if rng.Intn(2) == 0 {
					d += time.Second
				}
				hits = append(hits, hitPoint{At: at.Add(d), CanaryID: fmt.Sprintf("c%d", (rng.Intn(2)+1+int(c[1]-'0'))%3)})
			}
			if rng.Intn(4) == 0 { // a burst inside one span
				for k := 0; k < 1+rng.Intn(8); k++ {
					hits = append(hits, hitPoint{At: at.Add(time.Duration(rng.Intn(500)) * time.Second), CanaryID: c})
				}
			}
		}
		kept := judgePoints(hits)
		if isSweep(kept) != isSweep(hits) {
			t.Fatalf("iteration %d: isSweep differs between all hits (%v) and the kept points (%v)\nhits: %v\nkept: %v", iter, isSweep(hits), isSweep(kept), hits, kept)
		}
		if isRepeat(kept) != isRepeat(hits) {
			t.Fatalf("iteration %d: isRepeat differs between all hits (%v) and the kept points (%v)", iter, isRepeat(hits), isRepeat(kept))
		}
		per := map[[2]string]int{}
		first := map[[2]string]time.Time{}
		last := map[[2]string]time.Time{}
		for _, h := range hits {
			k := span(h)
			if f, ok := first[k]; !ok || h.At.Before(f) {
				first[k] = h.At
			}
			if l, ok := last[k]; !ok || h.At.After(l) {
				last[k] = h.At
			}
		}
		have := map[[2]string]map[time.Time]bool{}
		for _, h := range kept {
			k := span(h)
			per[k]++
			if have[k] == nil {
				have[k] = map[time.Time]bool{}
			}
			have[k][h.At] = true
		}
		for k, c := range per {
			if c > 2 {
				t.Fatalf("iteration %d: %d kept points for canary %s span %s, want at most 2", iter, c, k[0], k[1])
			}
		}
		for k := range first {
			if !have[k][first[k]] || !have[k][last[k]] {
				t.Fatalf("iteration %d: the first or last hit of canary %s span %s was not kept", iter, k[0], k[1])
			}
		}
	}
	// The pair exactly 15 minutes apart is a sweep, 15 minutes and a second is not.
	a := hitPoint{At: base, CanaryID: "a"}
	for _, c := range []struct {
		gap  time.Duration
		want bool
	}{{15 * time.Minute, true}, {15*time.Minute + time.Second, false}} {
		hits := []hitPoint{a, {At: base.Add(c.gap), CanaryID: "b"}}
		if got := isSweep(judgePoints(hits)); got != c.want {
			t.Errorf("isSweep on the kept points of a pair %s apart = %v, want %v", c.gap, got, c.want)
		}
	}
}

// --- B29 --------------------------------------------------------------------

// B29: a batch that has begun is finished, so a run commits at least one batch
// even when the clock is past the limit from the first look.
func TestB29_EveryRunCommitsAtLeastOneBatch(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		start := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		calls := 0
		old := diskBudgetClock
		diskBudgetClock = func() time.Time { calls++; return start.Add(time.Duration(calls) * 25 * time.Second) }
		t.Cleanup(func() { diskBudgetClock = old })
		res := bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		if !res.TimedOut {
			t.Error("TimedOut = false although every look at the clock is 25 seconds later")
		}
		if res.Removed[1] < 500 {
			t.Errorf("the run removed %d rows, want at least one batch (500): a run that has judged must commit", res.Removed[1])
		}
		if rows := sizePruned(t, database); len(rows) != 1 {
			t.Errorf("%d audit rows, want 1", len(rows))
		}
	})
}

// --- B30, B31 ---------------------------------------------------------------

// strandLedger runs a budget-1 run over 1200 synthetic rows that goes down with
// the audit table blocked (so its closing attempt fails too), leaving the
// ledger. cancelAfterFirst makes it a kill after one batch. It returns the
// counted size at the start and the remover of the audit block.
func strandLedger(t *testing.T, database *db.DB, cancelAfterFirst bool) (size0 int64, unblock func()) {
	t.Helper()
	bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
	size0 = bCounted(t, database)
	remove := failStatements(t, database, "audit_log", "INSERT")
	ctx, kill := context.WithCancel(context.Background())
	t.Cleanup(kill)
	if cancelAfterFirst {
		rec := recordBudget(t)
		rec.after = func(int, []int64) { kill() }
	}
	if _, err := RunDiskBudget(ctx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t)); err == nil {
		remove()
		t.Fatal("RunDiskBudget = nil error although its audit row could not be written")
	}
	return size0, remove
}

// B30: audit inserts blocked: no row, the ledger holds what went; unblocked,
// the next check writes one row that accounts for it.
func TestB30_BlockedAuditInsertsLeaveTheLedgerAndTheNextCheckWritesTheRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		size0, unblock := strandLedger(t, database, false)
		if n := len(sizePruned(t, database)); n != 0 {
			t.Errorf("%d audit rows while the insert was blocked, want none", n)
		}
		got, before := ledgerOf(t, database)
		if len(got) != 1 || got["1"] != 1000 {
			t.Errorf("ledger = %v, want step 1 = 1000", got)
		}
		if before != size0 {
			t.Errorf("unreported_before = %d, want the size before the first removal, %d", before, size0)
		}
		unblock()
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1 << 40}, keepClock(t).Add(time.Minute))
		rows := sizePruned(t, database)
		if len(rows) != 1 || !rows[0].Incomplete || rows[0].Removed["1"] != 1000 || rows[0].Before != size0 {
			t.Fatalf("audit rows after the next check = %+v, want one incomplete row with step 1 = 1000 and before = %d", rows, size0)
		}
		if got, _ := ledgerOf(t, database); len(got) != 0 {
			t.Errorf("ledger after the row = %v, want empty", got)
		}
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1 << 40}, keepClock(t).Add(2*time.Minute))
		if n := len(sizePruned(t, database)); n != 1 {
			t.Errorf("%d audit rows after a further check, want still 1", n)
		}
	})
}

// B31: a kill after one batch leaves no closing attempt; the next check, under
// the budget or with the budget off, writes the one row, incomplete.
func TestB31_AKillAfterOneBatchThenACheckWritesOneIncompleteRow(t *testing.T) {
	for _, c := range []struct {
		name   string
		policy DiskBudgetPolicy
	}{
		{"under the budget", DiskBudgetPolicy{MaxBytes: 1 << 40}},
		{"budget off", DiskBudgetPolicy{MaxBytes: 0}},
	} {
		c := c
		t.Run(c.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				size0, unblock := strandLedger(t, database, true)
				if got, _ := ledgerOf(t, database); len(got) != 1 || got["1"] != 500 {
					t.Fatalf("ledger after the kill = %v, want step 1 = 500", got)
				}
				if n := len(sizePruned(t, database)); n != 0 {
					t.Fatalf("%d audit rows after the kill, want none", n)
				}
				unblock()
				res := bRun(t, database, c.policy, keepClock(t).Add(time.Minute))
				if res.Ran {
					t.Error("the check ran a clean-up although the size is under the budget or the budget is off")
				}
				rows := sizePruned(t, database)
				if len(rows) != 1 || !rows[0].Incomplete || rows[0].Removed["1"] != 500 || rows[0].Before != size0 {
					t.Fatalf("audit rows = %+v, want one incomplete row with step 1 = 500 and before = %d", rows, size0)
				}
				if got, _ := ledgerOf(t, database); len(got) != 0 {
					t.Errorf("ledger after the row = %v, want empty", got)
				}
			})
		})
	}
}

// B3, B31: with a ledger left, the check writes exactly once; with it empty,
// not at all.
func TestB3_ALedgerLeftMakesTheCheckWriteExactlyOnce(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		_, unblock := strandLedger(t, database, true)
		unblock()
		p := DiskBudgetPolicy{MaxBytes: 1 << 40}
		auditBefore := count(t, database, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, AuditSizePruned)
		f0 := budgetRowVersions(t, database)
		bRun(t, database, p, keepClock(t).Add(time.Minute))
		f1 := budgetRowVersions(t, database)
		if f1 == f0 {
			t.Error("the check with a ledger left wrote nothing")
		}
		if got := count(t, database, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, AuditSizePruned); got != auditBefore+1 {
			t.Errorf("%d %s rows, want %d", got, AuditSizePruned, auditBefore+1)
		}
		bRun(t, database, p, keepClock(t).Add(2*time.Minute))
		if f2 := budgetRowVersions(t, database); f2 != f1 {
			t.Errorf("a check with an empty ledger wrote: %q then %q", f1, f2)
		}
	})
}

// --- B32 --------------------------------------------------------------------

// B32: the last step reported is the step of the last batch executed: when the
// clock passes the limit as step 3's last batch commits, step 4 has not been
// reached.
func TestB32_TheLastStepIsTheLastBatchExecutedNotTheNextStage(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		src := "203.0.113.82"
		bSeed(t, database, bRow{label: "x1", src: src, raw: rawNoTry, at: bAt(t, "2026-05-20T10:00:00Z")})
		bSeed(t, database, bRow{label: "x2", src: src, raw: rawCreds, at: bAt(t, "2026-05-20T10:01:00Z")})
		rec := recordBudget(t)
		start := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		var elapsed time.Duration
		old := diskBudgetClock
		diskBudgetClock = func() time.Time { return start.Add(elapsed) }
		t.Cleanup(func() { diskBudgetClock = old })
		rec.after = func(step int, _ []int64) {
			if step == 3 {
				elapsed = 25 * time.Second
			}
		}
		p := DiskBudgetPolicy{MaxBytes: 1}
		res := bRun(t, database, p, keepClock(t))
		if !res.TimedOut {
			t.Error("TimedOut = false")
		}
		if res.LastStep != 3 {
			t.Errorf("result LastStep = %d, want 3", res.LastStep)
		}
		rows := sizePruned(t, database)
		if len(rows) != 1 || rows[0].LastStep != 3 {
			t.Errorf("audit rows = %+v, want one with last_step 3", rows)
		}
		if st := bStatus(t, database, p); st.State != BudgetStateTrimming || st.LastStep != 3 {
			t.Errorf("state = %q at step %d, want %q at step 3", st.State, st.LastStep, BudgetStateTrimming)
		}
	})
}

// --- B33 --------------------------------------------------------------------

// B33: rows whose received_at is not a timestamp survive every step.
func TestB33_RowsWithoutATimestampShapeSurviveEveryStep(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		var garbage []string
		for i, at := range []string{"", "garbage", "1999-bad"} {
			for _, k := range []struct {
				kind, src string
				syn       bool
			}{
				{"syn", addrLAN, true}, {"out", "203.0.113.90", false}, {"in", addrLAN, false},
			} {
				label := fmt.Sprintf("g%d-%s", i, k.kind)
				bSeed(t, database, bRow{label: label, src: k.src, synthetic: k.syn, raw: rawCreds, at: at})
				garbage = append(garbage, label)
			}
		}
		bSeed(t, database, bRow{label: "n-syn", src: addrLAN, synthetic: true, raw: rawCreds, at: bAt(t, "2026-05-10T10:00:00Z")})
		bSeed(t, database, bRow{label: "n-o1", src: "203.0.113.91", at: bAt(t, "2026-05-10T10:00:00Z")})
		bSeed(t, database, bRow{label: "n-o2", src: "203.0.113.91", at: bAt(t, "2026-05-10T10:01:00Z")})
		bSeed(t, database, bRow{label: "n-in", src: addrLAN, at: bAt(t, "2026-05-10T10:00:00Z")})
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		for _, l := range []string{"n-syn", "n-o1", "n-o2", "n-in"} {
			if bPresent(t, database, l) {
				t.Errorf("%s (a normal old row) was not removed", l)
			}
		}
		for _, l := range garbage {
			if !bPresent(t, database, l) {
				t.Errorf("%s (received_at without the timestamp shape) was removed", l)
			}
		}
		assertAlertStorage(t, database, "after the clean-up")
	})
}
