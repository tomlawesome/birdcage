package ingest

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/stream"
)

// A-F1 (#279, design A-F1, decision 122a): an event the fold has counted is
// counted once, however often the agent resends it. Driven through the HTTP
// ingest entry point only, on the injected clock. Not written here: T5 (the
// bound) needs the not-yet-existing variable foldSeenMax, and T8 (a failed
// write is not remembered) needs a write the harness cannot make fail.

func resendEvs(from, to int) []foldEv {
	var evs []foldEv
	for n := from; n <= to; n++ {
		evs = append(evs, foldEv{id: n, src: foldSrc})
	}
	return evs
}

// nudgeCounter counts every message the hub delivers, reading all the while so
// the hub never evicts the subscriber for a full buffer.
func nudgeCounter(ch <-chan []byte) *atomic.Int64 {
	var n atomic.Int64
	go func() {
		for range ch {
			n.Add(1)
		}
	}()
	return &n
}

// waitNudges polls (real time, bounded) until the counter exceeds base.
func waitNudges(n *atomic.Int64, base int64) bool {
	for i := 0; i < 200; i++ {
		if n.Load() > base {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// T1: a resent burst of 20 is acked and changes nothing.
func TestFoldA_F1_ResentBurstIsCountedOnce(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		f.send(h, token, resendEvs(1, 20)...)
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 16)
		lastBefore := rows[4].last

		f.clock.set(foldT0.Add(time.Second))
		f.send(h, token, resendEvs(1, 20)...)
		rows = f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 16)
		if rows[4].last != lastBefore {
			t.Errorf("last_received_at changed by a resend: %v -> %v", lastBefore, rows[4].last)
		}
	})
}

// T2 (legitimate path): after the resend, a genuinely new event still folds
// and nudges the dashboard. Must pass before and after the fix.
func TestFoldA_F1_NewEventAfterResendStillFoldsAndNudges(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		hub := stream.NewHub()
		ch, cancel, ok := hub.Subscribe()
		if !ok {
			t.Fatal("Subscribe refused")
		}
		defer cancel()
		cnt := nudgeCounter(ch)
		h := f.handler(hub)
		f.send(h, token, resendEvs(1, 20)...)
		f.clock.set(foldT0.Add(time.Second))
		f.send(h, token, resendEvs(1, 20)...)
		time.Sleep(100 * time.Millisecond)
		base := cnt.Load()
		before := f.rows("instance_id = ?", "canary-a")[4].repeats

		f.send(h, token, foldEv{id: 21, src: foldSrc})
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		// The new event adds exactly one, whatever the resend did (T2b pins the figure).
		if rows[4].repeats != before+1 {
			t.Errorf("row 5 repeats = %d, want %d (one more for the new event)", rows[4].repeats, before+1)
		}
		if !waitNudges(cnt, base) {
			t.Fatal("no nudge for a genuinely new folded event")
		}
	})
}

// T2b: the same, pinned to the correct figure (fails today with 37).
func TestFoldA_F1_NewEventAfterResendIsSeventeen(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		f.send(h, token, resendEvs(1, 20)...)
		f.clock.set(foldT0.Add(time.Second))
		f.send(h, token, resendEvs(1, 20)...)
		f.send(h, token, foldEv{id: 21, src: foldSrc})
		wantRepeats(t, f.rows("instance_id = ?", "canary-a"), 1, 1, 1, 1, 17)
	})
}

// T3: a recognised resend publishes nothing to the live stream.
func TestFoldA_F1_ResendPublishesNoNudge(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		hub := stream.NewHub()
		ch, cancel, ok := hub.Subscribe()
		if !ok {
			t.Fatal("Subscribe refused")
		}
		defer cancel()
		cnt := nudgeCounter(ch)
		h := f.handler(hub)
		f.send(h, token, resendEvs(1, 20)...)
		time.Sleep(100 * time.Millisecond)
		base := cnt.Load()

		f.clock.set(foldT0.Add(time.Second))
		f.send(h, token, resendEvs(1, 20)...)
		if waitNudges(cnt, base) {
			t.Fatal("a resent, already counted batch published a dashboard nudge")
		}
		f.send(h, token, foldEv{id: 21, src: foldSrc})
		if !waitNudges(cnt, base) {
			t.Fatal("no nudge for the genuinely new event 21 (hub subscriber lost?)")
		}
	})
}

// T4: after the 60 s window has closed, a resend inside the 10 minute memory
// is still not counted or stored again; at 10 minutes it is forgotten.
func TestFoldA_F1_LateResendInsideTenMinutes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		f.send(h, token, resendEvs(1, 6)...)
		wantRepeats(t, f.rows("instance_id = ?", "canary-a"), 1, 1, 1, 1, 2)

		f.clock.set(foldT0.Add(9*time.Minute + 59*time.Second))
		f.send(h, token, resendEvs(1, 6)...)
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 2)

		f.clock.set(foldT0.Add(10 * time.Minute))
		f.send(h, token, foldEv{id: 6, src: foldSrc})
		f.mustHaveRows(f.rows("instance_id = ?", "canary-a"), 6)
	})
}

// T6: the same batch posted by 8 goroutines at once is counted once in total.
func TestFoldA_F1_ConcurrentSameBatchCountedOnce(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for w := 0; w < 8; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, _, problem := f.post(h, token, resendEvs(1, 20)...)
				if problem != "" {
					t.Errorf("concurrent batch: %s", problem)
				}
			}()
		}
		close(start)
		wg.Wait()
		f.send(h, token, resendEvs(1, 20)...) // the last reply acks all 20 (send checks)
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		sum := 0
		for _, r := range rows {
			sum += r.repeats
		}
		if sum != 20 {
			t.Errorf("SUM(repeats) = %d, want 20 (each id counted once)", sum)
		}
	})
}

// T7: the key is per canary: the same event id from two canaries is two events.
func TestFoldA_F1_SameIdFromTwoCanariesIsTwoEvents(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		ta := mintToken(t, database, "canary-a")
		tb := mintToken(t, database, "canary-b")
		h := f.handler(nil)
		f.send(h, ta, resendEvs(1, 8)...)
		f.send(h, tb, resendEvs(1, 8)...)
		wantRepeats(t, f.rows("instance_id = ?", "canary-a"), 1, 1, 1, 1, 4)
		wantRepeats(t, f.rows("instance_id = ?", "canary-b"), 1, 1, 1, 1, 4)
	})
}
