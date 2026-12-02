package store

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 2 (fold repeated alerts at ingest): reader tests.
//
// Surface assumed from the builder: columns alerts.repeats (INTEGER NOT NULL
// DEFAULT 1) and alerts.last_received_at (nullable TEXT, same layout as
// received_at); store.Alert gains Repeats int and LastReceivedAt string
// (empty when unset). The fixtures here write those columns with plain SQL,
// the way ingest leaves them after folding.

const (
	foldInstance = "node-fold"
	foldSource   = "203.0.113.9"
)

// insertFoldedGroup stores what ingest leaves after eight events for one key
// inside a minute: five rows, the fifth carrying repeats 4 and a
// last_received_at of start+7s. It returns the id of the fifth row.
func insertFoldedGroup(t *testing.T, database *db.DB, start time.Time) int64 {
	t.Helper()
	for i := 0; i < 5; i++ {
		at := start.Add(time.Duration(i) * time.Second).UTC().Format(time.RFC3339Nano)
		insertAlertRaw(t, database, foldInstance, foldSource, 22, "ssh", `{"logdata":{}}`, at)
	}
	var id int64
	if err := database.QueryRow(`SELECT MAX(id) FROM alerts WHERE instance_id = ?`, foldInstance).Scan(&id); err != nil {
		t.Fatalf("find the fifth row: %v", err)
	}
	last := start.Add(7 * time.Second).UTC().Format(time.RFC3339Nano)
	if _, err := database.Exec(`UPDATE alerts SET repeats = 4, last_received_at = ? WHERE id = ?`, last, id); err != nil {
		t.Fatalf("set the counter on the fifth row: %v", err)
	}
	return id
}

// F6: every count of alerts counts events, not rows.
func TestFoldF6_CountsCountEventsNotRows(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		start := mustParse(t, "2026-03-01T12:00:00Z")
		now := start.Add(5 * time.Minute)
		insertCanary(t, database, Canary{
			ID: foldInstance, Name: "fold", Lane: "lan",
			HeartbeatIntervalS: 60, EnrolledAt: start.Add(-time.Hour),
		})
		insertFoldedGroup(t, database, start)

		stats, err := GetStats(context.Background(), database, now)
		if err != nil {
			t.Fatalf("GetStats: %v", err)
		}
		if stats.Total != 8 {
			t.Errorf("GetStats total = %d, want 8 (five rows standing for eight events)", stats.Total)
		}
		if stats.Last24h != 8 {
			t.Errorf("GetStats last 24h = %d, want 8", stats.Last24h)
		}
		// Unchanged by the fold: one source, one instance.
		if stats.DistinctSources != 1 || stats.Instances != 1 {
			t.Errorf("distinct sources/instances = %d/%d, want 1/1", stats.DistinctSources, stats.Instances)
		}

		instances, err := ListInstances(context.Background(), database)
		if err != nil {
			t.Fatalf("ListInstances: %v", err)
		}
		if len(instances) != 1 || instances[0].Count != 8 {
			t.Errorf("ListInstances = %+v, want one instance with count 8", instances)
		}

		c := findCanary(t, listCanaries(t, database, now, rangeDurations[DefaultRange]), foldInstance)
		if c.Hits != 8 {
			t.Errorf("canary tile hits = %d, want 8", c.Hits)
		}

		visitors, err := ListVisitors(context.Background(), database, now, VisitorFilter{
			Since: now.Add(-24 * time.Hour), Until: now,
		}, nil)
		if err != nil {
			t.Fatalf("ListVisitors: %v", err)
		}
		if len(visitors) != 1 {
			t.Fatalf("visitors = %+v, want exactly one", visitors)
		}
		v := visitors[0]
		if v.Hits != 8 {
			t.Errorf("visitor hits = %d, want 8", v.Hits)
		}
		if len(v.Canaries) != 1 || v.Canaries[0].Hits != 8 {
			t.Errorf("visitor per-canary hits = %+v, want one canary with 8", v.Canaries)
		}
		// The repeat line (R1 on #49) replaced F6's "the kind does not depend
		// on how many events a row stands for": a fold row is a burst, and a
		// burst is a repeat.
		if v.Kind != KindRepeat {
			t.Errorf("visitor kind = %q, want %q (a fold row is a burst, and a burst is a repeat)", v.Kind, KindRepeat)
		}
	})
}

// F6, range rule: a row belongs to the range of its received_at. The counter
// row was received at start+4s, so it is inside a window ending at start+5s
// even though its last_received_at (start+7s) is after that bound.
func TestFoldF6_RowBelongsToTheRangeOfItsReceivedAt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		start := mustParse(t, "2026-03-02T12:00:00Z")
		now := start.Add(5 * time.Second)
		insertFoldedGroup(t, database, start)

		stats, err := GetStats(context.Background(), database, now)
		if err != nil {
			t.Fatalf("GetStats: %v", err)
		}
		if stats.Last24h != 8 {
			t.Errorf("last 24h = %d, want 8 (the range is decided by received_at, not last_received_at)", stats.Last24h)
		}
	})
}

// F14: last seen uses last_received_at when the newest row has one.
func TestFoldF14_ListInstancesLastSeenIsTheLastFoldedEvent(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		start := mustParse(t, "2026-03-01T12:00:00Z")
		insertFoldedGroup(t, database, start)

		instances, err := ListInstances(context.Background(), database)
		if err != nil {
			t.Fatalf("ListInstances: %v", err)
		}
		if len(instances) != 1 {
			t.Fatalf("instances = %+v, want one", instances)
		}
		want := start.Add(7 * time.Second)
		if !instances[0].LastSeen.Equal(want) {
			t.Errorf("last seen = %s, want %s (the eighth event's receive time)", instances[0].LastSeen, want)
		}
	})
}

// F7 (store half): ListAlerts reads the counter columns back.
func TestFoldF7_ListAlertsCarriesRepeatsAndLastReceivedAt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		start := mustParse(t, "2026-03-01T12:00:00Z")
		fifth := insertFoldedGroup(t, database, start)

		alerts, err := ListAlerts(context.Background(), database, AlertFilter{InstanceID: foldInstance})
		if err != nil {
			t.Fatalf("ListAlerts: %v", err)
		}
		if len(alerts) != 5 {
			t.Fatalf("alerts = %d rows, want 5", len(alerts))
		}
		for _, a := range alerts {
			if a.ID == fifth {
				if a.Repeats != 4 {
					t.Errorf("counter row repeats = %d, want 4", a.Repeats)
				}
				want := start.Add(7 * time.Second)
				got, err := time.Parse(time.RFC3339Nano, a.LastReceivedAt)
				if err != nil || !got.Equal(want) {
					t.Errorf("counter row last_received_at = %q, want %s", a.LastReceivedAt, want.Format(time.RFC3339Nano))
				}
				continue
			}
			if a.Repeats != 1 {
				t.Errorf("row %d repeats = %d, want 1", a.ID, a.Repeats)
			}
			if a.LastReceivedAt != "" {
				t.Errorf("row %d last_received_at = %q, want empty", a.ID, a.LastReceivedAt)
			}
		}
	})
}
