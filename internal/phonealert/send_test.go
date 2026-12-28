package phonealert

import (
	"encoding/base64"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// sendAt sends one alert of a level the way the product does: the test
// level only ever leaves through Test.
func sendAt(t *testing.T, s *running, level Level) (title, text string) {
	t.Helper()
	switch level {
	case LevelTest:
		if _, err := s.Test(t.Context(), dbtest.SQLite(t), "admin"); err != nil {
			t.Fatalf("Test: %v", err)
		}
		synctest.Wait()
		return "", ""
	case LevelWarning:
		a := warningAlert("w1")
		s.Offer(a)
		synctest.Wait()
		return a.title, a.text
	default:
		a := reuse("s1")
		s.Offer(a)
		synctest.Wait()
		return a.title, a.text
	}
}

func wantTestText(t *testing.T, title, text any) {
	t.Helper()
	if s, _ := title.(string); !strings.HasPrefix(s, "Birdcage: ") {
		t.Errorf("title = %v, want it to start %q", title, "Birdcage: ")
	}
	if want := "Test alert from Birdcage. If you can read this, phone alerts work."; text != want {
		t.Errorf("text = %v, want %q", text, want)
	}
}

func TestPA02_NtfyRequest(t *testing.T) {
	for _, r := range []struct {
		level    Level
		priority float64
		tag      string
		link     bool
	}{
		{LevelCritical, 5, "rotating_light", false},
		{LevelCritical, 5, "rotating_light", true},
		{LevelWarning, 4, "warning", false},
		{LevelWarning, 4, "warning", true},
		{LevelTest, 3, "white_check_mark", false},
	} {
		name := string(r.level)
		if r.link {
			name += " with a link"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				ntfy := l.serve(ntfyHost, answer(200))
				o := Options{Transport: l.transport()}
				if r.link {
					o.PublicURL = "https://birdcage.example.net"
				}
				s := start(t, mustLoad(t, ntfyEnv(t)), o)
				title, text := sendAt(t, s, r.level)
				ntfy.wantCount(t, 1, "ntfy")

				got := ntfy.requests()[0]
				if got.Method != http.MethodPost || got.Path != "/" || got.Query != "" {
					t.Errorf("request = %s %s?%s, want POST /", got.Method, got.Path, got.Query)
				}
				if h := got.Header.Values("Authorization"); !reflect.DeepEqual(h, []string{"Bearer " + markerToken}) {
					t.Errorf("Authorization = %q, want the bearer token", h)
				}
				if h := got.Header.Get("Content-Type"); h != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", h)
				}
				for _, name := range []string{"Cache", "X-Cache"} {
					if h := got.Header.Values(name); len(h) != 0 {
						t.Errorf("%s = %q, want no such header", name, h)
					}
				}

				fields := got.fields(t)
				if r.level == LevelTest {
					wantTestText(t, fields["title"], fields["message"])
					title, text = fields["title"].(string), fields["message"].(string)
				}
				want := map[string]any{
					"topic": "birdcage-alerts", "title": title, "message": text,
					"priority": r.priority, "tags": []any{r.tag},
				}
				if r.link {
					want["click"] = "https://birdcage.example.net/"
				}
				if !reflect.DeepEqual(fields, want) {
					t.Errorf("body = %v\nwant   %v", fields, want)
				}
			})
		})
	}
}

