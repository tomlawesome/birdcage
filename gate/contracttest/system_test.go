package contracttest

// A running birdcage: the real dashboard handler behind the real sign-in
// gate (internal/auth, over gauntlet), on a SQLite file, served over HTTP.
// The sign-in steps below are the ones internal/auth's own tests use,
// repeated here because those helpers sit in test files another module
// cannot import.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 test code generator, not a security use.
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet/gauntlettest"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/stream"
)

// TestMain makes every password hash cheap; no test here is about their cost.
func TestMain(m *testing.M) {
	gauntlettest.UseCheapPasswordHashes(m)
	os.Exit(m.Run())
}

const (
	adminName     = "contract-admin"
	adminPassword = "mulberry cadence anvil 71 harbour"
	plainName     = "contract-user"
	plainPassword = "lantern cobalt thistle 58 meadow"
	csrfHeader    = "X-Requested-With"
	csrfValue     = "birdcage"
	serverVersion = "0.5.0"
)

// logBuffer collects the service's log lines, where the one-time setup code
// is announced.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

var setupCodeLine = regexp.MustCompile(`with setup code (\S+)`)

// system is one running birdcage.
type system struct {
	t        *testing.T
	svc      *auth.Service
	log      *logBuffer
	server   *httptest.Server
	database *db.DB
	hub      *stream.Hub
}

// startSystem opens the sign-in service over database and serves it in front
// of the real dashboard handler. The handler is given a mail configuration,
// storage settings, an upgrade command and phone alerts so those members have
// values.
func startSystem(t *testing.T, database *db.DB) *system {
	t.Helper()
	logs := &logBuffer{}
	svc, err := auth.Open(context.Background(), database, auth.Config{Key: bytes.Repeat([]byte{'a'}, 32)},
		slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()

	hub := stream.NewHub()
	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandlerWithPhoneAlerts(database, nil, hub, true, serverVersion, upgradeConfig(), storageConfig(), phoneAlerts(t, database)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><title>frontend stand-in</title>")
	})
	server := httptest.NewServer(svc.Wrap(mux))
	t.Cleanup(server.Close)
	return &system{t: t, svc: svc, log: logs, server: server, database: database, hub: hub}
}

// phoneAlerts is a phone alert service whose ntfy channel is failing and whose
// Apprise channel is off. It is never started, so it sends nothing.
func phoneAlerts(t *testing.T, database *db.DB) *phonealert.Service {
	t.Helper()
	success, failure := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 27, 14, 2, 11, 0, time.UTC)
	reason, status := "token-refused", 403
	alerts := store.NewPhoneAlerts(database)
	if err := alerts.SavePhoneAlertState(t.Context(), store.PhoneAlertState{
		Channel: "ntfy", LastSuccessAt: &success, LastFailureAt: &failure,
		LastFailureReason: &reason, LastFailureStatus: &status, FailingSince: &failure,
	}); err != nil {
		t.Fatalf("SavePhoneAlertState: %v", err)
	}
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("tk_MARKERTOKEN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		phonealert.EnvNtfyURL:       "https://ntfy.example.com",
		phonealert.EnvNtfyTopic:     "birdcage-alerts",
		phonealert.EnvNtfyTokenFile: tokenFile,
	}
	loaded, err := phonealert.Load(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("phonealert.Load: %v", err)
	}
	return phonealert.New(loaded.Config, phonealert.Options{Log: slog.New(slog.DiscardHandler), Store: alerts})
}

func newClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// postJSON posts body with the dashboard's own request header and returns
// status and body.
func postJSON(t *testing.T, c *http.Client, url string, body any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeader, csrfValue)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func totpCode(t *testing.T, secretBase32 string, counter uint64) string {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.ReplaceAll(secretBase32, " ", "")))
	if err != nil {
		t.Fatalf("decode TOTP secret: %v", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := (uint32(sum[off])&0x7f)<<24 | uint32(sum[off+1])<<16 | uint32(sum[off+2])<<8 | uint32(sum[off+3])
	return fmt.Sprintf("%06d", n%1_000_000)
}

func counterNow() uint64 { return uint64(time.Now().Unix()) / 30 }

// registerAdmin creates the first admin with the setup code from the log and
// returns the client, still stopped at the door (no authenticator yet), and
// a func that finishes enrolment and returns the authenticator secret.
func (s *system) registerAdmin() (door *http.Client, enrol func() string) {
	t := s.t
	t.Helper()
	m := setupCodeLine.FindStringSubmatch(s.log.String())
	if m == nil {
		t.Fatalf("no setup code in the log: %s", s.log.String())
	}
	door = newClient(t)
	base := s.server.URL
	if st, b := postJSON(t, door, base+"/api/auth/register", map[string]string{"username": adminName, "password": adminPassword, "setupCode": m[1]}); st != http.StatusCreated {
		t.Fatalf("register first admin: status %d; body=%s", st, b)
	}
	enrol = func() string {
		st, b := postJSON(t, door, base+"/api/auth/totp/enrol", map[string]string{"password": adminPassword})
		var e struct {
			Secret string `json:"secret"`
		}
		if st != http.StatusOK || json.Unmarshal(b, &e) != nil || e.Secret == "" {
			t.Fatalf("enrol authenticator: status %d; body=%s", st, b)
		}
		if st, b = postJSON(t, door, base+"/api/auth/totp/confirm", map[string]string{"code": totpCode(t, e.Secret, counterNow())}); st != http.StatusOK {
			t.Fatalf("confirm authenticator: status %d; body=%s", st, b)
		}
		if st, b = postJSON(t, door, base+"/api/auth/recovery-codes/confirm", struct{}{}); st != http.StatusOK {
			t.Fatalf("confirm recovery codes: status %d; body=%s", st, b)
		}
		return e.Secret
	}
	return door, enrol
}

// signIn signs a user in with no session, from the browser the account was set
// up in: password, then a code for the next 30-second step (the one spent on
// enrolment cannot be used twice). Only the remembered-browser cookie is kept;
// without it the sign-in would be held (#189).
func (s *system) signIn(from *http.Client, name, password, secret string) *http.Client {
	t := s.t
	t.Helper()
	c := newClient(t)
	base := s.server.URL
	at, err := url.Parse(base + "/api/auth/login")
	if err != nil {
		t.Fatalf("parse %s: %v", base, err)
	}
	for _, k := range from.Jar.Cookies(at) {
		if k.Name == "gate_known_browser" {
			k.Path = "/api/auth"
			c.Jar.SetCookies(at, []*http.Cookie{k})
		}
	}
	if st, b := postJSON(t, c, base+"/api/auth/login", map[string]string{"username": name, "password": password}); st != http.StatusOK {
		t.Fatalf("sign in %s, password step: status %d; body=%s", name, st, b)
	}
	if st, b := postJSON(t, c, base+"/api/auth/login/factor", map[string]string{"code": totpCode(t, secret, counterNow()+1)}); st != http.StatusOK {
		t.Fatalf("sign in %s, factor step: status %d; body=%s", name, st, b)
	}
	return c
}

// plainUser has the signed-in admin create an ordinary account and returns a
// client signed in as it.
func (s *system) plainUser(admin *http.Client) *http.Client {
	t := s.t
	t.Helper()
	base := s.server.URL
	if st, b := postJSON(t, admin, base+"/api/auth/users", map[string]string{"username": plainName, "password": plainPassword, "role": "user"}); st != http.StatusCreated {
		t.Fatalf("create ordinary user: status %d; body=%s", st, b)
	}
	c := newClient(t)
	if st, b := postJSON(t, c, base+"/api/auth/login", map[string]string{"username": plainName, "password": plainPassword}); st != http.StatusOK {
		t.Fatalf("ordinary user sign-in: status %d; body=%s", st, b)
	}
	st, b := postJSON(t, c, base+"/api/auth/totp/enrol", map[string]string{"password": plainPassword})
	var e struct {
		Secret string `json:"secret"`
	}
	if st != http.StatusOK || json.Unmarshal(b, &e) != nil || e.Secret == "" {
		t.Fatalf("ordinary user enrol: status %d; body=%s", st, b)
	}
	if st, b = postJSON(t, c, base+"/api/auth/totp/confirm", map[string]string{"code": totpCode(t, e.Secret, counterNow())}); st != http.StatusOK {
		t.Fatalf("ordinary user confirm: status %d; body=%s", st, b)
	}
	if st, b = postJSON(t, c, base+"/api/auth/recovery-codes/confirm", struct{}{}); st != http.StatusOK {
		t.Fatalf("ordinary user recovery codes: status %d; body=%s", st, b)
	}
	return s.signIn(c, plainName, plainPassword, e.Secret)
}

// readToken has the signed-in admin mint a read API token.
func (s *system) readToken(admin *http.Client) string {
	t := s.t
	t.Helper()
	st, b := postJSON(t, admin, s.server.URL+"/api/tokens", map[string]string{"name": "contract", "password": adminPassword})
	var tok struct {
		Value string `json:"value"`
	}
	if (st != http.StatusCreated && st != http.StatusOK) || json.Unmarshal(b, &tok) != nil || tok.Value == "" {
		t.Fatalf("mint read token: status %d; body=%s", st, b)
	}
	return tok.Value
}
