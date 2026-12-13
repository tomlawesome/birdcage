package ingest

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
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

// setFoldSeenMax lowers the bound for one test and restores it afterwards.
func setFoldSeenMax(t *testing.T, n int) {
	t.Helper()
	old := foldSeenMax
	foldSeenMax = n
	t.Cleanup(func() { foldSeenMax = old })
}

// T5 (design A-F1): with a bound of 10, ids 1-25 are counted; a resend of a
// kept id (25) changes nothing, a resend of a dropped one (6) is counted again.
func TestFoldA_F1_BoundDropsOldestAndResendOfDroppedCounts(t *testing.T) {
	setFoldSeenMax(t, 10)
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		f.send(h, token, resendEvs(1, 25)...)
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 21)

		f.send(h, token, resendEvs(25, 25)...)
		rows = f.rows("instance_id = ?", "canary-a")
		wantRepeats(t, rows, 1, 1, 1, 1, 21)

		f.send(h, token, resendEvs(6, 6)...)
		rows = f.rows("instance_id = ?", "canary-a")
		wantRepeats(t, rows, 1, 1, 1, 1, 22)
	})
}

func seenK(n int) seenKey { return seenKey{instanceID: "c", eventID: fmt.Sprintf("e%d", n)} }

func countSeen(s *foldSeen, k seenKey, now time.Time) {
	if s.claim(k, now) == claimNew {
		s.remember(k, now)
	}
}

// The memory holds exactly the limit; the oldest-counted goes first, and a
// dropped id counts again while a kept one does not.
func TestFoldSeenBoundKeepsExactlyTheLimitOldestFirst(t *testing.T) {
	setFoldSeenMax(t, 5)
	s := newFoldSeen()
	now := foldT0
	for n := 0; n < 12; n++ {
		countSeen(s, seenK(n), now.Add(time.Duration(n)*time.Second))
	}
	if got := len(s.done); got != 5 {
		t.Fatalf("remembered ids = %d, want exactly 5", got)
	}
	at := now.Add(20 * time.Second)
	for n := 7; n < 12; n++ {
		if r := s.claim(seenK(n), at); r != claimDone {
			t.Errorf("kept id %d: claim = %v, want claimDone", n, r)
		}
	}
	for n := 0; n < 7; n++ {
		if r := s.claim(seenK(n), at); r != claimNew {
			t.Errorf("dropped id %d: claim = %v, want claimNew (counts again)", n, r)
		}
		s.release(seenK(n))
	}
}

// Past the bound, expired ids go before live ones, even if a live one is older
// in the queue than none: the live ids all survive.
func TestFoldSeenBoundDropsExpiredBeforeOldestLive(t *testing.T) {
	setFoldSeenMax(t, 4)
	s := newFoldSeen()
	// Two ids counted at T0 that will have expired, then two live ones.
	countSeen(s, seenK(0), foldT0)
	countSeen(s, seenK(1), foldT0)
	late := foldT0.Add(foldSeenTTL + time.Minute)
	countSeen(s, seenK(2), late)
	countSeen(s, seenK(3), late.Add(time.Second))
	// A fifth, counted now: expired 0 and 1 go, 2 and 3 stay.
	countSeen(s, seenK(4), late.Add(2*time.Second))
	if got := len(s.done); got != 3 {
		t.Fatalf("remembered ids = %d, want 3 (expired dropped, live kept)", got)
	}
	at := late.Add(3 * time.Second)
	for _, n := range []int{2, 3, 4} {
		if r := s.claim(seenK(n), at); r != claimDone {
			t.Errorf("live id %d: claim = %v, want claimDone", n, r)
		}
	}
	for _, n := range []int{0, 1} {
		if r := s.claim(seenK(n), at); r != claimNew {
			t.Errorf("expired id %d: claim = %v, want claimNew", n, r)
		}
		s.release(seenK(n))
	}
}

// Queue rebuild: many ids that expire on the injected clock must not let the
// internal queue grow without bound.
func TestFoldSeenQueueStaysBoundedAsIdsExpire(t *testing.T) {
	setFoldSeenMax(t, 1000)
	s := newFoldSeen()
	for n := 0; n < 20000; n++ {
		// Each id counted a minute apart on the clock: all but ~10 expire.
		k := seenKey{instanceID: "c", eventID: fmt.Sprint(n)}
		countSeen(s, k, foldT0.Add(time.Duration(n)*time.Minute))
		if live := len(s.order) - s.head; live > 2*len(s.done)+64+1 {
			t.Fatalf("after %d ids the queue holds %d live entries for %d remembered", n+1, live, len(s.done))
		}
	}
	if len(s.order) > 5000 {
		t.Errorf("queue backing slice = %d entries after 20000 expiring ids", len(s.order))
	}
}

// Stale queue entries behind a live head (clocks interleave) are rebuilt away.
func TestFoldSeenQueueRebuildsWhenStaleEntriesCollect(t *testing.T) {
	setFoldSeenMax(t, 100000)
	s := newFoldSeen()
	live := foldT0.Add(time.Hour)
	countSeen(s, seenKey{"c", "head"}, live) // a live head that blocks the front sweep
	// The same key forgotten and counted again leaves a stale queue entry each time.
	k := seenKey{"c", "again"}
	for i := 0; i < 5000; i++ {
		at := live.Add(time.Duration(i) * time.Millisecond)
		s.mu.Lock()
		delete(s.done, k)
		s.mu.Unlock()
		countSeen(s, k, at)
	}
	if n := len(s.order) - s.head; n > 2*len(s.done)+64+1 {
		t.Errorf("queue holds %d entries for %d remembered ids", n, len(s.done))
	}
}

// Claim release on panic: the counting work panics (no database), the claim is
// released, and a later send of the same id is counted.
func TestFoldA_F1_PanicInTheWorkReleasesTheClaim(t *testing.T) {
	h := &ingestHandler{fold: newFoldTracker()} // db nil: the insert panics
	in := store.AlertInsert{InstanceID: "c", EventID: "e1", Synthetic: true}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the work did not panic; the test cannot reach the release path")
			}
		}()
		_, _, _ = h.storeOrFold(context.Background(), in, foldT0)
	}()
	k := seenKey{instanceID: "c", eventID: "e1"}
	if r := h.fold.seen.claim(k, foldT0); r != claimNew {
		t.Fatalf("after a panic claim = %v, want claimNew (released, not busy or done)", r)
	}
}
