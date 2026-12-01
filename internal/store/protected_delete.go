package store

// Issue #49 slice 2b: an admin deletes protected alerts, the one way they
// ever leave (they never expire by age).
//
// Standard patterns: validate, then act, all or nothing for a request by
// ids (every id must be eligible or nothing is touched); batched deletes
// with the guard in the DELETE itself, as the age-based cleanup does
// (retention_policy.go): each batch is its own transaction of at most
// retentionBatch rows, and the closing audit row commits in the last one;
// a delete that needs more than one batch also writes a start row with its
// first, so no batch is ever committed without a record (D13, D14). The
// DELETE carries `protected = 1` and the 24-hour bound whatever the caller
// passed, so a row that changed after the checks is skipped, never wrongly
// deleted.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/db"
)

// AuditProtectedDeleted is the audit action of one protected-alert delete.
const AuditProtectedDeleted = "alerts.protected_deleted"

// AuditProtectedDeleteStarted is written with the first batch of a delete
// that may need more than one: a start row with no closing row after it
// means a delete began and did not finish (write-ahead record).
const AuditProtectedDeleteStarted = "alerts.protected_delete_started"

// protectedDeleteHook is a test seam, nil in production. It is called with
// "batch-selected" (candidates read, DELETE not yet run, c is the batch's
// open transaction) and "batch-committed" (after each successful commit, c
// is nil).
var protectedDeleteHook func(stage string, c db.Conn)

// protectedMinAge is how old an alert must be before this route may take it.
const protectedMinAge = 24 * time.Hour

// ProtectedDelete is one request: exactly one of IDs and Before.
type ProtectedDelete struct {
	IDs    []int64   // alert ids; repeats count once
	Before time.Time // every protected alert received strictly before this
	Actor  string    // the signed-in admin, recorded as triggered_by
}

// ProtectedDeleteResult counts rows deleted (a fold row is one row).
type ProtectedDeleteResult struct {
	Deleted int
}

// ProtectedDeleteRefusal is the error for an ids request that names an
// alert that cannot be deleted. Nothing was deleted. Each id is listed
// under the first reason that applies: missing, not protected, too young.
type ProtectedDeleteRefusal struct {
	Missing, NotProtected, TooYoung []int64
}

func (r *ProtectedDeleteRefusal) Error() string {
	return fmt.Sprintf("protected delete refused: %d missing, %d not protected, %d under 24 hours old",
		len(r.Missing), len(r.NotProtected), len(r.TooYoung))
}

// protectedDeleteDetail is the audit row's Reason: one JSON object.
type protectedDeleteDetail struct {
	Rows       int     `json:"rows"`
	Mode       string  `json:"mode"`
	IDs        []int64 `json:"ids,omitempty"`
	Before     string  `json:"before,omitempty"`
	Oldest     string  `json:"oldest,omitempty"`
	Newest     string  `json:"newest,omitempty"`
	Incomplete bool    `json:"incomplete,omitempty"`
}

