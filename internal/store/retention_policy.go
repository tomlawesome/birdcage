package store

// Issue #49 slice 1: keep periods for alerts, sent mail and agent history,
// and the sticky protected mark that keeps an alert out of the age-based
// prune. Spec note 73380 (and its correction on triedFor) is the source.
//
// Standard pattern for the prune: batched deletes in short transactions
// with a keyset cursor (the shape pruneOldSnapshots uses). Each batch
// reads at most retentionBatch candidate rows, deletes the ones that are
// due and commits on its own; the audit row commits with the last batch.
// A stop at any point leaves only whole committed batches, and the next
// run finishes the rest.
//
// Standard pattern for the mark on rows an older binary stored:
// expand-then-backfill with the state on the row (migration 0035 adds the
// mark, 0044 protected_decided; BackfillProtectedAlerts decides the rows
// still undecided, in batches, at the start of every run).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/db"
)

// retentionBatch is the most rows one prune or backfill transaction
// reads, deletes or updates.
const retentionBatch = 500

// The kinds RunRetention prunes, as RetentionError and the hook name them.
const (
	RetentionKindAlerts  = "alerts"
	RetentionKindMail    = "mail"
	RetentionKindHistory = "history"
)

// Audit actions, one per kind, written once per run that removed anything.
const (
	AuditActionAlertsPruned  = "alerts.retention_pruned"
	AuditActionMailPruned    = "mail.retention_pruned"
	AuditActionHistoryPruned = "history.retention_pruned"
)

// The settings the audit rows name (the environment variables read in
// cmd/birdcage; the names are the operator-facing contract).
const (
	settingAlertsKeepDays  = "BIRDCAGE_ALERTS_KEEP_DAYS"
	settingMailKeepDays    = "BIRDCAGE_MAIL_KEEP_DAYS"
	settingHistoryKeepDays = "BIRDCAGE_HISTORY_KEEP_DAYS"
)

// MaxKeepDays is the largest keep period that prunes anything; a longer one
// counts as 0 (keep for good).
const MaxKeepDays = maxRetentionDays

// RetentionPolicy is the three keep periods as start-up read them (whole
// days; 0 keeps for good, over 366000 counts as 0) plus the parsed
// BIRDCAGE_INTERNAL_RANGES the protected-mark backfill needs.
// *FromHost is true when the host's variable set that period (issue #49 K2);
// the days are then the host's value, else the built-in default, which a
// saved settings row overrides. ResolveKeep is the one place the period in
// force is worked out; RunRetention calls it on every run.
type RetentionPolicy struct {
	AlertsDays      int
	MailDays        int
	HistoryDays     int
	AlertsFromHost  bool
	MailFromHost    bool
	HistoryFromHost bool
	InternalRanges  []*net.IPNet
}

// effectiveKeepDays: negative is refused; 0 and anything over
// maxRetentionDays (a window no stored row can be that old for, and one
// that would overflow AddDate) keep for good.
func effectiveKeepDays(days int) (int, error) {
	switch {
	case days < 0:
		return 0, fmt.Errorf("keep period of %d days is negative", days)
	case days > maxRetentionDays:
		return 0, nil
	}
	return days, nil
}

// RetentionResult is what one RunRetention run removed. History is keyed
// by table name.
type RetentionResult struct {
	Alerts  int64
	Mail    int64
	History map[string]int64
}

// RetentionError is one kind's failure in a RunRetention run.
type RetentionError struct {
	Kind string
	Err  error
}

func (e *RetentionError) Error() string { return "retention " + e.Kind + ": " + e.Err.Error() }
func (e *RetentionError) Unwrap() error { return e.Err }

// ProtectedAlert is the one function that decides the sticky mark, used
// by ingest at insert and by the backfill. An alert is protected iff it is
// not synthetic and either comes from the poisoner (link-local by
// construction), or its source is inside and either the hit carries
// something the visitor tried or raw does not decode as OpenCanary
// logdata. "Tried" is triedForFound's boolean, never a comparison of its
// text with the service name (a share or user may be named like it).
func ProtectedAlert(service, sourceIP, raw string, synthetic bool, internalRanges []*net.IPNet) bool {
	if synthetic {
		return false
	}
	if service == poisonerService {
		return true
	}
	if !isInside(sourceIP, internalRanges) {
		return false
	}
	if _, found := triedForFound(service, raw); found {
		return true
	}
	return extractLogData(raw) == nil
}

