package auth

import (
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
)

// SetGateClock makes the sign-in gate read now instead of the real clock
// for one test and restores the real clock on Cleanup. Call it before the
// server is built: the gate takes the clock when it is created. It changes
// package state, so a test using it must not call t.Parallel.
func SetGateClock(t *testing.T, now func() time.Time) {
	old := gateNow
	gateNow = now
	t.Cleanup(func() { gateNow = old })
}

// IdleClock is the gate clock for the idle-expiry tests (issue #291). It
// runs at real speed while a test sets up (register, sign in), so nothing
// the set-up needs can idle out however slow the host is. Arm then makes the
// session idle limit effectively d: from that moment the clock runs faster
// than real time by gauntlet.MaxSessionIdle/d, so d of real time is one full
// idle limit. The clock is continuous at Arm, so the session last used just
// before it has its whole limit ahead of it.
type IdleClock struct {
	mu   sync.Mutex
	real time.Time // real time at the last rebase
	fake time.Time // clock reading at the last rebase
	rate float64
}

// NewIdleClock installs an IdleClock as the gate clock for one test (see
// SetGateClock: call it before the server is built; no t.Parallel).
func NewIdleClock(t *testing.T) *IdleClock {
	now := time.Now()
	c := &IdleClock{real: now, fake: now, rate: 1}
	SetGateClock(t, c.Now)
	return c
}

// Now is the clock reading.
func (c *IdleClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nowLocked(time.Now())
}

func (c *IdleClock) nowLocked(real time.Time) time.Time {
	return c.fake.Add(time.Duration(float64(real.Sub(c.real)) * c.rate))
}

// Arm applies the short idle limit d from now on.
func (c *IdleClock) Arm(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.fake, c.real = c.nowLocked(now), now
	c.rate = float64(gauntlet.MaxSessionIdle) / float64(d)
}
