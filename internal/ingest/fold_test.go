package ingest

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/stream"
)

// Issue #49 slice 2: fold repeated alerts at ingest. One test per acceptance
// criterion F1-F15 of the specification (F6, F7, F11 and F14 have their
// readers' halves in internal/store, internal/api and internal/db; F4's
// empty-event-id case cannot be expressed here, see TestFoldF4).
//
// Surface assumed from the builder, and nothing else:
//   - columns alerts.repeats (INTEGER NOT NULL DEFAULT 1) and
//     alerts.last_received_at (nullable TEXT, RFC 3339 like received_at),
//     read here with plain SQL;
//   - for F10 only, a package variable `var foldMaxKeys = 50000` in this
//     package, read when the handler is built or when state is admitted,
//     that a test lowers before newHandler and restores afterwards.
//
// The clock is injected through newHandler; nothing here sleeps for real time.

// foldClock is a settable clock safe for concurrent reads.
type foldClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *foldClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *foldClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

var foldT0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// foldEv is one event to send. id 0 means "next unused id".
type foldEv struct {
	id      int
	src     string
	port    int
	service string
	raw     string
}

type foldHarness struct {
	t     *testing.T
	db    *db.DB
	clock *foldClock
	next  atomic.Int64
}

func newFoldHarness(t *testing.T, database *db.DB) *foldHarness {
	t.Helper()
	return &foldHarness{t: t, db: database, clock: &foldClock{t: foldT0}}
}

func (f *foldHarness) handler(hub *stream.Hub, opts ...Option) http.Handler {
	return newHandler(f.db, hub, f.clock.now, defaultLimiterLimits, store.NewSelfTestIndex(), nil, opts...)
}

func (f *foldHarness) eventID(n int) string { return fmt.Sprintf("%064x", n) }

func (f *foldHarness) body(evs []foldEv) (string, []string) {
	var wire []map[string]any
	var ids []string
	for _, e := range evs {
		n := e.id
		if n == 0 {
			n = int(f.next.Add(1))
		}
		src, port, svc, raw := e.src, e.port, e.service, e.raw
		if svc == "" {
			svc = "ssh"
		}
		if port == 0 {
			port = 22
		}
		if raw == "" {
			raw = "hit"
		}
		id := f.eventID(n)
		ids = append(ids, id)
		wire = append(wire, map[string]any{"event_id": id, "source_ip": src, "dest_port": port, "service": svc, "raw": raw})
	}
	b, err := json.Marshal(map[string]any{"events": wire})
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b), ids
}

// post sends one batch (from any goroutine) and returns the ids it sent and
// the acked ones, or an error string.
func (f *foldHarness) post(h http.Handler, token string, evs ...foldEv) (sent, stored []string, problem string) {
	body, ids := f.body(evs)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, batchRequest(token, body))
	if rec.Code != http.StatusOK {
		return ids, nil, fmt.Sprintf("status %d, body %q", rec.Code, rec.Body.String())
	}
	var resp ackResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		return ids, nil, "decode ack: " + err.Error()
	}
	if len(resp.Rejected) != 0 {
		return ids, resp.Stored, fmt.Sprintf("rejected: %v", resp.Rejected)
	}
	return ids, resp.Stored, ""
}

// send posts one batch and fails the test unless every event in it is acked
// as stored (a folded event is acked as stored too). It returns the ids sent.
func (f *foldHarness) send(h http.Handler, token string, evs ...foldEv) []string {
	f.t.Helper()
	sent, stored, problem := f.post(h, token, evs...)
	if problem != "" {
		f.t.Fatalf("batch of %d events: %s", len(evs), problem)
	}
	acked := map[string]bool{}
	for _, id := range stored {
		acked[id] = true
	}
	for _, id := range sent {
		if !acked[id] {
			f.t.Fatalf("event %s was not acknowledged as stored (acked: %v)", id, stored)
		}
	}
	return sent
}

type foldRow struct {
	id        int64
	instance  string
	src       string
	port      int
	service   string
	repeats   int
	last      sql.NullString
	protected int
	synthetic int
	eventID   sql.NullString
}