// BackfillProtectedAlerts decides every alert no binary that knows the rule
// has decided (protected_decided = 0), with ProtectedAlert and the given
// ranges, oldest first, 500 rows to a transaction. It only ever sets the
// mark, and never decides a decided row again. A stop leaves whole committed batches; the
// rows left are still undecided, so the next call carries on with them.
// Returns rows newly marked.
func BackfillProtectedAlerts(ctx context.Context, database *db.DB, internalRanges []*net.IPNet) (int64, error) {
	var marked int64
	cursor := ""
	for {
		if err := ctx.Err(); err != nil {
			return marked, err
		}
		n, last, scanned, err := backfillBatch(ctx, database, internalRanges, cursor)
		if err != nil {
			return marked, err
		}
		marked += n
		if scanned < retentionBatch {
			return marked, nil
		}
		cursor = last
	}
}

// undecidedAlerts is the FROM and WHERE that select the alerts not decided
// yet. The 0 is a literal so the partial index idx_alerts_undecided serves the
// read. SQLite is told to use that index: after an ANALYZE taken while every
// alert was undecided it would walk a full index instead. Postgres has no such
// clause and picks it once its statistics are current.
func undecidedAlerts(database *db.DB) string {
	if database.Engine == db.SQLite {
		return `alerts INDEXED BY idx_alerts_undecided WHERE protected_decided = 0`
	}
	return `alerts WHERE protected_decided = 0`
}

