package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 3b: the alert disk budget and its clean-up, written from
// /tmp/49-slice3b-spec.md (rules B1 to B22) alone. The settings (B1, B2) are
// tested in cmd/birdcage, the minute timer in internal/retentionsched.
//
// Names these tests pin (the stubs are in disk_budget_stubs_for_tests.go):
//
//	RunDiskBudget(ctx, database, DiskBudgetPolicy, now) (DiskBudgetResult, error)
//	GetAlertBudgetStatus(ctx, database, DiskBudgetPolicy) (AlertBudgetStatus, error)
//	seams: diskBudgetClock, diskBudgetWorkLimit, diskBudgetBatchRead,
//	       diskBudgetBeforeDelete, diskBudgetBatchCommitted
//	table alert_source_marks(source_ip, rule 'sweep'|'repeat', marked_at)
//	table alert_prune_state: exactly one row (its columns are not pinned; the
//	      tests read it through GetAlertBudgetStatus)
//	audit alerts.size_pruned reason, JSON:
//	      {"removed":{"<step>":n,...},"before":n,"after":n,"budget":n,
//	       "last_step":n,"under_target":bool}
//	audit alerts.protected_store_warning reason, JSON: {"level":80|100,"size":n,"setting":n}
//	audit alerts.budget_exceeded: the action only
//	WARN and ERROR lines go to slog's default logger (as the age-based
//	prune's do); an ERROR for a failed batch names the step as "step N".
//
// A step here is the spec's numbering: 1 synthetic, 2 to 4 the three passes
// over outside one-off addresses, 5 sweep and repeat addresses (three passes
// inside the one step), 6 everything left that is unprotected.

// --- fixtures ---------------------------------------------------------------

func bAt(t *testing.T, s string) string {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("bad fixture time %q: %v", s, err)
	}
	return ts(tm)
}

// bRow is one alert. label becomes event_id (unique); canary is instance_id.
type bRow struct {
	label     string
	canary    string
	src       string
	service   string
	raw       string
	at        string // stored received_at text
	synthetic bool
	protected bool
	repeats   int
}

func bSeed(t *testing.T, database *db.DB, r bRow) int64 {
	t.Helper()
	if r.canary == "" {
		r.canary = "node-1"
	}
	if r.src == "" {
		r.src = "203.0.113.10"
	}
	if r.service == "" {
		r.service = "ssh"
	}
	if r.raw == "" {
		r.raw = rawNoTry
	}
	if r.repeats == 0 {
		r.repeats = 1
	}
	var last any
	if r.repeats > 1 {
		last = r.at
	}
	syn, prot := 0, 0
	if r.synthetic {
		syn = 1
	}
	if r.protected {
		prot = 1
	}
	var id int64
	err := database.QueryRow(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected, repeats, last_received_at, event_id)
		VALUES (?, ?, 22, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		r.canary, r.src, r.service, r.raw, r.at, syn, prot, r.repeats, last, r.label).Scan(&id)
	if err != nil {
		t.Fatalf("seed %s: %v", r.label, err)
	}
	return id
}

func bCost(raw string) int64 { return AlertRowOverheadBytes + int64(len(raw)) }

func bPresent(t *testing.T, database *db.DB, label string) bool {
	t.Helper()
	return count(t, database, `SELECT COUNT(*) FROM alerts WHERE event_id = ?`, label) == 1
}