func (f *foldHarness) rows(where string, args ...any) []foldRow {
	f.t.Helper()
	q := `SELECT id, instance_id, source_ip, dest_port, service, repeats, last_received_at, protected, synthetic, event_id FROM alerts`
	if where != "" {
		q += " WHERE " + where
	}
	q += " ORDER BY id"
	rs, err := f.db.Query(q, args...)
	if err != nil {
		f.t.Fatalf("read alerts: %v", err)
	}
	defer func() { _ = rs.Close() }()
	var out []foldRow
	for rs.Next() {
		var r foldRow
		if err := rs.Scan(&r.id, &r.instance, &r.src, &r.port, &r.service, &r.repeats, &r.last, &r.protected, &r.synthetic, &r.eventID); err != nil {
			f.t.Fatalf("scan alert: %v", err)
		}
		out = append(out, r)
	}
	if err := rs.Err(); err != nil {
		f.t.Fatalf("iterate alerts: %v", err)
	}
	return out
}

func (f *foldHarness) mustHaveRows(got []foldRow, want int) {
	f.t.Helper()
	if len(got) != want {
		f.t.Fatalf("alerts rows = %d, want %d: %+v", len(got), want, got)
	}
}

func wantRepeats(t *testing.T, rows []foldRow, want ...int) {
	t.Helper()
	if len(rows) != len(want) {
		t.Fatalf("rows = %d, want %d", len(rows), len(want))
	}
	for i, r := range rows {
		if r.repeats != want[i] {
			t.Errorf("row %d (id %d) repeats = %d, want %d", i+1, r.id, r.repeats, want[i])
		}
		if want[i] == 1 && r.last.Valid {
			t.Errorf("row %d (id %d) last_received_at = %q, want NULL (nothing folded into it)", i+1, r.id, r.last.String)
		}
	}
}

func wantLast(t *testing.T, r foldRow, want time.Time) {
	t.Helper()
	if !r.last.Valid {
		t.Errorf("row id %d last_received_at is NULL, want %s", r.id, want.Format(time.RFC3339Nano))
		return
	}
	got, err := time.Parse(time.RFC3339Nano, r.last.String)
	if err != nil || !got.Equal(want) {
		t.Errorf("row id %d last_received_at = %q, want %s", r.id, r.last.String, want.Format(time.RFC3339Nano))
	}
}

const foldSrc = "203.0.113.9"

// F1: eight events for one key inside 60 seconds give 5 rows; rows 1-4 have
// repeats 1; row 5 has repeats 4 and last_received_at of the eighth event's
// receive time; all eight are acknowledged as stored (send checks that).
func TestFoldF1_FirstFiveWholeThenCounter(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		for i := 0; i < 8; i++ {
			f.clock.set(foldT0.Add(time.Duration(i) * time.Second))
			f.send(h, token, foldEv{src: foldSrc})
		}
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 4)
		wantLast(t, rows[4], foldT0.Add(7*time.Second))
	})
}

// F2: an event 60 s or more after the window's first event is stored whole
// and a new window of 5 starts.
func TestFoldF2_SixtySecondsOpensANewWindow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		for i := 0; i < 5; i++ {
			f.send(h, token, foldEv{src: foldSrc}) // all at T0
		}
		f.clock.set(foldT0.Add(59 * time.Second))
		f.send(h, token, foldEv{src: foldSrc}) // still the first window: folds
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 2)

		f.clock.set(foldT0.Add(60 * time.Second))
		f.send(h, token, foldEv{src: foldSrc}) // exactly 60 s: a new window, stored whole
		rows = f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 6)
		wantRepeats(t, rows, 1, 1, 1, 1, 2, 1)

		f.clock.set(foldT0.Add(61 * time.Second))
		for i := 0; i < 4; i++ { // new window: places 2 to 5 are whole too
			f.send(h, token, foldEv{src: foldSrc})
		}
		rows = f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 10)
		wantRepeats(t, rows, 1, 1, 1, 1, 2, 1, 1, 1, 1, 1)

		f.clock.set(foldT0.Add(62 * time.Second))
		f.send(h, token, foldEv{src: foldSrc}) // the new window's sixth event folds
		rows = f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 10)
		wantRepeats(t, rows, 1, 1, 1, 1, 2, 1, 1, 1, 1, 2)
		wantLast(t, rows[9], foldT0.Add(62*time.Second))
	})
}

// F3: events that differ in instance, source address, service or port do not
// share a window. With the base key's window full, one event differing in
// each field in turn must be stored whole, not folded.
func TestFoldF3_DifferentKeysDoNotShareAWindow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		tokenA := mintToken(t, database, "canary-a")
		tokenB := mintToken(t, database, "canary-b")
		h := f.handler(nil)
		for i := 0; i < 5; i++ {
			f.send(h, tokenA, foldEv{src: foldSrc})
		}
		f.send(h, tokenB, foldEv{src: foldSrc})                    // other instance
		f.send(h, tokenA, foldEv{src: "203.0.113.10"})             // other source
		f.send(h, tokenA, foldEv{src: foldSrc, service: "telnet"}) // other service
		f.send(h, tokenA, foldEv{src: foldSrc, port: 2222})        // other port
		rows := f.rows("")
		f.mustHaveRows(rows, 9)
		wantRepeats(t, rows, 1, 1, 1, 1, 1, 1, 1, 1, 1)
	})
}

