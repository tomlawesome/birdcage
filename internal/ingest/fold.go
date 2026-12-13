package ingest

import (
	"context"
	"sync"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 2: fold repeated alerts at ingest.
//
// Standard pattern: a fixed-window counter per key, held in memory -- the
// shape auditcoalesce.go already uses, and syslog's "last message repeated
// N times". The first foldWhole events of a key in a window are stored whole;
// every later one is counted into the foldWhole-th row (its "anchor") with
// store.FoldAlert instead of getting a row.
//
// The window state is memory only: after a restart the next event for a key
// is stored whole. Nothing here ever drops an event: when folding cannot be
// done (key table full, anchor row gone) the event is stored whole.
//
// A-F1 (#279): every event storeOrFold counts has its id remembered
// (fold_seen.go), memory only, for foldSeenTTL (10 minutes) on the injected
// clock, at most foldSeenMax ids, expired then oldest dropped first. A resend
// of a remembered id is acked and changes nothing, so a resent batch is
// counted once.
const (
	foldWindow = store.FoldWindow
	foldWhole  = store.FoldWhole

	// foldPoisonerService is the service name store.ProtectedAlert also
	// special-cases; poisoner events are never folded.
	foldPoisonerService = "poisoner"
)

// foldMaxKeys bounds the live keys the tracker holds. A variable so a test
// can lower it; read each time the tracker admits a new key.
var foldMaxKeys = 50000

// foldKey is what makes two events repeats of each other. The protected mark
// is part of it, so protected evidence is never folded into an unprotected
// row.
type foldKey struct {
	instanceID string
	sourceIP   string
	service    string
	destPort   int
	protected  bool
}

// foldEntry is one key's window. mu serialises the whole decide-and-write
// step for the key, so concurrent requests for one key neither over-store nor
// lose a count, while different keys do not wait for each other.
type foldEntry struct {
	mu            sync.Mutex
	start         time.Time
	created       time.Time
	stored        int
	anchorEventID string
	evicted       bool
}

// foldTracker holds the entries. Its own mutex guards only the map.
type foldTracker struct {
	mu sync.Mutex
	m  map[foldKey]*foldEntry
	// scans counts runs of the removal search; lastScan is the time of the
	// latest one (the search runs at most once a second).
	scans    int
	lastScan time.Time
	// seen is the counted-id memory (A-F1); it has its own lock.
	seen *foldSeen
}

func newFoldTracker() *foldTracker {
	return &foldTracker{m: make(map[foldKey]*foldEntry), seen: newFoldSeen()}
}

// entry returns the key's entry, creating it when absent. nil means the
// table is full of live windows and the key is not tracked.
func (t *foldTracker) entry(k foldKey, now time.Time) *foldEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.m[k]; ok {
		return e
	}
	if len(t.m) >= foldMaxKeys {
		if !t.lastScan.IsZero() && now.Sub(t.lastScan) < time.Second {
			return nil
		}
		t.lastScan = now
		t.scans++
		for key, e := range t.m {
			// TryLock: an entry in use is not finished.
			if !e.mu.TryLock() {
				continue
			}
			if (e.stored > 0 && now.Sub(e.start) >= foldWindow) || (e.stored == 0 && now.Sub(e.created) >= foldWindow) {
				e.evicted = true
				delete(t.m, key)
			}
			e.mu.Unlock()
		}
		if len(t.m) >= foldMaxKeys {
			return nil
		}
	}
	e := &foldEntry{created: now}
	t.m[k] = e
	return e
}

// foldable reports whether an event may be folded at all.
func foldable(in store.AlertInsert) bool {
	return !in.Synthetic && in.EventID != "" && in.SourceIP != "" && in.Service != foldPoisonerService
}

// storeOrFold counts in once: it stores it whole or folds it into its key's
// anchor row, unless its id was already counted (fold_seen.go).
//
// ok means the event is acked as stored. publish means the dashboard changed
// and gets a nudge: a row was written or a count went up. A recognised resend
// (already counted, or already stored by the unique index) is acked, writes
// nothing and is not a nudge. ok false with a nil err means another request
// is counting this id right now: no ack and no error, the agent retries. A
// non-nil err is an infrastructure failure: no ack, the claim is released and
// the agent's retry is counted.
func (h *ingestHandler) storeOrFold(ctx context.Context, in store.AlertInsert, now time.Time) (ok, publish bool, err error) {
	if in.EventID == "" {
		return h.countEvent(ctx, in, now)
	}
	k := seenKey{instanceID: in.InstanceID, eventID: in.EventID}
	switch h.fold.seen.claim(k, now) {
	case claimDone:
		return true, false, nil
	case claimBusy:
		return false, false, nil
	}
	counted := false
	defer func() {
		// Also on a panic: a claim left in flight would never be acked.
		if counted {
			h.fold.seen.remember(k, now)
		} else {
			h.fold.seen.release(k)
		}
	}()
	ok, publish, err = h.countEvent(ctx, in, now)
	counted = err == nil && ok
	return ok, publish, err
}

// countEvent is storeOrFold's work once the id is claimed.
func (h *ingestHandler) countEvent(ctx context.Context, in store.AlertInsert, now time.Time) (ok, publish bool, err error) {
	if !foldable(in) {
		stored, err := store.InsertAlertIfNew(ctx, h.db, in)
		return err == nil, stored, err
	}
	k := foldKey{in.InstanceID, in.SourceIP, in.Service, in.DestPort, in.Protected}
	for {
		e := h.fold.entry(k, now)
		if e == nil {
			stored, err := store.InsertAlertIfNew(ctx, h.db, in)
			return err == nil, stored, err
		}
		e.mu.Lock()
		if e.evicted {
			e.mu.Unlock()
			continue
		}
		ok, publish, err = h.foldLocked(ctx, e, in, now)
		e.mu.Unlock()
		return ok, publish, err
	}
}

// foldLocked is storeOrFold's step under the entry lock.
func (h *ingestHandler) foldLocked(ctx context.Context, e *foldEntry, in store.AlertInsert, now time.Time) (ok, publish bool, err error) {
	if e.stored > 0 && now.Sub(e.start) >= foldWindow {
		e.stored, e.anchorEventID = 0, ""
	}
	if e.stored >= foldWhole {
		folded, err := store.FoldAlert(ctx, h.db, in.InstanceID, e.anchorEventID, now)
		if err != nil {
			return false, false, err
		}
		if folded {
			// No row, but acknowledged, and the dashboard still refreshes.
			return true, true, nil
		}
		// The anchor row is gone: store whole and start a new window.
		e.stored, e.anchorEventID = 0, ""
	}
	stored, err := store.InsertAlertIfNew(ctx, h.db, in)
	if err != nil {
		return false, false, err
	}
	if stored {
		if e.stored == 0 {
			e.start = now
		}
		e.stored++
		if e.stored == foldWhole {
			e.anchorEventID = in.EventID
		}
	}
	return true, stored, nil
}
