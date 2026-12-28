package phonealert

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

func TestPA11_TestReportsEachReason(t *testing.T) {
	const second = "second.test"
	failed := func(reason, status string) string {
		return `{"result":"failed","reason":"` + reason + `","status":` + status + `}`
	}
	const accepted = `{"result":"accepted","reason":null,"status":200}`
	type row struct {
		name     string
		channels string // "ntfy", "apprise" or "both"
		handle   http.HandlerFunc
		unknown  bool
		want     string // each channel's part of the answer
		audit    string // each channel's part of the audit reason
		took     time.Duration
	}
	for _, r := range []row{
		{"200", "both", answer(200), false, accepted, "accepted", 0},
		{"200 on ntfy only", "ntfy", answer(200), false, accepted, "accepted", 0},
		{"200 on Apprise only", "apprise", answer(200), false, accepted, "accepted", 0},
		{"401", "both", answer(401), false, failed("token-refused", "401"), "token-refused", 0},
		{"403", "both", answer(403), false, failed("token-refused", "403"), "token-refused", 0},
		{"404", "both", answer(404), false, failed("not-found", "404"), "not-found", 0},
		{"429", "both", answer(429), false, failed("rate-limited", "429"), "rate-limited", 0},
		{"500", "both", answer(500), false, failed("server-error", "500"), "server-error", 0},
		{"424", "apprise", answer(424), false, failed("service-failed", "424"), "service-failed", 0},
		{"418", "both", answer(418), false, failed("refused-status", "418"), "refused-status", 0},
		{"302", "both", redirectTo(302, "http://"+second+"/"), false, failed("redirected", "302"), "redirected", 0},
		{"connection refused", "both", nil, false, failed("cannot-connect", "null"), "cannot-connect", 0},
		{"name not found", "both", nil, true, failed("name-not-found", "null"), "name-not-found", 0},
		// Both hang, and the two are tried at the same time.
		{"no answer", "both", neverAnswer, false, failed("timed-out", "null"), "timed-out", 10 * time.Second},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				if r.handle != nil {
					l.serve(ntfyHost, r.handle)
					l.serve(appriseHost, r.handle)
				}
				l.serve(second, answer(200))
				l.unknown[ntfyHost], l.unknown[appriseHost] = r.unknown, r.unknown
				env := map[string]map[string]string{"both": bothEnv(t), "ntfy": ntfyEnv(t), "apprise": appriseEnv()}[r.channels]
				s := start(t, mustLoad(t, env), Options{Transport: l.transport()})
				database := dbtest.SQLite(t)

				res, err := s.Test(t.Context(), database, "alice")
				if err != nil {
					t.Fatalf("Test: %v", err)
				}
				if took := time.Since(bubbleStart); took != r.took {
					t.Errorf("the answer took %s, want %s", took, r.took)
				}
				ntfy, apprise, ntfyAudit, appriseAudit := r.want, r.want, r.audit, r.audit
				ntfyTries, appriseTries := 1, 1
				if r.channels == "apprise" {
					ntfy, ntfyAudit, ntfyTries = notSetUp, "not-set-up", 0
				}
				if r.channels == "ntfy" {
					apprise, appriseAudit, appriseTries = notSetUp, "not-set-up", 0
				}
				if got, want := toJSON(t, res), `{"ntfy":`+ntfy+`,"apprise":`+apprise+`}`; got != want {
					t.Errorf("answer = %s\nwant     %s", got, want)
				}
				want := auditRow{"phone_alerts.test", "phone-alerts", "ntfy: " + ntfyAudit + "; apprise: " + appriseAudit, "alice"}
				if got := auditRows(t, database); len(got) != 1 || got[0] != want {
					t.Errorf("audit rows = %+v, want only %+v", got, want)
				}

				// One attempt each, now and later, and none to a third party.
				advance(5 * time.Minute)
				if n, a, b := l.dialCount(ntfyHost), l.dialCount(appriseHost), l.dialCount(second); n != ntfyTries || a != appriseTries || b != 0 {
					t.Errorf("attempts: ntfy %d, apprise %d, second host %d, want %d, %d and 0", n, a, b, ntfyTries, appriseTries)
				}
			})
		})
	}

	t.Run("nothing set", func(t *testing.T) {
		s := start(t, Config{}, Options{})
		res, err := s.Test(t.Context(), dbtest.SQLite(t), "alice")
		if err != nil {
			t.Fatalf("Test: %v", err)
		}
		if got, want := toJSON(t, res), `{"ntfy":`+notSetUp+`,"apprise":`+notSetUp+`}`; got != want {
			t.Errorf("answer = %s, want %s", got, want)
		}
	})

	// The transport the product builds for itself, on real loopback sockets.
	// An untrusted certificate is TestPA12_UnknownAuthorityRefused.
	t.Run("own transport", func(t *testing.T) {
		hs := httptest.NewServer(&server{handlers: []http.HandlerFunc{answer(200)}})
		defer hs.Close()
		s := start(t, mustLoad(t, with(bothEnv(t), map[string]string{
			EnvNtfyURL: "http://" + closedPort(t), EnvAppriseURL: "http://" + hostOf(t, hs.URL),
		})), Options{})
		res, err := s.Test(t.Context(), dbtest.SQLite(t), "alice")
		if err != nil {
			t.Fatalf("Test: %v", err)
		}
		if got, want := toJSON(t, res), `{"ntfy":`+failed("cannot-connect", "null")+`,"apprise":`+accepted+`}`; got != want {
			t.Errorf("answer = %s\nwant     %s", got, want)
		}
	})
}