// bSeedMany stores n old synthetic alerts (raw rawCreds) in one transaction,
// labelled prefix-0 .. prefix-(n-1), a millisecond apart from at.
func bSeedMany(t *testing.T, database *db.DB, n int, prefix string, at time.Time, synthetic bool) {
	t.Helper()
	ctx := context.Background()
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	syn := 0
	if synthetic {
		syn = 1
	}
	for i := 0; i < n; i++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, event_id)
			VALUES ('node-1', ?, 22, 'ssh', ?, ?, ?, ?)`, "203.0.113.200", rawCreds, ts(at.Add(time.Duration(i)*time.Millisecond)), syn, fmt.Sprintf("%s-%d", prefix, i)); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed many: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func bCounted(t *testing.T, database *db.DB) int64 {
	t.Helper()
	tot, err := AlertStorage(context.Background(), database)
	if err != nil {
		t.Fatalf("AlertStorage: %v", err)
	}
	return tot.Bytes()
}

func bRun(t *testing.T, database *db.DB, p DiskBudgetPolicy, now time.Time) DiskBudgetResult {
	t.Helper()
	res, err := RunDiskBudget(context.Background(), database, p, now)
	if err != nil {
		t.Fatalf("RunDiskBudget: %v", err)
	}
	return res
}

func bStatus(t *testing.T, database *db.DB, p DiskBudgetPolicy) AlertBudgetStatus {
	t.Helper()
	st, err := GetAlertBudgetStatus(context.Background(), database, p)
	if err != nil {
		t.Fatalf("GetAlertBudgetStatus: %v", err)
	}
	return st
}

// bRecorder records what the run reports through its seams.
type bRecorder struct {
	mu      sync.Mutex
	reads   map[int]int
	batches []bBatch
	after   func(step int, ids []int64) // called after a batch is recorded
}

type bBatch struct {
	step int
	ids  []int64
}

func recordBudget(t *testing.T) *bRecorder {
	t.Helper()
	r := &bRecorder{reads: map[int]int{}}
	diskBudgetBatchRead = func(step, rows int) {
		r.mu.Lock()
		r.reads[step] += rows
		r.mu.Unlock()
	}
	diskBudgetBatchCommitted = func(step int, ids []int64) {
		r.mu.Lock()
		r.batches = append(r.batches, bBatch{step, append([]int64(nil), ids...)})
		after := r.after
		r.mu.Unlock()
		if after != nil {
			after(step, ids)
		}
	}
	t.Cleanup(func() {
		diskBudgetBatchRead, diskBudgetBatchCommitted, diskBudgetBeforeDelete = nil, nil, nil
	})
	return r
}

// stepOf is the step that deleted id, 0 if no recorded batch did.
func (r *bRecorder) stepOf(id int64) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.batches {
		for _, x := range b.ids {
			if x == id {
				return b.step
			}
		}
	}
	return 0
}

// order is every deleted id in deletion order.
func (r *bRecorder) order() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []int64
	for _, b := range r.batches {
		out = append(out, b.ids...)
	}
	return out
}

func (r *bRecorder) readTotal() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, v := range r.reads {
		n += v
	}
	return n
}

func (r *bRecorder) reset() {
	r.mu.Lock()
	r.reads, r.batches = map[int]int{}, nil
	r.mu.Unlock()
}

func budgetLines(buf interface{ String() string }, level string) []string {
	var out []string
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level="+level) {
			out = append(out, l)
		}
	}
	return out
}

type sizePrunedDetail struct {
	Removed     map[string]int64 `json:"removed"`
	Before      int64            `json:"before"`
	After       int64            `json:"after"`
	Budget      int64            `json:"budget"`
	LastStep    int              `json:"last_step"`
	UnderTarget bool             `json:"under_target"`
	Incomplete  bool             `json:"incomplete"` // B31
}

func sizePruned(t *testing.T, database *db.DB) []sizePrunedDetail {
	t.Helper()
	var out []sizePrunedDetail
	for _, r := range keepAuditRows(t, database, AuditSizePruned) {
		var d sizePrunedDetail
		if err := json.Unmarshal([]byte(r), &d); err != nil {
			t.Fatalf("%s reason is not the pinned JSON: %v\n%s", AuditSizePruned, err, r)
		}
		out = append(out, d)
	}
	return out
}

func rawTried(n int) string {
	base := `{"logdata":{"USERNAME":"root","PASSWORD":""},"logtype":4002}`
	if n < len(base) {
		n = len(base)
	}
	return `{"logdata":{"USERNAME":"root","PASSWORD":"` + strings.Repeat("p", n-len(base)) + `"},"logtype":4002}`
}

// bFixture holds one row of every kind. Insertion order is id order.
//
//	S1  synthetic, inside address                        step 1
//	A1  one-off outside, first row of its day            step 4
//	A2  same address, nothing tried                      step 2
//	A3  same address, something tried                    step 3
//	A4  same address, nothing tried, repeats 3           step 4
//	M1  sweep address (two canaries in 5 minutes), first of day, nothing tried   step 5 (third pass)
//	M2  same address, other canary, nothing tried        step 5 (first pass)
//	M3  same address, tried                              step 5 (second pass)
//	I1  inside address, nothing tried, not protected     step 6
//	P1  inside address, tried, protected                 never
//	Y   outside, received 23h59m before now              never
type bFixture struct {
	rows  []bRow
	ids   map[string]int64
	byLbl map[string]bRow
}

func seedAllKinds(t *testing.T, database *db.DB) bFixture {
	t.Helper()
	now := keepClock(t)
	rows := []bRow{
		{label: "S1", src: addrLAN, synthetic: true, raw: rawTried(300), at: bAt(t, "2026-05-19T09:00:00Z")},
		{label: "A1", src: "203.0.113.10", raw: rawNoTry, at: bAt(t, "2026-05-20T10:00:00Z")},
		{label: "A2", src: "203.0.113.10", raw: rawNoTry, at: bAt(t, "2026-05-20T10:01:00Z")},
		{label: "A3", src: "203.0.113.10", raw: rawCreds, at: bAt(t, "2026-05-20T10:02:00Z")},
		{label: "A4", src: "203.0.113.10", raw: rawNoTry, at: bAt(t, "2026-05-20T10:03:00Z"), repeats: 3},
		{label: "M1", src: "198.51.100.20", canary: "node-1", raw: rawNoTry, at: bAt(t, "2026-05-21T10:00:00Z")},
		{label: "M2", src: "198.51.100.20", canary: "node-2", raw: rawNoTry, at: bAt(t, "2026-05-21T10:05:00Z")},
		{label: "M3", src: "198.51.100.20", canary: "node-1", raw: rawCreds, at: bAt(t, "2026-05-21T10:10:00Z")},
		{label: "I1", src: addrLAN, raw: rawNoTry, at: bAt(t, "2026-05-22T10:00:00Z")},
		{label: "P1", src: addrLAN, raw: rawCreds, protected: true, at: bAt(t, "2026-05-22T11:00:00Z")},
		{label: "Y", src: "203.0.113.77", raw: rawCreds, at: ts(now.Add(-23*time.Hour - 59*time.Minute))},
	}
	f := bFixture{rows: rows, ids: map[string]int64{}, byLbl: map[string]bRow{}}
	for _, r := range rows {
		f.ids[r.label] = bSeed(t, database, r)
		f.byLbl[r.label] = r
	}
	return f
}

// --- B3 ---------------------------------------------------------------------

// B3: a check that finds the size not over the budget reads the running total
// and does nothing else: no alerts read, no write. Addendum: on both engines;
// "no write" is seen as unchanged row versions (xmin) on Postgres.
func TestB3_UnderTheBudgetTheCheckIsOneReadAndNoWrite(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAllKinds(t, database)
		size := bCounted(t, database)
		p := DiskBudgetPolicy{MaxBytes: size + 1}
		if database.Engine == db.Postgres {
			before := budgetRowVersions(t, database)
			res, err := RunDiskBudget(context.Background(), database, p, keepClock(t))
			if err != nil {
				t.Fatalf("RunDiskBudget: %v", err)
			}
			if res.Ran {
				t.Error("the check ran a clean-up although the size is under the budget")
			}
			if after := budgetRowVersions(t, database); after != before {
				t.Errorf("the check wrote: row versions %q before, %q after", before, after)
			}
			return
		}
		traced, trace := tracedCopy(t, database)
		var before, after int64
		if err := traced.QueryRow(`SELECT total_changes()`).Scan(&before); err != nil {
			t.Fatal(err)
		}
		trace.mu.Lock()
		trace.on = true
		trace.mu.Unlock()
		res, err := RunDiskBudget(context.Background(), traced, p, keepClock(t))
		trace.mu.Lock()
		trace.on = false
		queries := trace.queries
		trace.mu.Unlock()
		if err != nil {
			t.Fatalf("RunDiskBudget: %v", err)
		}
		if res.Ran {
			t.Error("the check ran a clean-up although the size is under the budget")
		}
		if err := traced.QueryRow(`SELECT total_changes()`).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after != before {
			t.Errorf("the check wrote %d rows, want none", after-before)
		}
		storage := 0
		for _, q := range queries {
			s := strings.Join(strings.Fields(q.sql), " ")
			if regexp.MustCompile(`(?i)\balerts\b`).MatchString(s) {
				t.Errorf("the check read the alerts table: %s", s)
			}
			if regexp.MustCompile(`(?i)\balert_storage\b`).MatchString(s) {
				storage++
			}
		}
		if storage != 1 {
			t.Errorf("the check read alert_storage %d times, want exactly 1 (%d statements in all)", storage, len(queries))
		}
	})
}

// B1: a budget of 0 is off: nothing is removed whatever the size.
func TestB1_ZeroBudgetTurnsTheCleanupOff(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 50, "old", keepAgo(t, 10, 0), true)
		res := bRun(t, database, DiskBudgetPolicy{MaxBytes: 0}, keepClock(t))
		if res.Ran {
			t.Error("a budget of 0 ran a clean-up")
		}
		if n := rowCount(t, database, "alerts", "instance_id", "node-1"); n != 50 {
			t.Errorf("rows left = %d, want 50", n)
		}
	})
}

// --- B4 ---------------------------------------------------------------------

func TestB4_StopsAtNinetyPercentOfTheBudget(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeed(t, database, bRow{label: "o-first", src: "203.0.113.60", at: bAt(t, "2026-05-20T10:00:00Z")})
		bSeed(t, database, bRow{label: "o-second", src: "203.0.113.60", at: bAt(t, "2026-05-20T10:01:00Z")})
		bSeedMany(t, database, 1500, "syn", keepAgo(t, 10, 0), true)
		size := bCounted(t, database)
		budget := size - 1
		res := bRun(t, database, DiskBudgetPolicy{MaxBytes: budget}, keepClock(t))
		after := bCounted(t, database)
		if !res.Ran || !res.UnderTarget {
			t.Errorf("Ran=%v UnderTarget=%v, want both true", res.Ran, res.UnderTarget)
		}
		if float64(after) > 0.9*float64(budget) {
			t.Errorf("counted size after = %d, over 90%% of the budget %d", after, budget)
		}
		removed := int64(1500) - int64(count(t, database, `SELECT COUNT(*) FROM alerts WHERE event_id LIKE 'syn-%'`))
		needed := int64(math.Ceil((float64(size) - 0.9*float64(budget)) / float64(bCost(rawCreds))))
		if removed < needed {
			t.Errorf("removed %d synthetic rows, fewer than the %d the target needs", removed, needed)
		}
		if removed > needed+500 {
			t.Errorf("removed %d synthetic rows, more than the target needs (%d) plus one batch", removed, needed)
		}
		if removed >= 1500 {
			t.Error("the run emptied step 1 instead of stopping at 90%")
		}
		if !bPresent(t, database, "o-second") {
			t.Error("a step-2 row went although step 1 was enough")
		}
		if res.LastStep != 1 {
			t.Errorf("LastStep = %d, want 1", res.LastStep)
		}
	})
}

func TestB4_StopsAtTwentySecondsOfWorkAndCarriesOnFromTheCursor(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if diskBudgetWorkLimit != 20*time.Second {
			t.Fatalf("diskBudgetWorkLimit = %s, want 20s", diskBudgetWorkLimit)
		}
		bSeedMany(t, database, 3000, "syn", keepAgo(t, 10, 0), true)
		rec := recordBudget(t)
		start := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		var elapsed time.Duration
		old := diskBudgetClock
		diskBudgetClock = func() time.Time { return start.Add(elapsed) }
		t.Cleanup(func() { diskBudgetClock = old })
		// Every committed batch costs 11 seconds of the injected clock.
		rec.after = func(int, []int64) { elapsed += 11 * time.Second }

		p := DiskBudgetPolicy{MaxBytes: 1}
		now := keepClock(t)
		res := bRun(t, database, p, now)
		if !res.TimedOut {
			t.Error("first run: TimedOut = false after 22 seconds of injected work")
		}
		if res.Removed[1] != 1000 {
			t.Errorf("first run removed %d rows in step 1, want 1000 (two batches, then the limit)", res.Removed[1])
		}
		if left := rowCount(t, database, "alerts", "instance_id", "node-1"); left != 2000 {
			t.Errorf("rows left after the first run = %d, want 2000", left)
		}
		// Addendum: the cut run also leaves its audit row and its state.
		rows := sizePruned(t, database)
		if len(rows) != 1 || rows[0].LastStep != 1 || rows[0].Removed["1"] != 1000 || rows[0].Incomplete {
			t.Errorf("audit rows after the cut run = %+v, want one at step 1 with 1000 removed, not incomplete", rows)
		}
		if st := bStatus(t, database, p); st.State != BudgetStateTrimming || st.LastStep != 1 {
			t.Errorf("state after the cut run = %q at step %d, want %q at step 1", st.State, st.LastStep, BudgetStateTrimming)
		}
		bRun(t, database, p, now.Add(time.Minute))
		if left := rowCount(t, database, "alerts", "instance_id", "node-1"); left != 1000 {
			t.Errorf("rows left after the second run = %d, want 1000", left)
		}
		bRun(t, database, p, now.Add(2*time.Minute))
		if left := rowCount(t, database, "alerts", "instance_id", "node-1"); left != 0 {
			t.Errorf("rows left after the third run = %d, want 0", left)
		}
		if rec.reads[1] != 3000 {
			t.Errorf("step 1 read %d rows over three runs, want 3000 (carried on from the cursor, nothing read twice)", rec.reads[1])
		}
	})
}

// B4, B6 to B9 together: with a budget of 1 byte every step runs, and each row
// goes in the step the table gives it.
func TestB4_ExhaustsEveryStepInOrderAndReportsOverBudget(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := seedAllKinds(t, database)
		rec := recordBudget(t)
		now := keepClock(t)
		res := bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)

		want := map[string]int{"S1": 1, "A2": 2, "A3": 3, "A1": 4, "A4": 4, "M2": 5, "M3": 5, "M1": 5, "I1": 6}
		for label, step := range want {
			if got := rec.stepOf(f.ids[label]); got != step {
				t.Errorf("%s was removed in step %d, want %d", label, got, step)
			}
			if bPresent(t, database, label) {
				t.Errorf("%s is still stored", label)
			}
		}
		for _, label := range []string{"P1", "Y"} {
			if !bPresent(t, database, label) {
				t.Errorf("%s (protected or under 24 hours old) was removed", label)
			}
		}
		wantCounts := [7]int64{0, 1, 1, 1, 2, 3, 1}
		if res.Removed != wantCounts {
			t.Errorf("Removed by step = %v, want %v", res.Removed, wantCounts)
		}
		if res.LastStep != 6 || res.UnderTarget {
			t.Errorf("LastStep=%d UnderTarget=%v, want 6 and false", res.LastStep, res.UnderTarget)
		}
		// step 5's passes: nothing tried first, then tried, then each address's first of day.
		order := rec.order()
		pos := func(label string) int {
			for i, id := range order {
				if id == f.ids[label] {
					return i
				}
			}
			return -1
		}
		if pos("M2") >= pos("M3") || pos("M3") >= pos("M1") {
			t.Errorf("step 5 removed in the order M2=%d M3=%d M1=%d, want the three passes M2, M3, M1", pos("M2"), pos("M3"), pos("M1"))
		}
		if st := bStatus(t, database, DiskBudgetPolicy{MaxBytes: 1}); st.State != BudgetStateOver || st.LastStep != 6 {
			t.Errorf("status = %q at step %d, want %q at step 6", st.State, st.LastStep, BudgetStateOver)
		}
		assertAlertStorage(t, database, "after the clean-up")
	})
}

// --- B5 ---------------------------------------------------------------------

func TestB5_YoungAndProtectedRowsSurviveEveryStep(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		young := ts(now.Add(-23*time.Hour - 59*time.Minute))
		old := ts(now.Add(-30 * time.Hour))
		bSeed(t, database, bRow{label: "y-syn", src: addrLAN, synthetic: true, raw: rawCreds, at: young})
		bSeed(t, database, bRow{label: "y-out-untried", src: "203.0.113.31", at: young})
		bSeed(t, database, bRow{label: "y-out-tried", src: "203.0.113.31", raw: rawCreds, at: young})
		bSeed(t, database, bRow{label: "y-inside", src: addrLAN, at: young})
		bSeed(t, database, bRow{label: "p-out", src: "203.0.113.32", at: old, protected: true})
		bSeed(t, database, bRow{label: "p-syn", src: addrLAN, synthetic: true, at: old, protected: true})
		bSeed(t, database, bRow{label: "p-inside", src: addrLAN, raw: rawCreds, at: old, protected: true})
		bSeed(t, database, bRow{label: "just-old", src: addrLAN, synthetic: true, raw: rawCreds, at: ts(now.Add(-24*time.Hour - time.Minute))})
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
		for _, l := range []string{"y-syn", "y-out-untried", "y-out-tried", "y-inside", "p-out", "p-syn", "p-inside"} {
			if !bPresent(t, database, l) {
				t.Errorf("%s was removed with the budget at 1 byte", l)
			}
		}
		if bPresent(t, database, "just-old") {
			t.Error("a row 24 hours and a minute old was not removed")
		}
	})
}

// B5, the seam: a row that becomes protected, or young, between the read and
// the DELETE survives, because both conditions are in the DELETE itself.
func TestB5_ChangedBetweenReadAndDeleteSurvives(t *testing.T) {
	for _, change := range []string{"protected", "young"} {
		change := change
		t.Run(change, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				now := keepClock(t)
				var ids []int64
				for i := 0; i < 6; i++ {
					ids = append(ids, bSeed(t, database, bRow{label: fmt.Sprintf("s%d", i), src: addrLAN, synthetic: true, raw: rawCreds, at: ts(now.Add(-time.Duration(40-i) * time.Hour))}))
				}
				victim := ids[2]
				fired := false
				recordBudget(t)
				diskBudgetBeforeDelete = func(tx db.Conn, step int, batch []int64) {
					if fired {
						return
					}
					fired = true
					var err error
					if change == "protected" {
						_, err = tx.ExecContext(context.Background(), `UPDATE alerts SET protected = 1 WHERE id = ?`, victim)
					} else {
						_, err = tx.ExecContext(context.Background(), `UPDATE alerts SET received_at = ? WHERE id = ?`, ts(now.Add(-time.Hour)), victim)
					}
					if err != nil {
						t.Errorf("change between read and delete: %v", err)
					}
				}
				bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
				if !fired {
					t.Fatal("diskBudgetBeforeDelete was never called")
				}
				if !bPresent(t, database, "s2") {
					t.Errorf("a row that became %s between the read and the delete was removed", change)
				}
				for _, l := range []string{"s0", "s1", "s3", "s4", "s5"} {
					if bPresent(t, database, l) {
						t.Errorf("%s was not removed", l)
					}
				}
				assertAlertStorage(t, database, "after a guarded delete")
			})
		})
	}
}

// --- B6 to B9 ---------------------------------------------------------------

// One database holding one row of every kind, cleaned up one step at a time by
// lowering the budget: after each step exactly the rows the table says are gone.
func TestB6to9_OneStepAtATimeByLoweringTheBudget(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := seedAllKinds(t, database)
		now := keepClock(t)
		stages := []struct {
			step  int
			gone  []string
			state string
		}{
			{1, []string{"S1"}, BudgetStateTrimming},
			{2, []string{"A2"}, BudgetStateTrimming},
			{3, []string{"A3"}, BudgetStateTrimming},
			{4, []string{"A1", "A4"}, BudgetStateKeepNotHeld},
			{5, []string{"M2", "M3", "M1"}, BudgetStateKeepNotHeld},
			{6, []string{"I1"}, BudgetStateKeepNotHeld},
		}
		gone := map[string]bool{}
		sizeAfter := func() int64 {
			var n int64
			for _, r := range f.rows {
				if !gone[r.label] && !r.protected {
					n += bCost(r.raw)
				}
			}
			return n
		}
		prev := sizeAfter()
		if got := bCounted(t, database); got != prev {
			t.Fatalf("fixture sizes: counted %d, worked out %d", got, prev)
		}
		for i, st := range stages {
			for _, l := range st.gone {
				gone[l] = true
			}
			next := sizeAfter()
			// The smallest budget at which 90% of it holds what is left after
			// this step (plus a margin for rounding), and which is still
			// under what is stored before it.
			budget := int64(math.Ceil(float64(next)/0.9)) + 2
			if budget >= prev {
				t.Fatalf("fixture: step %d cannot be isolated, budget %d >= size before %d", st.step, budget, prev)
			}
			p := DiskBudgetPolicy{MaxBytes: budget}
			// Stages are 10 seconds apart so Y (23h59m old at now) stays
			// under 24 hours old through the last stage.
			res := bRun(t, database, p, now.Add(time.Duration(i)*10*time.Second))
			for _, r := range f.rows {
				if want := !gone[r.label] || r.protected; bPresent(t, database, r.label) != want {
					t.Errorf("after step %d: %s present = %v, want %v", st.step, r.label, !want, want)
				}
			}
			if res.LastStep != st.step || !res.UnderTarget {
				t.Errorf("after step %d: LastStep=%d UnderTarget=%v", st.step, res.LastStep, res.UnderTarget)
			}
			if res.Removed[st.step] != int64(len(st.gone)) {
				t.Errorf("after step %d: Removed[%d] = %d, want %d", st.step, st.step, res.Removed[st.step], len(st.gone))
			}
			if s := bStatus(t, database, p); s.State != st.state || s.LastStep != st.step {
				t.Errorf("after step %d: state %q last step %d, want %q and %d", st.step, s.State, s.LastStep, st.state, st.step)
			}
			prev = next
		}
	})
}

// B10: "inside" is isInside with the ranges in force when the row is judged.
func TestB10_InsideUsesTheRangesInForce(t *testing.T) {
	for _, withRange := range []bool{true, false} {
		withRange := withRange
		t.Run(fmt.Sprintf("range=%v", withRange), func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				a := bSeed(t, database, bRow{label: "r1", src: "198.51.100.9", at: bAt(t, "2026-05-20T10:00:00Z")})
				b := bSeed(t, database, bRow{label: "r2", src: "198.51.100.9", at: bAt(t, "2026-05-20T10:01:00Z")})
				rec := recordBudget(t)
				p := DiskBudgetPolicy{MaxBytes: 1}
				if withRange {
					p.InternalRanges = mustRanges(t, "198.51.100.0/24")
				}
				bRun(t, database, p, keepClock(t))
				wantA, wantB := 4, 2
				if withRange {
					wantA, wantB = 6, 6
				}
				if got := rec.stepOf(a); got != wantA {
					t.Errorf("first row removed in step %d, want %d", got, wantA)
				}
				if got := rec.stepOf(b); got != wantB {
					t.Errorf("second row removed in step %d, want %d", got, wantB)
				}
			})
		})
	}
}

// B10: tried and not tried, per service fixture, exactly as triedForFound says,
// and a detail line that does not decode counts as tried.
func TestB10_TriedAndNotTriedPerService(t *testing.T) {
	fixtures := []struct {
		name    string
		service string
		raw     string
		want    int // step of the second row of the day
	}{
		{"ssh credentials", "ssh", rawCreds, 3},
		{"ssh bare connect", "ssh", rawNoTry, 2},
		{"ssh undecodable", "ssh", rawUndecodable, 3},
		{"redis command", "redis", rawRedisCmd, 3},
		{"http path", "http", `{"logdata":{"PATH":"/admin"},"logtype":3000}`, 3},
		{"http no path", "http", `{"logdata":{"HOSTNAME":"x"},"logtype":3000}`, 2},
		{"smb empty share", "smb", `{"logdata":{"SHARENAME":""},"logtype":5000}`, 2},
		{"rdp username", "rdp", `{"logdata":{"USERNAME":"admin"},"logtype":14001}`, 3},
		{"tftp filename", "tftp", `{"logdata":{"FILENAME":"x.bin","OPCODE":"READ","MODE":"octet"},"logtype":11001}`, 3},
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		second := map[string]int64{}
		for i, fx := range fixtures {
			_, found := triedForFound(fx.service, fx.raw)
			tried := found || extractLogData(fx.raw) == nil
			if (fx.want == 3) != tried {
				t.Fatalf("fixture %q: triedForFound says tried=%v, the table says step %d", fx.name, tried, fx.want)
			}
			src := fmt.Sprintf("203.0.113.%d", 100+i)
			bSeed(t, database, bRow{label: fmt.Sprintf("first-%d", i), src: src, service: fx.service, raw: rawNoTry, at: bAt(t, "2026-05-20T10:00:00Z")})
			second[fx.name] = bSeed(t, database, bRow{label: fmt.Sprintf("second-%d", i), src: src, service: fx.service, raw: fx.raw, at: bAt(t, "2026-05-20T10:01:00Z")})
		}
		rec := recordBudget(t)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		for _, fx := range fixtures {
			if got := rec.stepOf(second[fx.name]); got != fx.want {
				t.Errorf("%s: removed in step %d, want %d", fx.name, got, fx.want)
			}
		}
	})
}

// --- B11 --------------------------------------------------------------------

func markRule(t *testing.T, database *db.DB, src string) (string, bool) {
	t.Helper()
	var rule string
	err := database.QueryRow(`SELECT rule FROM alert_source_marks WHERE source_ip = ?`, src).Scan(&rule)
	if err != nil {
		return "", false
	}
	return rule, true
}

func TestB11_AFloodOfOneCanaryInOneDayIsNotMarked(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		src := "203.0.113.40"
		ids := map[string]int64{}
		for i := 0; i < 30; i++ {
			l := fmt.Sprintf("f%d", i)
			ids[l] = bSeed(t, database, bRow{label: l, src: src, at: bAt(t, fmt.Sprintf("2026-05-20T10:00:%02dZ", i))})
		}
		ids["fold"] = bSeed(t, database, bRow{label: "fold", src: src, at: bAt(t, "2026-05-20T10:01:00Z"), repeats: 40})
		rec := recordBudget(t)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		for l, id := range ids {
			if step := rec.stepOf(id); step < 2 || step > 4 {
				t.Errorf("%s of a flooding address was removed in step %d, want 2 to 4", l, step)
			}
		}
		if rule, ok := markRule(t, database, src); ok {
			t.Errorf("a one-canary, one-day flood was marked %q", rule)
		}
	})
}

func TestB11_SweepAndThreeDayRepeatAreMarkedOthersAreNot(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ids := map[string]int64{}
		// sweep: two canaries 5 minutes apart
		ids["sw1"] = bSeed(t, database, bRow{label: "sw1", src: "198.51.100.31", canary: "node-1", at: bAt(t, "2026-05-20T10:00:00Z")})
		ids["sw2"] = bSeed(t, database, bRow{label: "sw2", src: "198.51.100.31", canary: "node-2", at: bAt(t, "2026-05-20T10:05:00Z")})
		// repeat: one canary on three UTC days
		ids["rp1"] = bSeed(t, database, bRow{label: "rp1", src: "198.51.100.32", at: bAt(t, "2026-05-18T10:00:00Z")})
		ids["rp2"] = bSeed(t, database, bRow{label: "rp2", src: "198.51.100.32", at: bAt(t, "2026-05-19T10:00:00Z")})
		ids["rp3"] = bSeed(t, database, bRow{label: "rp3", src: "198.51.100.32", at: bAt(t, "2026-05-20T10:00:00Z")})
		// two canaries 16 minutes apart: not a sweep
		ids["ns1"] = bSeed(t, database, bRow{label: "ns1", src: "198.51.100.33", canary: "node-1", at: bAt(t, "2026-05-20T10:00:00Z")})
		ids["ns2"] = bSeed(t, database, bRow{label: "ns2", src: "198.51.100.33", canary: "node-2", at: bAt(t, "2026-05-20T10:16:00Z")})
		// one canary on two days: not a repeat
		ids["nr1"] = bSeed(t, database, bRow{label: "nr1", src: "198.51.100.34", at: bAt(t, "2026-05-19T10:00:00Z")})
		ids["nr2"] = bSeed(t, database, bRow{label: "nr2", src: "198.51.100.34", at: bAt(t, "2026-05-20T10:00:00Z")})
		rec := recordBudget(t)
		// The marks are read while the run is working, after the first batch.
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		for _, l := range []string{"sw1", "sw2", "rp1", "rp2", "rp3"} {
			if step := rec.stepOf(ids[l]); step != 5 {
				t.Errorf("%s (sweep or repeat address) removed in step %d, want 5", l, step)
			}
		}
		for _, l := range []string{"ns1", "ns2", "nr1", "nr2"} {
			if step := rec.stepOf(ids[l]); step < 2 || step > 4 {
				t.Errorf("%s (one-off address) removed in step %d, want 2 to 4", l, step)
			}
		}
		if rule, ok := markRule(t, database, "198.51.100.31"); !ok || rule != "sweep" {
			t.Errorf("sweep address mark = %q (stored %v), want %q", rule, ok, "sweep")
		}
		if rule, ok := markRule(t, database, "198.51.100.32"); !ok || rule != "repeat" {
			t.Errorf("repeat address mark = %q (stored %v), want %q", rule, ok, "repeat")
		}
		for _, src := range []string{"198.51.100.33", "198.51.100.34"} {
			if rule, ok := markRule(t, database, src); ok {
				t.Errorf("%s was marked %q", src, rule)
			}
		}
		var at string
		if err := database.QueryRow(`SELECT marked_at FROM alert_source_marks WHERE source_ip = ?`, "198.51.100.31").Scan(&at); err != nil || at == "" {
			t.Errorf("a mark carries when it was made: %q, %v", at, err)
		}
	})
}

// B11: a mark is never removed, so rows the address sends later still go in
// step 5, after the rows that earned the mark are gone.
func TestB11_AMarkSurvivesTheDeletionOfTheRowsThatEarnedIt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeed(t, database, bRow{label: "sw1", src: "198.51.100.31", canary: "node-1", at: bAt(t, "2026-05-20T10:00:00Z")})
		bSeed(t, database, bRow{label: "sw2", src: "198.51.100.31", canary: "node-2", at: bAt(t, "2026-05-20T10:05:00Z")})
		rec := recordBudget(t)
		now := keepClock(t)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
		if bPresent(t, database, "sw1") || bPresent(t, database, "sw2") {
			t.Fatal("the rows that earned the mark were not removed")
		}
		if rule, ok := markRule(t, database, "198.51.100.31"); !ok || rule != "sweep" {
			t.Fatalf("mark after deleting its rows = %q (stored %v), want sweep", rule, ok)
		}

		// Later, old enough, from the marked address and from a one-off address.
		bSeed(t, database, bRow{label: "m-late0", src: "198.51.100.31", at: bAt(t, "2026-05-25T10:00:00Z")})
		m := bSeed(t, database, bRow{label: "m-late", src: "198.51.100.31", at: bAt(t, "2026-05-25T10:01:00Z")})
		bSeed(t, database, bRow{label: "x-late0", src: "203.0.113.41", at: bAt(t, "2026-05-25T10:00:00Z")})
		x := bSeed(t, database, bRow{label: "x-late", src: "203.0.113.41", at: bAt(t, "2026-05-25T10:01:00Z")})
		rec.reset()
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now.Add(time.Minute))
		if got := rec.stepOf(m); got != 5 {
			t.Errorf("a later row of the marked address removed in step %d, want 5", got)
		}
		if got := rec.stepOf(x); got != 2 {
			t.Errorf("a later row of a one-off address removed in step %d, want 2", got)
		}
	})
}

// B11: an address is judged before any of its rows is considered, from every
// row it has stored, including rows too young to be removed.
func TestB11_AnAddressIsJudgedFromAllItsRowsYoungOnesIncluded(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		src := "198.51.100.35"
		m0 := bSeed(t, database, bRow{label: "m0", src: src, canary: "node-1", at: ts(now.Add(-30 * time.Hour))})
		m1 := bSeed(t, database, bRow{label: "m1", src: src, canary: "node-1", at: ts(now.Add(-24*time.Hour - 5*time.Minute))})
		bSeed(t, database, bRow{label: "m2", src: src, canary: "node-2", at: ts(now.Add(-24*time.Hour + 5*time.Minute))}) // young
		rec := recordBudget(t)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
		if !bPresent(t, database, "m2") {
			t.Fatal("the young row was removed")
		}
		for l, id := range map[string]int64{"m0": m0, "m1": m1} {
			if got := rec.stepOf(id); got != 5 {
				t.Errorf("%s removed in step %d, want 5: its address sweeps with a young row", l, got)
			}
		}
	})
}

// --- B12 --------------------------------------------------------------------

func TestB12_FirstRowOfTheDayIsTheLowestIdOfTheUTCDay(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		src := "203.0.113.50"
		ids := map[string]int64{}
		// One canary per UTC day, so no canary is on three days (B11 repeat)
		// and the address stays a one-off: steps 2 and 4 apply.
		ids["prev-day"] = bSeed(t, database, bRow{label: "prev-day", src: src, canary: "node-1", at: bAt(t, "2026-05-19T23:59:59Z")})
		ids["tie1"] = bSeed(t, database, bRow{label: "tie1", src: src, canary: "node-2", at: bAt(t, "2026-05-20T10:00:00Z")})
		ids["tie2"] = bSeed(t, database, bRow{label: "tie2", src: src, canary: "node-2", at: bAt(t, "2026-05-20T10:00:00Z")})
		ids["next-day"] = bSeed(t, database, bRow{label: "next-day", src: src, canary: "node-3", at: bAt(t, "2026-05-21T00:00:01Z")})
		// Lower id but later time: the id decides, not the time.
		ids["late-low-id"] = bSeed(t, database, bRow{label: "late-low-id", src: src, canary: "node-4", at: bAt(t, "2026-05-22T10:05:00Z")})
		ids["early-high-id"] = bSeed(t, database, bRow{label: "early-high-id", src: src, canary: "node-4", at: bAt(t, "2026-05-22T10:00:00Z")})
		rec := recordBudget(t)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		want := map[string]int{"prev-day": 4, "tie1": 4, "tie2": 2, "next-day": 4, "late-low-id": 4, "early-high-id": 2}
		for l, step := range want {
			if got := rec.stepOf(ids[l]); got != step {
				t.Errorf("%s removed in step %d, want %d", l, got, step)
			}
		}
	})
}

// --- B13 --------------------------------------------------------------------

func TestB13_ASecondRunWithNothingNewReadsNoAlertRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAllKinds(t, database)
		rec := recordBudget(t)
		now := keepClock(t)
		p := DiskBudgetPolicy{MaxBytes: 1}
		bRun(t, database, p, now)
		first := rec.readTotal()
		if first == 0 {
			t.Fatal("the first run read nothing")
		}
		for step, n := range rec.reads {
			if n > 11 {
				t.Errorf("step %d read %d rows, more than the 11 stored", step, n)
			}
		}
		rec.reset()
		// Runs are 20 seconds apart so the fixture's Y row (23h59m old at
		// now) stays under 24 hours old and only N is new to the third run.
		res := bRun(t, database, p, now.Add(20*time.Second))
		if !res.Ran {
			t.Fatal("the second run did not start although the size is still over the budget")
		}
		if n := rec.readTotal(); n != 0 {
			t.Errorf("the second run read %d alert rows, want none", n)
		}

		// A new old row is read once per step, not more.
		bSeed(t, database, bRow{label: "N", src: "203.0.113.66", at: bAt(t, "2026-05-28T10:00:00Z")})
		rec.reset()
		bRun(t, database, p, now.Add(40*time.Second))
		for step, n := range rec.reads {
			if n > 1 {
				t.Errorf("step %d read the one new row %d times", step, n)
			}
		}
		if rec.readTotal() == 0 {
			t.Error("the run did not read the new row")
		}
		if bPresent(t, database, "N") {
			t.Error("the new old row was not removed")
		}
	})
}

// --- B14 --------------------------------------------------------------------

func TestB14_BatchesOfAtMost500AndIngestIsNotBlocked(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		rec := recordBudget(t)
		inserted := false
		var insertErr error
		rec.after = func(int, []int64) {
			if inserted {
				return
			}
			inserted = true
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, insertErr = InsertAlertIfNew(ctx, database, AlertInsert{
				InstanceID: "meanwhile", SourceIP: "203.0.113.77", DestPort: 22, Service: "ssh", Raw: rawCreds,
				ReceivedAt: keepClock(t), EventID: "during-budget-run",
			})
		}
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		if insertErr != nil {
			t.Fatalf("an alert inserted between batches failed: %v", insertErr)
		}
		rec.mu.Lock()
		defer rec.mu.Unlock()
		total := 0
		for _, b := range rec.batches {
			if len(b.ids) > 500 {
				t.Errorf("a batch deleted %d rows, want at most 500", len(b.ids))
			}
			total += len(b.ids)
		}
		if total != 1200 || len(rec.batches) < 3 {
			t.Errorf("%d rows in %d batches, want 1200 in at least 3", total, len(rec.batches))
		}
		if !bPresent(t, database, "during-budget-run") {
			t.Error("the alert inserted during the run was not kept")
		}
	})
}

// --- B15 --------------------------------------------------------------------

func TestB15_OneAuditRowCarriesTheRunsFigures(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAllKinds(t, database)
		before := bCounted(t, database)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		rows := sizePruned(t, database)
		if len(rows) != 1 {
			t.Fatalf("%d %s rows, want exactly 1 for a run over six steps", len(rows), AuditSizePruned)
		}
		d := rows[0]
		wantRemoved := map[string]int64{"1": 1, "2": 1, "3": 1, "4": 2, "5": 3, "6": 1}
		for step, n := range wantRemoved {
			if d.Removed[step] != n {
				t.Errorf("removed in step %s = %d, want %d", step, d.Removed[step], n)
			}
		}
		if d.Before != before || d.After != bCounted(t, database) || d.Budget != 1 {
			t.Errorf("before/after/budget = %d/%d/%d, want %d/%d/1", d.Before, d.After, d.Budget, before, bCounted(t, database))
		}
		if d.LastStep != 6 || d.UnderTarget {
			t.Errorf("last_step=%d under_target=%v, want 6 and false", d.LastStep, d.UnderTarget)
		}
	})
}

func TestB15_UnderTargetIsReportedAndNoRunNoRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		// Nothing removable: only a young row, over a 1-byte budget.
		bSeed(t, database, bRow{label: "young", src: "203.0.113.9", raw: rawCreds, at: ts(now.Add(-time.Hour))})
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
		if n := len(keepAuditRows(t, database, AuditSizePruned)); n != 0 {
			t.Errorf("a run that removed nothing wrote %d %s rows", n, AuditSizePruned)
		}
		// Under the budget: no run, no row.
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1 << 30}, now.Add(time.Minute))
		if n := len(keepAuditRows(t, database, AuditSizePruned)); n != 0 {
			t.Errorf("a check with nothing to do wrote %d %s rows", n, AuditSizePruned)
		}

		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		size := bCounted(t, database)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: size / 2}, now.Add(2*time.Minute))
		rows := sizePruned(t, database)
		if len(rows) != 1 || !rows[0].UnderTarget || rows[0].LastStep != 1 || rows[0].Budget != size/2 {
			t.Fatalf("audit rows = %+v, want one at step 1, under target, budget %d", rows, size/2)
		}
	})
}

// B15: the audit row is written in the same transaction as the last batch.
func TestB15_TheAuditRowCommitsWithTheLastBatch(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		size0 := bCounted(t, database)
		remove := failStatements(t, database, "audit_log", "INSERT")
		removed := false
		defer func() {
			if !removed {
				remove()
			}
		}()
		// A budget of 100 rows: batches of 500 and 500 leave 200 rows, still over
		// 90%; the third batch (200 rows) reaches the target and is the last.
		p := DiskBudgetPolicy{MaxBytes: 100 * bCost(rawCreds)}
		_, err := RunDiskBudget(context.Background(), database, p, keepClock(t))
		if err == nil {
			t.Fatal("RunDiskBudget = nil error although its audit row could not be written")
		}
		if left := rowCount(t, database, "alerts", "instance_id", "node-1"); left != 200 {
			t.Errorf("rows left = %d, want 200: the last batch (200 rows) must roll back with its audit row, the two before it stay", left)
		}
		// Addendum (B30): the 1,000 rows that went are in the ledger, not lost.
		if got, _ := ledgerOf(t, database); got["1"] != 1000 || len(got) != 1 {
			t.Errorf("ledger after the failed last batch = %v, want step 1 = 1000", got)
		}
		remove()
		removed = true
		bRun(t, database, p, keepClock(t).Add(time.Minute))
		rows := sizePruned(t, database)
		if len(rows) != 1 || rows[0].Removed["1"] != 1200 || rows[0].Before != size0 {
			t.Errorf("audit rows after the next check = %+v, want one with step 1 = 1200 and before = %d", rows, size0)
		}
		if got, _ := ledgerOf(t, database); len(got) != 0 {
			t.Errorf("ledger after the row was written = %v, want empty", got)
		}
	})
}

// --- B16 --------------------------------------------------------------------

func TestB16_StateIsStoredInOneRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 100, "syn", keepAgo(t, 10, 0), true)
		now := keepClock(t)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
		if n := count(t, database, `SELECT COUNT(*) FROM alert_prune_state`); n != 1 {
			t.Errorf("alert_prune_state has %d rows, want exactly 1", n)
		}
		st := bStatus(t, database, DiskBudgetPolicy{MaxBytes: 1})
		if !st.LastRunAt.Equal(now) || st.LastStep != 1 {
			t.Errorf("last run %v step %d, want %v and 1", st.LastRunAt, st.LastStep, now)
		}
	})
}

func TestB16_TrimmingGoesBackToOkAtTheFirstCheckAfter24HoursWithNoRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		size := bCounted(t, database)
		p := DiskBudgetPolicy{MaxBytes: size / 2}
		start := keepClock(t)
		bRun(t, database, p, start)
		if st := bStatus(t, database, p); st.State != BudgetStateTrimming {
			t.Fatalf("state after the run = %q, want %q", st.State, BudgetStateTrimming)
		}
		for _, d := range []time.Duration{time.Minute, 23 * time.Hour} {
			res := bRun(t, database, p, start.Add(d))
			if res.Ran {
				t.Fatalf("a check at +%s ran a clean-up although the size is under the budget", d)
			}
			if st := bStatus(t, database, p); st.State != BudgetStateTrimming {
				t.Errorf("state at +%s = %q, want it still %q", d, st.State, BudgetStateTrimming)
			}
		}
		bRun(t, database, p, start.Add(24*time.Hour+time.Minute))
		if st := bStatus(t, database, p); st.State != BudgetStateOK {
			t.Errorf("state 24 hours after the last run = %q, want %q", st.State, BudgetStateOK)
		}
	})
}

func TestB16_OverBudgetGoesBackToOkOnceTheSizeIsUnderForADay(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		bSeed(t, database, bRow{label: "young", src: "203.0.113.9", raw: rawCreds, at: ts(now.Add(-time.Hour))})
		over := DiskBudgetPolicy{MaxBytes: 1}
		bRun(t, database, over, now)
		if st := bStatus(t, database, over); st.State != BudgetStateOver {
			t.Fatalf("state = %q, want %q", st.State, BudgetStateOver)
		}
		roomy := DiskBudgetPolicy{MaxBytes: 1 << 30}
		bRun(t, database, roomy, now.Add(time.Hour))
		if st := bStatus(t, database, roomy); st.State != BudgetStateOver {
			t.Errorf("state an hour after = %q, want it still %q", st.State, BudgetStateOver)
		}
		bRun(t, database, roomy, now.Add(25*time.Hour))
		if st := bStatus(t, database, roomy); st.State != BudgetStateOK {
			t.Errorf("state 25 hours after = %q, want %q", st.State, BudgetStateOK)
		}
	})
}

// --- B17 --------------------------------------------------------------------

func TestB17_OverBudgetWarnsAndRecordsOnceThenOncePerDayWritingNeverStops(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		logs := captureDefaultLog(t)
		now := keepClock(t)
		// Received an hour before the last run (+25h), so the rows are under
		// 24 hours old at every run and nothing is ever removable.
		for i := 0; i < 3; i++ {
			bSeed(t, database, bRow{label: fmt.Sprintf("y%d", i), src: "203.0.113.9", raw: rawCreds, at: ts(now.Add(24 * time.Hour))})
		}
		p := DiskBudgetPolicy{MaxBytes: 1}
		steps := []struct {
			at        time.Duration
			wantWarn  int
			wantAudit int
		}{
			{0, 1, 1},
			{time.Minute, 0, 1},
			{23 * time.Hour, 0, 1},
			{24*time.Hour + time.Minute, 1, 2},
			{25 * time.Hour, 0, 2},
		}
		for _, s := range steps {
			logs.Reset()
			bRun(t, database, p, now.Add(s.at))
			if got := len(budgetLines(logs, "WARN")); got != s.wantWarn {
				t.Errorf("at +%s: %d WARN lines, want %d; log:\n%s", s.at, got, s.wantWarn, logs.String())
			}
			if got := len(keepAuditRows(t, database, AuditBudgetExceeded)); got != s.wantAudit {
				t.Errorf("at +%s: %d %s rows, want %d", s.at, got, AuditBudgetExceeded, s.wantAudit)
			}
		}
		if n := rowCount(t, database, "alerts", "source_ip", "203.0.113.9"); n != 3 {
			t.Errorf("rows left = %d, want 3: nothing removable, nothing removed", n)
		}
		if st := bStatus(t, database, p); st.State != BudgetStateOver {
			t.Errorf("state = %q, want %q", st.State, BudgetStateOver)
		}
	})
}

// --- B18 --------------------------------------------------------------------

type protectedWarning struct {
	Level   int   `json:"level"`
	Size    int64 `json:"size"`
	Setting int64 `json:"setting"`
}

func seedProtectedUpTo(t *testing.T, database *db.DB, label string, atLeast int64) {
	t.Helper()
	for i := 0; ; i++ {
		tot, err := AlertStorage(context.Background(), database)
		if err != nil {
			t.Fatal(err)
		}
		if tot.ProtectedBytes() >= atLeast {
			return
		}
		bSeed(t, database, bRow{label: fmt.Sprintf("%s-%d", label, i), src: addrLAN, raw: rawCreds, protected: true, at: bAt(t, "2026-05-10T10:00:00Z")})
	}
}

func warnings(t *testing.T, database *db.DB) []protectedWarning {
	t.Helper()
	var out []protectedWarning
	for _, r := range keepAuditRows(t, database, AuditProtectedStoreWarning) {
		var w protectedWarning
		if err := json.Unmarshal([]byte(r), &w); err != nil {
			t.Fatalf("%s reason is not the pinned JSON: %v\n%s", AuditProtectedStoreWarning, err, r)
		}
		out = append(out, w)
	}
	return out
}

func TestB18_ProtectedStoreWarnsAt80And100PercentThenDailyAndRemovesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		logs := captureDefaultLog(t)
		now := keepClock(t)
		const setting = 10000
		p := DiskBudgetPolicy{MaxBytes: 1 << 40, ProtectedMaxBytes: setting}

		seedProtectedUpTo(t, database, "p1", 7000)
		bRun(t, database, p, now)
		if n := len(warnings(t, database)); n != 0 || len(budgetLines(logs, "WARN")) != 0 {
			t.Fatalf("below 80%%: %d audit rows, %d WARN lines, want none", n, len(budgetLines(logs, "WARN")))
		}

		seedProtectedUpTo(t, database, "p2", 8000)
		tot, _ := AlertStorage(context.Background(), database)
		if tot.ProtectedBytes() >= setting {
			t.Fatal("fixture: jumped past 100%")
		}
		logs.Reset()
		bRun(t, database, p, now.Add(time.Minute))
		ws := warnings(t, database)
		if len(ws) != 1 || ws[0].Level != 80 || ws[0].Size != tot.ProtectedBytes() || ws[0].Setting != setting {
			t.Fatalf("after reaching 80%%: warnings = %+v, want one {80 %d %d}", ws, tot.ProtectedBytes(), setting)
		}
		warn := budgetLines(logs, "WARN")
		if len(warn) != 1 {
			t.Fatalf("%d WARN lines at 80%%, want 1; log:\n%s", len(warn), logs.String())
		}
		if strings.Contains(strings.ToLower(warn[0]+keepAuditRows(t, database, AuditProtectedStoreWarning)[0]), "delete") {
			t.Errorf("the warning tells the operator to delete protected alerts: %s", warn[0])
		}
		if st := bStatus(t, database, p); st.ProtectedLevel != 80 {
			t.Errorf("status ProtectedLevel = %d, want 80", st.ProtectedLevel)
		}

		bRun(t, database, p, now.Add(2*time.Minute))
		if n := len(warnings(t, database)); n != 1 {
			t.Errorf("a second check the same day wrote a warning: %d rows, want 1", n)
		}

		seedProtectedUpTo(t, database, "p3", setting)
		bRun(t, database, p, now.Add(3*time.Minute))
		ws = warnings(t, database)
		if len(ws) != 2 || ws[1].Level != 100 {
			t.Fatalf("after reaching 100%%: warnings = %+v, want a second one at level 100", ws)
		}
		if st := bStatus(t, database, p); st.ProtectedLevel != 100 {
			t.Errorf("status ProtectedLevel = %d, want 100", st.ProtectedLevel)
		}

		bRun(t, database, p, now.Add(25*time.Hour))
		if n := len(warnings(t, database)); n != 3 {
			t.Errorf("a day later the warning was not repeated: %d rows, want 3", n)
		}
		after, _ := AlertStorage(context.Background(), database)
		if after.ProtectedRows != tot.ProtectedRows+int64(count(t, database, `SELECT COUNT(*) FROM alerts WHERE event_id LIKE 'p3-%'`)) {
			t.Error("protected alerts were removed")
		}
		if n := len(keepAuditRows(t, database, AuditSizePruned)); n != 0 {
			t.Errorf("a protected-store warning wrote %d %s rows", n, AuditSizePruned)
		}
	})
}

func TestB18_ASettingOfZeroTurnsTheWarningsOff(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		logs := captureDefaultLog(t)
		seedProtectedUpTo(t, database, "p", 20000)
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1 << 40, ProtectedMaxBytes: 0}, keepClock(t))
		if n := len(warnings(t, database)); n != 0 || len(budgetLines(logs, "WARN")) != 0 {
			t.Errorf("setting 0: %d audit rows and %d WARN lines, want none", n, len(budgetLines(logs, "WARN")))
		}
	})
}

// --- B19 --------------------------------------------------------------------

func TestB19_OneCallReturnsTheStateTheTotalsAndBothSettings(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		seedProtectedUpTo(t, database, "p", 8000)
		size := bCounted(t, database)
		p := DiskBudgetPolicy{MaxBytes: size / 2, ProtectedMaxBytes: 10000}
		res := bRun(t, database, p, now)
		st := bStatus(t, database, p)
		tot, _ := AlertStorage(context.Background(), database)
		want := AlertBudgetStatus{
			Totals: tot, MaxBytes: size / 2, ProtectedMaxBytes: 10000,
			State: BudgetStateTrimming, LastRunAt: now, LastStep: 1, ProtectedLevel: 80,
			// C8: the episode this run opened.
			EpisodeStartedAt: now, EpisodeRemoved: resRemoved(res), EpisodeMaxStep: res.LastStep,
		}
		if !st.EpisodeStartedAt.Equal(now) {
			t.Errorf("EpisodeStartedAt = %v, want %v", st.EpisodeStartedAt, now)
		}
		st.EpisodeStartedAt, want.EpisodeStartedAt = time.Time{}, time.Time{}
		if !st.LastRunAt.Equal(want.LastRunAt) {
			t.Errorf("LastRunAt = %v, want %v", st.LastRunAt, want.LastRunAt)
		}
		st.LastRunAt, want.LastRunAt = time.Time{}, time.Time{}
		if !reflect.DeepEqual(st, want) {
			t.Errorf("status = %+v, want %+v", st, want)
		}
	})
}

// --- B20 --------------------------------------------------------------------

func TestB20_AFailureInTheSecondBatchLeavesNoHalfBatchAndTheNextRunResumes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		setStatementLimit(t, 10*time.Minute) // not about the limit: a slow host must not fail the read (#312)
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		rec := recordBudget(t)
		var remove func()
		rec.after = func(int, []int64) {
			if remove == nil {
				remove = failStatements(t, database, "alerts", "DELETE")
			}
		}
		p := DiskBudgetPolicy{MaxBytes: 1}
		_, err := RunDiskBudget(context.Background(), database, p, keepClock(t))
		if err == nil {
			t.Fatal("RunDiskBudget = nil error although the second batch failed")
		}
		if !regexp.MustCompile(`(?i)step[ =:]*1\b`).MatchString(err.Error()) {
			t.Errorf("error %q does not name the step (want \"step 1\")", err)
		}
		if remove == nil {
			t.Fatal("the first batch never committed")
		}
		if left := rowCount(t, database, "alerts", "instance_id", "node-1"); left != 700 {
			t.Errorf("rows left after the failure = %d, want 700 (the first batch of 500 gone, the second not at all)", left)
		}
		assertAlertStorage(t, database, "after a failed batch")
		remove()
		// Addendum (B31): the failed run still leaves one incomplete row that
		// accounts for the first batch, and an empty ledger.
		rows := sizePruned(t, database)
		if len(rows) != 1 || !rows[0].Incomplete || rows[0].Removed["1"] != 500 {
			t.Errorf("audit rows after the failed run = %+v, want one incomplete row with step 1 = 500", rows)
		}
		if got, _ := ledgerOf(t, database); len(got) != 0 {
			t.Errorf("ledger after the failed run = %v, want empty", got)
		}

		rec.after = nil
		rec.reset()
		res := bRun(t, database, p, keepClock(t).Add(time.Minute))
		if left := rowCount(t, database, "alerts", "instance_id", "node-1"); left != 0 {
			t.Errorf("rows left after the resumed run = %d, want 0", left)
		}
		if res.Removed[1] != 700 {
			t.Errorf("the resumed run removed %d rows, want 700", res.Removed[1])
		}
		var accounted int64
		for _, d := range sizePruned(t, database) {
			accounted += d.Removed["1"]
		}
		if accounted != 1200 {
			t.Errorf("audit rows account for %d removed rows after the resumed run, want 1200", accounted)
		}
		if rec.reads[1] != 700 {
			t.Errorf("the resumed run read %d rows in step 1, want 700: the failed batch must not have moved the cursor", rec.reads[1])
		}
	})
}

func TestB20_AKillLeavesNoHalfBatchAndTheNextRunCarriesOn(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		bSeedMany(t, database, 1200, "syn", keepAgo(t, 10, 0), true)
		ctx, kill := context.WithCancel(context.Background())
		defer kill()
		rec := recordBudget(t)
		rec.after = func(int, []int64) { kill() }
		p := DiskBudgetPolicy{MaxBytes: 1}
		if _, err := RunDiskBudget(ctx, database, p, keepClock(t)); err == nil {
			t.Fatal("RunDiskBudget = nil error after its context was cancelled mid-run")
		}
		left := rowCount(t, database, "alerts", "instance_id", "node-1")
		if left == 1200 || left == 0 || (1200-left)%500 != 0 {
			t.Fatalf("rows left = %d: want some whole batches of 500 removed and not all", left)
		}
		// Addendum (B31): after the cancelled context one closing attempt, with a
		// context that is not cancelled, writes the incomplete row.
		rows := sizePruned(t, database)
		if len(rows) != 1 || !rows[0].Incomplete || rows[0].Removed["1"] != int64(1200-left) {
			t.Errorf("audit rows after the kill = %+v, want one incomplete row with step 1 = %d", rows, 1200-left)
		}
		if got, _ := ledgerOf(t, database); len(got) != 0 {
			t.Errorf("ledger after the kill = %v, want empty", got)
		}
		rec.after = nil
		rec.reset()
		bRun(t, database, p, keepClock(t).Add(time.Minute))
		if n := rowCount(t, database, "alerts", "instance_id", "node-1"); n != 0 {
			t.Errorf("rows left after the next run = %d, want 0", n)
		}
		if rec.reads[1] != left {
			t.Errorf("the next run read %d rows in step 1, want %d: it must carry on from the stored cursor", rec.reads[1], left)
		}
	})
}

// --- B21 --------------------------------------------------------------------

// After a run, counts, visitor kinds and the trace are those of a database
// that never held the removed rows (extends acceptance 10 of 2026-11-27).
func TestB21_StatsVisitorsAndTraceMatchADatabaseOfOnlyTheSurvivors(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		ranges := mustRanges(t, "")
		// Survivors first, so their ids match a database that never held the rest.
		bSeed(t, database, bRow{label: "k-young-1", src: "203.0.113.9", raw: rawCreds, at: ts(now.Add(-2 * time.Hour))})
		bSeed(t, database, bRow{label: "k-young-2", src: "198.51.100.20", canary: "node-2", raw: rawNoTry, at: ts(now.Add(-90 * time.Minute))})
		bSeed(t, database, bRow{label: "k-prot", src: addrLAN, raw: rawCreds, protected: true, at: bAt(t, "2026-05-22T11:00:00Z")})
		snap := func() (Stats, []Visitor, Trace) {
			stats, err := GetStats(context.Background(), database, now)
			if err != nil {
				t.Fatalf("GetStats: %v", err)
			}
			vs, err := ListVisitors(context.Background(), database, now, VisitorFilter{Since: now.AddDate(0, 0, -400), Until: now, Limit: 100}, ranges)
			if err != nil {
				t.Fatalf("ListVisitors: %v", err)
			}
			tr, err := ListTrace(context.Background(), database, now, "7d", 7*24*time.Hour, ranges, "v0")
			if err != nil {
				t.Fatalf("ListTrace: %v", err)
			}
			return stats, vs, tr
		}
		wantStats, wantVisitors, wantTrace := snap()
		if wantStats.Total == 0 {
			t.Fatal("precondition: the survivors should count")
		}
		// Rows the clean-up removes, from addresses that would change every view,
		// including a sweep that shares an address with a survivor.
		bSeed(t, database, bRow{label: "g-syn", src: addrLAN, synthetic: true, raw: rawCreds, at: bAt(t, "2026-05-19T09:00:00Z")})
		bSeed(t, database, bRow{label: "g-1", src: "198.51.100.20", canary: "node-1", at: bAt(t, "2026-05-30T10:00:00Z")})
		bSeed(t, database, bRow{label: "g-2", src: "198.51.100.20", canary: "node-2", at: bAt(t, "2026-05-30T10:05:00Z")})
		for i := 0; i < 10; i++ {
			bSeed(t, database, bRow{label: fmt.Sprintf("g-o%d", i), src: fmt.Sprintf("198.51.100.%d", 100+i), at: bAt(t, "2026-05-29T10:00:00Z")})
			bSeed(t, database, bRow{label: fmt.Sprintf("g-p%d", i), src: fmt.Sprintf("198.51.100.%d", 100+i), raw: rawCreds, at: bAt(t, "2026-05-29T10:01:00Z")})
		}
		bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, now)
		for _, l := range []string{"g-syn", "g-1", "g-2", "g-o0", "g-p9"} {
			if bPresent(t, database, l) {
				t.Fatalf("%s was not removed", l)
			}
		}
		gotStats, gotVisitors, gotTrace := snap()
		if !reflect.DeepEqual(gotStats, wantStats) {
			t.Errorf("GetStats after the clean-up = %+v, want %+v", gotStats, wantStats)
		}
		if !reflect.DeepEqual(gotVisitors, wantVisitors) {
			t.Errorf("ListVisitors after the clean-up = %+v, want %+v", gotVisitors, wantVisitors)
		}
		if !reflect.DeepEqual(gotTrace, wantTrace) {
			t.Errorf("ListTrace after the clean-up = %+v, want %+v", gotTrace, wantTrace)
		}
	})
}

// --- B22 --------------------------------------------------------------------

// Two server processes on one Postgres may both run: no row is counted twice
// in the total, no error surfaces, and the audit rows account for every row.
func TestB22_TwoRunsAtOnceCountNoRowTwiceAndTheAuditRowsAccountForEveryRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.Postgres {
			t.Skip("two processes share one database only on Postgres")
		}
		const n = 3000
		bSeedMany(t, database, n, "syn", keepAgo(t, 10, 0), true)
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
		left := rowCount(t, database, "alerts", "instance_id", "node-1")
		if left != 0 {
			t.Errorf("rows left = %d, want 0", left)
		}
		var accounted int64
		for _, d := range sizePruned(t, database) {
			for _, v := range d.Removed {
				accounted += v
			}
		}
		if accounted != n-int64(left) {
			t.Errorf("audit rows account for %d removed rows, want %d", accounted, n-left)
		}
		before, after, err := RecountAlertStorage(context.Background(), database)
		if err != nil {
			t.Fatal(err)
		}
		if before != after {
			t.Errorf("running total %+v differs from a fresh count %+v: a row was counted twice or missed", before, after)
		}
	})
}

// --- real space (SQLite) ----------------------------------------------------

func fileBytes(t *testing.T, database *db.DB) int64 {
	t.Helper()
	var pages, size int64
	if err := database.QueryRow(`PRAGMA page_count`).Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRow(`PRAGMA page_size`).Scan(&size); err != nil {
		t.Fatal(err)
	}
	return pages * size
}

// Fill, let the clean-up bring the counted size under the budget, fill again by
// the amount it removed: the database file grows by less than a fifth, because
// the space inside it is reused. The repository has no slow-test convention;
// -short skips this one.
func TestRealSpace_SpaceFreedByTheCleanupIsReusedOnSQLite(t *testing.T) {
	if raceEnabled {
		t.Skip("slow real-disk test; run without -race by the test:go CI job (#49, owner 126a)")
	}
	if testing.Short() {
		t.Skip("fills a SQLite file with tens of thousands of rows")
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("the file is SQLite's")
		}
		const n = 20000
		bSeedMany(t, database, n, "fill1", keepAgo(t, 10, 0), true)
		peak := fileBytes(t, database)
		size := bCounted(t, database)
		p := DiskBudgetPolicy{MaxBytes: size / 2}
		start := keepClock(t)
		for i := 0; i < 20; i++ {
			if res := bRun(t, database, p, start.Add(time.Duration(i)*time.Minute)); !res.Ran {
				break
			}
		}
		after := bCounted(t, database)
		if float64(after) > 0.9*float64(p.MaxBytes) {
			t.Fatalf("the clean-up left %d counted bytes, over 90%% of the budget %d", after, p.MaxBytes)
		}
		removed := int(int64(n) - int64(count(t, database, `SELECT COUNT(*) FROM alerts`)))
		if removed < n/3 {
			t.Fatalf("only %d rows removed", removed)
		}
		bSeedMany(t, database, removed, "fill2", keepAgo(t, 9, 0), true)
		grown := fileBytes(t, database)
		if float64(grown) > 1.2*float64(peak) {
			t.Errorf("the file grew from %d to %d bytes (+%.0f%%) after refilling what the clean-up freed, want under +20%%",
				peak, grown, 100*float64(grown-peak)/float64(peak))
		}
	})
}
