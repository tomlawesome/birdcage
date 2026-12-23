package enrol

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/tomlawesome/birdcage/internal/db"
)

// TestSourceLimitersAllowBoundary proves the real cap this package ships
// with: helloRequestsPerMinute allowed calls for one address succeed, the
// next is refused, and a different address is unaffected. allow() takes
// its clock from the caller, so the bucket refills only as the passed
// now moves, never with real time, and the test cannot flake on a slow or
// busy machine.
func TestSourceLimitersAllowBoundary(t *testing.T) {
	s := newSourceLimiters()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < helloRequestsPerMinute; i++ {
		if !s.allow("192.0.2.1", t0) {
			t.Fatalf("allow() call %d/%d = false, want true (still inside the burst)", i+1, helloRequestsPerMinute)
		}
	}
	// Real time passing must not refill the bucket: at 50 tokens a second
	// this pause is worth several, so a real-clock limiter would allow.
	time.Sleep(100 * time.Millisecond)
	if s.allow("192.0.2.1", t0) {
		t.Errorf("allow() call %d = true, want false (burst exhausted)", helloRequestsPerMinute+1)
	}
	if !s.allow("192.0.2.2", t0) {
		t.Error("allow() for a different address = false, want true (buckets are per-address)")
	}

	// Moving the caller's clock forward by one token's refill time buys
	// exactly one more call.
	t1 := t0.Add(time.Minute / helloRequestsPerMinute)
	if !s.allow("192.0.2.1", t1) {
		t.Error("allow() one refill interval later = false, want true (one token refilled)")
	}
	if s.allow("192.0.2.1", t1) {
		t.Error("allow() a second time at the same now = true, want false (only one token refilled)")
	}
}

// exhaust uses up addr's whole burst at t0.
func exhaust(t *testing.T, s *sourceLimiters, addr string, t0 time.Time) {
	t.Helper()
	for i := 0; i < helloRequestsPerMinute; i++ {
		if !s.allow(addr, t0) {
			t.Fatalf("allow() call %d/%d = false, want true (still inside the burst)", i+1, helloRequestsPerMinute)
		}
	}
}

// TestSourceLimitersRefillFollowsCallersClock: the bucket refills at
// 50 a second (one token per 20 ms) measured on the time the caller
// passes, not the real clock.
func TestSourceLimitersRefillFollowsCallersClock(t *testing.T) {
	s := newSourceLimiters()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	exhaust(t, s, "192.0.2.1", t0)

	if s.allow("192.0.2.1", t0.Add(19*time.Millisecond)) {
		t.Error("allow() at t0+19ms = true, want false (less than one token refilled)")
	}
	if !s.allow("192.0.2.1", t0.Add(20*time.Millisecond)) {
		t.Error("allow() at t0+20ms = false, want true (one token refilled)")
	}
	if s.allow("192.0.2.1", t0.Add(20*time.Millisecond)) {
		t.Error("second allow() at t0+20ms = true, want false (only one token refilled)")
	}
}

// TestSourceLimitersBucketCapsAtBurst: after a long gap the bucket holds
// the burst and no more.
func TestSourceLimitersBucketCapsAtBurst(t *testing.T) {
	s := newSourceLimiters()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	exhaust(t, s, "192.0.2.1", t0)

	later := t0.Add(10 * time.Minute)
	for i := 0; i < helloRequestsPerMinute; i++ {
		if !s.allow("192.0.2.1", later) {
			t.Fatalf("allow() call %d/%d after 10 minutes = false, want true (bucket refilled to the burst)", i+1, helloRequestsPerMinute)
		}
	}
	if s.allow("192.0.2.1", later) {
		t.Errorf("allow() call %d after 10 minutes = true, want false (bucket never holds more than the burst)", helloRequestsPerMinute+1)
	}
}

// TestLimitBySourceUsesHandlerClock: limitBySource decides on the
// handler's own clock, never the real one. The handler's clock is held at
// t0 for the whole burst, so the test passes however long the loop takes.
func TestLimitBySourceUsesHandlerClock(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		h := &handler{
			db: database, now: func() time.Time { return now },
			logger: slog.Default(), limiters: newSourceLimiters(),
		}
		call := func() (bool, *httptest.ResponseRecorder) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/enrol/hello", nil)
			return h.limitBySource(rec, req, "POST /enrol/hello", "enrolment.hello_rate_limited"), rec
		}

		for i := 0; i < helloRequestsPerMinute; i++ {
			if ok, _ := call(); !ok {
				t.Fatalf("limitBySource call %d/%d = false, want true (still inside the burst)", i+1, helloRequestsPerMinute)
			}
		}
		ok, rec := call()
		if ok || rec.Code != http.StatusTooManyRequests {
			t.Fatalf("call %d = (%v, %d), want (false, %d)", helloRequestsPerMinute+1, ok, rec.Code, http.StatusTooManyRequests)
		}

		now = now.Add(20 * time.Millisecond)
		if ok, _ := call(); !ok {
			t.Error("limitBySource after the handler's clock moved 20ms = false, want true (one token refilled)")
		}
	})
}

