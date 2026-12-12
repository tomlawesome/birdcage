package auth_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// Issue #190 (gauntlet v0.4.7, Gate.ProtectBackground): a dashboard request
// the page makes by itself (the 30 s poll) carries the request header
// `X-Birdcage-Background: 1`; the server serves it through ProtectBackground,
// which applies Protect's rules but does not move the session's idle expiry.
// A request without the header counts as activity, as before.
//
// These tests need gauntlet v0.4.7 in go.mod; until it is, the package may not
// compile, which counts as failing for the right reason.
//
// Timing uses the shared testIdleLimit (see stream_idle_test.go), measured on
// a fake clock the test moves (fakeclock_test.go, #291): the clock holds still
// through sign-in, so `signed` is exactly the session's last real use, and
// "half the limit" or "just past the limit" is where the test puts the clock,
// whatever a loaded runner does to real time.
const backgroundHeader = "X-Birdcage-Background"

var (
	marked   = map[string]string{backgroundHeader: "1"}
	unmarked map[string]string
)

// TestMarkedRequestDoesNotMoveTheIdleExpiry: a marked request part-way through
// the idle limit is answered (the session is still valid) but leaves the
// expiry where it was, so an unmarked request just past the limit, counted
// from sign-in, is refused 401.
func TestMarkedRequestDoesNotMoveTheIdleExpiry(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL
	signed := clk.Now()

	clk.Advance(testIdleLimit / 2)
	if status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, marked); status != http.StatusOK {
		t.Fatalf("marked GET /api/stats at half the idle limit: status %d, want 200; body=%s", status, body)
	}

	clk.Advance(testIdleLimit/2 + time.Second)
	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusUnauthorized {
		t.Errorf("unmarked GET /api/stats %s after sign-in on the gate clock, past the %s idle limit, with only a marked request between: status %d, want 401 (a marked request must not extend the session); body=%s",
			clk.Now().Sub(signed), testIdleLimit, status, body)
	}
}

// TestUnmarkedRequestMovesTheIdleExpiry: the control for the test above. The
// same sequence with an unmarked request part-way through keeps the session
// alive past the limit counted from sign-in.
func TestUnmarkedRequestMovesTheIdleExpiry(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL
	signed := clk.Now()

	clk.Advance(testIdleLimit / 2)
	if status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked); status != http.StatusOK {
		t.Fatalf("unmarked GET /api/stats at half the idle limit: status %d, want 200; body=%s", status, body)
	}

	clk.Advance(testIdleLimit/2 + time.Second)
	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusOK {
		t.Errorf("unmarked GET /api/stats %s after sign-in on the gate clock, %s after the previous unmarked request, inside the %s idle limit: status %d, want 200 (an unmarked request must extend the session); body=%s",
			clk.Now().Sub(signed), testIdleLimit/2+time.Second, testIdleLimit, status, body)
	}
}

// TestSessionPolledOnlyByMarkedRequestsIsRefusedAfterTheIdleLimit: an
// untouched dashboard that keeps polling is signed out on the first poll past
// the idle limit, and is answered until then.
func TestSessionPolledOnlyByMarkedRequestsIsRefusedAfterTheIdleLimit(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL

	// One poll every `every` on the gate clock, from sign-in to well past the
	// limit; `at` is exactly how long the session has gone without real use.
	const every = time.Second
	refusedAt := time.Duration(-1)
	for at := time.Duration(0); at <= testIdleLimit+testIdleSlack; at += every {
		if at > 0 {
			clk.Advance(every)
		}
		status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, marked)
		if status == http.StatusUnauthorized {
			refusedAt = at
			break
		}
		if status != http.StatusOK {
			t.Fatalf("marked poll at %s: status %d, want 200 or 401; body=%s", at, status, body)
		}
	}
	if refusedAt < 0 {
		t.Fatalf("marked polls every %s for %s past the %s idle limit were never refused, want 401 once the limit passed", every, testIdleSlack, testIdleLimit)
	}
	// Not cut short: every poll before the limit was answered.
	if refusedAt < testIdleLimit {
		t.Errorf("first refusal at %s on the gate clock, before the %s idle limit: a session in use must not be cut short", refusedAt, testIdleLimit)
	}
	// Signed out on the first poll past the limit, not some later one.
	if refusedAt > testIdleLimit+every {
		t.Errorf("first refusal at %s on the gate clock, want it on the first poll past the %s idle limit (by %s)", refusedAt, testIdleLimit, testIdleLimit+every)
	}
}

// TestStreamReconnectsDoNotMoveTheIdleExpiry: an EventSource cannot send the
// mark and reconnects by itself whenever a proxy drops the quiet stream, so
// GET /api/stream is served as background whether marked or not. Several
// unmarked opens at intervals inside the idle limit, on an otherwise untouched
// session, leave the expiry where it was: an ordinary request just past the
// limit, counted from sign-in, is refused 401. (Issue #190 fix 1.)
func TestStreamReconnectsDoNotMoveTheIdleExpiry(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL
	signed := clk.Now()

	for range 3 {
		clk.Advance(testIdleLimit / 4)
		// No mark; openEventStream fails the test unless the open answers 200.
		_ = openEventStream(t, admin, base, nil)
	}

	clk.Advance(testIdleLimit/4 + time.Second)
	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusUnauthorized {
		t.Errorf("unmarked GET /api/stats %s after sign-in on the gate clock, past the %s idle limit, with only unmarked stream opens between: status %d, want 401 (a stream reconnect must not extend the session); body=%s",
			clk.Now().Sub(signed), testIdleLimit, status, body)
	}
}