// F4: events that are never folded each give a row apiece: ten synthetic
// (self-test) events, ten with an empty source address, ten poisoner events.
//
// Not expressible here: ten events with an empty event id. validateEvent
// refuses an empty or non-64-hex event_id with "invalid event_id" before the
// fold is reached, so no such event can arrive through the batch handler
// (the rule is unreachable through the public surface; only a unit test of
// an internal fold function could reach it, and that name is not in the
// agreed surface).
func TestFoldF4_NeverFoldedKinds(t *testing.T) {
	t.Run("synthetic", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			f := newFoldHarness(t, database)
			token := mintToken(t, database, "canary-a")
			idx := store.NewSelfTestIndex()
			h := newHandler(database, nil, f.clock.now, defaultLimiterLimits, idx, nil)
			for i := 0; i < 10; i++ {
				marker := mintSelfTestCommandForCanary(t, database, idx, "canary-a", foldT0, 10*time.Minute)
				f.send(h, token, foldEv{src: foldSrc, raw: `{"logdata":{"probe":"` + marker + `"}}`})
			}
			rows := f.rows("instance_id = ?", "canary-a")
			f.mustHaveRows(rows, 10)
			for _, r := range rows {
				if r.synthetic != 1 {
					t.Fatalf("test setup: row %d is not synthetic; the markers did not match", r.id)
				}
			}
			wantRepeats(t, rows, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)
		})
	})
	t.Run("empty source address", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			f := newFoldHarness(t, database)
			token := mintToken(t, database, "canary-a")
			h := f.handler(nil)
			for i := 0; i < 10; i++ {
				f.send(h, token, foldEv{src: ""})
			}
			rows := f.rows("instance_id = ?", "canary-a")
			f.mustHaveRows(rows, 10)
			wantRepeats(t, rows, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)
		})
	})
	t.Run("poisoner", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			f := newFoldHarness(t, database)
			token := mintToken(t, database, "canary-a")
			h := f.handler(nil)
			for i := 0; i < 10; i++ {
				f.send(h, token, foldEv{src: foldSrc, service: "poisoner", raw: protRawNoTry})
			}
			rows := f.rows("instance_id = ?", "canary-a")
			f.mustHaveRows(rows, 10)
			wantRepeats(t, rows, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1)
		})
	})
}

// F5: events 1-3, then 1-3 again, then 4, 5 and 6: five rows, and row 5 has
// repeats 2. A resent stored event stores nothing and uses up no place.
func TestFoldF5_ResentEventsDoNotUseUpPlaces(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		for _, n := range []int{1, 2, 3, 1, 2, 3, 4, 5, 6} {
			f.clock.set(foldT0.Add(time.Duration(n) * time.Second))
			f.send(h, token, foldEv{id: n, src: foldSrc})
		}
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 2)
		if !rows[4].eventID.Valid || rows[4].eventID.String != f.eventID(5) {
			t.Errorf("row 5 event_id = %v, want the fifth distinct event", rows[4].eventID)
		}
	})
}

// F8: from one inside source in one window: 5 bare connections, then 7
// events that carry a credential. 5 unprotected rows, then 5 protected rows of
// which the 5th has repeats 3. A protected event is never folded into an
// unprotected row.
func TestFoldF8_ProtectedMarkIsPartOfTheKey(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		for i := 0; i < 5; i++ {
			f.send(h, token, foldEv{src: addrLAN, raw: protRawNoTry})
		}
		for i := 0; i < 7; i++ {
			f.send(h, token, foldEv{src: addrLAN, raw: protRawCreds})
		}
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 10)
		wantRepeats(t, rows, 1, 1, 1, 1, 1, 1, 1, 1, 1, 3)
		for i, r := range rows {
			want := 0
			if i >= 5 {
				want = 1
			}
			if r.protected != want {
				t.Errorf("row %d protected = %d, want %d", i+1, r.protected, want)
			}
		}
	})
}

