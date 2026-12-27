package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/logging"
)

// Issue #189, slice 4 (the switch): a sign-in from a browser the account does
// not remember is held until it is proved with a passkey, allowed by an
// admin, or let through with the escape code. Everything here goes through
// birdcage's own Service, so it checks the policy birdcage sets.

const (
	holdViewerName     = "harbour-viewer"
	holdViewerPassword = "copper lattice juniper 27 mooring"
	holdSecondAdmin    = "second-admin"
	holdWrongPassword  = "this is not the password"
	holdWrongCode      = "AAAA-AAAA-AAAA-AAAA"
)

// holdUser is the part of a GET /api/auth/users entry that says what holds
// the account.
type holdUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	HeldSignIn *struct {
		At      string `json:"at"`
		Outcome string `json:"outcome"`
	} `json:"heldSignIn"`
	AllowedUntil string `json:"allowedUntil"`
	LockedUntil  string `json:"lockedUntil"`
}

// newHoldFx is a running service on a clock the test moves, with the first
// admin signed in at f.admin, the only browser that account remembers.
func newHoldFx(t *testing.T, publicURL string) *unlockFx {
	t.Helper()
	clk := newFakeClock()
	auth.SetGateClock(t, clk.Now)
	f := &unlockFx{clk: clk, key: testKey(9)}
	f.sys = startSystemWith(t, openDatabase(t), auth.Config{Key: f.key, PublicURL: publicURL})
	f.sys.now = clk.Now
	f.admin = newClient(t)
	f.secret = f.sys.registerFirstAdmin(t, f.admin)
	return f
}

// reopen stops the running service and starts another on the same database,
// as an upgrade does. It logs to log, or to a capture when that is nil.
func (f *unlockFx) reopen(t *testing.T, cfg auth.Config, log *slog.Logger) {
	t.Helper()
	database := f.sys.database
	f.sys.server.Close()
	f.sys.svc.Close()
	var capture *logCapture
	if log == nil {
		log, capture = newLogCapture()
	}
	svc, err := auth.Open(context.Background(), database, cfg, log)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()
	server := httptest.NewServer(svc.Wrap(http.NotFoundHandler()))
	t.Cleanup(server.Close)
	f.sys = &system{svc: svc, log: capture, server: server, database: database, now: f.clk.Now}
}

func (f *unlockFx) createViewer(t *testing.T) {
	t.Helper()
	if status, body := post(t, f.admin, f.url("/api/auth/users"), map[string]string{
		"username": holdViewerName, "password": holdViewerPassword, "role": "user",
	}); status != http.StatusCreated {
		t.Fatalf("create %s: status %d; body=%s", holdViewerName, status, body)
	}
}

func (f *unlockFx) login(t *testing.T, c *http.Client, name, password string) (int, []byte) {
	t.Helper()
	return post(t, c, f.url("/api/auth/login"), map[string]string{"username": name, "password": password})
}

// viewerLogin signs the viewer in a second after whatever came before:
// gauntlet notes a held sign-in only when it is later than the last
// completed one, and this clock otherwise stands still.
func (f *unlockFx) viewerLogin(t *testing.T, c *http.Client) (int, []byte) {
	t.Helper()
	f.clk.Advance(time.Second)
	return f.login(t, c, holdViewerName, holdViewerPassword)
}

// withFactor is a whole sign-in with password and authenticator code, and
// returns the second step's answer. The clock moves to the next code first:
// a code is single-use.
func (f *unlockFx) withFactor(t *testing.T, c *http.Client, name, password, secret string) (int, []byte) {
	t.Helper()
	f.clk.Advance(31 * time.Second)
	if status, body := f.login(t, c, name, password); status != http.StatusOK || !strings.Contains(string(body), "totp") {
		t.Fatalf("%s, password step: status %d, want 200 asking for a code; body=%s", name, status, body)
	}
	return post(t, c, f.url("/api/auth/login/factor"), map[string]string{"code": totpCode(t, secret, f.sys.counter())})
}

func (f *unlockFx) adminLogin(t *testing.T, c *http.Client) (int, []byte) {
	t.Helper()
	return f.withFactor(t, c, testAdminName, testAdminPassword, f.secret)
}

