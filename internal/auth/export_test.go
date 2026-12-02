package auth

import (
	"testing"
	"time"
)

// SetSessionIdle shortens the session idle limit for one test.
func SetSessionIdle(t *testing.T, d time.Duration) {
	old := sessionIdle
	sessionIdle = d
	t.Cleanup(func() { sessionIdle = old })
}

// SetGateClock makes the sign-in gate read now instead of the real clock
// for one test and restores the real clock on Cleanup. Call it before the
// server is built: the gate takes the clock when it is created. It changes
// package state, so a test using it must not call t.Parallel.
func SetGateClock(t *testing.T, now func() time.Time) {
	old := gateNow
	gateNow = now
	t.Cleanup(func() { gateNow = old })
}