// DeleteProtectedAlerts deletes protected alerts at least 24 hours old,
// oldest first, retentionBatch rows per transaction, and writes one
// alerts.protected_deleted audit row (also when nothing matched), plus an
// alerts.protected_delete_started row with a full first batch. If a
// later batch fails, the rows already deleted stay deleted, the audit row
// is written with the count so far and incomplete true, and the error is
// returned with that count.
func DeleteProtectedAlerts(ctx context.Context, database *db.DB, req ProtectedDelete, now time.Time) (ProtectedDeleteResult, error) {
	if (len(req.IDs) > 0) == !req.Before.IsZero() {
		return ProtectedDeleteResult{}, errors.New("protected delete needs exactly one of ids and before")
	}
	if strings.TrimSpace(req.Actor) == "" {
		return ProtectedDeleteResult{}, errors.New("protected delete needs an actor")
	}
	limit := now.Add(-protectedMinAge).UTC().Format(receivedAtLayout)
	detail := protectedDeleteDetail{Mode: "before"}
	var ids []int64
	if len(req.IDs) > 0 {
		ids = sortedUnique(req.IDs)
		detail.Mode, detail.IDs = "ids", ids
		if err := checkProtectedIDs(ctx, database, ids, limit); err != nil {
			return ProtectedDeleteResult{}, err
		}
	} else {
		detail.Before = req.Before.UTC().Format(receivedAtLayout)
		if err := ctx.Err(); err != nil {
			return ProtectedDeleteResult{}, err
		}
	}
	// The checks are done: from here the delete and its records no longer
	// depend on the caller staying connected.
	ctx = context.WithoutCancel(ctx)

	// candidates: the rows this request may take, oldest first, keyset on id
	// (id order agrees with receipt order; see ListAlerts).
	where := `protected = 1 AND ` + receivedAtCompare(database.Engine, "<=") + ` AND id > ?`
	if ids != nil {
		where += ` AND id IN (` + placeholders(len(ids)) + `)`
	} else {
		where += ` AND ` + receivedAtCompare(database.Engine, "<")
	}

	var (
		total          int
		oldest, newest time.Time
		cursor         int64
		started        bool
	)
	var write func(tx db.Conn, action string, incomplete bool) error
	record := func(tx db.Conn, incomplete bool) error {
		return write(tx, AuditProtectedDeleted, incomplete)
	}
	write = func(tx db.Conn, action string, incomplete bool) error {
		d := detail
		d.Rows, d.Incomplete = total, incomplete
		if total > 0 && action == AuditProtectedDeleted {
			d.Oldest, d.Newest = oldest.UTC().Format(receivedAtLayout), newest.UTC().Format(receivedAtLayout)
		}
		reason, err := json.Marshal(d)
		if err != nil {
			return fmt.Errorf("encode %s: %w", action, err)
		}
		_, err = audit.Append(ctx, tx, audit.Entry{
			Action: action, Target: "alerts", Reason: string(reason),
			TriggeredBy: req.Actor, CreatedAt: now,
		})
		if err != nil {
			return fmt.Errorf("record %s: %w", action, err)
		}
		return nil
	}

	for {
		last, err := func() (last bool, err error) {
			tx, err := database.Begin(ctx)
			if err != nil {
				return false, fmt.Errorf("begin protected delete batch: %w", err)
			}
			defer func() { _ = tx.Rollback() }()

			// placeholders: limit, cursor, then the ids or the cutoff, then LIMIT
			qargs := []any{limit, cursor}
			if ids != nil {
				for _, id := range ids {
					qargs = append(qargs, id)
				}
			} else {
				qargs = append(qargs, detail.Before)
			}
			qargs = append(qargs, retentionBatch)
			rows, err := tx.QueryContext(ctx, `SELECT id FROM alerts WHERE `+where+` ORDER BY id LIMIT ?`, qargs...)
			if err != nil {
				return false, fmt.Errorf("read protected delete candidates: %w", err)
			}
			var due []any
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					_ = rows.Close()
					return false, fmt.Errorf("scan protected delete candidate: %w", err)
				}
				due = append(due, id)
				cursor = id
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return false, fmt.Errorf("iterate protected delete candidates: %w", err)
			}
			if err := rows.Close(); err != nil {
				return false, fmt.Errorf("close protected delete candidates: %w", err)
			}

			if protectedDeleteHook != nil {
				protectedDeleteHook("batch-selected", tx)
			}
			var stamps []time.Time
			n := 0
			if len(due) > 0 {
				// The guard is part of the delete itself.
				del, err := tx.QueryContext(ctx, `DELETE FROM alerts WHERE id IN (`+placeholders(len(due))+`)
					AND protected = 1 AND `+receivedAtCompare(database.Engine, "<=")+` RETURNING received_at`,
					append(append([]any{}, due...), limit)...)
				if err != nil {
					return false, fmt.Errorf("delete protected alerts: %w", err)
				}
				for del.Next() {
					var s string
					if err := del.Scan(&s); err != nil {
						_ = del.Close()
						return false, fmt.Errorf("scan deleted alert: %w", err)
					}
					if t, perr := time.Parse(receivedAtLayout, s); perr == nil {
						stamps = append(stamps, t)
					}
					n++
				}
				if err := del.Err(); err != nil {
					_ = del.Close()
					return false, fmt.Errorf("iterate deleted alerts: %w", err)
				}
				if err := del.Close(); err != nil {
					return false, fmt.Errorf("close delete: %w", err)
				}
			}

			// Counters move only after the commit.
			prevTotal, prevOldest, prevNewest := total, oldest, newest
			total += n
			widen(&oldest, &newest, stamps, prevTotal == 0)
			last = len(due) < retentionBatch
			switch {
			case last:
				if err := record(tx, false); err != nil {
					total, oldest, newest = prevTotal, prevOldest, prevNewest
					return false, err
				}
			case !started:
				// More may follow: the start row commits with the first batch.
				saved := total
				total = 0
				err := write(tx, AuditProtectedDeleteStarted, false)
				total = saved
				if err != nil {
					total, oldest, newest = prevTotal, prevOldest, prevNewest
					return false, err
				}
			}
			if err := tx.Commit(); err != nil {
				total, oldest, newest = prevTotal, prevOldest, prevNewest
				return false, fmt.Errorf("commit protected delete batch: %w", err)
			}
			if !last {
				started = true
			}
			if protectedDeleteHook != nil {
				protectedDeleteHook("batch-committed", nil)
			}
			return last, nil
		}()
		if err != nil {
			res := ProtectedDeleteResult{Deleted: total}
			if total > 0 {
				// Rows already gone stay gone: say so.
				if rerr := recordIncomplete(ctx, database, record); rerr != nil {
					err = errors.Join(err, rerr)
				}
			}
			return res, err
		}
		if last {
			return ProtectedDeleteResult{Deleted: total}, nil
		}
	}
}

