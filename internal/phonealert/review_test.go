package phonealert

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

func wantTime(t *testing.T, name string, got *time.Time, want time.Time) {
	t.Helper()
	switch {
	case want.IsZero() && got != nil:
		t.Errorf("%s = %v, want null", name, got)
	case !want.IsZero() && (got == nil || !got.Equal(want)):
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// ntfyRow is the stored row for ntfy.
func ntfyRow(t *testing.T, database *db.DB) store.PhoneAlertState {
	t.Helper()
	rows, err := store.NewPhoneAlerts(database).LoadPhoneAlertStates(t.Context())
	if err != nil {
		t.Fatalf("read the stored states: %v", err)
	}
	for _, r := range rows {
		if r.Channel == "ntfy" {
			return r
		}
	}
	t.Fatalf("no stored row for ntfy in %+v", rows)
	return store.PhoneAlertState{}
}

// twoProcesses is the running server and the command, both started before
// anything was sent, so neither has seen the other's results.
func twoProcesses(t *testing.T, answers ...http.HandlerFunc) (server, command *running, database *db.DB) {
	t.Helper()
	l := newLab(t)
	l.serve(ntfyHost, answers...)
	database = dbtest.SQLite(t)
	boot := func() *running {
		return start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Store: store.NewPhoneAlerts(database)})
	}
	return boot(), boot(), database
}

func commandTest(t *testing.T, s *running, database *db.DB, want string) {
	t.Helper()
	res, err := s.Test(t.Context(), database, "cli")
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if res.Ntfy.Result != want {
		t.Fatalf("Test: ntfy %s, want %s", toJSON(t, res.Ntfy), want)
	}
}

// TestOtherProcessSuccessClearsTheServersNotice: the operator proves the fix
// with the command, and the running server must stop saying it is failing.
func TestOtherProcessSuccessClearsTheServersNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, command, database := twoProcesses(t, answer(403), answer(200))
		failed := time.Now()
		server.Offer(reuse("a"))
		advance(time.Minute)
		wantFailing(t, "server before the command", server.Status(time.Now()).Ntfy, "token-refused")

		accepted := time.Now()
		commandTest(t, command, database, "accepted")
		advance(time.Minute)
		c := server.Status(time.Now()).Ntfy
		wantTime(t, "server: failing_since", c.FailingSince, time.Time{})
		wantTime(t, "server: last_success_at", c.LastSuccessAt, accepted)
		// The command had not seen the failure when it started.
		wantTime(t, "server: last_failure_at", c.LastFailureAt, failed)
		wantTime(t, "row: last_failure_at", ntfyRow(t, database).LastFailureAt, failed)

		if got := c.Dropped24h; got != 1 {
			t.Errorf("server: dropped_24h = %d, want its own 1", got)
		}
		if got := command.Status(time.Now()).Ntfy.Dropped24h; got != 0 {
			t.Errorf("command: dropped_24h = %d, want 0: drops belong to the process", got)
		}
	})
}

// TestServerFailureKeepsOtherProcessSuccess never reads the server's Status
// before its second failure, so only recording can bring the row in.
func TestServerFailureKeepsOtherProcessSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		server, command, database := twoProcesses(t, answer(403), answer(200), answer(403))
		server.Offer(reuse("a"))
		advance(time.Minute)
		accepted := time.Now()
		commandTest(t, command, database, "accepted")
		advance(time.Minute)

		again := time.Now()
		server.Offer(reuse("b"))
		synctest.Wait()
		row := ntfyRow(t, database)
		wantTime(t, "row: failing_since", row.FailingSince, again)
		wantTime(t, "row: last_failure_at", row.LastFailureAt, again)
		wantTime(t, "row: last_success_at", row.LastSuccessAt, accepted)
		c := server.Status(time.Now()).Ntfy
		wantTime(t, "server: failing_since", c.FailingSince, again)
		wantTime(t, "server: last_success_at", c.LastSuccessAt, accepted)
	})
}

