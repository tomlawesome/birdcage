package enrol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #60: a deploy token presented a second time raises a phone alert.

// guard bounds a wait for something that must happen. Reaching it is a
// failure; no test measures how long anything took.
const guard = 20 * time.Second

const reuseRow = `SELECT COUNT(*) FROM audit_log WHERE action = 'enrolment.deploy_token_reuse'`

// offers records what enrolment hands to the phone alerts, and whether the
// audit row could be read from outside the handler at that moment.
type offers struct {
	t        *testing.T
	database *db.DB
	got      []phonealert.Alert
	rows     []int
}

func (o *offers) Offer(a phonealert.Alert) bool {
	ctx, cancel := context.WithTimeout(context.Background(), guard)
	defer cancel()
	var n int
	if err := o.database.QueryRowContext(ctx, reuseRow).Scan(&n); err != nil {
		o.t.Errorf("read audit_log when offered: %v", err)
	}
	o.got = append(o.got, a)
	o.rows = append(o.rows, n)
	return true
}

var (
	mintTime    = time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	contactTime = mintTime.Add(time.Minute)
)

func mint(t *testing.T, database *db.DB) (token, sessionID string) {
	t.Helper()
	token, session, err := store.MintEnrolmentSession(t.Context(), database, "canary-a", "lane-a", agentkind.Honeypot, "", "", nil, "", "", mintTime)
	if err != nil {
		t.Fatalf("MintEnrolmentSession: %v", err)
	}
	return token, session.ID
}

func alertHandler(t *testing.T, database *db.DB, at time.Time, opts ...Option) http.Handler {
	t.Helper()
	return NewHandler(database, newTestCA(t), "https://canary.example:8443", func() time.Time { return at },
		slog.New(slog.NewTextHandler(io.Discard, nil)), opts...)
}

func hello(h http.Handler, token string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/enrol/hello", helloRequestBody(token)))
	return rec
}

func wantStatus(t *testing.T, what string, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("%s: status %d, want %d; body=%s", what, rec.Code, want, rec.Body.String())
	}
}

func wantRefused(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	wantStatus(t, what, rec, http.StatusUnauthorized)
	if got, want := rec.Body.String(), `{"error":"refused"}`+"\n"; got != want {
		t.Errorf("%s: body %q, want the uniform refusal %q", what, got, want)
	}
}

func TestEnrolReuseOffersAlertAfterAuditRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		setAddresses(t, database)
		token, sessionID := mint(t, database)
		o := &offers{t: t, database: database}
		h := alertHandler(t, database, contactTime, WithAlerts(o))

		wantStatus(t, "first contact", hello(h, token), http.StatusOK)
		wantRefused(t, "reuse", hello(h, token))

		if len(o.got) != 1 {
			t.Fatalf("%d alerts offered, want 1", len(o.got))
		}
		if o.rows[0] != 1 {
			t.Errorf("%d audit rows when the alert was offered, want the row to be there already", o.rows[0])
		}
		if got, want := o.got[0].Key(), "deploy-token-reuse/"+sessionID; got != want {
			t.Errorf("Key = %q, want %q", got, want)
		}
		// The whole value: level critical, and the title and text that
		// TestDeployTokenReuseTemplate holds, at the time of the reuse.
		if want := phonealert.DeployTokenReuse(sessionID, contactTime); !reflect.DeepEqual(o.got[0], want) {
			t.Errorf("offered %+v\nwant    %+v", o.got[0], want)
		}
	})
}