// F9: delete the 5th row, then send another event for the key inside the
// window: it is stored whole.
func TestFoldF9_CounterRowGoneStoresWhole(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		for i := 0; i < 7; i++ {
			f.send(h, token, foldEv{src: foldSrc})
		}
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 3)

		if _, err := database.Exec(`DELETE FROM alerts WHERE id = ?`, rows[4].id); err != nil {
			t.Fatalf("delete the fifth row: %v", err)
		}
		f.clock.set(foldT0.Add(10 * time.Second))
		ids := f.send(h, token, foldEv{src: foldSrc})

		after := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(after, 5)
		last := after[4]
		if !last.eventID.Valid || last.eventID.String != ids[0] {
			t.Fatalf("the event sent after the delete has no row of its own (last row %+v); it was dropped or folded into nothing", last)
		}
		if last.repeats != 1 || last.last.Valid {
			t.Errorf("new row repeats = %d, last_received_at = %v; want a whole row (1, NULL)", last.repeats, last.last)
		}
	})
}

// F10: with the key limit set to 2, events for a third key are all stored
// whole (never dropped, never folded).
func TestFoldF10_KeyLimitStoresNewKeysWhole(t *testing.T) {
	old := foldMaxKeys
	foldMaxKeys = 2
	t.Cleanup(func() { foldMaxKeys = old })

	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)
		keyA := foldEv{src: "203.0.113.1"}
		keyB := foldEv{src: "203.0.113.2"}
		keyC := foldEv{src: "203.0.113.3"}
		for i := 0; i < 6; i++ {
			f.send(h, token, keyA) // key 1 of 2
		}
		f.send(h, token, keyB) // key 2 of 2
		for i := 0; i < 8; i++ {
			f.send(h, token, keyC) // a third live key: over the limit
		}
		rowsC := f.rows("source_ip = ?", keyC.src)
		f.mustHaveRows(rowsC, 8)
		wantRepeats(t, rowsC, 1, 1, 1, 1, 1, 1, 1, 1)
		// A key already admitted still folds.
		rowsA := f.rows("source_ip = ?", keyA.src)
		f.mustHaveRows(rowsA, 5)
		wantRepeats(t, rowsA, 1, 1, 1, 1, 2)
	})
}

// F12: a folded event publishes the dashboard nudge, and still stores no row.
func TestFoldF12_FoldedEventStillNudgesTheDashboard(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		hub := stream.NewHub()
		ch, cancel, ok := hub.Subscribe()
		if !ok {
			t.Fatal("Subscribe refused")
		}
		defer cancel()
		h := f.handler(hub)

		for i := 0; i < 5; i++ {
			f.send(h, token, foldEv{src: foldSrc})
		}
		for drained := false; !drained; { // the five stored events' nudges
			select {
			case <-ch:
			default:
				drained = true
			}
		}

		f.send(h, token, foldEv{src: foldSrc}) // the sixth: folded
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 2)
		select {
		case _, open := <-ch:
			if !open {
				t.Fatal("subscriber channel closed instead of nudged")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no dashboard nudge was published for the folded event")
		}
	})
}

// F13: a new handler (as after a restart) stores the next event for a key
// whole: the window state is memory only.
func TestFoldF13_RestartStoresNextEventWhole(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		first := f.handler(nil)
		for i := 0; i < 6; i++ {
			f.send(first, token, foldEv{src: foldSrc})
		}
		rows := f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 5)
		wantRepeats(t, rows, 1, 1, 1, 1, 2)

		f.clock.set(foldT0.Add(5 * time.Second))
		second := f.handler(nil)
		f.send(second, token, foldEv{src: foldSrc})
		rows = f.rows("instance_id = ?", "canary-a")
		f.mustHaveRows(rows, 6)
		wantRepeats(t, rows, 1, 1, 1, 1, 2, 1)
	})
}

// F15: requests folding into the same key at once lose no event: rows plus
// folded counts equal events sent. Meaningful under -race.
func TestFoldF15_ConcurrentFoldsLoseNoEvent(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newFoldHarness(t, database)
		token := mintToken(t, database, "canary-a")
		h := f.handler(nil)

		const workers, requests, perRequest = 8, 10, 5
		var wg sync.WaitGroup
		start := make(chan struct{})
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for r := 0; r < requests; r++ {
					evs := make([]foldEv, perRequest)
					for i := range evs {
						evs[i] = foldEv{src: foldSrc}
					}
					sent, stored, problem := f.post(h, token, evs...)
					if problem != "" {
						t.Errorf("concurrent batch: %s", problem)
						continue
					}
					if len(stored) != len(sent) {
						t.Errorf("concurrent batch: %d of %d events acknowledged", len(stored), len(sent))
					}
				}
			}()
		}
		close(start)
		wg.Wait()

		const total = workers * requests * perRequest
		var rowsN, sum int
		if err := database.QueryRow(`SELECT COUNT(*), COALESCE(SUM(repeats), 0) FROM alerts WHERE instance_id = ?`, "canary-a").Scan(&rowsN, &sum); err != nil {
			t.Fatalf("count: %v", err)
		}
		if sum != total {
			t.Errorf("SUM(repeats) = %d, want %d events sent", sum, total)
		}
		if rowsN != 5 {
			t.Errorf("rows = %d, want 5 (five stored whole, the rest folded)", rowsN)
		}
	})
}

