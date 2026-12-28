package phonealert

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// fakeStore keeps the states in memory and announces each write.
type fakeStore struct {
	fail  error
	saved chan store.PhoneAlertState

	mu     sync.Mutex
	states map[string]store.PhoneAlertState
}

func newFakeStore() *fakeStore {
	return &fakeStore{saved: make(chan store.PhoneAlertState, 100), states: map[string]store.PhoneAlertState{}}
}

func (f *fakeStore) LoadPhoneAlertStates(context.Context) ([]store.PhoneAlertState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []store.PhoneAlertState
	for _, s := range f.states {
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeStore) SavePhoneAlertState(_ context.Context, s store.PhoneAlertState) error {
	if f.fail != nil {
		return f.fail
	}
	f.mu.Lock()
	if f.states[s.Channel].Revision != s.Revision {
		f.mu.Unlock()
		return store.ErrPhoneAlertStale
	}
	s.Revision++
	f.states[s.Channel] = s
	f.mu.Unlock()
	f.saved <- s
	return nil
}

// next returns the next state written. It waits on real sockets, so a
// service that never writes one fails here and not at go test's own limit.
func (f *fakeStore) next(t *testing.T) store.PhoneAlertState {
	t.Helper()
	select {
	case s := <-f.saved:
		return s
	case <-time.After(20 * time.Second):
		t.Fatal("no state was written within 20 seconds of the alert")
		return store.PhoneAlertState{}
	}
}

func writeCert(t *testing.T, hs *httptest.Server) string {
	t.Helper()
	return writeFile(t, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: hs.Certificate().Raw})))
}

func TestPA11_FailureRaisesAndSuccessClears(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		database := dbtest.SQLite(t)
		l.serve(ntfyHost, answer(403), answer(401), answer(200), answer(403), answer(200), answer(403))
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport()})
		status := func() ChannelStatus { return s.Status(time.Now()).Ntfy }
		at := func(p *time.Time, want time.Time) bool { return p != nil && p.Equal(want) }

		if c := status(); c.LastSuccessAt != nil || c.LastFailureAt != nil || c.FailingSince != nil || c.Reason != nil {
			t.Fatalf("before any send: %+v, want nothing recorded", c)
		}

		first := time.Now()
		s.Offer(reuse("a"))
		synctest.Wait()
		// The whole answer, field for field, as the page's API block has it.
		want := `{"ntfy":{"configured":true,"host":"ntfy.test","topic":"birdcage-alerts",` +
			`"last_success_at":null,"last_failure_at":"2000-01-01T00:00:00Z",` +
			`"failing_since":"2000-01-01T00:00:00Z","reason":"token-refused","status":403,"dropped_24h":1},` +
			`"apprise":` + offChannel + `}`
		if got := toJSON(t, s.Status(time.Now())); got != want {
			t.Errorf("after one failure: %s\nwant %s", got, want)
		}

		advance(time.Hour)
		second := time.Now()
		s.Offer(reuse("b"))
		synctest.Wait()
		c := status()
		if !at(c.FailingSince, first) || !at(c.LastFailureAt, second) {
			t.Errorf("after a second failure: failing_since %v, last_failure_at %v, want %v and %v", c.FailingSince, c.LastFailureAt, first, second)
		}
		if num(c.Status) != 401 || c.Dropped24h != 2 {
			t.Errorf("after a second failure: status %d, dropped_24h %d, want 401 and 2", num(c.Status), c.Dropped24h)
		}

		advance(time.Hour)
		third := time.Now()
		s.Offer(reuse("c"))
		synctest.Wait()
		c = status()
		if c.FailingSince != nil || !at(c.LastSuccessAt, third) || !at(c.LastFailureAt, second) {
			t.Errorf("after a success: failing_since %v, last_success_at %v, last_failure_at %v, want null, %v and %v", c.FailingSince, c.LastSuccessAt, c.LastFailureAt, third, second)
		}

		// A test counts like any send, except that it is never a drop.
		advance(time.Hour)
		failedTest := time.Now()
		if _, err := s.Test(t.Context(), database, "admin"); err != nil {
			t.Fatalf("Test: %v", err)
		}
		c = status()
		if !at(c.FailingSince, failedTest) || c.Dropped24h != 2 {
			t.Errorf("after a failed test: failing_since %v, dropped_24h %d, want %v and 2", c.FailingSince, c.Dropped24h, failedTest)
		}
		advance(time.Minute)
		if _, err := s.Test(t.Context(), database, "admin"); err != nil {
			t.Fatalf("Test: %v", err)
		}
		c = status()
		if c.FailingSince != nil || !at(c.LastSuccessAt, time.Now()) {
			t.Errorf("after an accepted test: failing_since %v, last_success_at %v, want null and now", c.FailingSince, c.LastSuccessAt)
		}

		// The first drop leaves the count after 24 hours, the second an
		// hour later.
		for _, r := range []struct {
			at   time.Time
			want int
		}{
			{first.Add(24*time.Hour - time.Second), 2},
			{first.Add(24*time.Hour + time.Second), 1},
			{second.Add(24*time.Hour + time.Second), 0},
		} {
			if got := s.Status(r.at).Ntfy.Dropped24h; got != r.want {
				t.Errorf("dropped_24h %s after the first failure = %d, want %d", r.at.Sub(first), got, r.want)
			}
		}
	})
}

func TestPhoneAlertStateSurvivesRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		database := dbtest.SQLite(t)
		states := store.NewPhoneAlerts(database)
		ntfy := l.serve(ntfyHost, answer(200), answer(403), answer(200))
		boot := func(env map[string]string) *running {
			return start(t, mustLoad(t, env), Options{Transport: l.transport(), Store: states})
		}

		s := boot(ntfyEnv(t))
		succeeded := time.Now()
		s.Offer(reuse("a"))
		advance(time.Minute)
		failed := time.Now()
		s.Offer(reuse("b"))
		synctest.Wait()
		ntfy.wantCount(t, 2, "before the restart")
		if got := s.Status(time.Now()).Ntfy.Dropped24h; got != 1 {
			t.Fatalf("before the restart: dropped_24h = %d, want 1", got)
		}
		s.stop()
		advance(time.Minute)

		check := func(when string, c ChannelStatus) {
			t.Helper()
			wantFailing(t, when, c, "token-refused")
			if num(c.Status) != 403 {
				t.Errorf("%s: status = %d, want 403", when, num(c.Status))
			}
			for name, p := range map[string]struct {
				got  *time.Time
				want time.Time
			}{
				"failing_since": {c.FailingSince, failed}, "last_failure_at": {c.LastFailureAt, failed},
				"last_success_at": {c.LastSuccessAt, succeeded},
			} {
				if p.got == nil || !p.got.Equal(p.want) {
					t.Errorf("%s: %s = %v, want %v", when, name, p.got, p.want)
				}
			}
			if c.Dropped24h != 0 {
				t.Errorf("%s: dropped_24h = %d, want 0", when, c.Dropped24h)
			}
		}

		s = boot(ntfyEnv(t))
		check("after a restart", s.Status(time.Now()).Ntfy)
		s.stop()

		// With ntfy unset the row stays but is not shown.
		s = boot(appriseEnv())
		if got := toJSON(t, s.Status(time.Now()).Ntfy); got != offChannel {
			t.Errorf("a channel no longer set up: %s, want %s", got, offChannel)
		}
		s.stop()

		s = boot(ntfyEnv(t))
		check("set up again", s.Status(time.Now()).Ntfy)
		s.Offer(reuse("b"))
		synctest.Wait()
		wantHealthy(t, "after a success", s.Status(time.Now()).Ntfy)
		s.stop()

		s = boot(ntfyEnv(t))
		c := s.Status(time.Now()).Ntfy
		wantHealthy(t, "after a success and a restart", c)
		if c.LastFailureAt == nil || !c.LastFailureAt.Equal(failed) {
			t.Errorf("last_failure_at = %v after a success and a restart, want %v kept", c.LastFailureAt, failed)
		}
	})
}

func TestPhoneAlertStateWriteFailureKeepsMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		l.serve(ntfyHost, answer(403))
		states := newFakeStore()
		states.fail = errors.New("disk is full")
		s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Store: states})
		s.Offer(reuse("a"))
		synctest.Wait()
		wantFailing(t, "ntfy", s.Status(time.Now()).Ntfy, "token-refused")
		if !strings.Contains(s.log.String(), "disk is full") {
			t.Errorf("the failed write is not in the log:\n%s", s.log.String())
		}
	})
}

