package auth_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/authstore"
)

// Issue #189, slice 2 fix review (F5): `sso` on a held sign-in says it came
// through single sign-on. It is true for an account that has an SSO identity and
// no local password, and absent or false for every other held account.
func TestHoldsRouteSaysSSOOnlyForAnAccountThatCanOnlySignInThatWay(t *testing.T) {
	clk := newFakeClock()
	key := testKey(9)
	sys := startSystemOnClock(t, openDatabase(t), key, clk)
	first := newClient(t)
	secret := sys.registerFirstAdmin(t, first)
	const (
		passwordUser = "pw-held"
		ssoUser      = "sso-held"
	)
	for _, name := range []string{passwordUser} {
		if status, body := post(t, first, sys.server.URL+"/api/auth/users", map[string]string{"username": name, "password": holdsPassword, "role": "user"}); status != http.StatusCreated {
			t.Fatalf("create %s: status %d; body=%s", name, status, body)
		}
	}
	clk.Advance(2 * time.Minute)
	admin := sys.signIn(t, secret)

	sealed, err := persist.Encrypt(authstore.NewBackend(sys.database, "accounts"), key, persist.EncryptOptions{Label: "accounts"})
	if err != nil {
		t.Fatalf("persist.Encrypt: %v", err)
	}
	store, err := gauntlet.OpenStore(sealed, gauntlet.Options{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), ProductName: "birdcage",
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		t.Fatalf("open accounts: %v", err)
	}
	sso, _, err := store.FindOrCreateOIDCUser("https://sso.example.test", "subject-1", ssoUser, clk.Now())
	if err != nil {
		t.Fatalf("make the SSO-only account: %v", err)
	}
	status, body := call(t, admin, http.MethodGet, sys.server.URL+"/api/auth/users", nil, nil)
	var users []struct{ ID, Username string }
	if status != http.StatusOK || json.Unmarshal(body, &users) != nil {
		t.Fatalf("list users: status %d; body=%s", status, body)
	}
	ids := map[string]string{ssoUser: sso.ID}
	for _, u := range users {
		ids[u.Username] = u.ID
	}
	at := clk.Now().Add(-10 * time.Minute).UTC().Truncate(time.Second)
	for _, name := range []string{passwordUser, ssoUser} {
		if err := store.HoldSignIn(ids[name], gauntlet.HeldSignIn{At: at, Outcome: "refused"}); err != nil {
			t.Fatalf("hold a sign-in for %s: %v", name, err)
		}
	}

	status, body = call(t, admin, http.MethodGet, sys.server.URL+holdsPath, nil, marked)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status %d; body=%s", holdsPath, status, body)
	}
	var out struct {
		Holds []holdEntry `json:"holds"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("not JSON: %v; body=%s", err, body)
	}
	seen := map[string]bool{}
	for _, e := range out.Holds {
		if e.Kind != "held" {
			continue
		}
		seen[e.Username] = true
		if want := e.Username == ssoUser; e.SSO != want {
			t.Errorf("%s held: sso %v, want %v (true only for the account with an SSO identity and no local password); body=%s", e.Username, e.SSO, want, body)
		}
	}
	for _, name := range []string{passwordUser, ssoUser} {
		if !seen[name] {
			t.Errorf("no held entry for %s; body=%s", name, body)
		}
	}
}