// ---- Addendum F17-F19 (issue #49 slice 2, 2026-11-30) ----------------------
//
// These call the fold path directly (storeOrFold on a bare ingestHandler),
// passing the time as the `now` argument; nothing sleeps.
//
// Seam the builder must add, named here: an int field `scans` on foldTracker
// that counts each run of the search for removable entries. It is read by
// reflection so that its absence fails these tests at run time instead of
// stopping the whole package from compiling.

func directFold(database *db.DB) *ingestHandler {
	return &ingestHandler{db: database, fold: newFoldTracker()}
}

func foldIn(src string, eventID string) store.AlertInsert {
	return store.AlertInsert{InstanceID: "canary-a", SourceIP: src, DestPort: 22, Service: "ssh", Raw: "hit", EventID: eventID}
}

// foldDirect runs one event through the fold path at time now and requires
// that it is acknowledged.
func foldDirect(t *testing.T, h *ingestHandler, in store.AlertInsert, now time.Time) {
	t.Helper()
	in.ReceivedAt = now
	ok, _, err := h.storeOrFold(context.Background(), in, now)
	if err != nil || !ok {
		t.Fatalf("storeOrFold(%s, %q) ok=%v err=%v, want acknowledged", in.SourceIP, in.EventID, ok, err)
	}
}

// phantom makes an entry that never stored a row: the event id already exists
// for the instance (written straight through the store, not the fold), so the
// fold's insert is a resent duplicate and writes nothing.
func phantom(t *testing.T, h *ingestHandler, src string, n int, now time.Time) {
	t.Helper()
	id := fmt.Sprintf("%064x", n)
	seed := foldIn("203.0.113.250", id)
	seed.ReceivedAt = now
	if _, err := store.InsertAlertIfNew(context.Background(), h.db, seed); err != nil {
		t.Fatalf("seed event %d: %v", n, err)
	}
	foldDirect(t, h, foldIn(src, id), now)
}

func lowerFoldMaxKeys(t *testing.T, n int) {
	t.Helper()
	old := foldMaxKeys
	foldMaxKeys = n
	t.Cleanup(func() { foldMaxKeys = old })
}

func foldScans(t *testing.T, h *ingestHandler) int {
	t.Helper()
	f := reflect.ValueOf(h.fold).Elem().FieldByName("scans")
	if !f.IsValid() || f.Kind() != reflect.Int {
		t.Fatal("seam missing: foldTracker needs an int field `scans` counting each run of the removal search")
	}
	return int(f.Int())
}

func foldRowCount(t *testing.T, database *db.DB, where string, args ...any) int {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM alerts WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

// F17: an entry that never stored a row is finished once its 60 s window (from
// when it was made) has passed, and is removed first when the table is full,
// so a new key still folds. Before the window has passed it is not removable.
func TestFoldF17_EntryWithNoRowIsClearedAfterItsWindow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		lowerFoldMaxKeys(t, 3)
		h := directFold(database)
		for i := 1; i <= 3; i++ {
			phantom(t, h, fmt.Sprintf("198.51.100.%d", i), i, foldT0)
		}
		if got := foldRowCount(t, database, "source_ip <> ?", "203.0.113.250"); got != 0 {
			t.Fatalf("test setup: %d rows stored by the phantom keys, want 0", got)
		}

		// Inside the window the phantoms are still live: the table is full
		// and the new key is stored whole (its 8 events give 8 rows).
		for i := 0; i < 8; i++ {
			foldDirect(t, h, foldIn("203.0.113.1", fmt.Sprintf("%064x", 100+i)), foldT0.Add(59*time.Second))
		}
		if got := foldRowCount(t, database, "source_ip = ?", "203.0.113.1"); got != 8 {
			t.Fatalf("new key inside the phantoms' window: %d rows, want 8 (table full, stored whole)", got)
		}

		// Past the window the phantoms are removed and the new key folds.
		later := foldT0.Add(61 * time.Second)
		for i := 0; i < 8; i++ {
			foldDirect(t, h, foldIn("203.0.113.2", fmt.Sprintf("%064x", 200+i)), later.Add(time.Duration(i)*time.Millisecond))
		}
		if got := foldRowCount(t, database, "source_ip = ?", "203.0.113.2"); got != 5 {
			t.Errorf("new key after the phantoms' window: %d rows, want 5 (folding works again)", got)
		}
		var rep int
		if err := database.QueryRow(`SELECT COALESCE(MAX(repeats), 0) FROM alerts WHERE source_ip = ?`, "203.0.113.2").Scan(&rep); err != nil {
			t.Fatal(err)
		}
		if rep != 4 {
			t.Errorf("counter row repeats = %d, want 4", rep)
		}
		if n := len(h.fold.m); n > foldMaxKeys {
			t.Errorf("table holds %d entries, limit %d", n, foldMaxKeys)
		}
	})
}