// widen extends [oldest, newest] by stamps; first says the range is empty.
func widen(oldest, newest *time.Time, stamps []time.Time, first bool) {
	for _, t := range stamps {
		if first || t.Before(*oldest) {
			*oldest = t
		}
		if first || t.After(*newest) {
			*newest = t
		}
		first = false
	}
}

func recordIncomplete(ctx context.Context, database *db.DB, record func(db.Conn, bool) error) error {
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin incomplete record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := record(tx, true); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit incomplete record: %w", err)
	}
	return nil
}

func sortedUnique(in []int64) []int64 {
	out := append([]int64(nil), in...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	n := 0
	for i, v := range out {
		if i == 0 || v != out[n-1] {
			out[n] = v
			n++
		}
	}
	return out[:n]
}

// checkProtectedIDs is the all-or-nothing check for an ids request.
func checkProtectedIDs(ctx context.Context, database *db.DB, ids []int64, limit string) error {
	args := []any{limit}
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := database.QueryContext(ctx, `SELECT id, protected, CASE WHEN `+receivedAtCompare(database.Engine, "<=")+` THEN 1 ELSE 0 END
		FROM alerts WHERE id IN (`+placeholders(len(ids))+`)`, args...)
	if err != nil {
		return fmt.Errorf("check alerts to delete: %w", err)
	}
	defer func() { _ = rows.Close() }()
	found := map[int64][2]bool{}
	for rows.Next() {
		var id int64
		var prot, old int
		if err := rows.Scan(&id, &prot, &old); err != nil {
			return fmt.Errorf("scan alert to delete: %w", err)
		}
		found[id] = [2]bool{prot == 1, old == 1}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate alerts to delete: %w", err)
	}
	var ref ProtectedDeleteRefusal
	for _, id := range ids {
		f, ok := found[id]
		switch {
		case !ok:
			ref.Missing = append(ref.Missing, id)
		case !f[0]:
			ref.NotProtected = append(ref.NotProtected, id)
		case !f[1]:
			ref.TooYoung = append(ref.TooYoung, id)
		}
	}
	if len(ref.Missing)+len(ref.NotProtected)+len(ref.TooYoung) > 0 {
		return &ref
	}
	return nil
}
