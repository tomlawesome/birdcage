package store

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// Issue #290: steps 2 to 4 page through every row of a marked flood and must
// not save their cursor in a commit of its own after every page that took
// nothing (periodic checkpointing of a keyset cursor).

const cursorFloodRows = 15000 // 30 pages of 500

func cursorFlood(t *testing.T, database *db.DB) {
	t.Helper()
	end := keepClock(t).Add(-25 * time.Hour)
	floodRowsAt(t, database, floodIP, floodCanary, cursorFloodRows, end.Add(-time.Duration(cursorFloodRows-1)*12*time.Second), "flood")
}

// T1: one run over a flood of at least 20 pages saves steps 2 to 4's cursors
// at most once per stage plus one, counted by a trigger on the cursor table.
func TestB290_FloodPagesDoNotEachSaveTheCursor(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("the flood fixture and the counting trigger are SQLite's")
		}
		cursorFlood(t, database)
		for _, q := range []string{
			`CREATE TABLE t290_saves (step TEXT NOT NULL)`,
			`CREATE TRIGGER t290_upd AFTER UPDATE ON alert_prune_cursors BEGIN INSERT INTO t290_saves VALUES (NEW.step); END`,
			`CREATE TRIGGER t290_ins AFTER INSERT ON alert_prune_cursors BEGIN INSERT INTO t290_saves VALUES (NEW.step); END`,
		} {
			if _, err := database.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		rec := recordBudget(t)
		pages := map[int]int{}
		diskBudgetBatchRead = func(step, rows int) {
			if rows >= retentionBatch {
				pages[step]++
			}
		}
		if _, err := RunDiskBudget(context.Background(), database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t)); err != nil {
			t.Fatalf("RunDiskBudget: %v", err)
		}
		_ = rec
		for _, s := range []int{2, 3, 4} {
			if pages[s] < 20 {
				t.Fatalf("step %d read %d full pages of the flood, want at least 20 (fixture)", s, pages[s])
			}
		}
		saves := count(t, database, `SELECT COUNT(*) FROM t290_saves WHERE step IN ('2', '3', '4')`)
		if saves > 4 {
			t.Errorf("steps 2 to 4 saved their cursors %d times over %d+%d+%d pages that took nothing, want at most 4 (one per stage plus one)",
				saves, pages[2], pages[3], pages[4])
		}
	})
}

// floodRemaining runs the budget until a run removes nothing, the first run
// optionally cut by the clock in the middle of step 2's pass over the flood,
// and returns the ids left and the first run's step 2 cursor id.
func floodRemaining(t *testing.T, database *db.DB, cut bool) (map[int64]bool, int64, int64) {
	t.Helper()
	cursorFlood(t, database)
	start := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	var elapsed time.Duration
	oldClock := diskBudgetClock
	diskBudgetClock = func() time.Time { return start.Add(elapsed) }
	t.Cleanup(func() { diskBudgetClock = oldClock })
	recordBudget(t)
	var stoppedAfter int64 // id of the last row of the last page read in the cut run
	if cut {
		const cutPage = 10
		n := 0
		diskBudgetBatchRead = func(step, rows int) {
			if step == 2 {
				n++
				if n == cutPage {
					elapsed = diskBudgetWorkLimit // the next limit check stops the run
				}
			}
		}
		if err := database.QueryRow(`SELECT id FROM alerts WHERE source_ip = ? ORDER BY received_at, id LIMIT 1 OFFSET ?`,
			floodIP, cutPage*retentionBatch-1).Scan(&stoppedAfter); err != nil {
			t.Fatalf("last row of page %d: %v", cutPage, err)
		}
	}
	p := DiskBudgetPolicy{MaxBytes: 1}
	now := keepClock(t)
	res := bRun(t, database, p, now)
	var cursorID int64
	if cut {
		if !res.TimedOut {
			t.Fatal("the cut run did not stop at its time limit")
		}
		_, id, ok := cursorOf(t, database, "2")
		if !ok {
			t.Fatal("the cut run left no step 2 cursor")
		}
		cursorID = id
		diskBudgetBatchRead = nil
		elapsed = 0
	}
	for i := 1; i <= 20; i++ {
		elapsed = 0
		r := bRun(t, database, p, now.Add(time.Duration(i)*time.Minute))
		var removed int64
		for _, n := range r.Removed {
			removed += n
		}
		if removed == 0 && !r.TimedOut {
			break
		}
	}
	return floodIDs(t, database, floodIP), cursorID, stoppedAfter
}

