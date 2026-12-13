package ingest

import (
	"sync"
	"time"
)

// A-F1 (#279, decision 122a): the ids of the events storeOrFold has counted.
//
// Standard pattern: an idempotent receiver with a time-limited, bounded
// idempotency-key store, claimed before the work (the shape of SQS FIFO's
// deduplication window and of payment-API idempotency keys). The agent sends
// a stable event id and resends whatever got no ack; a folded event leaves no
// row for the unique index to catch, so without this a resend is counted
// again. Memory only, like the fold windows: a restart forgets it.

// foldSeenTTL is how long a counted id is remembered, on the handler's
// injected clock, from the moment it was counted. A resend does not extend it.
const foldSeenTTL = 10 * time.Minute

// foldSeenMax bounds the ids held across all canaries. A variable so a test
// can lower it; read on each add. Past it, expired ids go first, then the
// oldest-counted.
var foldSeenMax = 200000

// seenKey is one event: ids are per canary (instance_id from the token).
type seenKey struct {
	instanceID string
	eventID    string
}

type seenItem struct {
	key seenKey
	at  time.Time
}

// claimResult is what claim found for a key.
type claimResult int

const (
	claimNew  claimResult = iota // not counted yet: the caller counts it
	claimDone                    // counted inside foldSeenTTL: a resend
	claimBusy                    // another request is counting it right now
)

// foldSeen is the store. One mutex guards it all; it is never held across a
// database call.
type foldSeen struct {
	mu       sync.Mutex
	done     map[seenKey]time.Time // counted ids and when they were counted
	inflight map[seenKey]struct{}  // claimed, being counted
	order    []seenItem            // counting order, oldest first, from head
	head     int
}

func newFoldSeen() *foldSeen {
	return &foldSeen{done: make(map[seenKey]time.Time), inflight: make(map[seenKey]struct{})}
}

// claim reserves k for counting, or reports it is a resend or in flight.
func (s *foldSeen) claim(k seenKey, now time.Time) claimResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.inflight[k]; busy {
		return claimBusy
	}
	if at, ok := s.done[k]; ok {
		if now.Sub(at) < foldSeenTTL {
			return claimDone
		}
		delete(s.done, k) // forgotten: counted again as a new event
	}
	s.inflight[k] = struct{}{}
	return claimNew
}

// release drops a claim whose work failed, so the retry is counted.
func (s *foldSeen) release(k seenKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inflight, k)
}

// remember turns k's claim into a counted id, counted at now.
func (s *foldSeen) remember(k seenKey, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.inflight, k)
	// Expired (or stale) ids at the front go first.
	for s.head < len(s.order) {
		it := s.order[s.head]
		at, ok := s.done[it.key]
		if ok && !at.Equal(it.at) {
			ok = false // the key was forgotten and counted again later
		}
		if ok && now.Sub(at) < foldSeenTTL {
			break
		}
		if ok {
			delete(s.done, it.key)
		}
		s.popFront()
	}
	// Then, at the bound, the oldest-counted.
	for len(s.done) >= foldSeenMax && s.head < len(s.order) {
		it := s.order[s.head]
		if at, ok := s.done[it.key]; ok && at.Equal(it.at) {
			delete(s.done, it.key)
		}
		s.popFront()
	}
	s.done[k] = now
	s.order = append(s.order, seenItem{key: k, at: now})
	// Stale entries can collect behind a live head when requests' clocks
	// interleave; rebuild so the queue stays within a small multiple of the map.
	if len(s.order)-s.head > 2*len(s.done)+64 {
		s.compact()
	}
}

func (s *foldSeen) popFront() {
	s.order[s.head] = seenItem{}
	s.head++
	if s.head > len(s.order)/2 && s.head > 1024 {
		n := copy(s.order, s.order[s.head:])
		clear(s.order[n:])
		s.order = s.order[:n]
		s.head = 0
	}
}

func (s *foldSeen) compact() {
	kept := make([]seenItem, 0, len(s.done))
	for _, it := range s.order[s.head:] {
		if at, ok := s.done[it.key]; ok && at.Equal(it.at) {
			kept = append(kept, it)
		}
	}
	s.order, s.head = kept, 0
}
