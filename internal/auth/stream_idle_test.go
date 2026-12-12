package auth_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// Issue #190: the re-check an open /api/stream makes must answer "is this
// session still signed in?" without extending the session. An open tab then
// idles out like any other client, and a stream no longer keeps a session alive
// forever.
//
// The session idle limit is read when auth.Open builds the session store, so
// each test sets it (auth.SetSessionIdle, export_test.go) BEFORE startSystem.
// It is measured on a fake clock the test moves (fakeclock_test.go, #291),
// not on real time: the clock holds still while the first admin registers and
// signs in, however long a loaded runner takes over it, and the test puts it
// before or past the limit by hand. The stream's re-check still runs on its
// real (shortened) ticker, testRecheck from stream_signout_test.go, and reads
// the fake clock each time; a test waits for re-checks by counting those
// reads, a wait on an event bounded by testEventWithin.
const (
	testIdleLimit = 15 * time.Second
	// testIdleSlack is how far past the limit the poll test keeps polling.
	testIdleSlack = 3 * time.Second
	// testRechecks is how many re-checks a test waits for at one clock time.
	testRechecks = 3
)

// TestStreamEndsOnceTheSessionHasIdledOut: a stream opened with a session and
// held open, with no other request, ends once the session's idle limit has
// passed, because the re-checks do not extend it.
func TestStreamEndsOnceTheSessionHasIdledOut(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	shortenRecheck(t)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)

	stream := openEventStream(t, admin, sys.server.URL, nil)

	// Re-checks part-way through the limit, each a chance to extend it.
	clk.Advance(testIdleLimit / 2)
	if !clk.waitReads(clk.readCount(), testRechecks, testEventWithin) {
		t.Fatalf("the open stream did not re-check %d times within %s at half the idle limit", testRechecks, testEventWithin)
	}

	clk.Advance(testIdleLimit/2 + time.Second)
	if !stream.waitEnded(testEventWithin) {
		t.Fatalf("the stream is still open %s after the gate clock passed the %s idle limit (counted from sign-in, with re-checks at half the limit and no other request), want it ended: the re-checks must not keep the session alive", testEventWithin, testIdleLimit)
	}
}

// TestStreamRecheckDoesNotExtendTheSession: while a stream sits open and
// re-checks several times, the session still expires on schedule. After the idle
// limit, counted from the last real request, an ordinary dashboard request with
// the same cookie answers 401.
func TestStreamRecheckDoesNotExtendTheSession(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	shortenRecheck(t)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL

	// The clock has not moved since sign-in, so this is the session's last
	// real use whichever request made it.
	_ = openEventStream(t, admin, base, nil)
	opened := clk.Now()

	// Re-checks well inside the limit, then the clock past it with no other
	// request from the client.
	for _, at := range []time.Duration{testIdleLimit / 4, testIdleLimit / 2, 3 * testIdleLimit / 4} {
		clk.Advance(opened.Add(at).Sub(clk.Now()))
		if !clk.waitReads(clk.readCount(), testRechecks, testEventWithin) {
			t.Fatalf("the open stream did not re-check %d times within %s at %s into the idle limit", testRechecks, testEventWithin, at)
		}
	}
	clk.Advance(opened.Add(testIdleLimit + time.Second).Sub(clk.Now()))

	status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, nil)
	if status != http.StatusUnauthorized {
		t.Errorf("GET /api/stats %s after the last real request on the gate clock, past the %s idle limit, with a stream re-checking in between: status %d, want 401 (a re-check must not extend the session); body=%s",
			testIdleLimit+time.Second, testIdleLimit, status, body)
	}
}

// TestStreamStaysOpenWhileTheSessionIsWithinItsIdleLimit: the re-checks do not
// close a stream whose session is still valid. Several re-checks pass, all
// inside the idle limit, and the stream is still open.
func TestStreamStaysOpenWhileTheSessionIsWithinItsIdleLimit(t *testing.T) {
	auth.SetSessionIdle(t, testIdleLimit)
	shortenRecheck(t)
	clk := newFakeClock()
	database := openDatabase(t)
	sys := startSystemOnClock(t, database, testKey('a'), clk)
	admin := sys.signInFirstAdmin(t)

	stream := openEventStream(t, admin, sys.server.URL, nil)

	// Six re-checks with the clock just inside the limit. A stream re-checks
	// again only if the check before said the session is valid, so a seventh
	// read means six checks passed and the stream carried on.
	clk.Advance(testIdleLimit - time.Second)
	if !clk.waitReads(clk.readCount(), 7, testEventWithin) {
		if stream.ended() {
			t.Fatalf("the stream ended %s into the %s idle limit on the gate clock, want it open while the session is valid", testIdleLimit-time.Second, testIdleLimit)
		}
		t.Fatalf("the open stream did not re-check 7 times within %s", testEventWithin)
	}
	if stream.ended() {
		t.Errorf("the stream ended after six re-checks %s into the %s idle limit on the gate clock, want it open while the session is valid", testIdleLimit-time.Second, testIdleLimit)
	}
}

// Sign-out and read-token revocation ending a stream are already covered by
// stream_signout_test.go (TestStreamOpenedWithASessionEndsWhenTheSessionSignsOut
// and TestStreamOpenedWithAReadTokenEndsWhenTheTokenIsRevoked), so they are not
// repeated here.