func TestPA11_SecondTestInsideTenSecondsWaits(t *testing.T) {
	for _, r := range []struct {
		name    string
		another bool // the second press comes from another process
	}{{"the same service", false}, {"another service on the same database", true}} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				ntfy := l.serve(ntfyHost, answer(200))
				database := dbtest.SQLite(t)
				first := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
				next := first
				if r.another {
					next = start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
				}

				if _, err := first.Test(t.Context(), database, "cli"); err != nil {
					t.Fatalf("first test: %v", err)
				}
				for _, wait := range []time.Duration{0, 9 * time.Second} {
					advance(wait)
					if _, err := next.Test(t.Context(), database, "alice"); !errors.Is(err, ErrTooSoon) {
						t.Errorf("a second test %s later: error %v, want ErrTooSoon", wait, err)
					}
				}
				ntfy.wantCount(t, 1, "inside ten seconds")
				if n := len(auditRows(t, database)); n != 1 {
					t.Errorf("%d audit rows inside ten seconds, want 1", n)
				}

				advance(time.Second)
				if _, err := next.Test(t.Context(), database, "alice"); err != nil {
					t.Fatalf("a test at ten seconds: %v", err)
				}
				ntfy.wantCount(t, 2, "at ten seconds")
				if rows := auditRows(t, database); len(rows) != 2 || rows[0].By != "cli" || rows[1].By != "alice" {
					t.Errorf("audit rows = %+v, want one by cli, then one by alice", rows)
				}
			})
		})
	}
}

// TestPA11_TwoTestsAtOnce: the audit row is only written at the end, so a
// press while the first is still being sent needs the lock.
func TestPA11_TwoTestsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		gate := make(chan struct{})
		ntfy := l.serve(ntfyHost, answerAfter(gate, 200))
		database := dbtest.SQLite(t)
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		done := make(chan error, 1)
		go func() {
			_, err := s.Test(t.Context(), database, "alice")
			done <- err
		}()
		synctest.Wait()
		ntfy.wantCount(t, 1, "the first test")
		// The deadline is for a service that sends the second one as well.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := s.Test(ctx, database, "bob"); !errors.Is(err, ErrTooSoon) {
			t.Errorf("a second test while the first is being sent: error %v, want ErrTooSoon", err)
		}
		if waited := time.Since(bubbleStart); waited != 0 {
			t.Errorf("the refusal took %s, want it at once", waited)
		}
		close(gate)
		if err := <-done; err != nil {
			t.Errorf("the first test: %v", err)
		}
		ntfy.wantCount(t, 1, "two tests at once")
	})
}

// TestPA11_TestSkipsBothLimits: a test is sent while warnings are held
// back, and its own key never makes it a repeat.
func TestPA11_TestSkipsBothLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy := l.serve(ntfyHost, answer(200))
		database := dbtest.SQLite(t)
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		for _, w := range []string{"a", "b", "c", "d", "e", "f"} {
			s.Offer(warningAlert(w))
		}
		synctest.Wait()
		ntfy.wantCount(t, 5, "a burst of six warnings")
		for i := range 2 {
			if _, err := s.Test(t.Context(), database, "alice"); err != nil {
				t.Fatalf("Test: %v", err)
			}
			ntfy.wantCount(t, 6+i, "a test inside the burst")
			advance(10 * time.Second)
		}
	})
}