// holdUserAs reads name's entry in the user list as the signed-in admin c.
func (f *unlockFx) holdUserAs(t *testing.T, c *http.Client, name string) holdUser {
	t.Helper()
	status, body := call(t, c, http.MethodGet, f.url("/api/auth/users"), nil, nil)
	var list []holdUser
	if status != http.StatusOK || json.Unmarshal(body, &list) != nil {
		t.Fatalf("list users: status %d; body=%s", status, body)
	}
	for _, u := range list {
		if u.Username == name {
			return u
		}
	}
	t.Fatalf("no account named %q in the user list", name)
	return holdUser{}
}

func (f *unlockFx) signedIn(t *testing.T, c *http.Client) bool {
	t.Helper()
	status, body := call(t, c, http.MethodGet, f.url("/api/auth/session"), nil, nil)
	var s struct {
		Username string `json:"username"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &s) != nil {
		t.Fatalf("GET session: status %d; body=%s", status, body)
	}
	return s.Username != ""
}

// wantHeld fails the test unless the answer is the refusal a held sign-in
// gets, and nobody was signed in.
func (f *unlockFx) wantHeld(t *testing.T, what string, c *http.Client, status int, body []byte) {
	t.Helper()
	if status != http.StatusForbidden {
		t.Fatalf("%s: status %d, want 403 (held); body=%s", what, status, body)
	}
	if kind, _ := problemKind(t, body); kind != "sign-in-refused" {
		t.Fatalf("%s: kind %q, want sign-in-refused; body=%s", what, kind, body)
	}
	if f.signedIn(t, c) {
		t.Errorf("%s: the held browser is signed in", what)
	}
}

func (f *unlockFx) wantIn(t *testing.T, what string, c *http.Client, status int, body []byte) {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("%s: status %d, want 200; body=%s", what, status, body)
	}
	if !f.signedIn(t, c) {
		t.Fatalf("%s: answered 200 but the browser is not signed in; body=%s", what, body)
	}
}

// enrolApp gives the account signed in at c an authenticator app and returns
// its secret.
func (f *unlockFx) enrolApp(t *testing.T, c *http.Client, password string) string {
	t.Helper()
	status, body := post(t, c, f.url("/api/auth/totp/enrol"), map[string]string{"password": password})
	var enrol struct {
		Secret string `json:"secret"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &enrol) != nil || enrol.Secret == "" {
		t.Fatalf("enrol authenticator app: status %d; body=%s", status, body)
	}
	if status, body = post(t, c, f.url("/api/auth/totp/confirm"), map[string]string{"code": totpCode(t, enrol.Secret, f.sys.counter())}); status != http.StatusOK {
		t.Fatalf("confirm authenticator app: status %d; body=%s", status, body)
	}
	if status, body = post(t, c, f.url("/api/auth/recovery-codes/confirm"), struct{}{}); status != http.StatusOK {
		t.Fatalf("confirm recovery codes: status %d; body=%s", status, body)
	}
	return enrol.Secret
}