func TestOtherProcessFailureShowsInTheServer(t *testing.T) {
	t.Run("server healthy", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			server, command, database := twoProcesses(t, answer(200), answer(403))
			accepted := time.Now()
			server.Offer(reuse("a"))
			advance(time.Minute)
			failed := time.Now()
			commandTest(t, command, database, "failed")
			advance(time.Minute)
			c := server.Status(time.Now()).Ntfy
			wantFailing(t, "server", c, "token-refused")
			if num(c.Status) != 403 || c.Dropped24h != 0 {
				t.Errorf("server: status %d, dropped_24h %d, want 403 and 0", num(c.Status), c.Dropped24h)
			}
			wantTime(t, "server: failing_since", c.FailingSince, failed)
			wantTime(t, "server: last_success_at", c.LastSuccessAt, accepted)
		})
	})
	t.Run("server already failing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			server, command, database := twoProcesses(t, answer(403), answer(404))
			first := time.Now()
			server.Offer(reuse("a"))
			advance(time.Minute)
			second := time.Now()
			commandTest(t, command, database, "failed")
			advance(time.Minute)
			c := server.Status(time.Now()).Ntfy
			wantFailing(t, "server", c, "not-found")
			wantTime(t, "server: failing_since", c.FailingSince, first)
			wantTime(t, "server: last_failure_at", c.LastFailureAt, second)
		})
	})
}

// brokenStore reads through load once it is set, and refuses writes then.
type brokenStore struct {
	*fakeStore
	load  atomic.Pointer[func(context.Context) error]
	reads atomic.Int64
}

func (b *brokenStore) LoadPhoneAlertStates(ctx context.Context) ([]store.PhoneAlertState, error) {
	b.reads.Add(1)
	if load := b.load.Load(); load != nil {
		if err := (*load)(ctx); err != nil {
			return nil, err
		}
	}
	return b.fakeStore.LoadPhoneAlertStates(ctx)
}

func (b *brokenStore) SavePhoneAlertState(ctx context.Context, s store.PhoneAlertState) error {
	if b.load.Load() != nil {
		return errors.New("disk is full")
	}
	return b.fakeStore.SavePhoneAlertState(ctx, s)
}

func TestStatusAnswersFromMemoryWhenTheStoreFails(t *testing.T) {
	for _, r := range []struct {
		name string
		load func(context.Context) error
	}{
		{"an error", func(context.Context) error { return errors.New("database is closed") }},
		{"no answer", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
		// Reads work, writes do not: the row is older than the memory.
		{"an old row", func(context.Context) error { return nil }},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				l.serve(ntfyHost, answer(200), answer(403))
				states := &brokenStore{fakeStore: newFakeStore()}
				s := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Store: states})
				accepted := time.Now()
				s.Offer(reuse("a"))
				advance(time.Minute)
				states.load.Store(&r.load)
				failedFrom := time.Now()
				s.Offer(reuse("b"))
				advance(time.Minute)

				reads, before := states.reads.Load(), time.Now()
				c := s.Status(before).Ntfy
				if took := time.Since(before); took > storeTimeout {
					t.Errorf("Status took %s, want at most the store's limit of %s", took, storeTimeout)
				}
				if states.reads.Load() == reads {
					t.Error("Status did not read the stored row: another process's result would not show")
				}
				wantFailing(t, "from memory", c, "token-refused")
				wantTime(t, "last_success_at", c.LastSuccessAt, accepted)
				if c.FailingSince != nil && (c.FailingSince.Before(failedFrom) || c.FailingSince.After(before)) {
					t.Errorf("failing_since = %v, want the failure after %v", c.FailingSince, failedFrom)
				}
				if c.Dropped24h != 1 {
					t.Errorf("dropped_24h = %d, want 1", c.Dropped24h)
				}
			})
		})
	}
}

// TestOfferDoesNotWaitForAStatusRead: enrolment calls Offer, so a slow
// database read for the settings page must not hold it. This one runs on the
// real clock, because a goroutine waiting for a lock stops a bubble's.
func TestOfferDoesNotWaitForAStatusRead(t *testing.T) {
	entered, release := make(chan struct{}, 10), make(chan struct{})
	states := &brokenStore{fakeStore: newFakeStore()}
	s := start(t, mustLoad(t, ntfyEnv(t)), Options{Store: states, Transport: acceptAll{}})
	load := func(context.Context) error { entered <- struct{}{}; <-release; return nil }
	states.load.Store(&load)
	defer close(release)

	status := make(chan struct{})
	go func() { s.Status(time.Now()); close(status) }()
	select {
	case <-entered:
	case <-status:
		t.Fatal("Status did not read the stored row")
	case <-time.After(20 * time.Second):
		t.Fatal("Status neither read the store nor answered")
	}
	offered := make(chan bool, 1)
	go func() { offered <- s.Offer(reuse("a")) }()
	select {
	case ok := <-offered:
		if !ok {
			t.Error("Offer returned false, want true")
		}
	case <-time.After(10 * time.Second):
		t.Error("Offer waited for Status's read of the database")
	}
}

