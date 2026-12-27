package main

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #189, slice 1 (server), section 3.3: `birdcage auth forget-browsers
// <account>` clears what an account remembers about the browsers and places
// it has signed in from, so its next sign-in sets a fresh baseline. It is
// the way back for a lone admin the sign-in gate holds, run on the host.

const forgetPassword = authTestPassword

// forgetAccounts is the accounts store as a running server holds it: avery
// remembers a browser (and, by case, a held sign-in or an allowance), blake
// remembers a browser and must be left alone.
type forgetAccounts struct {
	live             *gauntlet.Store
	averyID, blakeID string
}

func openForgetStore(t *testing.T, d *db.DB) *gauntlet.Store {
	t.Helper()
	sealed, err := persist.Encrypt(authstore.NewBackend(d, "accounts"), authTestKey(), persist.EncryptOptions{Label: "accounts"})
	if err != nil {
		t.Fatalf("persist.Encrypt: %v", err)
	}
	users, err := gauntlet.OpenStore(sealed, gauntlet.Options{
		Log: discardLog(), ProductName: "birdcage",
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		t.Fatalf("open accounts: %v", err)
	}
	return users
}

// seedForgetAccounts writes avery and blake. extra is "held" (a held sign-in
// note) or "allowed" (an admin's allowance of the next sign-in).
func seedForgetAccounts(t *testing.T, d *db.DB, extra string) forgetAccounts {
	t.Helper()
	now := time.Now().UTC()
	users := openForgetStore(t, d)
	avery, err := users.Register("avery", forgetPassword, now.Add(-72*time.Hour))
	if err != nil {
		t.Fatalf("register avery: %v", err)
	}
	blake, err := users.CreateUser("blake", forgetPassword, gauntlet.RoleUser, now.Add(-72*time.Hour))
	if err != nil {
		t.Fatalf("create blake: %v", err)
	}
	for _, id := range []string{avery.ID, blake.ID} {
		if _, err := users.RememberBrowser(id, "", now.Add(-48*time.Hour)); err != nil {
			t.Fatalf("remember a browser: %v", err)
		}
	}
	switch extra {
	case "held":
		if err := users.HoldSignIn(avery.ID, gauntlet.HeldSignIn{At: now.Add(-time.Hour), Outcome: "refused", UserAgent: "invented-browser/1.0"}); err != nil {
			t.Fatalf("hold a sign-in: %v", err)
		}
	case "allowed":
		if _, err := users.AllowNextSignIn(avery.ID, now); err != nil {
			t.Fatalf("allow the next sign-in: %v", err)
		}
	}
	return forgetAccounts{live: users, averyID: avery.ID, blakeID: blake.ID}
}

func (a forgetAccounts) user(t *testing.T, id string) *gauntlet.User {
	t.Helper()
	u, ok := a.live.Get(id)
	if !ok {
		t.Fatalf("account %s is gone", id)
	}
	return u
}

func auditRows(t *testing.T, d *db.DB, action string) (rows []struct{ target, reason, by string }) {
	t.Helper()
	r, err := d.QueryContext(context.Background(), `SELECT target, reason, triggered_by FROM audit_log WHERE action = ? ORDER BY id`, action)
	if err != nil {
		t.Fatalf("read audit rows: %v", err)
	}
	defer func() { _ = r.Close() }()
	for r.Next() {
		var row struct{ target, reason, by string }
		if err := r.Scan(&row.target, &row.reason, &row.by); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	return rows
}

// openRunningServerDB opens the env's database and keeps it open until the
// test ends: the handle a server already running on it would hold.
func openRunningServerDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	t.Cleanup(func() { closeCanaryDB(d) })
	return d
}

const forgetAction = "auth.browsers_forgotten"

// Test 13: exit 0, the exact line, one audit row, and what the account
// remembers is gone: seen by the server that was already running on the
// same database, which is not restarted. Nothing else about the account
// changes, and the other account is left alone.
func TestAuthForgetBrowsersClearsWhatTheAccountRemembers(t *testing.T) {
	for _, extra := range []string{"", "held", "allowed"} {
		t.Run("with "+strings.TrimSpace(extra+" browser"), func(t *testing.T) {
			newAuthResetEnv(t)
			// One handle stays open for the whole test, as the running server's.
			d := openRunningServerDB(t)
			acc := seedForgetAccounts(t, d, extra)
			svc, err := auth.Open(t.Context(), d, authCfg().auth, discardLog())
			if err != nil {
				t.Fatalf("server start: %v", err)
			}
			svc.ReleaseCodes()
			defer svc.Close()
			before := authStateOf(t, d)
			if len(acc.user(t, acc.averyID).KnownBrowsers) == 0 {
				t.Fatal("setup: avery remembers no browser")
			}

			r := runAuthCLI(t, "", "forget-browsers", "avery")
			if r.code != 0 {
				t.Fatalf("exit = %d, want 0; stdout %q, stderr %q, log %q", r.code, r.stdout, r.stderr, r.logged)
			}
			if want := "Remembered browsers for \"avery\" forgotten: the next sign-in from any browser is not held.\n"; r.stdout != want {
				t.Errorf("stdout:\n got %q\nwant %q", r.stdout, want)
			}

			// The running server's own handle sees the change.
			a := acc.user(t, acc.averyID)
			if len(a.KnownBrowsers) != 0 || len(a.SeenCountries) != 0 || a.LastPlace != nil {
				t.Errorf("avery still remembers browsers %d, countries %d, place %v", len(a.KnownBrowsers), len(a.SeenCountries), a.LastPlace)
			}
			if a.HeldSignIn != nil {
				t.Error("avery still has a held sign-in note")
			}
			if !a.SignInAllowedUntil.IsZero() {
				t.Errorf("avery still has an allowance until %v", a.SignInAllowedUntil)
			}
			// ...and nothing else moved: same password, no second step added or
			// removed, same role.
			if !acc.live.PasswordMatches(acc.averyID, forgetPassword) {
				t.Error("avery's password no longer matches")
			}
			if a.Role != gauntlet.RoleAdmin || a.HasActiveTOTP() {
				t.Errorf("avery's role %q, second step %t changed", a.Role, a.HasActiveTOTP())
			}
			if b := acc.user(t, acc.blakeID); len(b.KnownBrowsers) != 1 {
				t.Errorf("blake remembers %d browsers, want the 1 it had", len(b.KnownBrowsers))
			}

			{
				rows := auditRows(t, d, forgetAction)
				if len(rows) != 1 {
					t.Fatalf("%d %s rows, want 1", len(rows), forgetAction)
				}
				if rows[0].by != "cli" {
					t.Errorf("triggered_by %q, want \"cli\", as auth reset writes it", rows[0].by)
				}
				if !strings.Contains(rows[0].target+" "+rows[0].reason, "avery") {
					t.Errorf("audit row target %q reason %q do not name the account", rows[0].target, rows[0].reason)
				}
				if strings.Contains(rows[0].target+rows[0].reason, forgetPassword) {
					t.Error("the audit row holds a password")
				}
				if after := authStateOf(t, d); after.audits != before.audits+1 {
					t.Errorf("audit rows = %d, was %d; want exactly one more", after.audits, before.audits)
				}
			}
			if strings.Contains(r.stdout+r.stderr+r.logged, forgetPassword) {
				t.Error("the command printed a password")
			}
		})
	}
}

// Test 14: an unknown account is exit 1 with the message and changes
// nothing, not even an audit row; a wrong number of arguments is the usage.
func TestAuthForgetBrowsersUnknownAccountChangesNothing(t *testing.T) {
	newAuthResetEnv(t)
	d := openRunningServerDB(t)
	acc := seedForgetAccounts(t, d, "held")
	before := authStateOf(t, d)

	r := runAuthCLI(t, "", "forget-browsers", "nobody")
	if r.code != 1 {
		t.Errorf("exit = %d, want 1; stdout %q, stderr %q, log %q", r.code, r.stdout, r.stderr, r.logged)
	}
	if !strings.Contains(r.stderr+r.logged, `no account named "nobody"`) {
		t.Errorf("neither stderr %q nor the log %q says: no account named \"nobody\"", r.stderr, r.logged)
	}
	if r.stdout != "" {
		t.Errorf("stdout %q, want nothing", r.stdout)
	}
	wantAuthState(t, "forget-browsers for an unknown account", before, d)
	if n := len(auditRows(t, d, forgetAction)); n != 0 {
		t.Errorf("%d %s rows, want 0", n, forgetAction)
	}
	if u := acc.user(t, acc.averyID); len(u.KnownBrowsers) != 1 || u.HeldSignIn == nil {
		t.Error("an unknown account's name changed avery")
	}
}

func TestAuthForgetBrowsersWrongArgumentCountIsUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no account":   {"forget-browsers"},
		"two accounts": {"forget-browsers", "avery", "blake"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAuthResetEnv(t)
			var before authState
			e.seed(t, func(d *db.DB) {
				seedForgetAccounts(t, d, "held")
				before = authStateOf(t, d)
			})

			var out bytes.Buffer
			err := runAuth(args, strings.NewReader(""), &out, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "usage:") || !strings.Contains(err.Error(), "forget-browsers <account>") {
				t.Errorf("runAuth(%q) error = %v, want the usage naming forget-browsers <account>", args, err)
			}
			if out.Len() != 0 {
				t.Errorf("printed %q, want nothing", out.String())
			}
			// Through the command line it is a failure exit and the same text.
			r := runAuthCLI(t, "", args...)
			if r.code != 1 {
				t.Errorf("exit = %d, want 1 (every auth usage error exits 1); stderr %q, log %q", r.code, r.stderr, r.logged)
			}
			if !strings.Contains(r.stderr+r.logged, "forget-browsers <account>") {
				t.Errorf("neither stderr %q nor the log %q shows the usage", r.stderr, r.logged)
			}
			e.seed(t, func(d *db.DB) { wantAuthState(t, "forget-browsers usage error", before, d) })
		})
	}
}