// F18: with the table full and nothing removable, the event is stored whole
// with no new entry, and the search for something to remove runs at most once
// a second (by the passed time), not once per event.
func TestFoldF18_FullTableStoresWholeAndScansAtMostOncePerSecond(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		lowerFoldMaxKeys(t, 2)
		h := directFold(database)
		for i := 1; i <= 2; i++ { // two live keys, windows open for the whole test
			for j := 0; j < 2; j++ {
				foldDirect(t, h, foldIn(fmt.Sprintf("198.51.100.%d", i), fmt.Sprintf("%064x", i*10+j)), foldT0)
			}
		}
		before := foldScans(t, h)

		// 30 events, each a new key, 100 ms apart: three seconds.
		for i := 0; i < 30; i++ {
			now := foldT0.Add(time.Second + time.Duration(i)*100*time.Millisecond)
			foldDirect(t, h, foldIn(fmt.Sprintf("203.0.113.%d", i+1), fmt.Sprintf("%064x", 1000+i)), now)
		}
		if got := foldRowCount(t, database, "source_ip LIKE ?", "203.0.113.%"); got != 30 {
			t.Errorf("rows for the 30 untracked keys = %d, want 30 (each stored whole)", got)
		}
		if n := len(h.fold.m); n != 2 {
			t.Errorf("table holds %d entries, want 2 (no new entry when full)", n)
		}
		if scans := foldScans(t, h) - before; scans > 3 {
			t.Errorf("removal search ran %d times in 3 seconds of events, want at most 3 (once a second)", scans)
		}

		// Many events in one instant: still at most one search.
		before = foldScans(t, h)
		for i := 0; i < 50; i++ {
			foldDirect(t, h, foldIn(fmt.Sprintf("192.0.2.%d", i+1), fmt.Sprintf("%064x", 2000+i)), foldT0.Add(10*time.Second))
		}
		if scans := foldScans(t, h) - before; scans > 1 {
			t.Errorf("removal search ran %d times for 50 events at one instant, want at most 1", scans)
		}
	})
}

// F19: an event with an empty id is never folded: each gets its own row, both
// for a key with no window yet and for a key whose window is already full.
func TestFoldF19_EmptyEventIdIsNeverFolded(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		h := directFold(database)
		for i := 0; i < 10; i++ {
			foldDirect(t, h, foldIn("203.0.113.7", ""), foldT0.Add(time.Duration(i)*time.Second))
		}
		if got := foldRowCount(t, database, "source_ip = ?", "203.0.113.7"); got != 10 {
			t.Errorf("10 empty-id events gave %d rows, want 10", got)
		}

		for i := 0; i < 5; i++ { // fill the window of another key with ids
			foldDirect(t, h, foldIn("203.0.113.8", fmt.Sprintf("%064x", 300+i)), foldT0)
		}
		for i := 0; i < 3; i++ {
			foldDirect(t, h, foldIn("203.0.113.8", ""), foldT0.Add(time.Second))
		}
		if got := foldRowCount(t, database, "source_ip = ?", "203.0.113.8"); got != 8 {
			t.Errorf("5 whole + 3 empty-id events gave %d rows, want 8", got)
		}
		if got := foldRowCount(t, database, "source_ip = ? AND repeats <> 1", "203.0.113.8"); got != 0 {
			t.Errorf("%d rows of the key have repeats other than 1; an empty-id event was folded into one", got)
		}
	})
}
