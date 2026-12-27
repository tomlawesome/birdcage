package auth_test

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// movableClock is a gate clock a test moves by hand, so a whole idle limit
// passes without any waiting.
type movableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *movableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *movableClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// TestSessionIdleLimitIsTheConfiguredOne (#338): the session store Open builds
// must use gauntlet.MaxSessionIdle as its idle limit (ADR-0016 decision 6).
// A session unused for just under the limit is still answered; one unused for
// just over it is refused 401. Each probe signs in afresh, because an
// answered request moves the idle expiry. The clock is moved by hand.
func TestSessionIdleLimitIsTheConfiguredOne(t *testing.T) {
	const margin = time.Minute
	for _, tc := range []struct {
		name   string
		unused time.Duration
		want   int
	}{
		{"just inside the limit", gauntlet.MaxSessionIdle - margin, http.StatusOK},
		{"just past the limit", gauntlet.MaxSessionIdle + margin, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := &movableClock{now: time.Now()}
			auth.SetGateClock(t, clock.Now)
			database := openDatabase(t)
			sys := startSystem(t, database, testKey('a'))
			admin := sys.signInFirstAdmin(t)

			clock.advance(tc.unused)
			status, body := call(t, admin, http.MethodGet, sys.server.URL+"/api/stats", nil, unmarked)
			if status != tc.want {
				t.Errorf("GET /api/stats after the session sat unused for %s (idle limit %s): status %d, want %d; body=%s",
					tc.unused, gauntlet.MaxSessionIdle, status, tc.want, body)
			}
		})
	}
}
