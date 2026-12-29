package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// Issue #189, slice 1: `auth forget-browsers` on every engine birdcage
// supports, and when its audit row cannot be written.

// forgetEngines runs fn on SQLite always and on Postgres when
// BIRDCAGE_TEST_DATABASE_URL is set (as dbtest.Targets does). fn gets the
// env pointed at an empty database and one open handle to it, as a running
// server's.
func forgetEngines(t *testing.T, fn func(t *testing.T, d *db.DB)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) {
		newAuthResetEnv(t)
		fn(t, openRunningServerDB(t))
	})
	t.Run("postgres", func(t *testing.T) {
		admin := os.Getenv(dbtest.EnvPostgresURL)
		if admin == "" {
			t.Skip("BIRDCAGE_TEST_DATABASE_URL not set, skipping Postgres")
		}
		u, err := url.Parse(admin)
		if err != nil {
			t.Fatalf("parse %s: %v", dbtest.EnvPostgresURL, err)
		}
		name := fmt.Sprintf("birdcage_forget_%d_%d", os.Getpid(), time.Now().UnixNano())
		ad, err := db.Open(admin)
		if err != nil {
			t.Fatalf("open postgres admin connection: %v", err)
		}
		if _, err := ad.ExecContext(context.Background(), `CREATE DATABASE "`+name+`"`); err != nil {
			_ = ad.Close()
			t.Fatalf("create database: %v", err)
		}
		t.Cleanup(func() {
			_, _ = ad.ExecContext(context.Background(), `DROP DATABASE IF EXISTS "`+name+`" WITH (FORCE)`)
			_ = ad.Close()
		})
		u.Path = "/" + name
		newAuthResetEnv(t)
		t.Setenv(envDatabaseURL, u.String())
		fn(t, openRunningServerDB(t)) // migrates the new database
	})
}

func (a forgetAccounts) wantRemembers(t *testing.T, what string, id string, held, allowed bool) {
	t.Helper()
	u := a.user(t, id)
	if len(u.KnownBrowsers) != 1 {
		t.Errorf("%s: %d remembered browsers, want the 1 it had", what, len(u.KnownBrowsers))
	}
	if held && u.HeldSignIn == nil {
		t.Errorf("%s: the held sign-in note is gone", what)
	}
	if allowed && u.SignInAllowedUntil.IsZero() {
		t.Errorf("%s: the allowance is gone", what)
	}
}

// On every engine: exit 0, the exact line, one audit row, what the account
// remembers gone, the other account untouched.
func TestAuthForgetBrowsersOnEveryEngine(t *testing.T) {
	forgetEngines(t, func(t *testing.T, d *db.DB) {
		acc := seedForgetAccounts(t, d, "held")
		r := runAuthCLI(t, "", "forget-browsers", "avery")
		if r.code != 0 {
			t.Fatalf("exit = %d, want 0; stdout %q, stderr %q, log %q", r.code, r.stdout, r.stderr, r.logged)
		}
		if want := "Remembered browsers for \"avery\" forgotten: the next sign-in from any browser is not held.\n"; r.stdout != want {
			t.Errorf("stdout:\n got %q\nwant %q", r.stdout, want)
		}
		a := acc.user(t, acc.averyID)
		if len(a.KnownBrowsers) != 0 || a.HeldSignIn != nil || !a.SignInAllowedUntil.IsZero() {
			t.Errorf("avery still remembers %d browsers, held %v, allowance %v", len(a.KnownBrowsers), a.HeldSignIn != nil, a.SignInAllowedUntil)
		}
		if !acc.live.PasswordMatches(acc.averyID, forgetPassword) || a.Role != gauntlet.RoleAdmin {
			t.Error("avery's password or role changed")
		}
		if b := acc.user(t, acc.blakeID); len(b.KnownBrowsers) != 1 {
			t.Errorf("blake remembers %d browsers, want 1", len(b.KnownBrowsers))
		}
		if rows := auditRows(t, d, forgetAction); len(rows) != 1 || rows[0].by != "cli" {
			t.Errorf("audit rows %+v, want exactly one by \"cli\"", rows)
		}
	})
}

// breakAuditInsert makes every insert into audit_log fail, as a full disk
// or a locked table would, on either engine.
func breakAuditInsert(t *testing.T, d *db.DB) {
	t.Helper()
	if d.Engine == db.Postgres {
		execSQL(t, d, `CREATE FUNCTION test_audit_fault() RETURNS trigger AS $$
			BEGIN RAISE EXCEPTION '`+auditFault+`'; END $$ LANGUAGE plpgsql`)
		execSQL(t, d, `CREATE TRIGGER test_audit_fault BEFORE INSERT ON audit_log
			FOR EACH ROW EXECUTE FUNCTION test_audit_fault()`)
		return
	}
	breakAuditRow(t, d)
}

// When the audit row cannot be written the command fails, exit 1, and the
// account still remembers everything: all of it or none of it.
func TestAuthForgetBrowsersAuditFailureChangesNothing(t *testing.T) {
	for _, extra := range []string{"held", "allowed"} {
		t.Run(extra, func(t *testing.T) {
			forgetEngines(t, func(t *testing.T, d *db.DB) {
				acc := seedForgetAccounts(t, d, extra)
				breakAuditInsert(t, d)
				before := authStateOf(t, d)

				r := runAuthCLI(t, "", "forget-browsers", "avery")
				if r.code != 1 {
					t.Errorf("exit = %d, want 1; stdout %q, stderr %q, log %q", r.code, r.stdout, r.stderr, r.logged)
				}
				if strings.Contains(r.stdout, "forgotten") {
					t.Errorf("stdout %q says the browsers were forgotten", r.stdout)
				}
				acc.wantRemembers(t, "avery after the failed audit write", acc.averyID, extra == "held", extra == "allowed")
				acc.wantRemembers(t, "blake", acc.blakeID, false, false)
				wantAuthState(t, "forget-browsers with the audit row refused", before, d)
			})
		})
	}
}

// The command is listed in `birdcage --help`.
func TestHelpListsAuthForgetBrowsers(t *testing.T) {
	r := runBirdcage(t, "--help")
	if r.exitCode != 0 || !strings.Contains(r.stdout, "auth forget-browsers <account>") {
		t.Errorf("birdcage --help exit %d, want 0 and \"auth forget-browsers <account>\" listed:\n%s", r.exitCode, r.stdout)
	}
}
