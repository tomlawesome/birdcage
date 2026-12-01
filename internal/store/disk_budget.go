package store

// Issue #49 slice 3b: the alert disk budget and its clean-up (ADR-0022,
// design rev 4).
//
// Standard patterns: high and low watermarks (a run starts when the counted
// size is over the budget and stops at 90% of it, as journald and
// Elasticsearch disk watermarks do); priority-tiered retention (the least
// valuable rows go first, in the six steps below); batched deletes in short
// transactions with a stored keyset cursor (the age-based clean-up's shape,
// with the cursor kept between runs); a summary table kept by triggers (the
// running total this reads, slice 3a).
//
// The steps, oldest first within a step, each exhausted before the next:
//
//	1 synthetic rows
//	2 outside one-off addresses: nothing tried, except each address's first
//	  row of each UTC day and rows carrying a count
//	3 the same, where something was tried
//	4 what steps 2 and 3 left
//	5 outside addresses marked sweep or repeat, in the same three passes
//	6 every unprotected row left (inside addresses, rows earlier steps passed)
//
// Nothing received in the last 24 hours and nothing protected is ever
// removed; both conditions are in every DELETE statement itself.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Audit actions the clean-up writes (B15, B17, B18).
const (
	AuditSizePruned            = "alerts.size_pruned"
	AuditBudgetExceeded        = "alerts.budget_exceeded"
	AuditProtectedStoreWarning = "alerts.protected_store_warning"
)

// The four states of alert_prune_state (B16).
const (
	BudgetStateOK          = "ok"
	BudgetStateTrimming    = "trimming"
	BudgetStateKeepNotHeld = "keep period not held"
	BudgetStateOver        = "over budget"
)

const (
	settingAlertsMaxBytes          = "BIRDCAGE_ALERTS_MAX_BYTES"
	settingAlertsProtectedMaxBytes = "BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES"

	// budgetRepeatEvery is how long a state or a warning stands before it is
	// repeated, or reset to ok.
	budgetRepeatEvery = 24 * time.Hour
	// budgetMinAge is how old a row must be to be touched at all (B5).
	budgetMinAge = 24 * time.Hour
	// budgetTriggeredBy is the audit rows' actor.
	budgetTriggeredBy = "disk_budget"
	// budgetLockKey is the Postgres advisory lock that makes the batches of
	// two server processes take turns (B22).
	budgetLockKey int64 = 0x4249524443414745
)

// DiskBudgetPolicy is the settings one check needs. MaxBytes 0 turns the
// budget off; ProtectedMaxBytes 0 turns the protected-store warnings off.
type DiskBudgetPolicy struct {
	MaxBytes          int64
	ProtectedMaxBytes int64
	InternalRanges    []*net.IPNet
}

// DiskBudgetResult is what one check did. Removed is indexed by step, 1 to 6
// (index 0 unused). Before and After are the counted size (AlertStorageTotals.Bytes)
// when the run began and ended. Ran is false when the check found the size not
// over the budget (or the budget off) and did nothing. TimedOut is true when
// the run stopped at the work limit with work left. UnderTarget is true when
// the run ended at or under 90% of the budget.
type DiskBudgetResult struct {
	Ran         bool
	Removed     [7]int64
	Before      int64
	After       int64
	LastStep    int
	UnderTarget bool
	TimedOut    bool
}

// AlertBudgetStatus is everything slice 3c's route shows (B19). ProtectedLevel
// is 0, 80 or 100. LastRunAt is the zero time before the first run.
type AlertBudgetStatus struct {
	Totals            AlertStorageTotals
	MaxBytes          int64
	ProtectedMaxBytes int64
	State             string
	LastRunAt         time.Time
	LastStep          int
	ProtectedLevel    int
}

// Seams. The run calls them as described; production leaves them nil or at
// the defaults shown.
var (
	// diskBudgetClock measures how long a run has worked (B4); production time.Now.
	diskBudgetClock = time.Now
	// diskBudgetWorkLimit is how long one run may work (B4).
	diskBudgetWorkLimit = 20 * time.Second
	// diskBudgetBatchRead is called after each batch read, with the step and
	// how many alert rows the read returned (B13).
	diskBudgetBatchRead func(step, rows int)
	// diskBudgetBeforeDelete is called inside a batch's transaction after the
	// read and before the DELETE, with the ids the DELETE is about to name (B5).
	diskBudgetBeforeDelete func(tx db.Conn, step int, ids []int64)
	// diskBudgetBatchCommitted is called after a batch's transaction commits
	// and it deleted at least one row, with the step and the ids deleted, in
	// deletion order (B6 to B9, B14, B20).
	diskBudgetBatchCommitted func(step int, ids []int64)
)