// T2: a run cut by its time limit in the middle of the flood keeps its place
// (never past what it read) and the runs after it remove what one
// uninterrupted series of runs removes.
func TestB290_ACutRunKeepsItsPlaceInTheFlood(t *testing.T) {
	var ref, got map[int64]bool
	var cursorID, stoppedAfter, firstID int64
	// The flood fixture is SQLite's: other targets are passed over, not a
	// t.Skip, which would end the whole test before the checks below.
	for _, tgt := range dbtest.Targets(t) {
		if tgt.DB.Engine != db.SQLite {
			continue
		}
		t.Run(tgt.Name+"/uninterrupted", func(t *testing.T) { ref, _, _ = floodRemaining(t, tgt.DB, false) })
	}
	for _, tgt := range dbtest.Targets(t) {
		if tgt.DB.Engine != db.SQLite {
			continue
		}
		t.Run(tgt.Name+"/cut", func(t *testing.T) {
			got, cursorID, stoppedAfter = floodRemaining(t, tgt.DB, true)
			_ = tgt.DB.QueryRow(`SELECT MIN(id) FROM alerts WHERE source_ip = ?`, floodIP).Scan(&firstID)
		})
	}
	if cursorID <= firstID {
		t.Errorf("the cut run left its step 2 cursor at id %d, not moved past where it started (id %d): its pages would be read again", cursorID, firstID)
	}
	if cursorID > stoppedAfter {
		t.Errorf("the cut run left its step 2 cursor at id %d, past the last row it read (id %d): rows would be skipped", cursorID, stoppedAfter)
	}
	if len(got) != len(ref) {
		t.Errorf("after a cut run and the runs that follow, %d flood rows are left; uninterrupted runs leave %d", len(got), len(ref))
	}
	for id := range ref {
		if !got[id] {
			t.Errorf("row %d is kept by uninterrupted runs but removed after a cut run", id)
			break
		}
	}
	for id := range got {
		if !ref[id] {
			t.Errorf("row %d is removed by uninterrupted runs but kept after a cut run", id)
			break
		}
	}
}

// floodRow is the received_at and id of the flood row at offset n of the
// stage order (received_at, id).
func floodRow(t *testing.T, database *db.DB, n int) (string, int64) {
	t.Helper()
	var at string
	var id int64
	if err := database.QueryRow(`SELECT received_at, id FROM alerts WHERE source_ip = ? ORDER BY received_at, id LIMIT 1 OFFSET ?`,
		floodIP, n).Scan(&at, &id); err != nil {
		t.Fatalf("flood row %d: %v", n, err)
	}
	return at, id
}

// T4: a run that stops on an error or a cancelled context in the middle of the
// flood stores the place it reached: past the pages it already read, never
// past the page it failed on.
func TestB290_ARunStoppedByAnErrorSavesItsPlace(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("the flood fixture is SQLite's")
		}
		cursorFlood(t, database)
		_, firstID := floodRow(t, database, 0)
		_, doneID := floodRow(t, database, 9*retentionBatch-1) // pages 1 to 9 read in full
		_, failID := floodRow(t, database, 10*retentionBatch-1)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		recordBudget(t)
		n := 0
		diskBudgetBatchRead = func(step, rows int) {
			if step == 2 {
				if n++; n == 10 {
					cancel() // the run stops on this page or just before the next
				}
			}
		}
		if _, err := RunDiskBudget(ctx, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t)); err == nil {
			t.Fatal("RunDiskBudget returned no error after its context was cancelled")
		}
		_, id, ok := cursorOf(t, database, "2")
		if !ok || id <= firstID {
			t.Fatalf("after the error the step 2 cursor is at id %d (stored: %v), want it moved past where the run started (id %d)", id, ok, firstID)
		}
		if id < doneID {
			t.Errorf("after the error the step 2 cursor is at id %d, before the pages already read (up to id %d): they would be read again", id, doneID)
		}
		if id > failID {
			t.Errorf("after the error the step 2 cursor is at id %d, past the page it failed on (up to id %d): rows would be skipped", id, failID)
		}
	})
}

// T5: when another run moved the stored cursor during this run, this run does
// not overwrite it with its own place, so no row is skipped.
func TestB290_ARunDoesNotOverwriteACursorAnotherRunMoved(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.SQLite {
			t.Skip("the flood fixture is SQLite's")
		}
		cursorFlood(t, database)
		otherAt, otherID := floodRow(t, database, 20*retentionBatch-1)
		start := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		var elapsed time.Duration
		oldClock := diskBudgetClock
		diskBudgetClock = func() time.Time { return start.Add(elapsed) }
		t.Cleanup(func() { diskBudgetClock = oldClock })
		recordBudget(t)
		n := 0
		diskBudgetBatchRead = func(step, rows int) {
			if step != 2 {
				return
			}
			if n++; n == 10 {
				// Another run stores a place well ahead, then this run's time is up.
				if _, err := database.Exec(`INSERT INTO alert_prune_cursors (step, last_received_at, last_id) VALUES ('2', ?, ?)
					ON CONFLICT (step) DO UPDATE SET last_received_at = excluded.last_received_at, last_id = excluded.last_id`, otherAt, otherID); err != nil {
					t.Errorf("store the other run's cursor: %v", err)
				}
				elapsed = diskBudgetWorkLimit
			}
		}
		res := bRun(t, database, DiskBudgetPolicy{MaxBytes: 1}, keepClock(t))
		if !res.TimedOut {
			t.Fatal("the run did not stop at its time limit")
		}
		at, id, ok := cursorOf(t, database, "2")
		if !ok || id != otherID || at != otherAt {
			t.Errorf("step 2 cursor is (%q, %d) (stored: %v), want the other run's (%q, %d) left as it was", at, id, ok, otherAt, otherID)
		}
	})
}