// acceptAll answers 200 without a network.
type acceptAll struct{}

func (acceptAll) RoundTrip(r *http.Request) (*http.Response, error) {
	_ = r.Body.Close()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
}

// upgradeAndHold answers 101 and keeps the connection open until the client
// closes it or release is closed.
func upgradeAndHold(release <-chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			panic(err)
		}
		defer func() { _ = conn.Close() }()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: other\r\n\r\n")
		gone := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, conn); close(gone) }()
		select {
		case <-release:
		case <-gone:
		}
	}
}

func TestUpgradeAnswerIsARefusal(t *testing.T) {
	for _, ch := range []struct{ name, host string }{{"ntfy", ntfyHost}, {"apprise", appriseHost}} {
		// run gives the body a started service whose server holds the first
		// request and accepts the rest, and lets go of it before clean-up, so
		// a service that is stuck fails an assertion and not the whole run.
		run := func(name string, body func(t *testing.T, s *running, srv *server, status func() ChannelStatus)) {
			t.Run(ch.name+" "+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					l := newLab(t)
					release := make(chan struct{})
					srv := l.serve(ch.host, upgradeAndHold(release), answer(200))
					env := ntfyEnv(t)
					if ch.host == appriseHost {
						env = appriseEnv()
					}
					s := start(t, mustLoad(t, env), Options{Transport: l.transport()})
					defer func() { close(release); synctest.Wait() }()
					body(t, s, srv, func() ChannelStatus {
						st := s.Status(time.Now())
						if ch.host == appriseHost {
							return st.Apprise
						}
						return st.Ntfy
					})
				})
			})
		}

		run("worker goes on", func(t *testing.T, s *running, srv *server, status func() ChannelStatus) {
			s.Offer(reuse("a"))
			s.Offer(reuse("b"))
			advance(10 * time.Second)
			srv.wantCount(t, 2, "ten seconds in, the held alert and the next")
			if n := len(s.log.linesWith("phone alert not sent", "status=101", "reason=refused-status")); n != 1 {
				t.Errorf("%d warnings of a refused status 101, want 1; log:\n%s", n, s.log.String())
			}
			wantHealthy(t, "after the next alert", status())
			advance(5 * time.Minute)
			srv.wantCount(t, 2, "a refused status is not tried again")
		})

		run("Stop returns", func(t *testing.T, s *running, _ *server, _ func() ChannelStatus) {
			s.Offer(reuse("a"))
			synctest.Wait()
			stopped := make(chan struct{})
			go func() { s.stop(); close(stopped) }()
			advance(5 * time.Second)
			select {
			case <-stopped:
			default:
				t.Error("Stop has not returned after its five seconds")
			}
		})

		run("Test returns", func(t *testing.T, s *running, srv *server, _ func() ChannelStatus) {
			database := dbtest.SQLite(t)
			type answered struct {
				res TestResult
				err error
			}
			done := make(chan answered, 1)
			go func() {
				res, err := s.Test(context.Background(), database, "admin")
				done <- answered{res, err}
			}()
			advance(10 * time.Second)
			select {
			case got := <-done:
				if got.err != nil {
					t.Fatalf("Test: %v", got.err)
				}
				c := got.res.Ntfy
				if ch.host == appriseHost {
					c = got.res.Apprise
				}
				if want := `{"result":"failed","reason":"refused-status","status":101}`; toJSON(t, c) != want {
					t.Errorf("answer = %s, want %s", toJSON(t, c), want)
				}
			default:
				t.Fatal("Test has not returned after ten seconds")
			}
			advance(10 * time.Second)
			if _, err := s.Test(t.Context(), database, "admin"); err != nil {
				t.Errorf("the next test: %v, want it sent", err)
			}
			srv.wantCount(t, 2, "two tests")
		})
	}
}