func backfillBatch(ctx context.Context, database *db.DB, internalRanges []*net.IPNet, cursor string) (marked int64, last string, scanned int, err error) {
	tx, err := database.Begin(ctx)
	if err != nil {
		return 0, "", 0, fmt.Errorf("begin backfill batch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The cursor bounds a batch even where the planner reads another received_at
	// index. It is >=, not >: alerts tied on the last batch's final time may
	// still be undecided, and the decided ones no longer match.
	rows, err := tx.QueryContext(ctx, `
		SELECT id, service, source_ip, raw, synthetic, protected, received_at FROM `+undecidedAlerts(database)+` AND received_at >= ?
		ORDER BY received_at, id LIMIT ?`, cursor, retentionBatch)
	if err != nil {
		return 0, "", 0, fmt.Errorf("read alerts to mark: %w", err)
	}
	// protect gets the mark; rest is decided with its mark left as it is.
	var protect, rest []any
	for rows.Next() {
		var id int64
		var service, src, raw string
		var synthetic, protected int
		if err := rows.Scan(&id, &service, &src, &raw, &synthetic, &protected, &last); err != nil {
			_ = rows.Close()
			return 0, "", 0, fmt.Errorf("scan alert to mark: %w", err)
		}
		scanned++
		if protected == 0 && ProtectedAlert(service, src, raw, synthetic != 0, internalRanges) {
			protect = append(protect, id)
		} else {
			rest = append(rest, id)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, "", 0, fmt.Errorf("iterate alerts to mark: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, "", 0, fmt.Errorf("close alerts to mark: %w", err)
	}
	// The unmarked rows go first: marking writes the alert_storage row through
	// its trigger, and a delete locks alerts before that row, so on Postgres
	// the other order could deadlock with one.
	if len(rest) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE alerts SET protected_decided = 1 WHERE id IN (`+placeholders(len(rest))+`)`, rest...); err != nil {
			return 0, "", 0, fmt.Errorf("mark alerts decided: %w", err)
		}
	}
	if len(protect) > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET protected = 1, protected_decided = 1 WHERE id IN (`+placeholders(len(protect))+`)`, protect...)
		if err != nil {
			return 0, "", 0, fmt.Errorf("mark alerts protected: %w", err)
		}
		if marked, err = res.RowsAffected(); err != nil {
			return 0, "", 0, fmt.Errorf("count marked alerts: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, "", 0, fmt.Errorf("commit backfill batch: %w", err)
	}
	return marked, last, scanned, nil
}

// ensureProtectedBackfill decides the undecided alerts at the start of every
// run, not once per database: an older binary can store more of them at any
// time (a rollback). RunRetention prunes no alert when it fails, so a failed
// or stopped marking leaves everything in place and the next run retries.
func ensureProtectedBackfill(ctx context.Context, database *db.DB, ranges []*net.IPNet) error {
	marked, err := BackfillProtectedAlerts(ctx, database, ranges)
	if err != nil {
		return err
	}
	if marked > 0 {
		slog.Info("store: marked alerts stored by an older version protected before the retention prune", "alerts", marked)
	}
	return nil
}

// retentionBatchCommitted, when non-nil, is called after each prune
// batch's transaction has committed (kind is "alerts", "mail" or
// "history"; rows is how many rows that batch deleted).
var retentionBatchCommitted func(kind string, rows int)

// retentionBatchChecked, when non-nil, is called inside each prune batch's
// transaction after the kind's lock is held and the period in force is
// re-checked, before the candidates are read.
var retentionBatchChecked func(kind string)

// retentionBeforeDelete, when non-nil, is called inside a prune batch's
// transaction after the candidates are read and before the first DELETE, only
// when at least one is due, with a copy of the due keys.
var retentionBeforeDelete func(tx db.Conn, table string, keys []any)

// RunRetention decides the alerts still undecided (before any alert prune),
// then prunes alerts, sent mail and history, each kind independently: a
// kind that fails is reported in the returned error (a *RetentionError
// each, joined) and stops neither the others nor the caller. The result
// holds what was removed, failed kinds included, up to the failure.
func RunRetention(ctx context.Context, database *db.DB, p RetentionPolicy, now time.Time) (RetentionResult, error) {
	res := RetentionResult{History: map[string]int64{}}
	if now.IsZero() {
		return res, errors.New("store: RunRetention: now is zero; callers must set it")
	}
	now = now.UTC()
	var errs []error
	fail := func(kind string, err error) { errs = append(errs, &RetentionError{Kind: kind, Err: err}) }

	// The periods in force, read now so a save applies from this run (K3).
	keep, err := ResolveKeep(ctx, database, p)
	if err != nil {
		for _, kind := range []string{RetentionKindAlerts, RetentionKindMail, RetentionKindHistory} {
			fail(kind, fmt.Errorf("read the keep period in force: %w", err))
		}
		return res, errors.Join(errs...)
	}
	for _, key := range keep.bad {
		slog.Error("store: a saved keep period does not parse; nothing of this kind is removed by age until it is saved again",
			"key", string(key))
	}

	if err := ensureProtectedBackfill(ctx, database, p.InternalRanges); err != nil {
		fail(RetentionKindAlerts, fmt.Errorf("mark protected alerts: %w", err))
	} else if keep.Alerts.Days > 0 {
		counts, err := pruneKind(ctx, database, p, keepKind(RetentionKindAlerts), AuditActionAlertsPruned, keep.Alerts, now, alertSpecs())
		res.Alerts = counts["alerts"]
		if err != nil {
			fail(RetentionKindAlerts, err)
		}
	}

	if keep.Mail.Days > 0 {
		counts, err := pruneKind(ctx, database, p, keepKind(RetentionKindMail), AuditActionMailPruned, keep.Mail, now, mailSpecs())
		res.Mail = counts["mail_outbox"]
		if err != nil {
			fail(RetentionKindMail, err)
		}
	}

	if keep.History.Days > 0 {
		counts, err := pruneKind(ctx, database, p, keepKind(RetentionKindHistory), AuditActionHistoryPruned, keep.History, now, historySpecs())
		for t, n := range counts {
			if n > 0 {
				res.History[t] = n
			}
		}
		if err != nil {
			fail(RetentionKindHistory, err)
		}
	}
	return res, errors.Join(errs...)
}

// keepSetting names where a period in force came from, for the prune's
// audit row: the host variable, or the saved settings row.
func keepSetting(kind string, p KeepPeriod) string {
	k, _ := KeepKindByName(kind)
	if p.Source == KeepSourceSaved {
		return "saved setting " + string(k.Key)
	}
	return k.Variable
}

// timestampPattern is the shape every stored timestamp has (RFC3339Nano
// text, "2006-01-02T15:04:05..."); a value that does not match it is
// reported, kept and never removed.
// It is written as a literal in the probe's SQL (never a bound parameter) so
// the partial index idx_alerts_bad_received_at, whose WHERE text is the same,
// serves it.
const timestampPattern = "'____-__-__T__:__:__%'"

// stamp parses a stored timestamp.
func stamp(s string) (time.Time, error) { return time.Parse(receivedAtLayout, s) }

// pruneSpec is one table's share of a kind: how to find candidates and
// how to remove them.
type pruneSpec struct {
	table  string // table pruned; the key of the counts
	key    string // single-column primary key
	intKey bool   // key is an integer (else text)
	// cols are the columns after the key the due check reads, all as text.
	cols []string
	// where is the SQL pre-filter over the stored text, with one "?" for
	// the cutoff's whole-second prefix. It may be a superset of what is due;
	// due is the exact test.
	where string
	// due decides from cols whether a candidate is old enough. bad is the
	// first value that failed to parse, which is logged and kept.
	due func(vals []sql.NullString, cutoff, now time.Time) (ok bool, bad string)
	// guard is appended to the delete, so a row that stopped being
	// eligible (or is protected) is never removed even if a read said so.
	guard string
	// alsoDelete are tables whose rows go with the candidate, by the same
	// key, in the same transaction, before it.
	alsoDelete []string
	// seek, when set, names cols[0] as the order the batches walk: a keyset
	// on (seek, key) rather than key alone, so a partial index on
	// (seek, key) serves every batch from its cursor with no sort.
	seek bool
	// probe lists columns checked for malformed stored timestamps.
	probe []string
}

// col0 is the due test for one nullable timestamp column.
func col0(vals []sql.NullString, cutoff, _ time.Time) (bool, string) {
	if !vals[0].Valid {
		return false, ""
	}
	t, err := stamp(vals[0].String)
	if err != nil {
		return false, vals[0].String
	}
	return t.Before(cutoff), ""
}

func alertSpecs() []pruneSpec {
	return []pruneSpec{{
		table: "alerts", key: "id", intKey: true,
		cols:  []string{"received_at"},
		where: `received_at < ? AND protected = 0`,
		seek:  true,
		due:   col0,
		guard: ` AND protected = 0 AND protected_decided = 1`,
		probe: []string{"received_at"},
	}}
}

func mailSpecs() []pruneSpec {
	return []pruneSpec{{
		table: "mail_outbox", key: "id", intKey: true,
		cols:  []string{"sent_at"},
		where: `sent_at IS NOT NULL AND sent_at < ?`,
		due:   col0,
		guard: ` AND sent_at IS NOT NULL`,
		probe: []string{"sent_at"},
	}}
}

const enrolmentFinalStates = `'` + string(EnrolmentStateVerified) + `', '` + string(EnrolmentStateExpired) + `', '` + string(EnrolmentStateFailed) + `'`

func historySpecs() []pruneSpec {
	return []pruneSpec{
		{
			// Finished state periods; open ones (ended_at NULL) stay.
			table: "agent_state_periods", key: "id", intKey: true,
			cols:  []string{"ended_at"},
			where: `ended_at IS NOT NULL AND ended_at < ?`,
			due:   col0,
			guard: ` AND ended_at IS NOT NULL`,
			probe: []string{"ended_at"},
		},
		{
			// Revoked tokens; active ones stay.
			table: "agent_tokens", key: "id",
			cols:  []string{"revoked_at"},
			where: `revoked_at IS NOT NULL AND revoked_at < ?`,
			due:   col0,
			guard: ` AND revoked_at IS NOT NULL`,
			probe: []string{"revoked_at"},
		},
		{
			// Enrolment sessions in a final state, from burned_at, else the
			// last deadline that has passed. The pre-filter is a necessary
			// condition (the reference time is never before it); due is exact.
			table: "enrolment_sessions", key: "id",
			cols:  []string{"burned_at", "first_contact_deadline", "window_deadline"},
			where: `state IN (` + enrolmentFinalStates + `) AND COALESCE(burned_at, first_contact_deadline) < ?`,
			due:   enrolmentDue,
			guard: ` AND state IN (` + enrolmentFinalStates + `)`,
			probe: []string{"burned_at", "first_contact_deadline", "window_deadline"},
		},
		{
			// Certs already expired for longer than the period. A revoked
			// cert that has not expired stays for revocation checks.
			table: "client_certs", key: "id", intKey: true,
			cols:  []string{"not_after"},
			where: `not_after < ?`,
			due:   col0,
			probe: []string{"not_after"},
		},
		{
			// Self-test runs from completed_at, else deadline_at, with their
			// targets. Each agent's newest run is kept, and so is its latest
			// completed run (store.LatestCompletedSelfTestRun feeds the health
			// state). Newer is by whole-second prefix: a tie keeps both.
			table: "self_test_runs", key: "command_id",
			cols: []string{"completed_at", "deadline_at"},
			where: `COALESCE(completed_at, deadline_at) < ?
				AND EXISTS (SELECT 1 FROM self_test_runs n WHERE n.agent_id = self_test_runs.agent_id
					AND substr(n.issued_at, 1, 19) > substr(self_test_runs.issued_at, 1, 19))
				AND (completed_at IS NULL OR EXISTS (SELECT 1 FROM self_test_runs c WHERE c.agent_id = self_test_runs.agent_id
					AND c.completed_at IS NOT NULL AND substr(c.completed_at, 1, 19) > substr(self_test_runs.completed_at, 1, 19)))`,
			due:        selfTestDue,
			alsoDelete: []string{"self_test_targets"},
			probe:      []string{"completed_at", "deadline_at"},
		},
	}
}

func enrolmentDue(vals []sql.NullString, cutoff, now time.Time) (bool, string) {
	burned, first, window := vals[0], vals[1], vals[2]
	if burned.Valid {
		t, err := stamp(burned.String)
		if err != nil {
			return false, burned.String
		}
		return t.Before(cutoff), ""
	}
	ref, err := stamp(first.String)
	if err != nil {
		return false, first.String
	}
	if window.Valid {
		w, err := stamp(window.String)
		if err != nil {
			return false, window.String
		}
		if !w.After(now) && w.After(ref) {
			ref = w
		}
	}
	return ref.Before(cutoff), ""
}

func selfTestDue(vals []sql.NullString, cutoff, _ time.Time) (bool, string) {
	completed, deadline := vals[0], vals[1]
	use := deadline
	if completed.Valid {
		use = completed
	}
	if !use.Valid {
		return false, ""
	}
	t, err := stamp(use.String)
	if err != nil {
		return false, use.String
	}
	return t.Before(cutoff), ""
}

// keepKind is the KeepKind named kind (one of RetentionKind*).
func keepKind(kind string) KeepKind {
	k, _ := KeepKindByName(kind)
	return k
}

// pruneKind prunes every table of one kind, in order, at period (what the
// run resolved from p), and returns the rows removed per table. The audit
// row is written in the last batch of the last table, or in the batch that
// finds the period changed.
func pruneKind(ctx context.Context, database *db.DB, p RetentionPolicy, kk KeepKind, action string, period KeepPeriod, now time.Time, specs []pruneSpec) (map[string]int64, error) {
	days := period.Days
	cutoff := now.AddDate(0, 0, -days).Truncate(time.Second)
	k := &kindRun{
		database: database, kind: kk.Kind, action: action, setting: keepSetting(kk.Kind, period), days: days, now: now, cutoff: cutoff,
		cutoffText: cutoff.Format("2006-01-02T15:04:05"),
		counts:     map[string]int64{},
		policy:     p, keepKind: kk, period: period,
	}
	for i, spec := range specs {
		if err := k.probe(ctx, spec); err != nil {
			return k.counts, err
		}
		if err := k.pruneTable(ctx, spec, i == len(specs)-1); err != nil {
			return k.counts, err
		}
		if k.stopped {
			slog.Info("store: the keep period changed during the run; the rest is left for the next run", "kind", k.kind)
			break
		}
	}
	return k.counts, nil
}

type kindRun struct {
	database   *db.DB
	kind       string
	action     string
	setting    string
	days       int
	now        time.Time
	cutoff     time.Time
	cutoffText string
	counts     map[string]int64

	policy   RetentionPolicy
	keepKind KeepKind
	period   KeepPeriod // the period in force when the run resolved it
	stopped  bool       // a batch found the period changed; the kind stops
}

func (k *kindRun) total(extra map[string]int64) int64 {
	var n int64
	for _, c := range k.counts {
		n += c
	}
	for _, c := range extra {
		n += c
	}
	return n
}

// probe logs, once per run, rows whose timestamp columns are not
// timestamps. They are kept: a text pre-filter alone would never reach
// one that sorts after the cutoff, and could not tell the operator why a
// row stays. Rows that sort before the cutoff are logged by pruneTable.
func (k *kindRun) probe(ctx context.Context, spec pruneSpec) error {
	for _, col := range spec.probe {
		rows, err := k.database.QueryContext(ctx,
			`SELECT `+spec.key+`, `+col+` FROM `+spec.table+`
			 WHERE `+col+` >= ? AND `+col+` NOT LIKE `+timestampPattern+`
			 ORDER BY `+spec.key+` LIMIT 20`, k.cutoffText)
		if err != nil {
			return fmt.Errorf("check %s.%s timestamps: %w", spec.table, col, err)
		}
		for rows.Next() {
			var key, val sql.NullString
			if err := rows.Scan(&key, &val); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan %s.%s timestamp check: %w", spec.table, col, err)
			}
			warnBadStamp(spec.table, col, key.String, val.String)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("iterate %s.%s timestamp check: %w", spec.table, col, err)
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("close %s.%s timestamp check: %w", spec.table, col, err)
		}
	}
	return nil
}

func warnBadStamp(table, col, key, val string) {
	if len(val) > 64 {
		val = val[:64]
	}
	slog.Warn("store: retention skipped a row whose timestamp does not parse; it is kept",
		"table", table, "column", col, "key", key, "value", val)
}

// cursor is where a table's keyset walk resumes: after (at, key) when the
// spec seeks by a timestamp column, after key alone otherwise.
type cursor struct {
	at  string
	key any
}

func (k *kindRun) pruneTable(ctx context.Context, spec pruneSpec, lastSpec bool) error {
	cur := cursor{}
	if spec.intKey {
		cur.key = int64(0)
	} else {
		cur.key = ""
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, scanned, err := k.batch(ctx, spec, cur, lastSpec)
		if err != nil {
			return err
		}
		if k.stopped || scanned < retentionBatch {
			return nil
		}
		cur = next
	}
}

// batch is one transaction: read up to retentionBatch candidates after
// cursor, delete the due ones, and (in the kind's final batch) append the
// audit row, then commit. Counts and the hook move only after the commit.
func (k *kindRun) batch(ctx context.Context, spec pruneSpec, cur cursor, lastSpec bool) (next cursor, scanned int, err error) {
	tx, err := k.database.Begin(ctx)
	if err != nil {
		return cursor{}, 0, fmt.Errorf("begin %s batch: %w", spec.table, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Lock, re-check, act: with the kind's lock held no save can land until
	// this batch commits, so the deletes below are made under the period
	// read here. If it is no longer the one the run started with, stop the
	// kind rather than recompute: the cursor has already passed rows a new
	// cutoff would make due, and one audit row covers one period.
	if err := lockKeep(ctx, tx, k.keepKind); err != nil {
		return cursor{}, 0, err
	}
	inForce, _, err := resolveKeepKind(ctx, tx, k.policy, k.keepKind)
	if err != nil {
		return cursor{}, 0, fmt.Errorf("re-check the keep period in force: %w", err)
	}
	if inForce != k.period {
		if k.total(nil) > 0 {
			if _, err := audit.Append(ctx, tx, k.auditEntry(k.counts)); err != nil {
				return cursor{}, 0, fmt.Errorf("record %s: %w", k.action, err)
			}
		}
		if err := tx.Commit(); err != nil {
			return cursor{}, 0, fmt.Errorf("commit %s stop: %w", spec.table, err)
		}
		k.stopped = true
		return cur, 0, nil
	}
	if retentionBatchChecked != nil {
		retentionBatchChecked(k.kind)
	}

	selectCols := spec.key
	for _, c := range spec.cols {
		selectCols += ", " + c
	}
	query := `SELECT ` + selectCols + ` FROM ` + spec.table +
		` WHERE (` + spec.where + `) AND ` + spec.key + ` > ? ORDER BY ` + spec.key + ` LIMIT ?`
	args := []any{k.cutoffText, cur.key, retentionBatch}
	if spec.seek {
		at := spec.cols[0]
		query = `SELECT ` + selectCols + ` FROM ` + spec.table +
			` WHERE (` + spec.where + `) AND (` + at + ` > ? OR (` + at + ` = ? AND ` + spec.key + ` > ?))` +
			` ORDER BY ` + at + `, ` + spec.key + ` LIMIT ?`
		args = []any{k.cutoffText, cur.at, cur.at, cur.key, retentionBatch}
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return cursor{}, 0, fmt.Errorf("read %s candidates: %w", spec.table, err)
	}
	var due []any
	for rows.Next() {
		var key any
		if spec.intKey {
			key = new(int64)
		} else {
			key = new(string)
		}
		vals := make([]sql.NullString, len(spec.cols))
		dest := []any{key}
		for i := range vals {
			dest = append(dest, &vals[i])
		}
		if err := rows.Scan(dest...); err != nil {
			_ = rows.Close()
			return cursor{}, 0, fmt.Errorf("scan %s candidate: %w", spec.table, err)
		}
		scanned++
		var id any
		if spec.intKey {
			id = *key.(*int64)
		} else {
			id = *key.(*string)
		}
		next = cursor{key: id}
		if spec.seek && vals[0].Valid {
			next.at = vals[0].String
		}
		ok, bad := spec.due(vals, k.cutoff, k.now)
		if bad != "" {
			warnBadStamp(spec.table, strings.Join(spec.cols, "/"), fmt.Sprint(id), bad)
		}
		if ok {
			due = append(due, id)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return cursor{}, 0, fmt.Errorf("iterate %s candidates: %w", spec.table, err)
	}
	if err := rows.Close(); err != nil {
		return cursor{}, 0, fmt.Errorf("close %s candidates: %w", spec.table, err)
	}

	deleted := map[string]int64{}
	if len(due) > 0 {
		if retentionBeforeDelete != nil {
			retentionBeforeDelete(tx, spec.table, append([]any(nil), due...))
		}
		in := `(` + placeholders(len(due)) + `)`
		for _, t := range spec.alsoDelete {
			res, err := tx.ExecContext(ctx, `DELETE FROM `+t+` WHERE `+spec.key+` IN `+in, due...)
			if err != nil {
				return cursor{}, 0, fmt.Errorf("delete %s: %w", t, err)
			}
			if deleted[t], err = res.RowsAffected(); err != nil {
				return cursor{}, 0, fmt.Errorf("count deleted %s: %w", t, err)
			}
		}
		// The guard is part of the delete itself: an alert that is protected,
		// or not yet decided protected or not (issue #235), is never removed,
		// whatever the read above saw.
		res, err := tx.ExecContext(ctx, `DELETE FROM `+spec.table+` WHERE `+spec.key+` IN `+in+spec.guard, due...)
		if err != nil {
			return cursor{}, 0, fmt.Errorf("delete %s: %w", spec.table, err)
		}
		if deleted[spec.table], err = res.RowsAffected(); err != nil {
			return cursor{}, 0, fmt.Errorf("count deleted %s: %w", spec.table, err)
		}
	}

	if lastSpec && scanned < retentionBatch && k.total(deleted) > 0 {
		merged := map[string]int64{}
		for t, n := range k.counts {
			merged[t] += n
		}
		for t, n := range deleted {
			merged[t] += n
		}
		if _, err := audit.Append(ctx, tx, k.auditEntry(merged)); err != nil {
			return cursor{}, 0, fmt.Errorf("record %s: %w", k.action, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return cursor{}, 0, fmt.Errorf("commit %s batch: %w", spec.table, err)
	}

	var batchRows int64
	for t, n := range deleted {
		k.counts[t] += n
		batchRows += n
	}
	if batchRows > 0 && retentionBatchCommitted != nil {
		retentionBatchCommitted(k.kind, int(batchRows))
	}
	return next, scanned, nil
}

func (k *kindRun) auditEntry(counts map[string]int64) audit.Entry {
	var total int64
	tables := make([]string, 0, len(counts))
	for t, n := range counts {
		if n > 0 {
			total += n
			tables = append(tables, t)
		}
	}
	sort.Strings(tables)
	parts := make([]string, len(tables))
	for i, t := range tables {
		parts[i] = fmt.Sprintf("%s=%d", t, counts[t])
	}
	return audit.Entry{
		Action: k.action,
		Target: k.kind,
		Reason: fmt.Sprintf("removed %d rows older than %d days (cutoff %s, %s): %s",
			total, k.days, k.cutoff.Format(time.RFC3339), k.setting, strings.Join(parts, ", ")),
		TriggeredBy: "retention",
		CreatedAt:   k.now,
	}
}
