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
// Timing uses the shared testIdleLimit (see stream_idle_test.go). Each test
// counts from `signed`, taken just after sign-in, the session's last real use.
const backgroundHeader = "X-Birdcage-Background"

var (
	marked   = map[string]string{backgroundHeader: "1"}
	unmarked map[string]string
)

func sleepUntil(t time.Time) { time.Sleep(time.Until(t)) }

// TestMarkedRequestDoesNotMoveTheIdleExpiry: a marked request part-way through
// the idle limit is answered (the session is still valid) but leaves the
// expiry where it was, so an unmarked request just past the limit, counted
// from sign-in, is refused 401.
func TestMarkedRequestDoesNotMoveTheIdleExpiry(t *testing.T) {
	idle := auth.NewIdleClock(t)
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	idle.Arm(testIdleLimit) // set-up is done: only now does the short limit count
	base := sys.server.URL
	signed := time.Now()

	sleepUntil(signed.Add(testIdleLimit / 2))
	if status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, marked); status != http.StatusOK {
		t.Fatalf("marked GET /api/stats at half the idle limit: status %d, want 200; body=%s", status, body)
	}

	sleepUntil(signed.Add(testIdleLimit + time.Second))
	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusUnauthorized {
		t.Errorf("unmarked GET /api/stats %s after sign-in, past the %s idle limit, with only a marked request between: status %d, want 401 (a marked request must not extend the session); body=%s",
			time.Since(signed).Round(time.Millisecond), testIdleLimit, status, body)
	}
}

// TestUnmarkedRequestMovesTheIdleExpiry: the control for the test above. The
// same sequence with an unmarked request part-way through keeps the session
// alive past the limit counted from sign-in.
func TestUnmarkedRequestMovesTheIdleExpiry(t *testing.T) {
	idle := auth.NewIdleClock(t)
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	idle.Arm(testIdleLimit) // set-up is done: only now does the short limit count
	base := sys.server.URL
	signed := time.Now()

	sleepUntil(signed.Add(testIdleLimit / 2))
	if status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked); status != http.StatusOK {
		t.Fatalf("unmarked GET /api/stats at half the idle limit: status %d, want 200; body=%s", status, body)
	}

	sleepUntil(signed.Add(testIdleLimit + time.Second))
	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusOK {
		t.Errorf("unmarked GET /api/stats %s after sign-in, %s after the previous unmarked request, inside the %s idle limit: status %d, want 200 (an unmarked request must extend the session); body=%s",
			time.Since(signed).Round(time.Millisecond), testIdleLimit/2, testIdleLimit, status, body)
	}
}

// TestSessionPolledOnlyByMarkedRequestsIsRefusedAfterTheIdleLimit: an
// untouched dashboard that keeps polling is signed out on the first poll past
// the idle limit, and is answered until then.
func TestSessionPolledOnlyByMarkedRequestsIsRefusedAfterTheIdleLimit(t *testing.T) {
	idle := auth.NewIdleClock(t)
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	idle.Arm(testIdleLimit) // set-up is done: only now does the short limit count
	base := sys.server.URL
	signed := time.Now()

	const every = time.Second
	var refusedAt time.Duration
	for time.Since(signed) < testIdleLimit+testIdleSlack {
		status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, marked)
		at := time.Since(signed)
		if status == http.StatusUnauthorized {
			refusedAt = at
			break
		}
		if status != http.StatusOK {
			t.Fatalf("marked poll at %s: status %d, want 200 or 401; body=%s", at.Round(time.Millisecond), status, body)
		}
		time.Sleep(every)
	}
	if refusedAt == 0 {
		t.Fatalf("marked polls every %s for %s past the %s idle limit were never refused, want 401 once the limit passed", every, testIdleSlack, testIdleLimit)
	}
	// Not cut short: sign-in happened slightly before `signed`, so allow a second.
	if refusedAt < testIdleLimit-time.Second {
		t.Errorf("first refusal at %s, before the %s idle limit: a session in use must not be cut short", refusedAt.Round(time.Millisecond), testIdleLimit)
	}
}

// TestStreamReconnectsDoNotMoveTheIdleExpiry: an EventSource cannot send the
// mark and reconnects by itself whenever a proxy drops the quiet stream, so
// GET /api/stream is served as background whether marked or not. Several
// unmarked opens at intervals inside the idle limit, on an otherwise untouched
// session, leave the expiry where it was: an ordinary request just past the
// limit, counted from sign-in, is refused 401. (Issue #190 fix 1.)
func TestStreamReconnectsDoNotMoveTheIdleExpiry(t *testing.T) {
	idle := auth.NewIdleClock(t)
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	idle.Arm(testIdleLimit) // set-up is done: only now does the short limit count
	base := sys.server.URL
	signed := time.Now()

	for _, quarter := range []time.Duration{1, 2, 3} {
		sleepUntil(signed.Add(quarter * testIdleLimit / 4))
		// No mark; openEventStream fails the test unless the open answers 200.
		_ = openEventStream(t, admin, base, nil)
	}

	sleepUntil(signed.Add(testIdleLimit + time.Second))
	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusUnauthorized {
		t.Errorf("unmarked GET /api/stats %s after sign-in, past the %s idle limit, with only unmarked stream opens between: status %d, want 401 (a stream reconnect must not extend the session); body=%s",
			time.Since(signed).Round(time.Millisecond), testIdleLimit, status, body)
	}
}
