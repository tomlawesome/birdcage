package auth_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// Issue #361: a sign-in that is between its password and its second step
// ends when the account's sessions are ended. Gauntlet does this; the test
// goes through birdcage's own Service, so it checks the wiring. birdcage has
// no command that sets a password, so that way of ending one is not here.

func TestPartWaySignInEndsWithTheAccountsSessions(t *testing.T) {
	for _, tc := range []struct {
		name string
		// end is what happens between the two steps; nil is the control.
		end func(t *testing.T, f *unlockFx, own *http.Client)
	}{
		{"nothing in between", nil},
		{"an admin resets the account", func(t *testing.T, f *unlockFx, own *http.Client) {
			id := f.holdUserAs(t, f.admin, holdViewerName).ID
			if status, body := post(t, f.admin, f.url("/api/auth/users/"+id+"/reset-password"),
				map[string]string{"password": testAdminPassword}); status != http.StatusOK {
				t.Fatalf("admin reset: status %d, want 200; body=%s", status, body)
			}
			if f.signedIn(t, own) {
				t.Fatal("the account's session is still live after the admin reset")
			}
		}},
		{"the account signs out everywhere", func(t *testing.T, f *unlockFx, own *http.Client) {
			status, body := post(t, own, f.url("/api/auth/logout-all"), map[string]string{"password": holdViewerPassword})
			f.wantIn(t, "sign out everywhere", own, status, body)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHoldFx(t, "")
			f.createViewer(t)
			own := newClient(t)
			status, body := f.viewerLogin(t, own)
			f.wantIn(t, "first sign-in", own, status, body)
			secret := f.enrolApp(t, own, holdViewerPassword)

			// A browser the account remembers, so the sign-in is not held.
			partWay := signedOutBrowser(t, f.url(""), own)
			f.clk.Advance(31 * time.Second) // a code is single-use: the next one
			if status, body = f.login(t, partWay, holdViewerName, holdViewerPassword); status != http.StatusOK || !strings.Contains(string(body), "totp") {
				t.Fatalf("password step: status %d, want 200 asking for a code; body=%s", status, body)
			}
			if f.signedIn(t, partWay) {
				t.Fatal("signed in before the second step")
			}

			f.clk.Advance(time.Second)
			if tc.end != nil {
				tc.end(t, f, own)
			}
			f.clk.Advance(time.Second)

			failedRows := func() int {
				return auditCount(t, f.sys.database, `action = 'user.login_failed' AND target = ?`, holdViewerName)
			}
			before := failedRows()
			status, body = post(t, partWay, f.url("/api/auth/login/factor"),
				map[string]string{"code": totpCode(t, secret, f.sys.counter())})
			if tc.end == nil {
				f.wantIn(t, "second step", partWay, status, body)
				return
			}

			// Errorf, so a failure also says whether a session was given.
			if status != http.StatusUnauthorized {
				t.Errorf("second step: status %d, want 401; body=%s", status, body)
			} else if kind, _ := problemKind(t, body); kind != "step-expired" {
				t.Errorf("second step: kind %q, want step-expired; body=%s", kind, body)
			}
			if f.signedIn(t, partWay) {
				t.Error("the part-way browser is signed in")
			}
			if u := f.holdUserAs(t, f.admin, holdViewerName); u.LockedUntil != "" || u.HeldSignIn != nil {
				t.Errorf("the user list shows %+v, want no lockout and no held sign-in", u)
			}
			if n := failedRows() - before; n != 0 {
				t.Errorf("%d failed sign-ins recorded for the account, want 0", n)
			}

			// The API shows no failure count, only the lockout that five
			// failures start: four more must not reach it, and a fifth must.
			f.wrongLogins(t, holdViewerName, 4)
			if f.holdUserAs(t, f.admin, holdViewerName).LockedUntil != "" {
				t.Error("locked after four wrong passwords: the ended sign-in was counted")
			}
			f.wrongLogins(t, holdViewerName, 1)
			if f.holdUserAs(t, f.admin, holdViewerName).LockedUntil == "" {
				t.Error("not locked after five wrong passwords, so the check above shows nothing")
			}
		})
	}
}
