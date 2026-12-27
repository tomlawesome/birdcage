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
// removed, no row not yet decided protected or not (protected_decided = 0,
// issue #235), and no row whose received_at is not a timestamp; all four
// conditions are in every DELETE statement itself. A check starts no run while an
// undecided row is older than 24 hours: see oldestUndecided.
//
// Addendum patterns (B23 to B38): expression index for a range seek (the
// first-of-the-day check and the judge pages); guard condition in the DELETE
// itself; optimistic concurrency (a batch reads and judges outside any
// transaction, then checks the cursor and writes in one short one); keyset
// pages with the connection released between pages; a count ledger committed
// with each batch and drained by the audit row (a transactional outbox);
// statement deadline (every statement runs under diskBudgetStatementLimit).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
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
// over the budget (or the budget off) or held. TimedOut is true when
// the run stopped at the work limit with work left. UnderTarget is true when
// the run ended at or under 90% of the budget. Held is true when the size was
// over the budget but no run started, because an alert older than 24 hours is
// undecided (issue #235).
type DiskBudgetResult struct {
	Ran         bool
	Removed     [7]int64
	Before      int64
	After       int64
	LastStep    int
	UnderTarget bool
	TimedOut    bool
	Held        bool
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
	// The clean-up episode (slice 3c, C1 to C8): when the stretch of size
	// clean-ups now open began (the zero time when none is open), the rows
	// removed since then and the highest step reached. The two counts are
	// those of the last episode while none is open.
	EpisodeStartedAt time.Time
	EpisodeRemoved   int64
	EpisodeMaxStep   int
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
	// diskBudgetStatementLimit is how long one clean-up statement may run
	// before it is cancelled and the batch fails (B23).
	diskBudgetStatementLimit = 5 * time.Second
	// diskBudgetJudgePage is called after each judge page, with the address
	// and how many rows the page returned (B27).
	diskBudgetJudgePage func(ip string, rows int)
)

const (
	// budgetJudgePageRows is the most rows one judge page returns (B27).
	budgetJudgePageRows = 1000
	// budgetCloseLimit bounds the closing attempt after a failure (B31).
	budgetCloseLimit = 5 * time.Second
	// budgetMaxRestarts bounds how often one batch starts again after losing
	// the cursor race to another process (B25).
	budgetMaxRestarts = 100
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
	ledger          budgetLedger
	episode         budgetEpisode
}

// budgetEpisode is the stored episode (slice 3c, C1): startedAt is empty text
// when none is open.
type budgetEpisode struct {
	startedAt string
	removed   int64
	maxStep   int
}

// advance is C2 and C3 for one state write: it opens an episode at now when
// none is open (its counts from 0), then adds removed and raises the step.
func (e budgetEpisode) advance(now time.Time, removed int64, step int) budgetEpisode {
	if e.startedAt == "" {
		e = budgetEpisode{startedAt: formatBudgetTime(now)}
	}
	e.removed += removed
	e.maxStep = max(e.maxStep, step)
	return e
}

// readBudget reads the running total and the state row in one statement.
func readBudget(ctx context.Context, q db.Conn) (budgetStored, error) {
	var s budgetStored
	var ledgerText string
	var ledgerBefore int64
	sctx, cancel := stmtCtx(ctx)
	defer cancel()
	err := q.QueryRowContext(sctx, `
		SELECT s.rows, s.raw_bytes, s.protected_rows, s.protected_raw_bytes,
		       p.state, p.last_run_at, p.last_step, p.last_exceeded_at, p.protected_level, p.last_protected_at,
		       p.unreported_removed, p.unreported_before,
		       p.episode_started_at, p.episode_removed, p.episode_max_step
		FROM alert_storage s CROSS JOIN alert_prune_state p
		WHERE s.id = 1 AND p.id = 1`,
	).Scan(&s.totals.Rows, &s.totals.RawBytes, &s.totals.ProtectedRows, &s.totals.ProtectedRawBytes,
		&s.state, &s.lastRunAt, &s.lastStep, &s.lastExceededAt, &s.protectedLevel, &s.lastProtectedAt,
		&ledgerText, &ledgerBefore, &s.episode.startedAt, &s.episode.removed, &s.episode.maxStep)
	if err != nil {
		return budgetStored{}, fmt.Errorf("read alert budget state: %w", err)
	}
	s.ledger = parseLedger(ledgerText, ledgerBefore)
	return s, nil
}

// stmtCtx is the deadline of one clean-up statement (B23).
func stmtCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, diskBudgetStatementLimit)
}

// appendAudit writes one audit row under the statement deadline (B23).
func appendAudit(ctx context.Context, tx *db.Tx, e audit.Entry) (int64, error) {
	sctx, cancel := stmtCtx(ctx)
	defer cancel()
	return audit.Append(sctx, tx, e)
}

// budgetLedger is B30's count ledger: rows removed per step and not yet in an
// audit row, and the counted size before the first of them.
type budgetLedger struct {
	removed map[string]int64
	before  int64
}

func parseLedger(text string, before int64) budgetLedger {
	l := budgetLedger{removed: map[string]int64{}, before: before}
	if strings.TrimSpace(text) != "" {
		_ = json.Unmarshal([]byte(text), &l.removed) // our own text; a bad one counts as empty
	}
	for k, v := range l.removed {
		if v <= 0 {
			delete(l.removed, k)
		}
	}
	return l
}

func (l budgetLedger) total() int64 {
	var n int64
	for _, v := range l.removed {
		n += v
	}
	return n
}