type budgetGroup int

const (
	groupAll    budgetGroup = iota // steps 1 and 6: no judging
	groupOneOff                    // steps 2 to 4: outside, not marked
	groupMarked                    // step 5: outside, marked
)

// budgetStage is one keyset walk: a step, or one of the three passes of a
// step. Each has its own stored cursor.
type budgetStage struct {
	key   string // alert_prune_cursors.step
	step  int
	group budgetGroup
	pass  int // 1 nothing tried, 2 tried, 3 what is left; 0 for steps 1 and 6
}

var budgetStages = []budgetStage{
	{"1", 1, groupAll, 0},
	{"2", 2, groupOneOff, 1},
	{"3", 3, groupOneOff, 2},
	{"4", 4, groupOneOff, 3},
	{"5a", 5, groupMarked, 1},
	{"5b", 5, groupMarked, 2},
	{"5c", 5, groupMarked, 3},
	{"6", 6, groupAll, 0},
}

// budgetStored is the running total and the one state row, read together.
type budgetStored struct {
	totals          AlertStorageTotals
	state           string
	lastRunAt       string
	lastStep        int
	lastExceededAt  string
	protectedLevel  int
	lastProtectedAt string
}

// readBudget reads the running total and the state row in one statement.
func readBudget(ctx context.Context, q db.Conn) (budgetStored, error) {
	var s budgetStored
	err := q.QueryRowContext(ctx, `
		SELECT s.rows, s.raw_bytes, s.protected_rows, s.protected_raw_bytes,
		       p.state, p.last_run_at, p.last_step, p.last_exceeded_at, p.protected_level, p.last_protected_at
		FROM alert_storage s CROSS JOIN alert_prune_state p
		WHERE s.id = 1 AND p.id = 1`,
	).Scan(&s.totals.Rows, &s.totals.RawBytes, &s.totals.ProtectedRows, &s.totals.ProtectedRawBytes,
		&s.state, &s.lastRunAt, &s.lastStep, &s.lastExceededAt, &s.protectedLevel, &s.lastProtectedAt)
	if err != nil {
		return budgetStored{}, fmt.Errorf("read alert budget state: %w", err)
	}
	return s, nil
}

// GetAlertBudgetStatus reads the stored state, the totals and echoes the two
// settings from p, in one call (B19).
func GetAlertBudgetStatus(ctx context.Context, database *db.DB, p DiskBudgetPolicy) (AlertBudgetStatus, error) {
	s, err := readBudget(ctx, database)
	if err != nil {
		return AlertBudgetStatus{}, err
	}
	at, _ := parseBudgetTime(s.lastRunAt)
	return AlertBudgetStatus{
		Totals: s.totals, MaxBytes: p.MaxBytes, ProtectedMaxBytes: p.ProtectedMaxBytes,
		State: s.state, LastRunAt: at, LastStep: s.lastStep, ProtectedLevel: s.protectedLevel,
	}, nil
}