func TestPA03_AppriseRequest(t *testing.T) {
	basic := func(user, password string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
	}
	password := writeFile(t, markerPassword+"\n")
	for _, r := range []struct {
		name     string
		set      map[string]string
		level    Level
		link     bool
		path     string
		kind     string
		tag      string
		wantAuth []string
	}{
		{name: "critical", level: LevelCritical, link: true, path: "/notify/MARKERKEY", kind: "failure"},
		{name: "warning", level: LevelWarning, link: true, path: "/notify/MARKERKEY", kind: "warning"},
		{name: "test", level: LevelTest, path: "/notify/MARKERKEY", kind: "info"},
		{name: "no link", level: LevelCritical, path: "/notify/MARKERKEY", kind: "failure"},
		{name: "prefix", set: map[string]string{EnvAppriseURL: "http://" + appriseHost + "/pfx/"}, level: LevelCritical, link: true, path: "/pfx/notify/MARKERKEY", kind: "failure"},
		{name: "tag", set: map[string]string{EnvAppriseTag: "phones"}, level: LevelCritical, link: true, path: "/notify/MARKERKEY", kind: "failure", tag: "phones"},
		{name: "user and password", set: map[string]string{EnvAppriseUser: "sender", EnvApprisePasswordFile: password}, level: LevelCritical, link: true, path: "/notify/MARKERKEY", kind: "failure", wantAuth: []string{basic("sender", markerPassword)}},
		{name: "user with no password", set: map[string]string{EnvAppriseUser: "sender"}, level: LevelCritical, link: true, path: "/notify/MARKERKEY", kind: "failure", wantAuth: []string{basic("sender", "")}},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				apprise := l.serve(appriseHost, answer(200))
				o := Options{Transport: l.transport()}
				if r.link {
					o.PublicURL = "https://birdcage.example.net"
				}
				s := start(t, mustLoad(t, with(appriseEnv(), r.set)), o)
				title, text := sendAt(t, s, r.level)
				apprise.wantCount(t, 1, "apprise")

				got := apprise.requests()[0]
				if got.Method != http.MethodPost || got.Path != r.path || got.Query != "" {
					t.Errorf("request = %s %s?%s, want POST %s", got.Method, got.Path, got.Query, r.path)
				}
				if h := got.Header.Get("Content-Type"); h != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", h)
				}
				if h := got.Header.Values("Authorization"); !reflect.DeepEqual(h, r.wantAuth) {
					t.Errorf("Authorization = %q, want %q", h, r.wantAuth)
				}

				fields := got.fields(t)
				if !r.link {
					// The documents do not say whether the newline stays when
					// there is no link.
					body, _ := fields["body"].(string)
					fields["body"] = strings.TrimRight(body, "\n")
				}
				if r.level == LevelTest {
					wantTestText(t, fields["title"], fields["body"])
					title, text = fields["title"].(string), fields["body"].(string)
				}
				if r.link {
					text += "\nhttps://birdcage.example.net/"
				}
				want := map[string]any{"title": title, "body": text, "type": r.kind, "format": "text"}
				if r.tag != "" {
					want["tag"] = r.tag
				}
				if !reflect.DeepEqual(fields, want) {
					t.Errorf("body = %v\nwant   %v", fields, want)
				}
			})
		})
	}
}

func TestPA03_AppriseNoRetryAfterSend(t *testing.T) {
	for _, r := range []struct {
		name   string
		handle http.HandlerFunc
		reason string
		status int
	}{
		{"424", answer(424), "service-failed", 424},
		{"429", answerRetryAfter(429, "20"), "rate-limited", 429},
		{"500", answer(500), "server-error", 500},
		{"a server that never answers", neverAnswer, "timed-out", -1},
	} {
		t.Run(r.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLab(t)
				apprise := l.serve(appriseHost, r.handle)
				s := start(t, mustLoad(t, appriseEnv()), Options{Transport: l.transport()})
				s.Offer(reuse("s1"))
				advance(5 * time.Minute)
				apprise.wantCount(t, 1, "after five minutes")
				st := s.Status(time.Now()).Apprise
				wantFailing(t, "apprise", st, r.reason)
				if num(st.Status) != r.status {
					t.Errorf("status = %d, want %d", num(st.Status), r.status)
				}
				if st.Dropped24h != 1 {
					t.Errorf("dropped_24h = %d, want 1", st.Dropped24h)
				}
			})
		})
	}
}

func TestPA03_AppriseRetriesRefusedConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t) // nothing serves appriseHost: every dial is refused
		s := start(t, mustLoad(t, appriseEnv()), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		synctest.Wait()
		for _, step := range []struct {
			wait time.Duration
			want int
		}{
			{0, 1},
			{5*time.Second - time.Millisecond, 1},
			{time.Millisecond, 2},
			{30*time.Second - time.Millisecond, 2},
			{time.Millisecond, 3},
			{5 * time.Minute, 3},
		} {
			advance(step.wait)
			if got := l.dialCount(appriseHost); got != step.want {
				t.Fatalf("after another %s: %d dial attempts, want %d", step.wait, got, step.want)
			}
		}
		wantFailing(t, "apprise", s.Status(time.Now()).Apprise, "cannot-connect")
	})
}

func TestPA04_AttemptEndsAtTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		ntfy, apprise := l.serve(ntfyHost, neverAnswer), l.serve(appriseHost, neverAnswer)
		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport()})
		s.Offer(reuse("s1"))
		if at := time.Now(); !at.Equal(bubbleStart) {
			t.Errorf("Offer took %s, want it to return at once", at.Sub(bubbleStart))
		}

		advance(10*time.Second - time.Millisecond)
		ntfy.wantCount(t, 1, "before the timeout, ntfy")
		apprise.wantCount(t, 1, "before the timeout, apprise")
		if st := s.Status(time.Now()).Apprise; st.LastFailureAt != nil {
			t.Fatalf("the attempt failed before ten seconds: %+v", st)
		}
		advance(time.Millisecond)
		wantFailing(t, "apprise", s.Status(time.Now()).Apprise, "timed-out")

		// ntfy tries again five seconds after its attempt ended.
		advance(5 * time.Second)
		ntfy.wantCount(t, 2, "fifteen seconds in, ntfy")
		advance(time.Minute)
		wantFailing(t, "ntfy", s.Status(time.Now()).Ntfy, "timed-out")
	})
}

