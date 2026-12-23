package store

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #219: ListScanSnapshots takes a limit, as ListFindings' Limit does
// (#213): at most limit rows, newest first (ORDER BY id DESC kept), 0 means
// all. The API asks for limit+1 to learn whether the list was cut.
func TestListScanSnapshotsLimit(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		insertCanary(t, database, Canary{ID: "scanner-a", Name: "scanner-a", Lane: "lan", EnrolledAt: mustParse(t, "2026-01-01T00:00:00Z")})
		const n = 4
		for i := 0; i < n; i++ {
			at := time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC)
			recordScanSnapshot(t, database, ScanSnapshot{
				CanaryID: "scanner-a", TakenAt: at, ReceivedAt: at, Status: ScanStatusFailed, Reason: "x",
			})
		}

		got, err := ListScanSnapshots(ctx, database, n-1)
		if err != nil {
			t.Fatalf("ListScanSnapshots: %v", err)
		}
		if len(got) != n-1 {
			t.Fatalf("limit %d over %d rows: got %d, want %d", n-1, n, len(got), n-1)
		}
		for i := 1; i < len(got); i++ {
			if got[i-1].ID <= got[i].ID {
				t.Errorf("ids not strictly descending: %d then %d", got[i-1].ID, got[i].ID)
			}
		}
		all, err := ListScanSnapshots(ctx, database, n-1+1)
		if err != nil || len(all) != n {
			t.Fatalf("limit %d (limit+1 peek): %d rows, err %v; want %d", n, len(all), err, n)
		}
		if got[0].ID != all[0].ID {
			t.Errorf("limited list starts at id %d, want the newest (%d)", got[0].ID, all[0].ID)
		}
		if zero, err := ListScanSnapshots(ctx, database, 0); err != nil || len(zero) != n {
			t.Errorf("limit 0: %d rows, err %v; want all %d", len(zero), err, n)
		}
	})
}
