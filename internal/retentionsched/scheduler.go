// Package retentionsched runs issue #49's keep-period prune inside the
// server process, with no external scheduler: once shortly after start-up
// (StartupDelay) and then every Interval, so an item that becomes eligible
// is gone within the hour even with no new data arriving.
//
// The work is store.RunRetention (batched deletes, one audit row per kind
// that removed anything). This package only decides when it runs and what
// reaches the log: one INFO line per run that removed anything, and one
// ERROR naming the kind for each kind that failed. A failing kind stops
// neither the others nor the server; the next tick retries.
//
// It also recounts the alert storage totals once per process: at the first
// run, and at each later run until one recount succeeds.
package retentionsched

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

const (
	// StartupDelay is how long after start the first run happens; at most ten minutes.
	StartupDelay = 5 * time.Minute
	// Interval is how often later runs happen; at most one hour.
	Interval = time.Hour
)

// Scheduler holds what Tick needs: the database, the keep periods, the
// clock (so a test can pin it) and the logger.
type Scheduler struct {
	db     *db.DB
	policy store.RetentionPolicy
	now    func() time.Time
	log    *slog.Logger
	// recounted is set once a recount of alert_storage has succeeded.
	recounted bool
}

// New constructs a Scheduler.
func New(database *db.DB, policy store.RetentionPolicy, now func() time.Time, log *slog.Logger) *Scheduler {
	return &Scheduler{db: database, policy: policy, now: now, log: log}
}

// Tick runs one retention pass. It never returns an error and never lets
// a panic reach the server.
func (s *Scheduler) Tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("retention run panicked", "panic", fmt.Sprint(r))
		}
	}()
	if !s.recounted {
		s.recounted = s.recount(ctx)
	}
	res, err := store.RunRetention(ctx, s.db, s.policy, s.now().UTC())
	if res.Alerts > 0 || res.Mail > 0 || len(res.History) > 0 {
		s.log.Info("retention removed expired data", "alerts", res.Alerts, "mail", res.Mail, "history", historyText(res.History))
	}
	for _, e := range kindErrors(err) {
		s.log.Error("retention failed for "+e.Kind, "kind", e.Kind, "err", e.Err)
	}
}

// kindErrors unpacks RunRetention's joined per-kind errors. An error that
// is not a RetentionError (never expected) is reported under "unknown".
func kindErrors(err error) []*store.RetentionError {
	if err == nil {
		return nil
	}
	var out []*store.RetentionError
	var walk func(error)
	walk = func(e error) {
		if re, ok := e.(*store.RetentionError); ok {
			out = append(out, re)
			return
		}
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			for _, c := range j.Unwrap() {
				walk(c)
			}
			return
		}
		out = append(out, &store.RetentionError{Kind: "unknown", Err: e})
	}
	walk(err)
	return out
}

func historyText(m map[string]int64) string {
	if len(m) == 0 {
		return "0"
	}
	keys := make([]string, 0, len(m))
	for t := range m {
		keys = append(keys, t)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, t := range keys {
		parts[i] = fmt.Sprintf("%s=%d", t, m[t])
	}
	return strings.Join(parts, ",")
}

// Run runs Tick once after startupDelay, then every interval, until ctx is
// done.
func (s *Scheduler) Run(ctx context.Context, startupDelay, interval time.Duration) {
	timer := time.NewTimer(startupDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.Tick(ctx)
			timer.Reset(interval)
		}
	}
}

// recount rewrites the alert_storage totals from a fresh count, once per
// process. A change is logged as one WARN with both sets; a failure as one
// ERROR, and the clean-up goes on. It reports whether the recount succeeded.
func (s *Scheduler) recount(ctx context.Context) bool {
	before, after, err := store.RecountAlertStorage(ctx, s.db)
	if err != nil {
		s.log.Error("alert storage recount failed", "err", err)
		return false
	}
	if before != after {
		s.log.Warn("alert storage totals were wrong and have been recounted",
			"old_rows", before.Rows, "old_raw_bytes", before.RawBytes,
			"old_protected_rows", before.ProtectedRows, "old_protected_raw_bytes", before.ProtectedRawBytes,
			"new_rows", after.Rows, "new_raw_bytes", after.RawBytes,
			"new_protected_rows", after.ProtectedRows, "new_protected_raw_bytes", after.ProtectedRawBytes)
	}
	return true
}