// text is the stored form: empty when nothing is owed.
func (l budgetLedger) text() string {
	if len(l.removed) == 0 {
		return ""
	}
	b, _ := json.Marshal(l.removed)
	return string(b)
}

// add counts n rows removed in step; size is the counted size before them.
func (l *budgetLedger) add(step int, n, size int64) {
	if n <= 0 {
		return
	}
	if l.total() == 0 {
		l.before = size
	}
	l.removed[strconv.Itoa(step)] += n
}

// stmtQueryer is the multi-row read surface of a DB or a Tx.
type stmtQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// scanRows runs one read under the statement deadline and calls each per row.
func scanRows(ctx context.Context, q stmtQueryer, query string, args []any, each func(*sql.Rows) error) error {
	sctx, cancel := stmtCtx(ctx)
	defer cancel()
	rs, err := q.QueryContext(sctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rs.Close() }()
	for rs.Next() {
		if err := each(rs); err != nil {
			return err
		}
	}
	if err := rs.Err(); err != nil {
		return err
	}
	return rs.Close()
}

// execStmt runs one write under the statement deadline.
func execStmt(ctx context.Context, c db.Conn, query string, args ...any) (sql.Result, error) {
	sctx, cancel := stmtCtx(ctx)
	defer cancel()
	return c.ExecContext(sctx, query, args...)
}

// rowStmt runs a one-row read under the statement deadline.
func rowStmt(ctx context.Context, c db.Conn, query string, args []any, dest ...any) error {
	sctx, cancel := stmtCtx(ctx)
	defer cancel()
	return c.QueryRowContext(sctx, query, args...).Scan(dest...)
}

