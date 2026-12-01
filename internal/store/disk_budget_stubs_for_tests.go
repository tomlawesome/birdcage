package store

// Compile-only stand-ins for the seams of issue #49 slice 3b's addendum
// (B23 to B38), so the tests in disk_budget_addendum_test.go build before the
// behaviour exists. The builder replaces each with the real thing and deletes
// this file.

import "time"

// diskBudgetStatementLimit is how long one clean-up statement may run before
// it is cancelled (B23). Default 5 s.
var diskBudgetStatementLimit = 5 * time.Second

// diskBudgetJudgePage is called after each judge page, with the address and
// how many rows the page returned (B27). Production leaves it nil.
var diskBudgetJudgePage func(ip string, rows int)

// judgePoints keeps, per canary and per 10-minute UTC span, only the first and
// the last hit (B28). This stub keeps them all.
func judgePoints(hits []hitPoint) []hitPoint { return hits }
