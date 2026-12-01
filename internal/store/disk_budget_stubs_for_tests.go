package store

// Issue #49 slice 3b: stubs so the contract tests in disk_budget_test.go
// compile. The builder replaces this file with the real code and keeps every
// name, signature and meaning below (the tests are the contract and are not
// edited). Every function returns an error or zero until then.

import (
	"context"
	"errors"
	"net"
	"time"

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

// RunDiskBudget is the once-a-minute check and, when the size is over the
// budget, the clean-up run (B3 to B20). now is the clock for the 24-hour rule,
// the stored times and the daily repeats. Safe to call from two processes (B22).
func RunDiskBudget(ctx context.Context, database *db.DB, p DiskBudgetPolicy, now time.Time) (DiskBudgetResult, error) {
	return DiskBudgetResult{}, errors.New("RunDiskBudget: not implemented")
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

// GetAlertBudgetStatus reads the stored state, the totals and echoes the two
// settings from p, in one call (B19).
func GetAlertBudgetStatus(ctx context.Context, database *db.DB, p DiskBudgetPolicy) (AlertBudgetStatus, error) {
	return AlertBudgetStatus{}, errors.New("GetAlertBudgetStatus: not implemented")
}

// Seams. The run must call them as described; production leaves them nil or at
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
