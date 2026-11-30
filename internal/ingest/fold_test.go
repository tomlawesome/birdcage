package ingest

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