// bubbleStart is the time in every new synctest bubble.
var bubbleStart = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

func TestPA06_RedirectIsAFailure(t *testing.T) {
	const second = "second.test"
	for _, ch := range []struct{ name, host string }{{"ntfy", ntfyHost}, {"apprise", appriseHost}} {
		// 307 asks for the same POST again, body and all.
		for _, status := range []int{302, 307} {
			t.Run(ch.name+" "+http.StatusText(status), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					l := newLab(t)
					a := l.serve(ch.host, redirectTo(status, "http://"+second+"/"))
					b := l.serve(second, answer(200))
					env := ntfyEnv(t)
					if ch.host == appriseHost {
						env = appriseEnv()
					}
					s := start(t, mustLoad(t, env), Options{Transport: l.transport()})
					s.Offer(reuse("s1"))
					advance(5 * time.Minute)
					a.wantCount(t, 1, "the first server")
					b.wantCount(t, 0, "the second server")
					if n := l.dialCount(second); n != 0 {
						t.Errorf("%d connections to the second host, want none", n)
					}
					st := s.Status(time.Now())
					c := st.Ntfy
					if ch.host == appriseHost {
						c = st.Apprise
					}
					wantFailing(t, ch.name, c, "redirected")
					if num(c.Status) != status {
						t.Errorf("status = %d, want %d", num(c.Status), status)
					}
				})
			})
		}
	}
}

// tlsServer is a real loopback TLS server with a certificate from an
// authority nobody has heard of.
func tlsServer(t *testing.T) (*server, *httptest.Server) {
	t.Helper()
	s := &server{handlers: []http.HandlerFunc{answer(200)}}
	hs := httptest.NewUnstartedServer(s)
	hs.Config.ErrorLog = log.New(io.Discard, "", 0)
	hs.StartTLS()
	t.Cleanup(hs.Close)
	return s, hs
}

func tlsEnv(t *testing.T, address string, more map[string]string) map[string]string {
	t.Helper()
	return with(with(with(httpsNtfyEnv(t), httpsAppriseEnv()), map[string]string{
		EnvNtfyURL: address, EnvAppriseURL: address,
	}), more)
}

func TestPA12_UnknownAuthorityRefused(t *testing.T) {
	srv, hs := tlsServer(t)
	states := newFakeStore()
	s := start(t, mustLoad(t, tlsEnv(t, hs.URL, nil)), Options{Store: states, Sleep: recordSleep(t)})

	// A real alert: the state is written once the channel has given up.
	s.Offer(reuse("s1"))
	for range 2 {
		saved := states.next(t)
		if got := str(saved.LastFailureReason); got != "certificate-not-trusted" {
			t.Errorf("%s: an alert failed with %q, want certificate-not-trusted", saved.Channel, got)
		}
	}

	res, err := s.Test(t.Context(), dbtest.SQLite(t), "admin")
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	for name, c := range map[string]ChannelResult{"ntfy": res.Ntfy, "apprise": res.Apprise} {
		if c.Result != "failed" || str(c.Reason) != "certificate-not-trusted" || c.Status != nil {
			t.Errorf("%s: %s, want failed, certificate-not-trusted and no status", name, toJSON(t, c))
		}
	}
	srv.wantCount(t, 0, "a server that is not trusted")
}

func TestPA12_CAFileAccepted(t *testing.T) {
	srv, hs := tlsServer(t)
	s := start(t, mustLoad(t, tlsEnv(t, hs.URL, map[string]string{EnvCAFile: writeCert(t, hs)})), Options{})
	res, err := s.Test(t.Context(), dbtest.SQLite(t), "admin")
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	for name, c := range map[string]ChannelResult{"ntfy": res.Ntfy, "apprise": res.Apprise} {
		if c.Result != "accepted" {
			t.Errorf("%s: %s, want accepted", name, toJSON(t, c))
		}
	}
	srv.wantCount(t, 2, "with the authority in the CA file")
}

// hostOf is the host and port of a test server's address.
func hostOf(t *testing.T, address string) string {
	t.Helper()
	u, err := url.Parse(address)
	if err != nil {
		t.Fatalf("parse %s: %v", address, err)
	}
	return u.Host
}

var _ StateStore = (*store.PhoneAlerts)(nil)