func parseBudgetTime(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func formatBudgetTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// budgetDue reports whether at least a day has passed since the stored time
// (never, or unreadable, counts as due).
func budgetDue(stored string, now time.Time) bool {
	t, ok := parseBudgetTime(stored)
	return !ok || now.Sub(t) >= budgetRepeatEvery
}

// budgetTarget is 90% of the budget, rounded down, without overflow.
func budgetTarget(budget int64) int64 { return budget/10*9 + (budget%10)*9/10 }

// RunDiskBudget is the once-a-minute check and, when the size is over the
// budget, the clean-up run (B3 to B20). now is the clock for the 24-hour rule,
// the stored times and the daily repeats. Safe to call from two processes (B22).
func RunDiskBudget(ctx context.Context, database *db.DB, p DiskBudgetPolicy, now time.Time) (DiskBudgetResult, error) {
	var res DiskBudgetResult
	if now.IsZero() {
		return res, errors.New("store: RunDiskBudget: now is zero; callers must set it")
	}
	now = now.UTC()
	st, err := readBudget(ctx, database)
	if err != nil {
		return res, fmt.Errorf("disk budget: %w", err)
	}
	size := st.totals.Bytes()
	res.Before, res.After = size, size

	if p.MaxBytes > 0 && size > p.MaxBytes {
		r := &budgetRun{
			database: database, p: p, now: now, target: budgetTarget(p.MaxBytes),
			res: &res, judged: map[string]bool{},
			cutoff: now.Add(-budgetMinAge).Truncate(time.Second).Format("2006-01-02T15:04:05"),
		}
		res.Ran = true
		if err := r.run(ctx); err != nil {
			return res, err
		}
	} else if err := settleToOK(ctx, database, st, now); err != nil {
		return res, fmt.Errorf("disk budget: %w", err)
	}
	if err := checkProtectedStore(ctx, database, p, st, now); err != nil {
		return res, fmt.Errorf("disk budget: %w", err)
	}
	return res, nil
}

// settleToOK writes "ok" at the first check that finds the size under the
// budget with no run needed for 24 hours (B16). It writes only when the
// state changes, and only if no other process changed it first.
func settleToOK(ctx context.Context, database *db.DB, st budgetStored, now time.Time) error {
	if st.state == BudgetStateOK || !budgetDue(st.lastRunAt, now) {
		return nil
	}
	_, err := database.ExecContext(ctx,
		`UPDATE alert_prune_state SET state = ? WHERE id = 1 AND state = ? AND last_run_at = ?`,
		BudgetStateOK, st.state, st.lastRunAt)
	if err != nil {
		return fmt.Errorf("reset alert budget state: %w", err)
	}
	return nil
}

// protectedLevelFor is 0, 80 or 100: how far the protected store has got
// into its own size setting.
func protectedLevelFor(size, setting int64) int {
	switch {
	case setting <= 0:
		return 0
	case size >= setting:
		return 100
	case size > (1<<62)/10 || size*10 >= setting*8:
		return 80
	}
	return 0
}

// checkProtectedStore is B18: at 80% of the protected size setting, and again
// at 100%, one WARN line and one audit row, repeated once a day while it
// holds; the level is kept in the state row. Nothing is removed. The change
// is made only if the row is as this check read it, so two processes do not
// both write.
func checkProtectedStore(ctx context.Context, database *db.DB, p DiskBudgetPolicy, st budgetStored, now time.Time) error {
	size := st.totals.ProtectedBytes()
	level := protectedLevelFor(size, p.ProtectedMaxBytes)
	warn := level > st.protectedLevel || (level > 0 && level == st.protectedLevel && budgetDue(st.lastProtectedAt, now))
	if !warn && level == st.protectedLevel {
		return nil
	}
	at := st.lastProtectedAt
	if warn {
		at = formatBudgetTime(now)
	}
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin protected store check: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE alert_prune_state SET protected_level = ?, last_protected_at = ?
		 WHERE id = 1 AND protected_level = ? AND last_protected_at = ?`,
		level, at, st.protectedLevel, st.lastProtectedAt)
	if err != nil {
		return fmt.Errorf("write protected store level: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err // another process wrote first
	}
	if warn {
		reason, _ := json.Marshal(struct {
			Level   int   `json:"level"`
			Size    int64 `json:"size"`
			Setting int64 `json:"setting"`
		}{level, size, p.ProtectedMaxBytes})
		if _, err := audit.Append(ctx, tx, audit.Entry{
			Action: AuditProtectedStoreWarning, Target: "alerts", Reason: string(reason),
			TriggeredBy: budgetTriggeredBy, CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("record %s: %w", AuditProtectedStoreWarning, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit protected store check: %w", err)
	}
	if warn {
		slog.Warn(fmt.Sprintf("protected alerts hold %d%% or more of their size setting; none are removed", level),
			"level", level, "counted_bytes", size, "setting_bytes", p.ProtectedMaxBytes,
			"setting", settingAlertsProtectedMaxBytes)
	}
	return nil
}

// budgetRun is one clean-up run.
type budgetRun struct {
	database *db.DB
	p        DiskBudgetPolicy
	now      time.Time
	target   int64
	cutoff   string // received_at must sort before this text
	res      *DiskBudgetResult
	start    time.Time
	// judged remembers, for this run, which addresses are marked.
	judged map[string]bool
}

type budgetRow struct {
	id         int64
	receivedAt string
	src        string
	instance   string
	service    string
	raw        string
	repeats    int64
	hasEarlier bool
}

type budgetOutcome struct {
	read    int
	deleted []int64
	final   bool
}

func (r *budgetRun) run(ctx context.Context) error {
	r.start = diskBudgetClock()
	for i, stg := range budgetStages {
		for {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("disk budget step %d: %w", stg.step, err)
			}
			if diskBudgetClock().Sub(r.start) >= diskBudgetWorkLimit {
				return r.closeTimedOut(ctx, stg.step)
			}
			out, err := r.batch(ctx, stg, i == len(budgetStages)-1)
			if err != nil {
				return fmt.Errorf("disk budget step %d: %w", stg.step, err)
			}
			if out.final {
				return nil
			}
			if out.read < retentionBatch {
				break
			}
		}
	}
	return nil // not reached: the last stage's short read is always final
}

// lock makes the batches of two processes on one Postgres take turns.
func (r *budgetRun) lock(ctx context.Context, tx *db.Tx) error {
	if r.database.Engine != db.Postgres {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, budgetLockKey); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	return nil
}

func (r *budgetRun) readCursor(ctx context.Context, tx *db.Tx, key string) (at string, id int64, err error) {
	err = tx.QueryRowContext(ctx, `SELECT last_received_at, last_id FROM alert_prune_cursors WHERE step = ?`, key).Scan(&at, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, fmt.Errorf("read cursor: %w", err)
	}
	return at, id, nil
}

func (r *budgetRun) readRows(ctx context.Context, tx *db.Tx, stg budgetStage, curAt string, curID int64) ([]budgetRow, error) {
	raw, earlier := `'' AS raw`, `0`
	if stg.group != groupAll {
		raw = `a.raw`
		earlier = `CASE WHEN EXISTS (SELECT 1 FROM alerts b WHERE b.source_ip = a.source_ip AND b.id < a.id
			AND substr(b.received_at, 1, 10) = substr(a.received_at, 1, 10)) THEN 1 ELSE 0 END`
	}
	filter := ``
	switch {
	case stg.step == 1:
		filter = ` AND a.synthetic = 1`
	case stg.group == groupOneOff:
		filter = ` AND a.synthetic = 0`
	case stg.group == groupMarked:
		filter = ` AND a.synthetic = 0 AND a.source_ip IN (SELECT source_ip FROM alert_source_marks)`
	}
	rs, err := tx.QueryContext(ctx, `
		SELECT a.id, a.received_at, a.source_ip, a.instance_id, a.service, `+raw+`, a.repeats, `+earlier+`
		FROM alerts a
		WHERE a.protected = 0 AND a.received_at < ?`+filter+`
		  AND (a.received_at > ? OR (a.received_at = ? AND a.id > ?))
		ORDER BY a.received_at, a.id LIMIT ?`,
		r.cutoff, curAt, curAt, curID, retentionBatch)
	if err != nil {
		return nil, fmt.Errorf("read alerts: %w", err)
	}
	var rows []budgetRow
	for rs.Next() {
		var row budgetRow
		var earlierN int
		if err := rs.Scan(&row.id, &row.receivedAt, &row.src, &row.instance, &row.service, &row.raw, &row.repeats, &earlierN); err != nil {
			_ = rs.Close()
			return nil, fmt.Errorf("scan alert: %w", err)
		}
		row.hasEarlier = earlierN != 0
		rows = append(rows, row)
	}
	if err := rs.Err(); err != nil {
		_ = rs.Close()
		return nil, fmt.Errorf("iterate alerts: %w", err)
	}
	if err := rs.Close(); err != nil {
		return nil, fmt.Errorf("close alerts: %w", err)
	}
	return rows, nil
}

// budgetTried is B10: exactly what triedForFound says for the row, with a
// detail line that does not decode counted as tried.
func budgetTried(service, raw string) bool {
	if _, found := triedForFound(service, raw); found {
		return true
	}
	return extractLogData(raw) == nil
}

// ensureMarks judges every address in ips that this run has not yet judged,
// before any of its rows is considered (B11), and stores a mark for each
// sweep or repeat. Marks are never removed.
func (r *budgetRun) ensureMarks(ctx context.Context, tx *db.Tx, ips []string) error {
	var todo []string
	for _, ip := range ips {
		if _, ok := r.judged[ip]; !ok {
			todo = append(todo, ip)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	args := make([]any, len(todo))
	for i, ip := range todo {
		args[i] = ip
	}
	rs, err := tx.QueryContext(ctx, `SELECT source_ip FROM alert_source_marks WHERE source_ip IN (`+placeholders(len(todo))+`)`, args...)
	if err != nil {
		return fmt.Errorf("read marks: %w", err)
	}
	for rs.Next() {
		var ip string
		if err := rs.Scan(&ip); err != nil {
			_ = rs.Close()
			return fmt.Errorf("scan mark: %w", err)
		}
		r.judged[ip] = true
	}
	if err := rs.Err(); err != nil {
		_ = rs.Close()
		return fmt.Errorf("iterate marks: %w", err)
	}
	if err := rs.Close(); err != nil {
		return fmt.Errorf("close marks: %w", err)
	}
	for _, ip := range todo {
		if r.judged[ip] {
			continue
		}
		rule, err := r.judgeAddress(ctx, tx, ip)
		if err != nil {
			return err
		}
		if rule != "" {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO alert_source_marks (source_ip, rule, marked_at) VALUES (?, ?, ?) ON CONFLICT (source_ip) DO NOTHING`,
				ip, rule, formatBudgetTime(r.now)); err != nil {
				return fmt.Errorf("store mark: %w", err)
			}
		}
		r.judged[ip] = rule != ""
	}
	return nil
}

