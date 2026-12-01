package retentionsched

// Issue #49 slice 3b: stubs so disk_budget_test.go compiles. The builder
// replaces this file with the real code and keeps the names and meanings.

import (
	"context"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// BudgetInterval is how often the disk-budget check runs (B3): once a minute.
// The stub is wrong on purpose.
const BudgetInterval time.Duration = 0

// SetDiskBudget gives the Scheduler the settings the budget check uses. Until
// it is called the budget check does nothing.
func (s *Scheduler) SetDiskBudget(p store.DiskBudgetPolicy) {}

// BudgetTick runs one budget check (store.RunDiskBudget with the scheduler's
// clock). It never returns an error and never lets a panic reach the server:
// a failure is logged as one ERROR naming the step, and neither the server
// nor Tick (the age-based clean-up) is affected (B20).
func (s *Scheduler) BudgetTick(ctx context.Context) {}