// openAccounts opens the accounts store beside the running service, as a
// `birdcage auth` command does; the service re-reads a store that changed.
func openAccounts(t *testing.T, database *db.DB, key []byte) *gauntlet.Store {
	t.Helper()
	sealed, err := persist.Encrypt(authstore.NewBackend(database, "accounts"), key, persist.EncryptOptions{Label: "accounts"})
	if err != nil {
		t.Fatalf("seal accounts: %v", err)
	}
	users, err := gauntlet.OpenStore(sealed, gauntlet.Options{
		ProductName:  "birdcage",
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		t.Fatalf("open accounts: %v", err)
	}
	return users
}

// auditText is every column of every audit row a person can read.
func auditText(t *testing.T, database *db.DB) string {
	t.Helper()
	rows, err := database.QueryContext(context.Background(), `SELECT action, target, reason, triggered_by FROM audit_log`)
	if err != nil {
		t.Fatalf("read audit rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var text strings.Builder
	for rows.Next() {
		var action, target, reason, by string
		if err := rows.Scan(&action, &target, &reason, &by); err != nil {
			t.Fatal(err)
		}
		text.WriteString(action + " " + target + " " + reason + " " + by + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return text.String()
}

// Test 7: an account with no passkey, signing in from a browser it does not
// remember, is held; the user list says so; its own browser still works and
// answers the hold.
func TestHoldUnknownBrowserWithoutPasskey(t *testing.T) {
	f := newHoldFx(t, "")
	f.createViewer(t)
	own := newClient(t)
	status, body := f.viewerLogin(t, own)
	f.wantIn(t, "first sign-in", own, status, body)

	unknown := newClient(t)
	status, body = f.viewerLogin(t, unknown)
	f.wantHeld(t, "sign-in from an unknown browser", unknown, status, body)

	u := f.holdUserAs(t, f.admin, holdViewerName)
	if u.HeldSignIn == nil || u.HeldSignIn.At == "" {
		t.Fatalf("the user list shows no heldSignIn for the held account: %+v", u)
	}
	if u.HeldSignIn.Outcome != "refused" {
		t.Errorf("heldSignIn outcome %q, want refused", u.HeldSignIn.Outcome)
	}
	if u.LockedUntil != "" {
		t.Error("a held sign-in locked the account out; it is one attempt, not the account")
	}
	if a := f.holdUserAs(t, f.admin, testAdminName); a.HeldSignIn != nil {
		t.Error("the user list shows a held sign-in on an account that had none")
	}

	status, body = f.viewerLogin(t, own)
	f.wantIn(t, "the account's own browser after the hold", own, status, body)
	if u := f.holdUserAs(t, f.admin, holdViewerName); u.HeldSignIn != nil {
		t.Error("heldSignIn is still shown after the person signed in")
	}
	f.wantNoSecret(t, holdViewerPassword)
}

// Test 8: an account with a passkey that works at this address is asked for
// it; the same account where passkeys do not work is held. The passkey is
// put in through the store: no test here has a software authenticator.
func TestHoldUnknownBrowserWithPasskey(t *testing.T) {
	for _, tc := range []struct {
		name, publicURL string
		wantProve       bool
	}{
		{"passkeys ready", "http://localhost", true},
		{"no public address", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldFx(t, tc.publicURL)
			f.createViewer(t)
			own := newClient(t)
			status, body := f.viewerLogin(t, own)
			f.wantIn(t, "first sign-in", own, status, body)
			secret := f.enrolApp(t, own, holdViewerPassword)
			if _, err := openAccounts(t, f.sys.database, f.key).AddPasskey(f.holdUserAs(t, f.admin, holdViewerName).ID, gauntlet.Passkey{
				ID: []byte("made-up-credential-id"), PublicKey: []byte("made-up-public-key"),
				RPID: "localhost", Name: "made-up key", CreatedAt: f.clk.Now(),
			}); err != nil {
				t.Fatalf("store a passkey: %v", err)
			}

			unknown := newClient(t)
			status, body = f.withFactor(t, unknown, holdViewerName, holdViewerPassword, secret)
			if !tc.wantProve {
				f.wantHeld(t, "unknown browser", unknown, status, body)
				return
			}
			var got struct {
				Prove         string `json:"prove"`
				PasskeyOrigin string `json:"passkeyOrigin"`
			}
			if status != http.StatusOK || json.Unmarshal(body, &got) != nil {
				t.Fatalf("unknown browser: status %d, want 200 asking for the passkey; body=%s", status, body)
			}
			if got.Prove != "passkey" || got.PasskeyOrigin != tc.publicURL {
				t.Fatalf("answer %s, want prove passkey at %s", body, tc.publicURL)
			}
			if f.signedIn(t, unknown) {
				t.Error("signed in before the passkey was proved")
			}
			if f.holdUserAs(t, f.admin, holdViewerName).HeldSignIn == nil {
				t.Error("the user list shows no heldSignIn while the passkey is owed")
			}
			if status, body = post(t, unknown, f.url("/api/auth/login/prove/begin"), struct{}{}); status != http.StatusOK {
				t.Errorf("begin the passkey step: status %d, want 200; body=%s", status, body)
			}
			f.wantNoSecret(t, holdViewerPassword)
		})
	}
}

// Test 9: what is never held. Only "remembered 44 days ago" is new
// behaviour; the others pin what must stay as it is.
func TestHoldOnlyWhenAnotherBrowserIsStillRemembered(t *testing.T) {
	const day = 24 * time.Hour
	for _, tc := range []struct {
		name     string
		signedIn bool          // the account has signed in once before
		later    time.Duration // how long ago that was
		same     bool          // from that same browser
		wantHeld bool
	}{
		{"first sign-in ever", false, 0, false, false},
		{"same browser", true, day, true, false},
		{"unknown browser, the other remembered 44 days ago", true, 44 * day, false, true},
		{"unknown browser, the other remembered 46 days ago", true, 46 * day, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldFx(t, "")
			f.createViewer(t)
			c := newClient(t)
			if tc.signedIn {
				status, body := f.viewerLogin(t, c)
				f.wantIn(t, "earlier sign-in", c, status, body)
			}
			f.clk.Advance(tc.later)
			if !tc.same {
				c = newClient(t)
			}
			status, body := f.viewerLogin(t, c)
			if tc.wantHeld {
				f.wantHeld(t, tc.name, c, status, body)
			} else {
				f.wantIn(t, tc.name, c, status, body)
			}

			// The admin's session has ended by now; their own browser has not
			// been forgotten, or is old enough not to count.
			status, body = f.adminLogin(t, f.admin)
			f.wantIn(t, "admin in their own browser", f.admin, status, body)
			if held := f.holdUserAs(t, f.admin, holdViewerName).HeldSignIn != nil; held != tc.wantHeld {
				t.Errorf("heldSignIn shown = %t, want %t", held, tc.wantHeld)
			}
		})
	}
}

var escapeCodeInLog = regexp.MustCompile(`with escape code (\S+)`)

// Test 10: the only admin, held, finds one escape code in birdcage's log
// though the log level is error. It works in the held browser and nowhere
// else, once, even sent twice at the same moment; a wrong code does not.
func TestHoldLoneAdminGetsInWithTheEscapeCode(t *testing.T) {
	f := newHoldFx(t, "")

	// birdcage's real logger, raised to error, writing to a file. Installed
	// first so it is put back last, after the service has stopped.
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	old := os.Stdout
	t.Cleanup(func() {
		os.Stdout = old
		logging.SetLevel("info")
		_ = out.Close()
	})
	os.Stdout = out
	logging.SetLevel("error")
	f.reopen(t, auth.Config{Key: f.key}, logging.New("auth"))
	logged := func() string {
		raw, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatalf("read the log: %v", err)
		}
		return string(raw)
	}

	held := newClient(t)
	status, body := f.adminLogin(t, held)
	f.wantHeld(t, "lone admin in an unknown browser", held, status, body)

	found := escapeCodeInLog.FindAllStringSubmatch(logged(), -1)
	if len(found) != 1 {
		t.Fatalf("%d escape codes in the log, want exactly 1", len(found))
	}
	code := found[0][1]
	if !strings.Contains(logged(), testAdminName) {
		t.Error("the escape code's line does not name the account")
	}

	escape := func(c *http.Client, code string) (int, []byte) {
		return post(t, c, f.url("/api/auth/login/escape"), map[string]string{"code": code})
	}
	refused := func(what, want string, c *http.Client, code string) {
		t.Helper()
		status, body := escape(c, code)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, want 401; body=%s", what, status, body)
		}
		if kind, _ := problemKind(t, body); kind != want {
			t.Errorf("%s: kind %q, want %q", what, kind, want)
		}
		if f.signedIn(t, c) {
			t.Errorf("%s: signed in", what)
		}
	}
	refused("right code in a browser that was not held", "step-expired", newClient(t), code)
	refused("wrong code in the held browser", "invalid-credentials", held, holdWrongCode)

	answers := make(chan int, 2)
	for range 2 {
		go func() {
			status, _, _ := doReq(t, held, http.MethodPost, f.url("/api/auth/login/escape"), strings.NewReader(`{"code":"`+code+`"}`), withCSRF)
			answers <- status
		}()
	}
	a, b := <-answers, <-answers
	if min(a, b) != http.StatusOK || max(a, b) != http.StatusUnauthorized {
		t.Fatalf("the right code sent twice at once: %d and %d, want one 200 and one 401", a, b)
	}
	if !f.signedIn(t, held) {
		t.Fatal("the held browser is not signed in after the right code")
	}
	if f.holdUserAs(t, held, testAdminName).HeldSignIn != nil {
		t.Error("heldSignIn is still shown after the escape code was used")
	}
	if status, body := escape(held, code); status != http.StatusUnauthorized {
		t.Errorf("the code used again: status %d, want 401; body=%s", status, body)
	}

	audits := auditText(t, f.sys.database)
	for _, form := range []string{code, strings.ReplaceAll(code, "-", "")} {
		if strings.Contains(strings.ToUpper(audits), strings.ToUpper(form)) {
			t.Error("an audit row holds the escape code")
		}
	}
	if strings.Contains(audits+logged(), testAdminPassword) {
		t.Error("a log line or audit row holds the password")
	}
	if n := strings.Count(logged(), code); n != 1 {
		t.Errorf("the escape code is in the log %d times, want once", n)
	}
}

// Test 10: with another admin able to act no code is written.
func TestHoldWithASecondAdminWritesNoEscapeCode(t *testing.T) {
	f := newHoldFx(t, "")
	f.clk.Advance(31 * time.Second)
	// Making an admin asks for the password and second step again.
	if status, body := post(t, f.admin, f.url("/api/auth/users"), map[string]string{
		"username": holdSecondAdmin, "password": holdViewerPassword, "role": "admin",
		"adminPassword": testAdminPassword, "adminCode": totpCode(t, f.secret, f.sys.counter()),
	}); status != http.StatusCreated {
		t.Fatalf("create a second admin: status %d; body=%s", status, body)
	}
	held := newClient(t)
	status, body := f.adminLogin(t, held)
	f.wantHeld(t, "one of two admins in an unknown browser", held, status, body)
	for _, line := range f.sys.log.all() {
		if strings.Contains(line, "escape code") {
			t.Error("an escape code was written while another admin could act")
		}
	}
	f.wantNoSecret(t, testAdminPassword)
}

// Test 11: an admin's password allows the held account's next sign-in, once,
// even when two arrive together; a wrong password allows nothing.
func TestHoldAllowedByAnAdminOnce(t *testing.T) {
	f := newHoldFx(t, "")
	f.createViewer(t)
	own := newClient(t)
	status, body := f.viewerLogin(t, own)
	f.wantIn(t, "first sign-in", own, status, body)
	unknown := newClient(t)
	status, body = f.viewerLogin(t, unknown)
	f.wantHeld(t, "unknown browser", unknown, status, body)

	id := f.holdUserAs(t, f.admin, holdViewerName).ID
	allow := func(password string) (int, []byte) {
		return post(t, f.admin, f.url("/api/auth/users/"+id+"/allow-sign-in"), map[string]string{"password": password})
	}
	allowedRows := func() int {
		return auditCount(t, f.sys.database, `action = 'user.sign_in_allowed' AND target = ?`, holdViewerName)
	}

	if status, body = allow(holdWrongPassword); status != http.StatusUnauthorized {
		t.Fatalf("allow with a wrong password: status %d, want 401; body=%s", status, body)
	}
	if u := f.holdUserAs(t, f.admin, holdViewerName); u.AllowedUntil != "" || u.HeldSignIn == nil {
		t.Errorf("a wrong password changed the hold: %+v", u)
	}
	if n := allowedRows(); n != 0 {
		t.Errorf("%d user.sign_in_allowed rows after a wrong password, want 0", n)
	}
	status, body = f.viewerLogin(t, unknown)
	f.wantHeld(t, "after a wrong admin password", unknown, status, body)

	if status, body = allow(testAdminPassword); status != http.StatusOK {
		t.Fatalf("allow: status %d, want 200; body=%s", status, body)
	}
	if u := f.holdUserAs(t, f.admin, holdViewerName); u.AllowedUntil == "" || u.HeldSignIn != nil {
		t.Errorf("after the allowance the list shows %+v, want allowedUntil and no heldSignIn", u)
	}
	if n := allowedRows(); n != 1 {
		t.Errorf("%d user.sign_in_allowed rows, want 1", n)
	}
	status, body = f.viewerLogin(t, unknown)
	f.wantIn(t, "the allowed sign-in", unknown, status, body)
	another := newClient(t)
	status, body = f.viewerLogin(t, another)
	f.wantHeld(t, "the sign-in after the allowed one", another, status, body)

	// Two at once on one allowance: one gets in.
	if status, body = allow(testAdminPassword); status != http.StatusOK {
		t.Fatalf("allow again: status %d, want 200; body=%s", status, body)
	}
	answers := make(chan int, 2)
	for range 2 {
		c := newClient(t)
		go func() {
			status, _, _ := doReq(t, c, http.MethodPost, f.url("/api/auth/login"),
				strings.NewReader(`{"username":"`+holdViewerName+`","password":"`+holdViewerPassword+`"}`), withCSRF)
			answers <- status
		}()
	}
	a, b := <-answers, <-answers
	if min(a, b) != http.StatusOK || max(a, b) != http.StatusForbidden {
		t.Errorf("two sign-ins on one allowance: %d and %d, want one 200 and one 403", a, b)
	}
	f.wantNoSecret(t, holdWrongPassword, testAdminPassword, holdViewerPassword)
}

// Section 5: upgrading holds nobody in a browser the account already used.
// Gauntlet writes the same record of a browser at every sign-in whatever the
// policy, so the store left by the first service is the one an install has.
func TestHoldNobodyInTheirOwnBrowserAfterAnUpgrade(t *testing.T) {
	f := newHoldFx(t, "")
	f.createViewer(t)
	own := newClient(t)
	status, body := f.viewerLogin(t, own)
	f.wantIn(t, "sign-in before the upgrade", own, status, body)

	f.reopen(t, auth.Config{Key: f.key}, nil)

	status, body = f.adminLogin(t, f.admin)
	f.wantIn(t, "admin in their own browser", f.admin, status, body)
	status, body = f.viewerLogin(t, own)
	f.wantIn(t, "viewer in their own browser", own, status, body)
	if f.holdUserAs(t, f.admin, holdViewerName).HeldSignIn != nil {
		t.Error("the upgrade left a held sign-in")
	}
	// The baseline came across: another browser is held at once.
	unknown := newClient(t)
	status, body = f.viewerLogin(t, unknown)
	f.wantHeld(t, "unknown browser after the upgrade", unknown, status, body)
}

// Section 5: the way back for a lone admin with no code to hand. What
// `birdcage auth forget-browsers` calls lets the next sign-in through in any
// browser, with the service still running.
func TestHoldLoneAdminGetsInAfterBrowsersAreForgotten(t *testing.T) {
	f := newHoldFx(t, "")
	unknown := newClient(t)
	status, body := f.adminLogin(t, unknown)
	f.wantHeld(t, "lone admin in an unknown browser", unknown, status, body)

	users := openAccounts(t, f.sys.database, f.key)
	if err := users.ClearKnownBrowsers(f.holdUserAs(t, f.admin, testAdminName).ID); err != nil {
		t.Fatalf("ClearKnownBrowsers: %v", err)
	}
	status, body = f.adminLogin(t, unknown)
	f.wantIn(t, "the same browser after its account's browsers were forgotten", unknown, status, body)
	if f.holdUserAs(t, unknown, testAdminName).HeldSignIn != nil {
		t.Error("heldSignIn is still shown")
	}
}

// discoveryIssuer is an identity provider that answers discovery, which is
// all a start-up reads.
func discoveryIssuer(t *testing.T) string {
	t.Helper()
	var issuer string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.ReplaceAll(`{"issuer":"ISS","authorization_endpoint":"ISS/auth","token_endpoint":"ISS/token",
			"jwks_uri":"ISS/keys","response_types_supported":["code"],"subject_types_supported":["public"],
			"id_token_signing_alg_values_supported":["RS256"]}`, "ISS", issuer))
	}))
	t.Cleanup(provider.Close)
	issuer = provider.URL
	return issuer
}