// judgeAddress decides sweep or repeat from every row the address has stored
// (young and protected ones too), with the functions the visitor list uses.
// A burst alone marks nothing.
func (r *budgetRun) judgeAddress(ctx context.Context, tx *db.Tx, ip string) (string, error) {
	rs, err := tx.QueryContext(ctx, `SELECT instance_id, received_at FROM alerts WHERE source_ip = ?`, ip)
	if err != nil {
		return "", fmt.Errorf("read hits of %s: %w", ip, err)
	}
	var hits []hitPoint
	for rs.Next() {
		var inst, at string
		if err := rs.Scan(&inst, &at); err != nil {
			_ = rs.Close()
			return "", fmt.Errorf("scan hit: %w", err)
		}
		if t, err := stamp(at); err == nil {
			hits = append(hits, hitPoint{At: t, CanaryID: inst})
		}
	}
	if err := rs.Err(); err != nil {
		_ = rs.Close()
		return "", fmt.Errorf("iterate hits: %w", err)
	}
	if err := rs.Close(); err != nil {
		return "", fmt.Errorf("close hits: %w", err)
	}
	switch {
	case isSweep(hits):
		return "sweep", nil
	case isRepeat(hits):
		return "repeat", nil
	}
	return "", nil
}

// pick chooses, in read order, the rows of this batch the stage takes.
func (r *budgetRun) pick(ctx context.Context, tx *db.Tx, stg budgetStage, rows []budgetRow) ([]int64, error) {
	if stg.group == groupAll {
		ids := make([]int64, len(rows))
		for i, row := range rows {
			ids[i] = row.id
		}
		return ids, nil
	}
	var outside []string
	seen := map[string]bool{}
	for _, row := range rows {
		if !isInside(row.src, r.p.InternalRanges) && !seen[row.src] {
			seen[row.src] = true
			outside = append(outside, row.src)
		}
	}
	if err := r.ensureMarks(ctx, tx, outside); err != nil {
		return nil, err
	}
	var ids []int64
	for _, row := range rows {
		if isInside(row.src, r.p.InternalRanges) {
			continue
		}
		if r.judged[row.src] != (stg.group == groupMarked) {
			continue
		}
		// Passes 1 and 2 leave each address's first row of each UTC day (B12:
		// no other stored row of it that day with a lower id) and every row
		// that stands for a count.
		leave := !row.hasEarlier || row.repeats > 1
		switch stg.pass {
		case 1:
			if leave || budgetTried(row.service, row.raw) {
				continue
			}
		case 2:
			if leave || !budgetTried(row.service, row.raw) {
				continue
			}
		}
		ids = append(ids, row.id)
	}
	return ids, nil
}