func TestEnrolReuseNoAlertWhenAuditFails(t *testing.T) {
	database := dbtest.SQLite(t)
	setAddresses(t, database)
	token, _ := mint(t, database)
	o := &offers{t: t, database: database}
	h := alertHandler(t, database, contactTime, WithAlerts(o))
	wantStatus(t, "first contact", hello(h, token), http.StatusOK)

	if _, err := database.Exec(`CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'no audit today'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	wantRefused(t, "reuse with a failing audit write", hello(h, token))
	if len(o.got) != 0 {
		t.Errorf("%d alerts offered with no audit row written, want none", len(o.got))
	}

	// The same request with the audit log working again is offered: it was
	// the failed write that held the alert back.
	if _, err := database.Exec(`DROP TRIGGER refuse_audit`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	wantRefused(t, "reuse with the audit log back", hello(h, token))
	if len(o.got) != 1 {
		t.Errorf("%d alerts offered once the audit write works, want 1", len(o.got))
	}
}

func TestEnrolNoAlertForOtherRefusals(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		setAddresses(t, database)
		o := &offers{t: t, database: database}
		inTime := alertHandler(t, database, contactTime, WithAlerts(o))
		late := alertHandler(t, database, mintTime.Add(10*time.Minute), WithAlerts(o))

		wantRefused(t, "unknown token", hello(inTime, "never-minted"))
		expired, _ := mint(t, database)
		wantRefused(t, "expired token", hello(late, expired))
		good, _ := mint(t, database)
		wantStatus(t, "first contact", hello(inTime, good), http.StatusOK)
		if len(o.got) != 0 {
			t.Fatalf("offered for an unknown token, an expired token or a first contact: %+v", o.got)
		}

		wantRefused(t, "reuse", hello(inTime, good))
		if len(o.got) != 1 {
			t.Errorf("%d alerts offered after a real reuse, want 1", len(o.got))
		}
	})
}

func TestEnrolWithoutAlertsIsUnchanged(t *testing.T) {
	for name, opts := range map[string][]Option{
		"no option":     nil,
		"nil interface": {WithAlerts(nil)},
		"nil service":   {WithAlerts((*phonealert.Service)(nil))},
	} {
		t.Run(name, func(t *testing.T) {
			database := dbtest.SQLite(t)
			setAddresses(t, database)
			token, _ := mint(t, database)
			h := alertHandler(t, database, contactTime, opts...)
			wantStatus(t, "first contact", hello(h, token), http.StatusOK)
			wantRefused(t, "reuse", hello(h, token))
			var rows int
			if err := database.QueryRow(reuseRow).Scan(&rows); err != nil || rows != 1 {
				t.Errorf("%d audit rows (%v), want 1", rows, err)
			}
		})
	}
}

// alertService is a running phone alert service with only ntfy set up, at a
// loopback address. A wait before a retry lasts until the service stops, so
// a caller that waited for the send would never get its answer.
func alertService(t *testing.T, address, publicURL string) *phonealert.Service {
	t.Helper()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("tk_MARKERTOKEN\n"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	env := map[string]string{
		phonealert.EnvNtfyURL:       address,
		phonealert.EnvNtfyTopic:     "birdcage-alerts",
		phonealert.EnvNtfyTokenFile: tokenFile,
		phonealert.EnvAllowHTTP:     "true",
	}
	loaded, err := phonealert.Load(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("phonealert.Load: %v", err)
	}
	service := phonealert.New(loaded.Config, phonealert.Options{
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicURL: publicURL,
		Sleep: func(ctx context.Context, _ time.Duration) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})
	service.Start()
	t.Cleanup(func() {
		ended, cancel := context.WithCancel(context.Background())
		cancel()
		service.Stop(ended)
	})
	return service
}

func TestEnrolReuseReturnsAtOnceWhenAlertServerHangs(t *testing.T) {
	arrived := make(chan context.Context, 1)
	release := make(chan struct{})
	held := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // read, so the server notices when the caller goes away
		arrived <- r.Context()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(held.Close)
	t.Cleanup(func() { close(release) })

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedURL := "http://" + closed.Addr().String()
	if err := closed.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	for _, r := range []struct {
		name, address string
		holds         bool
	}{
		{"a server that never answers", held.URL, true},
		{"a closed port", closedURL, false},
	} {
		t.Run(r.name, func(t *testing.T) {
			database := dbtest.SQLite(t)
			setAddresses(t, database)

			plainToken, _ := mint(t, database)
			plain := alertHandler(t, database, contactTime)
			wantStatus(t, "first contact without alerts", hello(plain, plainToken), http.StatusOK)
			without := hello(plain, plainToken)
			wantRefused(t, "reuse without alerts", without)

			token, _ := mint(t, database)
			h := alertHandler(t, database, contactTime, WithAlerts(alertService(t, r.address, "")))
			wantStatus(t, "first contact", hello(h, token), http.StatusOK)

			answered := make(chan *httptest.ResponseRecorder, 1)
			go func() { answered <- hello(h, token) }()
			var got *httptest.ResponseRecorder
			select {
			case got = <-answered:
			case <-time.After(guard):
				t.Fatal("the reuse request waited for the alert server")
			}
			if r.holds {
				// The alert did go out, and its server still has not answered.
				select {
				case sending := <-arrived:
					if sending.Err() != nil {
						t.Error("the send was given up before the alert server answered: the request did not run beside it")
					}
				case <-time.After(guard):
					t.Fatal("the alert never reached the alert server")
				}
			}
			wantStatus(t, "reuse", got, http.StatusUnauthorized)
			if !bytes.Equal(got.Body.Bytes(), without.Body.Bytes()) {
				t.Errorf("body %q, want it equal to the refusal without alerts %q", got.Body, without.Body)
			}
			if !reflect.DeepEqual(got.Header(), without.Header()) {
				t.Errorf("headers %v, want those of the refusal without alerts %v", got.Header(), without.Header())
			}
		})
	}
}

func TestEnrolReuseLinkIgnoresHostHeader(t *testing.T) {
	type read struct {
		body []byte
		err  error
	}
	sent := make(chan read, 1)
	ntfy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		sent <- read{body, err}
	}))
	t.Cleanup(ntfy.Close)

	database := dbtest.SQLite(t)
	setAddresses(t, database)
	token, _ := mint(t, database)
	h := alertHandler(t, database, contactTime, WithAlerts(alertService(t, ntfy.URL, "https://birdcage.example.net")))
	wantStatus(t, "first contact", hello(h, token), http.StatusOK)

	req := httptest.NewRequest(http.MethodPost, "/enrol/hello", helloRequestBody(token))
	req.Host = "evil.example"
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	wantRefused(t, "reuse", rec)

	var got read
	select {
	case got = <-sent:
	case <-time.After(guard):
		t.Fatal("the alert never reached the alert server")
	}
	var fields map[string]any
	if err := errors.Join(got.err, json.Unmarshal(got.body, &fields)); err != nil {
		t.Fatalf("read the alert: %v; body=%s", err, got.body)
	}
	if want := "https://birdcage.example.net/"; fields["click"] != want {
		t.Errorf("click = %v, want %q", fields["click"], want)
	}
	if strings.Contains(string(got.body), "evil.example") {
		t.Errorf("the request's Host is in the alert: %s", got.body)
	}
	if fields["priority"] != float64(5) {
		t.Errorf("priority = %v, want 5 (critical)", fields["priority"])
	}
}
