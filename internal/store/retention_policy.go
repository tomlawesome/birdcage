package store

// Compile stubs for issue #49 slice 1 (tests first). No behaviour: the
// builder replaces every body here. Signatures are the ones the slice 1
// tests are written against; see internal/store/retention_policy_test.go.

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

var errRetentionNotImplemented = errors.New("store: #49 retention not implemented")

// RetentionPolicy is the three keep periods (whole days; 0 keeps for
// good, over 366000 counts as 0) plus the parsed BIRDCAGE_INTERNAL_RANGES
// the one-off protected-mark backfill needs.
type RetentionPolicy struct {
	AlertsDays     int
	MailDays       int
	HistoryDays    int
	InternalRanges []*net.IPNet
}

// RetentionResult is what one RunRetention run removed. History is keyed
// by table name.
type RetentionResult struct {
	Alerts  int64
	Mail    int64
	History map[string]int64
}

// RunRetention runs the one-off backfill (before its first prune), then
// prunes alerts, sent mail and history, each kind independently.
func RunRetention(ctx context.Context, database *db.DB, p RetentionPolicy, now time.Time) (RetentionResult, error) {
	return RetentionResult{}, errRetentionNotImplemented
}

// ProtectedAlert is the one function that decides the sticky mark, used
// by ingest at insert and by the backfill.
func ProtectedAlert(service, sourceIP, raw string, synthetic bool, internalRanges []*net.IPNet) bool {
	return false
}

// BackfillProtectedAlerts marks existing alerts with ProtectedAlert and
// the given ranges; it only ever sets the mark. Returns rows newly marked.
func BackfillProtectedAlerts(ctx context.Context, database *db.DB, internalRanges []*net.IPNet) (int64, error) {
	return 0, errRetentionNotImplemented
}

// retentionBatchCommitted, when non-nil, is called after each prune
// batch's transaction has committed (kind is "alerts", "mail" or
// "history"; rows is how many rows that batch deleted).
var retentionBatchCommitted func(kind string, rows int)