// TestShouldAuditCooldown proves the audit-write debounce: the first
// refusal for an address is always auditable, a second one inside the
// cooldown is not, and one after the cooldown is again.
func TestShouldAuditCooldown(t *testing.T) {
	s := newSourceLimiters()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if !s.shouldAudit("192.0.2.1", t0) {
		t.Error("shouldAudit at t0 = false, want true (first refusal for this address)")
	}
	if s.shouldAudit("192.0.2.1", t0.Add(helloAuditCooldown-time.Second)) {
		t.Error("shouldAudit one second inside the cooldown = true, want false")
	}
	if !s.shouldAudit("192.0.2.1", t0.Add(helloAuditCooldown)) {
		t.Error("shouldAudit exactly at the cooldown boundary = false, want true")
	}
	if !s.shouldAudit("192.0.2.2", t0) {
		t.Error("shouldAudit for a different address = false, want true (cooldowns are per-address)")
	}
}

// TestSourceAddrFallsBackOnUnparseableRemoteAddr: a RemoteAddr with no
// port (should never happen against a real listener, but httptest and a
// misbehaving proxy can both produce one) still yields a rate-limit key,
// rather than the limiter silently applying to nothing.
func TestSourceAddrFallsBackOnUnparseableRemoteAddr(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/enrol/hello", nil)
	req.RemoteAddr = "not-a-host-port"
	if got := sourceAddr(req); got != "not-a-host-port" {
		t.Errorf("sourceAddr(unparseable) = %q, want the raw value back", got)
	}

	req.RemoteAddr = "203.0.113.9:5555"
	if got := sourceAddr(req); got != "203.0.113.9" {
		t.Errorf("sourceAddr(host:port) = %q, want the host only", got)
	}
}

// TestHandleHelloRateLimitedRefusesAndAudits: with this source address's
// bucket already exhausted, POST /enrol/hello refuses with 429 (not the
// uniform token-refusal body -- this is a different failure class, never
// reached the token at all) and writes exactly one audit entry per
// helloAuditCooldown, not one per request.
func TestHandleHelloRateLimitedRefusesAndAudits(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		setAddresses(t, database)
		testCA := newTestCA(t)

		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		// Built directly rather than through NewHandler (which returns
		// http.Handler, the mux, not *handler) so this test can reach the
		// unexported limiters field and pre-exhaust one address's bucket
		// -- calling handleHello directly is equally valid, since
		// NewHandler's mux does nothing but route to it.
		h := &handler{
			db: database, ca: testCA, ingestURL: "https://canary.example:8443",
			now: func() time.Time { return now }, logger: slog.Default(), limiters: newSourceLimiters(),
		}
		h.limiters.byAddr["192.0.2.1"] = rate.NewLimiter(0, 0) // httptest.NewRequest's default RemoteAddr host

		rec := httptest.NewRecorder()
		h.handleHello(rec, httptest.NewRequest(http.MethodPost, "/enrol/hello", helloRequestBody("whatever")))
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusTooManyRequests, rec.Body.String())
		}
		if n := countAuditRows(t, database, "enrolment.hello_rate_limited"); n != 1 {
			t.Fatalf("enrolment.hello_rate_limited audit rows after one refusal = %d, want 1", n)
		}

		// A second refusal moments later, still inside the cooldown, must
		// not write a second entry.
		rec2 := httptest.NewRecorder()
		h.handleHello(rec2, httptest.NewRequest(http.MethodPost, "/enrol/hello", helloRequestBody("whatever")))
		if rec2.Code != http.StatusTooManyRequests {
			t.Fatalf("second status = %d, want %d", rec2.Code, http.StatusTooManyRequests)
		}
		if n := countAuditRows(t, database, "enrolment.hello_rate_limited"); n != 1 {
			t.Fatalf("enrolment.hello_rate_limited audit rows after a second refusal inside the cooldown = %d, want still 1", n)
		}
	})
}

// TestHandleProvisionRateLimitedRefusesAndAudits: POST /enrol/provision
// sits behind the same per-address bucket as /enrol/hello -- the same
// unauthenticated caller reaches both, and provision costs more per junk
// request (CSR parse and signature check). With the address's bucket
// exhausted it refuses with 429 before touching the CSR or the secret,
// and audits once per cooldown under its own action.
func TestHandleProvisionRateLimitedRefusesAndAudits(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		h := newTestHandler(database, newTestCA(t), func() time.Time { return now })
		h.limiters.byAddr["192.0.2.1"] = rate.NewLimiter(0, 0) // httptest.NewRequest's default RemoteAddr host

		rec := httptest.NewRecorder()
		h.handleProvision(rec, httptest.NewRequest(http.MethodPost, "/enrol/provision", provisionRequestBody("whatever")))
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusTooManyRequests, rec.Body.String())
		}
		if n := countAuditRows(t, database, "enrolment.provision_rate_limited"); n != 1 {
			t.Fatalf("enrolment.provision_rate_limited audit rows after one refusal = %d, want 1", n)
		}

		rec2 := httptest.NewRecorder()
		h.handleProvision(rec2, httptest.NewRequest(http.MethodPost, "/enrol/provision", provisionRequestBody("whatever")))
		if rec2.Code != http.StatusTooManyRequests {
			t.Fatalf("second status = %d, want %d", rec2.Code, http.StatusTooManyRequests)
		}
		if n := countAuditRows(t, database, "enrolment.provision_rate_limited"); n != 1 {
			t.Fatalf("enrolment.provision_rate_limited audit rows after a second refusal inside the cooldown = %d, want still 1", n)
		}
	})
}

func countAuditRows(t *testing.T, database *db.DB, action string) int {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatalf("count %s audit rows: %v", action, err)
	}
	return n
}