// GetAlertBudgetStatus reads the stored state, the totals and echoes the two
// settings from p, in one call (B19).
func GetAlertBudgetStatus(ctx context.Context, database *db.DB, p DiskBudgetPolicy) (AlertBudgetStatus, error) {
	s, err := readBudget(ctx, database)
	if err != nil {
		return AlertBudgetStatus{}, err
	}
	at, _ := parseBudgetTime(s.lastRunAt)
	started, _ := parseBudgetTime(s.episode.startedAt)
	return AlertBudgetStatus{
		Totals: s.totals, MaxBytes: p.MaxBytes, ProtectedMaxBytes: p.ProtectedMaxBytes,
		State: s.state, LastRunAt: at, LastStep: s.lastStep, ProtectedLevel: s.protectedLevel,
		EpisodeStartedAt: started, EpisodeRemoved: s.episode.removed, EpisodeMaxStep: s.episode.maxStep,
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

	over := p.MaxBytes > 0 && size > p.MaxBytes
	cutoff := now.Add(-budgetMinAge).Truncate(time.Second).Format("2006-01-02T15:04:05")
	var oldest string
	if over {
		at, found, err := oldestUndecided(ctx, database)
		if err != nil {
			return res, fmt.Errorf("disk budget: %w", err)
		}
		oldest, res.Held = at, found && at < cutoff
	}
	if over && !res.Held {
		r := &budgetRun{
			database: database, p: p, now: now, target: budgetTarget(p.MaxBytes),
			res: &res, judged: map[string]bool{}, cursors: map[string]budgetCursor{},
			saved:  map[string]budgetCursor{},
			cutoff: cutoff,
		}
		res.Ran = true
		if err := r.run(ctx); err != nil {
			return res, err
		}
	} else {
		if !res.Held {
			if err := settleToOK(ctx, database, st, now); err != nil {
				return res, fmt.Errorf("disk budget: %w", err)
			}
		}
		// B31: a check that starts no run reports a ledger a failed or killed
		// run left, as an incomplete row; with the ledger empty it writes nothing.
		if st.ledger.total() > 0 {
			if err := reportLedgerOnly(ctx, database, p, now); err != nil {
				return res, fmt.Errorf("disk budget: %w", err)
			}
		}
		if res.Held {
			if err := reportHold(ctx, database, p, st, size, oldest, now); err != nil {
				return res, fmt.Errorf("disk budget: %w", err)
			}
		}
	}
	if err := checkProtectedStore(ctx, database, p, st, now); err != nil {
		return res, fmt.Errorf("disk budget: %w", err)
	}
	return res, nil
}

// oldestUndecided is the received_at of the oldest alert not yet decided
// protected or not (found is false when there is none). While it is older than
// 24 hours no run starts (fail closed with an alarm: see reportHold). The guard
// in the DELETE keeps such an alert, but the stored cursors only move forward:
// a run that passed it could never come back for it in its own step. A run that
// stopped short of it would empty every step on the older part, real hits
// included, with less valuable alerts untouched on the newer part.
func oldestUndecided(ctx context.Context, database *db.DB) (at string, found bool, err error) {
	err = rowStmt(ctx, database, `SELECT received_at FROM `+undecidedAlerts(database)+` AND received_at >= ''
		ORDER BY received_at, id LIMIT 1`, nil, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read the oldest undecided alert: %w", err)
	}
	return at, true, nil
}

// reportHold says that a check over the budget started no run because an alert
// older than 24 hours is undecided: the "over budget" state, one audit row and
// one WARN line, at once and once a day while it lasts, on the clock the
// exhausted report uses (last_exceeded_at). The state is read again under the
// lock, so two processes do not both report. Nothing else of the state row is
// written: no clean-up ran.
func reportHold(ctx context.Context, database *db.DB, p DiskBudgetPolicy, st budgetStored, size int64, oldest string, now time.Time) error {
	due := func(state, lastExceeded string) bool {
		return state != BudgetStateOver || budgetDue(lastExceeded, now)
	}
	if !due(st.state, st.lastExceededAt) {
		return nil
	}
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin report of a held clean-up: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockBudget(ctx, database, tx); err != nil {
		return err
	}
	pre, err := readInTx(ctx, tx, "")
	if err != nil {
		return err
	}
	if !due(pre.state, pre.lastExceeded) {
		return nil // another process reported it first
	}
	reason := fmt.Sprintf("counted size %d bytes is over the budget of %d bytes (%s) and nothing is being removed: alerts stored by an older version have not all been checked for protection yet, and the clean-up waits until the hourly run has checked them; alerts are still being stored",
		size, p.MaxBytes, settingAlertsMaxBytes)
	if _, err := appendAudit(ctx, tx, audit.Entry{
		Action: AuditBudgetExceeded, Target: "alerts", Reason: reason,
		TriggeredBy: budgetTriggeredBy, CreatedAt: now,
	}); err != nil {
		return fmt.Errorf("record %s: %w", AuditBudgetExceeded, err)
	}
	if _, err := execStmt(ctx, tx, `UPDATE alert_prune_state SET state = ?, last_exceeded_at = ? WHERE id = 1`,
		BudgetStateOver, formatBudgetTime(now)); err != nil {
		return fmt.Errorf("write state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit report of a held clean-up: %w", err)
	}
	slog.Warn("alert disk budget exceeded: the clean-up is waiting for alerts stored by an older version to be checked for protection and removes nothing until then; alerts are still being stored",
		"counted_bytes", size, "budget_bytes", p.MaxBytes, "setting", settingAlertsMaxBytes, "oldest_unchecked", oldest)
	return nil
}

// settleToOK writes "ok" at the first check that finds the size under the
// budget with no run needed for 24 hours (B16), and closes the episode in the
// same UPDATE (C4; its counts are left). It writes only when the state
// changes, and only if no other process changed it first. On Postgres it
// takes the budget lock, as every write of the episode does (C5).
//
// A run stopped between batches while the state read "ok" leaves an episode
// open with the state unchanged; it is closed the same way once a day has
// also passed since it opened (#49 3c-1 review).
func settleToOK(ctx context.Context, database *db.DB, st budgetStored, now time.Time) error {
	if !budgetDue(st.lastRunAt, now) {
		return nil
	}
	if st.state == BudgetStateOK && (st.episode.startedAt == "" || !budgetDue(st.episode.startedAt, now)) {
		return nil
	}
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin reset of alert budget state: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockBudget(ctx, database, tx); err != nil {
		return err
	}
	if _, err := execStmt(ctx, tx,
		`UPDATE alert_prune_state SET state = ?, episode_started_at = '' WHERE id = 1 AND state = ? AND last_run_at = ?`,
		BudgetStateOK, st.state, st.lastRunAt); err != nil {
		return fmt.Errorf("reset alert budget state: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit reset of alert budget state: %w", err)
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
	res, err := execStmt(ctx, tx,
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
		if _, err := appendAudit(ctx, tx, audit.Entry{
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
	cutoff   string // received_at must sort before this text (24 hours ago)
	res      *DiskBudgetResult
	start    time.Time
	// batches is how many batches this run has executed (B29).
	batches int
	// judged remembers, for this run, which addresses are marked.
	judged map[string]bool
	// cursors holds each stage's position in this run: read once, then moved
	// by every page. A page that takes nothing moves it here only (#290).
	cursors map[string]budgetCursor
	// saved holds the cursor each stage was last known to have stored: read
	// once, then the value this run wrote. Part two checks it against the
	// stored one. It lags cursors only over pages that took nothing, so a
	// crash between saves re-reads those pages and nothing else.
	saved map[string]budgetCursor
}

type budgetCursor struct {
	at string
	id int64
}

type budgetRow struct {
	id         int64
	receivedAt string
	src        string
	instance   string
	service    string
	raw        string
	repeats    int64
	synthetic  bool
}

type budgetOutcome struct {
	read    int
	deleted []int64
	final   bool
}

// run walks the stages. A failed batch or a cancelled context ends it with one
// closing attempt (B31).
func (r *budgetRun) run(ctx context.Context) error {
	err := r.walk(ctx)
	if err == nil {
		return nil
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetCloseLimit)
	serr := r.saveCursors(sctx)
	cancel()
	if serr != nil {
		err = errors.Join(err, fmt.Errorf("disk budget: save cursors: %w", serr))
	}
	if cerr := r.closeIncomplete(ctx); cerr != nil {
		return errors.Join(err, fmt.Errorf("disk budget: closing attempt: %w", cerr))
	}
	return err
}

// saveCursors stores every stage's cursor this run moved past what it last
// stored (periodic checkpointing of a keyset cursor, #290): at the end of a
// stage, at the time limit and after an error. Each save only moves a cursor
// that still is what this run stored; one another process moved is dropped
// from memory and read again.
func (r *budgetRun) saveCursors(ctx context.Context) error {
	for key, cur := range r.cursors {
		was := r.saved[key]
		if cur == was {
			continue
		}
		moved, err := r.moveCursorIf(ctx, key, was.at, was.id, budgetRow{receivedAt: cur.at, id: cur.id})
		if err != nil {
			return err
		}
		if moved {
			r.saved[key] = cur
		} else {
			delete(r.cursors, key)
			delete(r.saved, key)
		}
	}
	return nil
}

func (r *budgetRun) walk(ctx context.Context) error {
	r.start = diskBudgetClock()
	for i, stg := range budgetStages {
		for {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("disk budget step %d: %w", stg.step, err)
			}
			// B29: the limit is looked at between batches, and only once this
			// run has read a batch, so a run always makes progress. A batch
			// that took nothing moved the cursor in memory only (#290), so
			// the cursor is saved here before the run stops.
			if r.batches > 0 && diskBudgetClock().Sub(r.start) >= diskBudgetWorkLimit {
				if err := r.saveCursors(ctx); err != nil {
					return fmt.Errorf("disk budget step %d: %w", stg.step, err)
				}
				if err := r.closeTimedOut(ctx); err != nil {
					return fmt.Errorf("disk budget step %d: %w", r.res.LastStep, err)
				}
				return nil
			}
			out, err := r.batch(ctx, stg, i == len(budgetStages)-1)
			if err != nil {
				return fmt.Errorf("disk budget step %d: %w", stg.step, err)
			}
			if out.final {
				return nil
			}
			if out.read < retentionBatch {
				if err := r.saveCursors(ctx); err != nil {
					return fmt.Errorf("disk budget step %d: %w", stg.step, err)
				}
				break
			}
		}
	}
	return nil // not reached: the last stage's short read is always final
}

// lock makes the batches of two processes on one Postgres take turns.
func (r *budgetRun) lock(ctx context.Context, tx *db.Tx) error {
	return lockBudget(ctx, r.database, tx)
}

// lockBudget takes the budget's transaction lock on Postgres (B22, B30).
func lockBudget(ctx context.Context, database *db.DB, tx *db.Tx) error {
	if database.Engine != db.Postgres {
		return nil
	}
	if _, err := execStmt(ctx, tx, `SELECT pg_advisory_xact_lock(?)`, budgetLockKey); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	return nil
}

func readCursor(ctx context.Context, q db.Conn, key string) (at string, id int64, err error) {
	err = rowStmt(ctx, q, `SELECT last_received_at, last_id FROM alert_prune_cursors WHERE step = ?`, []any{key}, &at, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, fmt.Errorf("read cursor: %w", err)
	}
	return at, id, nil
}

// timestampShaped is the Go twin of `received_at LIKE timestampPattern`
// (B33): four characters, '-', two, '-', two, 'T', two, ':', two, ':', two,
// then anything. A row that does not have it is never removed.
func timestampShaped(s string) bool {
	r := []rune(s)
	return len(r) >= 19 && r[4] == '-' && r[7] == '-' && (r[10] == 'T' || r[10] == 't') && r[13] == ':' && r[16] == ':'
}

// readRows is part one's page read (B23, B26): the next 500 unprotected rows
// older than 24 hours from the stage's cursor. The cursor test is
// `received_at >= ? AND (received_at > ? OR id > ?)`: the first comparison is
// what lets SQLite seek, the second part is checked on the rows it finds (a row
// value comparison does not seek). The seek is on idx_alerts_prune, or
// idx_alerts_prune_synthetic for step 1; idx_alerts_source_day is not used
// here, it serves the first-of-the-day guard in the DELETE. What the stage does not take is
// skipped in Go.
func (r *budgetRun) readRows(ctx context.Context, stg budgetStage, curAt string, curID int64) ([]budgetRow, error) {
	raw := `'' AS raw`
	if stg.group != groupAll {
		raw = `a.raw`
	}
	filter := ``
	if stg.step == 1 {
		filter = ` AND a.synthetic = 1`
	}
	var rows []budgetRow
	err := scanRows(ctx, r.database, `
		SELECT a.id, a.received_at, a.source_ip, a.instance_id, a.service, `+raw+`, a.repeats, a.synthetic
		FROM alerts a
		WHERE a.protected = 0 AND a.received_at < ?`+filter+`
		  AND a.received_at >= ? AND (a.received_at > ? OR a.id > ?)
		ORDER BY a.received_at, a.id LIMIT ?`,
		[]any{r.cutoff, curAt, curAt, curID, retentionBatch}, func(rs *sql.Rows) error {
			var row budgetRow
			var syn int
			if err := rs.Scan(&row.id, &row.receivedAt, &row.src, &row.instance, &row.service, &row.raw, &row.repeats, &syn); err != nil {
				return fmt.Errorf("scan alert: %w", err)
			}
			row.synthetic = syn != 0
			rows = append(rows, row)
			return nil
		})
	if err != nil {
		return nil, fmt.Errorf("read alerts: %w", err)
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

// judgeSpan is the span, in seconds, judgePoints thins to (B28).
const judgeSpan = 10 * 60

// judgePoints keeps, per canary and per 10-minute UTC span, only the first and
// the last hit (B28). The spans lie on a grid that divides the UTC day, so a
// span never crosses a day, and any two canaries' hits a window apart keep a
// pair no further apart: isSweep and isRepeat answer the same on the kept
// points as on all the hits.
func judgePoints(hits []hitPoint) []hitPoint {
	type key struct {
		canary string
		span   int64
	}
	type pair struct{ first, last hitPoint }
	spans := map[key]*pair{}
	var order []key
	for _, h := range hits {
		u := h.At.Unix()
		sp := u / judgeSpan
		if u%judgeSpan < 0 {
			sp--
		}
		k := key{h.CanaryID, sp}
		p, ok := spans[k]
		if !ok {
			spans[k] = &pair{first: h, last: h}
			order = append(order, k)
			continue
		}
		if h.At.Before(p.first.At) {
			p.first = h
		}
		if !h.At.Before(p.last.At) {
			p.last = h
		}
	}
	out := make([]hitPoint, 0, 2*len(order))
	for _, k := range order {
		p := spans[k]
		out = append(out, p.first)
		if !p.last.At.Equal(p.first.At) {
			out = append(out, p.last)
		}
	}
	return out
}

// ensureMarks judges every address in ips that this run has not yet judged,
// before any of its rows is considered (B11), and stores a mark for each
// sweep or repeat. Marks are never removed. It runs in part one: no
// transaction is open (B25).
func (r *budgetRun) ensureMarks(ctx context.Context, ips []string) error {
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
	err := scanRows(ctx, r.database, `SELECT source_ip FROM alert_source_marks WHERE source_ip IN (`+placeholders(len(todo))+`)`, args, func(rs *sql.Rows) error {
		var ip string
		if err := rs.Scan(&ip); err != nil {
			return fmt.Errorf("scan mark: %w", err)
		}
		r.judged[ip] = true
		return nil
	})
	if err != nil {
		return fmt.Errorf("read marks: %w", err)
	}
	for _, ip := range todo {
		if r.judged[ip] {
			continue
		}
		rule, err := r.judgeAddress(ctx, ip)
		if err != nil {
			return err
		}
		if rule != "" {
			if _, err := execStmt(ctx, r.database,
				`INSERT INTO alert_source_marks (source_ip, rule, marked_at) VALUES (?, ?, ?) ON CONFLICT (source_ip) DO NOTHING`,
				ip, rule, formatBudgetTime(r.now)); err != nil {
				return fmt.Errorf("store mark: %w", err)
			}
		}
		r.judged[ip] = rule != ""
	}
	return nil
}

// judgeAddress decides sweep or repeat from the rows the address has stored
// (young and protected ones too), with the functions the visitor list uses,
// read in keyset pages of at most 1,000 in (UTC day, id) order through
// idx_alerts_source_day, each page its own statement, asking after each page
// and stopping at the first yes (B27, B28). A burst alone marks nothing.
func (r *budgetRun) judgeAddress(ctx context.Context, ip string) (string, error) {
	day, id := "", int64(0)
	var kept []hitPoint
	for {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("judge %s: %w", ip, err)
		}
		n := 0
		var page []hitPoint
		// Two comparisons, not a row value: a row-value form does not seek on SQLite.
		err := scanRows(ctx, r.database, `
			SELECT id, instance_id, received_at, substr(received_at, 1, 10) FROM alerts
			WHERE source_ip = ? AND substr(received_at, 1, 10) >= ? AND (substr(received_at, 1, 10) > ? OR id > ?)
			ORDER BY substr(received_at, 1, 10), id LIMIT ?`,
			[]any{ip, day, day, id, budgetJudgePageRows}, func(rs *sql.Rows) error {
				var inst, at, d string
				var rid int64
				if err := rs.Scan(&rid, &inst, &at, &d); err != nil {
					return fmt.Errorf("scan hit: %w", err)
				}
				n++
				day, id = d, rid
				if t, err := stamp(at); err == nil {
					page = append(page, hitPoint{At: t, CanaryID: inst})
				}
				return nil
			})
		if err != nil {
			return "", fmt.Errorf("read hits of %s: %w", ip, err)
		}
		if diskBudgetJudgePage != nil {
			diskBudgetJudgePage(ip, n)
		}
		kept = judgePoints(append(kept, page...))
		switch {
		case isSweep(kept):
			return "sweep", nil
		case isRepeat(kept):
			return "repeat", nil
		}
		if n < budgetJudgePageRows {
			return "", nil
		}
	}
}

// pick chooses, in read order, the rows of this page the stage takes (part
// one). Passes 1 and 2 also leave each address's first row of each UTC day,
// but that check is in the DELETE itself (B24).
func (r *budgetRun) pick(ctx context.Context, stg budgetStage, rows []budgetRow) ([]int64, error) {
	var cand []budgetRow
	for _, row := range rows {
		if !timestampShaped(row.receivedAt) { // B33
			continue
		}
		if stg.group != groupAll && row.synthetic {
			continue
		}
		cand = append(cand, row)
	}
	if stg.group == groupAll {
		ids := make([]int64, len(cand))
		for i, row := range cand {
			ids[i] = row.id
		}
		return ids, nil
	}
	var outside []string
	seen := map[string]bool{}
	for _, row := range cand {
		if !isInside(row.src, r.p.InternalRanges) && !seen[row.src] {
			seen[row.src] = true
			outside = append(outside, row.src)
		}
	}
	if err := r.ensureMarks(ctx, outside); err != nil {
		return nil, err
	}
	var ids []int64
	for _, row := range cand {
		if isInside(row.src, r.p.InternalRanges) {
			continue
		}
		if r.judged[row.src] != (stg.group == groupMarked) {
			continue
		}
		switch stg.pass {
		case 1:
			if row.repeats > 1 || budgetTried(row.service, row.raw) {
				continue
			}
		case 2:
			if row.repeats > 1 || !budgetTried(row.service, row.raw) {
				continue
			}
		}
		ids = append(ids, row.id)
	}
	return ids, nil
}

// budgetPreRead is what a batch's transaction reads once it holds the lock.
type budgetPreRead struct {
	totals        AlertStorageTotals
	state         string
	lastExceeded  string
	ledger        budgetLedger
	cursorAt      string
	cursorID      int64
	cursorPresent bool
	episode       budgetEpisode
}

// readInTx reads the running total, the state row's ledger and (when key is
// not empty) the stage's cursor in one statement of the batch's transaction.
func readInTx(ctx context.Context, tx *db.Tx, key string) (budgetPreRead, error) {
	var p budgetPreRead
	var text string
	var before int64
	var cAt sql.NullString
	var cID sql.NullInt64
	if err := rowStmt(ctx, tx, `
		SELECT s.rows, s.raw_bytes, s.protected_rows, s.protected_raw_bytes,
		       p.state, p.last_exceeded_at, p.unreported_removed, p.unreported_before,
		       p.episode_started_at, p.episode_removed, p.episode_max_step,
		       c.last_received_at, c.last_id
		FROM alert_storage s CROSS JOIN alert_prune_state p
		LEFT JOIN alert_prune_cursors c ON c.step = ?
		WHERE s.id = 1 AND p.id = 1`, []any{key},
		&p.totals.Rows, &p.totals.RawBytes, &p.totals.ProtectedRows, &p.totals.ProtectedRawBytes,
		&p.state, &p.lastExceeded, &text, &before,
		&p.episode.startedAt, &p.episode.removed, &p.episode.maxStep, &cAt, &cID); err != nil {
		return p, fmt.Errorf("read size, ledger and cursor: %w", err)
	}
	p.ledger = parseLedger(text, before)
	p.cursorAt, p.cursorID, p.cursorPresent = cAt.String, cID.Int64, cAt.Valid
	return p, nil
}

// batch is one batch in two parts (B25). Part one, in no transaction: read the
// stage's cursor and its page, judge the page's unjudged outside addresses.
// Part two, one transaction: take the lock, check the cursor is still the one
// part one read (otherwise write nothing and start again), delete, move the
// cursor, add to the ledger and, when this is the run's last batch, write the
// closing rows. Counts and the hook move only after the commit.
func (r *budgetRun) batch(ctx context.Context, stg budgetStage, lastStage bool) (budgetOutcome, error) {
	for range budgetMaxRestarts {
		out, again, err := r.batchOnce(ctx, stg, lastStage)
		if err != nil || !again {
			return out, err
		}
	}
	return budgetOutcome{}, errors.New("lost the cursor to another process too many times")
}

func (r *budgetRun) batchOnce(ctx context.Context, stg budgetStage, lastStage bool) (out budgetOutcome, again bool, err error) {
	cur, known := r.cursors[stg.key]
	if !known {
		at, id, err := readCursor(ctx, r.database, stg.key)
		if err != nil {
			return out, false, err
		}
		cur = budgetCursor{at, id}
		r.cursors[stg.key], r.saved[stg.key] = cur, cur
	}
	was := r.saved[stg.key]
	curAt, curID := cur.at, cur.id
	rows, err := r.readRows(ctx, stg, curAt, curID)
	if err != nil {
		return out, false, err
	}
	out.read = len(rows)
	if diskBudgetBatchRead != nil {
		diskBudgetBatchRead(stg.step, len(rows))
	}
	ids, err := r.pick(ctx, stg, rows)
	if err != nil {
		return out, false, err
	}

	// A page that takes nothing and is not the run's last needs no transaction
	// on SQLite (one process, one connection): it moves the cursor in memory
	// only, and saveCursors or the next page that takes rows stores it (#290).
	// Postgres takes the lock as every other batch does.
	if len(ids) == 0 && len(rows) > 0 && r.database.Engine == db.SQLite && (!lastStage || len(rows) >= retentionBatch) {
		last := rows[len(rows)-1]
		r.cursors[stg.key] = budgetCursor{last.receivedAt, last.id}
		r.batches++
		r.res.LastStep = stg.step
		return out, false, nil
	}

	tx, err := r.database.Begin(ctx)
	if err != nil {
		return out, false, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.lock(ctx, tx); err != nil {
		return out, false, err
	}
	pre, err := readInTx(ctx, tx, stg.key)
	if err != nil {
		return out, false, err
	}
	if pre.cursorAt != was.at || pre.cursorID != was.id {
		delete(r.cursors, stg.key)
		delete(r.saved, stg.key)
		return budgetOutcome{}, true, nil // another process moved the cursor first
	}
	totals := pre.totals
	led := pre.ledger
	if len(ids) > 0 {
		if diskBudgetBeforeDelete != nil {
			diskBudgetBeforeDelete(tx, stg.step, append([]int64(nil), ids...))
		}
		out.deleted, err = r.deleteIDs(ctx, tx, stg, ids)
		if err != nil {
			return out, false, err
		}
		if len(out.deleted) > 0 {
			led.add(stg.step, int64(len(out.deleted)), pre.totals.Bytes())
			if err := rowStmt(ctx, tx,
				`SELECT rows, raw_bytes, protected_rows, protected_raw_bytes FROM alert_storage WHERE id = 1`, nil,
				&totals.Rows, &totals.RawBytes, &totals.ProtectedRows, &totals.ProtectedRawBytes); err != nil {
				return out, false, fmt.Errorf("read size: %w", err)
			}
		}
	}
	next := cur
	if len(rows) > 0 {
		last := rows[len(rows)-1]
		next = budgetCursor{last.receivedAt, last.id}
	}
	if next != was {
		if _, err := execStmt(ctx, tx, `
			INSERT INTO alert_prune_cursors (step, last_received_at, last_id) VALUES (?, ?, ?)
			ON CONFLICT (step) DO UPDATE SET last_received_at = EXCLUDED.last_received_at, last_id = EXCLUDED.last_id`,
			stg.key, next.at, next.id); err != nil {
			return out, false, fmt.Errorf("move cursor: %w", err)
		}
	}

	after := totals.Bytes()
	under := after <= r.target
	exhausted := lastStage && len(rows) < retentionBatch
	out.final = under || exhausted
	var fin budgetFinish
	if out.final {
		fin, err = r.finish(ctx, tx, pre, led, int64(len(out.deleted)), after, stg.step, under, exhausted, false)
		if err != nil {
			return out, false, err
		}
	} else if len(out.deleted) > 0 {
		// The ledger and the episode, in the deletes' transaction (B30, C3).
		ep := pre.episode.advance(r.now, int64(len(out.deleted)), stg.step)
		if _, err := execStmt(ctx, tx, `UPDATE alert_prune_state SET unreported_removed = ?, unreported_before = ?,
			episode_started_at = ?, episode_removed = ?, episode_max_step = ? WHERE id = 1`,
			led.text(), led.before, ep.startedAt, ep.removed, ep.maxStep); err != nil {
			return out, false, fmt.Errorf("write ledger: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return out, false, fmt.Errorf("commit: %w", err)
	}
	r.cursors[stg.key], r.saved[stg.key] = next, next

	r.batches++
	r.res.Removed[stg.step] += int64(len(out.deleted))
	r.res.After = after
	r.res.LastStep = stg.step
	r.res.UnderTarget = under
	if len(out.deleted) > 0 && diskBudgetBatchCommitted != nil {
		diskBudgetBatchCommitted(stg.step, out.deleted)
	}
	fin.log()
	return out, false, nil
}

// deleteIDs is the batch's DELETE. The guards are part of the statement itself:
// a protected row, one not yet decided protected or not, one received in the
// last 24 hours and one whose received_at is not a timestamp are never removed,
// whatever the read saw (B5, B33, issue #235); and
// passes 1 and 2 leave each address's first row of each UTC day and any
// counted row, decided at delete time through idx_alerts_source_day (B24).
// What it returns is which rows went.
func (r *budgetRun) deleteIDs(ctx context.Context, tx *db.Tx, stg budgetStage, ids []int64) ([]int64, error) {
	args := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		args = append(args, id)
	}
	args = append(args, r.cutoff)
	guard := ``
	if stg.group != groupAll && (stg.pass == 1 || stg.pass == 2) {
		guard = ` AND repeats <= 1 AND EXISTS (SELECT 1 FROM alerts b WHERE b.source_ip = alerts.source_ip
			AND substr(b.received_at, 1, 10) = substr(alerts.received_at, 1, 10) AND b.id < alerts.id)`
	}
	gone := map[int64]bool{}
	err := scanRows(ctx, tx,
		`DELETE FROM alerts WHERE id IN (`+placeholders(len(ids))+`) AND protected = 0 AND protected_decided = 1 AND received_at < ?
		 AND received_at LIKE `+timestampPattern+guard+` RETURNING id`, args, func(rs *sql.Rows) error {
			var id int64
			if err := rs.Scan(&id); err != nil {
				return fmt.Errorf("scan deleted id: %w", err)
			}
			gone[id] = true
			return nil
		})
	if err != nil {
		return nil, fmt.Errorf("delete: %w", err)
	}
	var deleted []int64
	for _, id := range ids {
		if gone[id] {
			deleted = append(deleted, id)
		}
	}
	return deleted, nil
}

// moveCursorIf moves a stage's cursor from (at, id) to last only if it still
// is (at, id): one statement, so no other writer's move is lost.
func (r *budgetRun) moveCursorIf(ctx context.Context, key, at string, id int64, last budgetRow) (bool, error) {
	res, err := execStmt(ctx, r.database,
		`UPDATE alert_prune_cursors SET last_received_at = ?, last_id = ? WHERE step = ? AND last_received_at = ? AND last_id = ?`,
		last.receivedAt, last.id, key, at, id)
	if err != nil {
		return false, fmt.Errorf("move cursor: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		return true, nil
	}
	if at != "" || id != 0 {
		return false, nil
	}
	res, err = execStmt(ctx, r.database,
		`INSERT INTO alert_prune_cursors (step, last_received_at, last_id) VALUES (?, ?, ?) ON CONFLICT (step) DO NOTHING`,
		key, last.receivedAt, last.id)
	if err != nil {
		return false, fmt.Errorf("move cursor: %w", err)
	}
	n, err := res.RowsAffected()
	return err == nil && n > 0, nil
}

func writeLedger(ctx context.Context, tx *db.Tx, led budgetLedger) error {
	if _, err := execStmt(ctx, tx, `UPDATE alert_prune_state SET unreported_removed = ?, unreported_before = ? WHERE id = 1`,
		led.text(), led.before); err != nil {
		return fmt.Errorf("write ledger: %w", err)
	}
	return nil
}

// closeTimedOut ends a run that reached its work limit with work left: one
// small transaction writes the audit row and the state. The step is the last
// batch executed (B32).
func (r *budgetRun) closeTimedOut(ctx context.Context) error {
	if err := r.closeTx(ctx, false, false); err != nil {
		return err
	}
	r.res.TimedOut = true
	return nil
}

// closeIncomplete is B31's one closing attempt after a failed batch or a
// cancelled context: a new transaction, a context that is not cancelled and a
// 5 s limit, writing the ledger as an incomplete row and the state. With
// nothing in the ledger it writes nothing.
func (r *budgetRun) closeIncomplete(ctx context.Context) error {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budgetCloseLimit)
	defer cancel()
	return r.closeTx(cctx, true, true)
}

func (r *budgetRun) closeTx(ctx context.Context, incomplete, onlyWithLedger bool) error {
	tx, err := r.database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.lock(ctx, tx); err != nil {
		return err
	}
	pre, err := readInTx(ctx, tx, "")
	if err != nil {
		return err
	}
	if onlyWithLedger && pre.ledger.total() == 0 {
		return nil
	}
	after := pre.totals.Bytes()
	under := after <= r.target
	var fin budgetFinish
	if r.res.LastStep == 0 {
		// No batch of this run was executed: only the ledger a run before left.
		if err := reportLedgerIn(ctx, tx, r.p, r.now, pre, after); err != nil {
			return err
		}
	} else {
		fin, err = r.finish(ctx, tx, pre, pre.ledger, 0, after, r.res.LastStep, under, false, incomplete)
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	r.res.After = after
	r.res.UnderTarget = under
	fin.log()
	return nil
}

// reportLedgerOnly writes the audit row for a ledger left by a failed or killed
// run, marked incomplete, and empties the ledger in the same transaction. It is
// the minute check's job when it starts no run, a held check included (B31). It reads the ledger again
// under the lock, so two processes do not both write it.
func reportLedgerOnly(ctx context.Context, database *db.DB, p DiskBudgetPolicy, now time.Time) error {
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if database.Engine == db.Postgres {
		if _, err := execStmt(ctx, tx, `SELECT pg_advisory_xact_lock(?)`, budgetLockKey); err != nil {
			return fmt.Errorf("lock: %w", err)
		}
	}
	pre, err := readInTx(ctx, tx, "")
	if err != nil {
		return err
	}
	if pre.ledger.total() == 0 {
		return nil
	}
	if err := reportLedgerIn(ctx, tx, p, now, pre, pre.totals.Bytes()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// reportLedgerIn writes the incomplete audit row for the ledger in pre and
// empties the ledger; the state row is otherwise left alone.
func reportLedgerIn(ctx context.Context, tx *db.Tx, p DiskBudgetPolicy, now time.Time, pre budgetPreRead, after int64) error {
	var lastStep int
	if err := rowStmt(ctx, tx, `SELECT last_step FROM alert_prune_state WHERE id = 1`, nil, &lastStep); err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	if err := appendSizePruned(ctx, tx, now, pre.ledger, after, p.MaxBytes, lastStep, p.MaxBytes > 0 && after <= budgetTarget(p.MaxBytes), true); err != nil {
		return err
	}
	return writeLedger(ctx, tx, budgetLedger{removed: map[string]int64{}})
}

// appendSizePruned writes one alerts.size_pruned row for a whole ledger.
func appendSizePruned(ctx context.Context, tx *db.Tx, now time.Time, led budgetLedger, after, budget int64, step int, under, incomplete bool) error {
	reason, _ := json.Marshal(struct {
		Removed     map[string]int64 `json:"removed"`
		Before      int64            `json:"before"`
		After       int64            `json:"after"`
		Budget      int64            `json:"budget"`
		LastStep    int              `json:"last_step"`
		UnderTarget bool             `json:"under_target"`
		Incomplete  bool             `json:"incomplete,omitempty"`
	}{led.removed, led.before, after, budget, step, under, incomplete})
	if _, err := appendAudit(ctx, tx, audit.Entry{
		Action: AuditSizePruned, Target: "alerts", Reason: string(reason),
		TriggeredBy: budgetTriggeredBy, CreatedAt: now,
	}); err != nil {
		return fmt.Errorf("record %s: %w", AuditSizePruned, err)
	}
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
// (B15 to B17, B30): the audit row for the whole ledger when it is not empty
// (and the ledger emptied with the state write), the state row, and the
// over-budget audit row when that state starts or a day has passed. step is
// the step of the last batch executed (B32). deleted is what this
// transaction's own batch removed: the episode, written with the state, opens
// if none is open, counts it and is raised to step (C2, C3).
func (r *budgetRun) finish(ctx context.Context, tx *db.Tx, pre budgetPreRead, led budgetLedger, deleted, after int64, step int, under, exhausted, incomplete bool) (budgetFinish, error) {
	fin := budgetFinish{after: after, budget: r.p.MaxBytes}
	if led.total() > 0 {
		if err := appendSizePruned(ctx, tx, r.now, led, after, r.p.MaxBytes, step, under, incomplete); err != nil {
			return fin, err
		}
	}
	state := BudgetStateTrimming
	if step >= 4 {
		state = BudgetStateKeepNotHeld
	}
	exceeded := pre.lastExceeded
	if exhausted && after > r.p.MaxBytes {
		state = BudgetStateOver
		if pre.state != BudgetStateOver || budgetDue(pre.lastExceeded, r.now) {
			reason := fmt.Sprintf("counted size %d bytes is over the budget of %d bytes (%s) and every clean-up step is exhausted; only protected alerts and the last 24 hours are left; alerts are still being stored",
				after, r.p.MaxBytes, settingAlertsMaxBytes)
			if _, err := appendAudit(ctx, tx, audit.Entry{
				Action: AuditBudgetExceeded, Target: "alerts", Reason: reason,
				TriggeredBy: budgetTriggeredBy, CreatedAt: r.now,
			}); err != nil {
				return fin, fmt.Errorf("record %s: %w", AuditBudgetExceeded, err)
			}
			exceeded = formatBudgetTime(r.now)
			fin.warnOver = true
		}
	}
	ep := pre.episode.advance(r.now, deleted, step)
	if _, err := execStmt(ctx, tx,
		`UPDATE alert_prune_state SET state = ?, last_run_at = ?, last_step = ?, last_exceeded_at = ?,
		 unreported_removed = '', unreported_before = 0,
		 episode_started_at = ?, episode_removed = ?, episode_max_step = ? WHERE id = 1`,
		state, formatBudgetTime(r.now), step, exceeded, ep.startedAt, ep.removed, ep.maxStep); err != nil {
		return fin, fmt.Errorf("write state: %w", err)
	}
	return fin, nil
}