// TestPA08_NoSecretInLogsOrAnswers has every secret in use, and servers
// that send them back in the body and the Location header.
func TestPA08_NoSecretInLogsOrAnswers(t *testing.T) {
	secrets := map[string]string{EnvAppriseUser: "sender", EnvApprisePasswordFile: writeFile(t, markerPassword)}
	leak := "http://second.test/notify/" + markerKey + "?auth=" + markerToken

	check := func(t *testing.T, s *running, auditText string, answers ...any) {
		t.Helper()
		log := s.log.String()
		assertNoSecret(t, "the log", log)
		if strings.Contains(log, "/notify") {
			t.Errorf("the Apprise path is in the log:\n%s", log)
		}
		for _, a := range answers {
			assertNoSecret(t, "an answer", toJSON(t, a))
		}
		assertNoSecret(t, "the audit log", auditText)
	}
	auditText := func(t *testing.T, rows []auditRow) string {
		t.Helper()
		if len(rows) != 1 {
			t.Fatalf("%d audit rows, want 1 to search", len(rows))
		}
		return toJSON(t, rows)
	}

	for _, r := range []struct {
		name          string
		handle        http.HandlerFunc // nil: refused, or not found if unknown
		unknown       bool
		ntfy, apprise string // the reason each logs, empty for a success
	}{
		{name: "success", handle: answer(200)},
		{name: "401", handle: answer(401), ntfy: "token-refused", apprise: "token-refused"},
		{name: "403", handle: answer(403), ntfy: "token-refused", apprise: "token-refused"},
		{name: "404", handle: answer(404), ntfy: "not-found", apprise: "not-found"},
		{name: "424", handle: answer(424), ntfy: "refused-status", apprise: "service-failed"},
		{name: "429", handle: answer(429), ntfy: "rate-limited", apprise: "rate-limited"},
		{name: "500", handle: answer(500), ntfy: "server-error", apprise: "server-error"},
		{name: "418", handle: answer(418), ntfy: "refused-status", apprise: "refused-status"},
		{name: "redirect", handle: redirectTo(302, leak), ntfy: "redirected", apprise: "redirected"},
		{name: "no answer", handle: neverAnswer, ntfy: "timed-out", apprise: "timed-out"},
		{name: "connection refused", ntfy: "cannot-connect", apprise: "cannot-connect"},
		{name: "name not found", unknown: true, ntfy: "name-not-found", apprise: "name-not-found"},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				if r.handle != nil {
					ntfy, apprise := l.serve(ntfyHost, r.handle), l.serve(appriseHost, r.handle)
					defer func() {
						// The secrets were in use, so there was something to leak.
						if got := ntfy.requests(); len(got) == 0 || !strings.Contains(got[0].Header.Get("Authorization"), markerToken) {
							t.Error("ntfy never got the token")
						}
						if got := apprise.requests(); len(got) == 0 || !strings.Contains(got[0].Path, markerKey) || got[0].Header.Get("Authorization") == "" {
							t.Error("apprise never got the key and the password")
						}
					}()
				}
				l.unknown[ntfyHost], l.unknown[appriseHost] = r.unknown, r.unknown

				database := dbtest.SQLite(t)
				s := start(t, mustLoad(t, with(bothEnv(t), secrets)), Options{Transport: l.transport()})
				s.Offer(reuse("s1"))
				advance(5 * time.Minute)

				// One warning per failed alert and channel, with its facts.
				for _, ch := range []struct{ name, host, reason string }{
					{"ntfy", ntfyHost, r.ntfy}, {"apprise", appriseHost, r.apprise},
				} {
					want := 0
					if ch.reason != "" {
						want = 1
					}
					all := s.log.linesWith("phone alert not sent", "channel="+ch.name)
					full := s.log.linesWith("level=WARN", "phone alert not sent", "kind=deploy-token-reuse",
						"channel="+ch.name, "host="+ch.host, "status=", "attempt=", "reason="+ch.reason)
					if len(all) != want || len(full) != want {
						t.Errorf("%s: %d warnings, %d of them complete, want %d; log:\n%s", ch.name, len(all), len(full), want, s.log.String())
					}
				}

				res, err := s.Test(t.Context(), database, "admin")
				if err != nil {
					t.Fatalf("Test: %v", err)
				}
				check(t, s, auditText(t, auditRows(t, database)), res, s.Status(time.Now()))
			})
		})
	}

	t.Run("certificate not trusted", func(t *testing.T) {
		_, hs := tlsServer(t)
		database := dbtest.SQLite(t)
		states := newFakeStore()
		s := start(t, mustLoad(t, tlsEnv(t, hs.URL, secrets)), Options{Store: states})
		s.Offer(reuse("s1"))
		states.next(t)
		states.next(t)
		res, err := s.Test(t.Context(), database, "admin")
		if err != nil {
			t.Fatalf("Test: %v", err)
		}
		if n := len(s.log.linesWith("reason=certificate-not-trusted")); n < 2 {
			t.Errorf("%d warnings about the certificate, want one for each channel; log:\n%s", n, s.log.String())
		}
		check(t, s, auditText(t, auditRows(t, database)), res, s.Status(time.Now()))
	})
}