// Section 5: a held SSO sign-in gets no escape code, so the start-up warning
// for an install whose admins have no local password names the command.
func TestHoldStartUpWarningNamesForgetBrowsersWhenSSOIsTheOnlyWayIn(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ssoOnly bool
	}{{"no admin has a password", true}, {"an admin has a password", false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldFx(t, "")
			if tc.ssoOnly {
				dropLocalPassword(t, f.sys.database, f.key, testAdminName)
			}
			f.reopen(t, auth.Config{
				Key: f.key, PublicURL: ssoTestPublicURL, OIDCIssuer: discoveryIssuer(t),
				OIDCClientID: "birdcage-test-client", OIDCClientSecret: "fake-client-secret-for-tests",
			}, nil)
			var lines []string
			for _, line := range f.sys.log.all() {
				if strings.Contains(line, "no admin has a local password") || strings.Contains(line, "forget-browsers") {
					lines = append(lines, line)
				}
			}
			if !tc.ssoOnly {
				if len(lines) != 0 {
					t.Errorf("warned though an admin has a password: %q", lines)
				}
				return
			}
			if len(lines) != 1 || !strings.Contains(lines[0], "no admin has a local password") {
				t.Fatalf("got %q, want the one existing warning", lines)
			}
			if want := `a held SSO sign-in is cleared with "birdcage auth forget-browsers"`; !strings.Contains(lines[0], want) {
				t.Errorf("the warning does not say %q: %q", want, lines[0])
			}
		})
	}
}