// batch is one transaction: read up to 500 rows past the stage's cursor,
// delete the ones the stage takes, move the cursor and, when this is the
// run's last transaction, write the audit row and the state. Counts and the
// hook move only after the commit.
func (r *budgetRun) batch(ctx context.Context, stg budgetStage, lastStage bool) (budgetOutcome, error) {
	var out budgetOutcome
	tx, err := r.database.Begin(ctx)
	if err != nil {
		return out, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.lock(ctx, tx); err != nil {
		return out, err
	}
	curAt, curID, err := r.readCursor(ctx, tx, stg.key)
	if err != nil {
		return out, err
	}
	rows, err := r.readRows(ctx, tx, stg, curAt, curID)
	if err != nil {
		return out, err
	}
	out.read = len(rows)
	if diskBudgetBatchRead != nil {
		diskBudgetBatchRead(stg.step, len(rows))
	}
	ids, err := r.pick(ctx, tx, stg, rows)
	if err != nil {
		return out, err
	}
	if len(ids) > 0 {
		if diskBudgetBeforeDelete != nil {
			diskBudgetBeforeDelete(tx, stg.step, append([]int64(nil), ids...))
		}
		args := make([]any, 0, len(ids)+1)
		for _, id := range ids {
			args = append(args, id)
		}
		args = append(args, r.cutoff)
		// The guards are part of the delete itself: a protected row, or one
		// received in the last 24 hours, is never removed, whatever the read
		// above saw (B5).
		rs, err := tx.QueryContext(ctx,
			`DELETE FROM alerts WHERE id IN (`+placeholders(len(ids))+`) AND protected = 0 AND received_at < ? RETURNING id`, args...)
		if err != nil {
			return out, fmt.Errorf("delete: %w", err)
		}
		gone := map[int64]bool{}
		for rs.Next() {
			var id int64
			if err := rs.Scan(&id); err != nil {
				_ = rs.Close()
				return out, fmt.Errorf("scan deleted id: %w", err)
			}
			gone[id] = true
		}
		if err := rs.Err(); err != nil {
			_ = rs.Close()
			return out, fmt.Errorf("iterate deleted ids: %w", err)
		}
		if err := rs.Close(); err != nil {
			return out, fmt.Errorf("close deleted ids: %w", err)
		}
		for _, id := range ids {
			if gone[id] {
				out.deleted = append(out.deleted, id)
			}
		}
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO alert_prune_cursors (step, last_received_at, last_id) VALUES (?, ?, ?)
			ON CONFLICT (step) DO UPDATE SET last_received_at = EXCLUDED.last_received_at, last_id = EXCLUDED.last_id`,
			stg.key, last.receivedAt, last.id); err != nil {
			return out, fmt.Errorf("move cursor: %w", err)
		}
	}

	var totals AlertStorageTotals
	if err := tx.QueryRowContext(ctx,
		`SELECT rows, raw_bytes, protected_rows, protected_raw_bytes FROM alert_storage WHERE id = 1`,
	).Scan(&totals.Rows, &totals.RawBytes, &totals.ProtectedRows, &totals.ProtectedRawBytes); err != nil {
		return out, fmt.Errorf("read size: %w", err)
	}
	after := totals.Bytes()
	under := after <= r.target
	exhausted := lastStage && len(rows) < retentionBatch
	out.final = under || exhausted
	removed := r.res.Removed
	removed[stg.step] += int64(len(out.deleted))
	var fin budgetFinish
	if out.final {
		fin, err = r.finish(ctx, tx, removed, after, stg.step, under, exhausted)
		if err != nil {
			return out, err
		}
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("commit: %w", err)
	}

	r.res.Removed = removed
	r.res.After = after
	r.res.LastStep = stg.step
	r.res.UnderTarget = under
	if len(out.deleted) > 0 && diskBudgetBatchCommitted != nil {
		diskBudgetBatchCommitted(stg.step, out.deleted)
	}
	fin.log()
	return out, nil
}

// closeTimedOut ends a run that reached its work limit with work left: one
// last small transaction writes the audit row and the state.
func (r *budgetRun) closeTimedOut(ctx context.Context, step int) error {
	st, err := readBudget(ctx, r.database)
	if err != nil {
		return fmt.Errorf("disk budget step %d: %w", step, err)
	}
	tx, err := r.database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("disk budget step %d: begin: %w", step, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.lock(ctx, tx); err != nil {
		return fmt.Errorf("disk budget step %d: %w", step, err)
	}
	after := st.totals.Bytes()
	under := after <= r.target
	fin, err := r.finish(ctx, tx, r.res.Removed, after, step, under, false)
	if err != nil {
		return fmt.Errorf("disk budget step %d: %w", step, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("disk budget step %d: commit: %w", step, err)
	}
	r.res.After = after
	r.res.LastStep = step
	r.res.UnderTarget = under
	r.res.TimedOut = true
	fin.log()
	return nil
}

// budgetFinish is what a run's last transaction decided, to be logged once
// that transaction has committed.
type budgetFinish struct {
	warnOver bool
	after    int64
	budget   int64
}

func (f budgetFinish) log() {
	if f.warnOver {
		slog.Warn("alert disk budget exceeded: every clean-up step is exhausted and the counted size is still over the budget; alerts are still being stored",
			"counted_bytes", f.after, "budget_bytes", f.budget, "setting", settingAlertsMaxBytes)
	}
}

// finish is the run's closing writes, in the transaction of its last batch
// (B15 to B17): the audit row when the run removed anything, the state row,
// and the over-budget audit row when that state starts or a day has passed.
func (r *budgetRun) finish(ctx context.Context, tx *db.Tx, removed [7]int64, after int64, step int, under, exhausted bool) (budgetFinish, error) {
	fin := budgetFinish{after: after, budget: r.p.MaxBytes}
	var total int64
	byStep := map[string]int64{}
	for s := 1; s <= 6; s++ {
		if removed[s] > 0 {
			total += removed[s]
			byStep[strconv.Itoa(s)] = removed[s]
		}
	}
	if total > 0 {
		reason, _ := json.Marshal(struct {
			Removed     map[string]int64 `json:"removed"`
			Before      int64            `json:"before"`
			After       int64            `json:"after"`
			Budget      int64            `json:"budget"`
			LastStep    int              `json:"last_step"`
			UnderTarget bool             `json:"under_target"`
		}{byStep, r.res.Before, after, r.p.MaxBytes, step, under})
		if _, err := audit.Append(ctx, tx, audit.Entry{
			Action: AuditSizePruned, Target: "alerts", Reason: string(reason),
			TriggeredBy: budgetTriggeredBy, CreatedAt: r.now,
		}); err != nil {
			return fin, fmt.Errorf("record %s: %w", AuditSizePruned, err)
		}
	}

	// The state as it stands now (another process may have changed it).
	var prevState, prevExceeded string
	if err := tx.QueryRowContext(ctx, `SELECT state, last_exceeded_at FROM alert_prune_state WHERE id = 1`).Scan(&prevState, &prevExceeded); err != nil {
		return fin, fmt.Errorf("read state: %w", err)
	}
	state := BudgetStateTrimming
	if step >= 4 {
		state = BudgetStateKeepNotHeld
	}
	exceeded := prevExceeded
	if exhausted && after > r.p.MaxBytes {
		state = BudgetStateOver
		if prevState != BudgetStateOver || budgetDue(prevExceeded, r.now) {
			reason := fmt.Sprintf("counted size %d bytes is over the budget of %d bytes (%s) and every clean-up step is exhausted; only protected alerts and the last 24 hours are left; alerts are still being stored",
				after, r.p.MaxBytes, settingAlertsMaxBytes)
			if _, err := audit.Append(ctx, tx, audit.Entry{
				Action: AuditBudgetExceeded, Target: "alerts", Reason: reason,
				TriggeredBy: budgetTriggeredBy, CreatedAt: r.now,
			}); err != nil {
				return fin, fmt.Errorf("record %s: %w", AuditBudgetExceeded, err)
			}
			exceeded = formatBudgetTime(r.now)
			fin.warnOver = true
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE alert_prune_state SET state = ?, last_run_at = ?, last_step = ?, last_exceeded_at = ? WHERE id = 1`,
		state, formatBudgetTime(r.now), step, exceeded); err != nil {
		return fin, fmt.Errorf("write state: %w", err)
	}
	return fin, nil
}