// TestStopEndsATestInFlight looks at the database the moment Stop returns,
// then closes it, as main does.
func TestStopEndsATestInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy, apprise := l.serve(ntfyHost, neverAnswer), l.serve(appriseHost, neverAnswer)
		database := dbtest.SQLite(t)
		states := store.NewPhoneAlerts(database)
		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport(), Store: states})
		done := make(chan error, 1)
		go func() {
			_, err := s.Test(context.Background(), database, "alice")
			done <- err
		}()
		advance(time.Second)
		ntfy.wantCount(t, 1, "the test in flight, ntfy")
		apprise.wantCount(t, 1, "the test in flight, apprise")

		before := time.Now()
		s.stop()
		if took := time.Since(before); took > 5*time.Second {
			t.Errorf("Stop took %s, want at most 5s", took)
		}
		if rows := auditRows(t, database); len(rows) != 1 || rows[0].Action != "phone_alerts.test" || rows[0].By != "alice" {
			t.Errorf("audit rows when Stop returned = %+v, want the test's", rows)
		}
		saved, err := states.LoadPhoneAlertStates(t.Context())
		if err != nil {
			t.Fatalf("read the stored states: %v", err)
		}
		if len(saved) != 2 {
			t.Errorf("%d stored states when Stop returned, want both channels'", len(saved))
		}
		for _, st := range saved {
			if st.LastFailureAt == nil || st.FailingSince == nil {
				t.Errorf("%s: stored %+v, want the test's failure", st.Channel, st)
			}
		}
		if err := database.Close(); err != nil {
			t.Fatalf("close the database: %v", err)
		}
		synctest.Wait()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Test: %v, want its answer", err)
			}
		default:
			t.Error("Test was still running when Stop returned")
			<-done
		}
		if log := s.log.String(); strings.Contains(log, "database is closed") {
			t.Errorf("the closed database was used after Stop:\n%s", log)
		}
	})
}

// TestLoadNeverQuotesASecretFileSetting: the easy mistake is to put the
// secret itself where its file's path belongs.
func TestLoadNeverQuotesASecretFileSetting(t *testing.T) {
	apprise := with(httpsAppriseEnv(), map[string]string{EnvAppriseUser: "sender"})
	for _, ch := range []struct {
		setting, marker string
		env             map[string]string
	}{
		{EnvNtfyTokenFile, markerToken, httpsNtfyEnv(t)},
		{EnvApprisePasswordFile, markerPassword, apprise},
	} {
		for name, value := range map[string]string{
			"alone":                   ch.marker,
			"with a slash":            ch.marker + "/x",
			"after a slash":           "/" + ch.marker,
			"with a space":            ch.marker + " x",
			"with a line break":       ch.marker + "\nx",
			"too long for a filename": ch.marker + strings.Repeat("x", 300),
		} {
			t.Run(ch.setting+" "+name, func(t *testing.T) {
				_, err := Load(getenv(with(ch.env, map[string]string{ch.setting: value})))
				if err == nil {
					t.Fatal("Load succeeded, want an error")
				}
				if !strings.Contains(err.Error(), ch.setting) {
					t.Errorf("the error does not name %s: %v", ch.setting, err)
				}
				assertNoSecret(t, "the error", err.Error())
			})
		}

		t.Run(ch.setting+" says what is wrong", func(t *testing.T) {
			missing := t.TempDir() + "/missing"
			unreadable := writeFile(t, ch.marker)
			if err := os.Chmod(unreadable, 0); err != nil {
				t.Fatalf("chmod: %v", err)
			}
			for path, want := range map[string]*regexp.Regexp{
				missing:    regexp.MustCompile(`(?i)no such file|not found|does not exist`),
				unreadable: regexp.MustCompile(`(?i)permission denied|not readable|cannot be read|may not read`),
			} {
				if path == unreadable && os.Getuid() == 0 {
					continue // root reads any file
				}
				_, err := Load(getenv(with(ch.env, map[string]string{ch.setting: path})))
				if err == nil || !strings.Contains(err.Error(), ch.setting) || !want.MatchString(err.Error()) {
					t.Errorf("error = %v, want one that names %s and matches %s", err, ch.setting, want)
				}
			}
		})
	}
}
