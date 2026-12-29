package auth_test

import (
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/db"
)

// fakeClock is a clock the test moves by hand (#291). The sign-in gate reads
// it through auth.SetGateClock, so a session's idle limit is measured on it,
// not on how long a loaded runner took between two requests. It counts its
// reads: once a stream is open and no request is in flight, every read is
// the stream's re-check (Gate.StillSignedIn reads the clock once), so a test
// can wait for re-checks to have happened instead of sleeping and hoping.
type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	reads int
}

// newFakeClock starts at the real time, so anything a browser compares with
// its own clock (a cookie's lifetime) still makes sense, and then holds still.
func newFakeClock() *fakeClock { return &fakeClock{now: time.Now()} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reads++
	return c.now
}

// Advance moves the clock d forward.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// readCount is how many times the clock has been read so far.
func (c *fakeClock) readCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads
}

// waitReads reports whether the clock is read at least n more times than
// `from` within d of real time. It waits on an event (the next re-checks),
// not for a stretch of time to pass, so d is only a bound on a hang.
func (c *fakeClock) waitReads(from, n int, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if c.readCount()-from >= n {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// testEventWithin bounds a real-time wait for something the server does by
// itself (a stream's next re-checks, a stream ending once its session is no
// longer valid). Generous: it only has to stop a hang on a loaded runner, and
// no assertion depends on how much of it is used.
const testEventWithin = 30 * time.Second

// startSystemOnClock is startSystem with the sign-in gate reading clk. The
// clock is installed before the server is built (the gate takes it at
// creation), and the authenticator-app codes signInFirstAdmin makes come
// from the same clock. auth.SetGateClock changes package state, so a test
// using this must not call t.Parallel.
func startSystemOnClock(t *testing.T, database *db.DB, key []byte, clk *fakeClock) *system {
	t.Helper()
	auth.SetGateClock(t, clk.Now)
	sys := startSystem(t, database, key)
	sys.now = clk.Now
	return sys
}
