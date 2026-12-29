package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #350, part A through the two operator entry points: `birdcage auth
// reset` and the server start (its restore guard, then auth.Open). A key file
// other than the one the accounts were sealed under must give birdcage's own
// message, change nothing, and still match persist.ErrUnknownKey where the
// error value is passed on.

var unknownKeyID = regexp.MustCompile(`[0-9a-f]{16}`)

func otherAuthTestKey() []byte { return bytes.Repeat([]byte{'z'}, 32) }

func writeOtherKeyFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "other.key")
	if err := os.WriteFile(path, otherAuthTestKey(), 0o600); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return path
}

func authDocRows(t *testing.T, d *db.DB) map[string]string {
	t.Helper()
	rows, err := d.QueryContext(context.Background(), `SELECT name, payload FROM auth_documents`)
	if err != nil {
		t.Fatalf("read auth_documents: %v", err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string]string{}
	for rows.Next() {
		var n string
		var p []byte
		if err := rows.Scan(&n, &p); err != nil {
			t.Fatal(err)
		}
		got[n] = string(p)
	}
	return got
}

func tableCount(t *testing.T, d *db.DB, table string) (n int) {
	t.Helper()
	if err := d.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return
}

func wantUnknownKeyText(t *testing.T, text string) {
	t.Helper()
	low := strings.ToLower(text)
	if strings.Contains(low, "read-only key") {
		t.Errorf("text mentions a read-only key, which birdcage cannot set: %q", text)
	}
	at := -1
	for _, p := range []string{"different key", "original key", "damaged", "backup", "who can write"} {
		i := strings.Index(low, p)
		if i < 0 {
			t.Errorf("text lacks %q: %q", p, text)
			continue
		}
		if i < at {
			t.Errorf("text has %q out of order: %q", p, text)
		}
		at = max(at, i)
	}
	for _, want := range []string{"BIRDCAGE_AUTH_KEY_FILE", "docs/configuration.md"} {
		if !strings.Contains(text, want) {
			t.Errorf("text does not name %s: %q", want, text)
		}
	}
	for _, k := range [][]byte{authTestKey(), otherAuthTestKey()} {
		for _, form := range []string{string(k), string(k[:8]), hex.EncodeToString(k), base64.StdEncoding.EncodeToString(k)} {
			if strings.Contains(text, form) {
				t.Errorf("text contains key material %q", form)
			}
		}
	}
	if id := unknownKeyID.FindString(text); id != "" {
		t.Errorf("text contains what looks like a key id %q: %q", id, text)
	}
}

// A7, reset: the command refuses, says what is wrong in birdcage's terms, and
// writes nothing: no settings row, no audit row, documents untouched.
func TestAuthResetWithAnotherKeyFileExplainsAndWritesNothing(t *testing.T) {
	e := newAuthResetEnv(t)
	e.seed(t, func(d *db.DB) {
		seedUsed(t, d)
		seedAccount(t, d)
	})
	var docs map[string]string
	var settings, audits int
	e.seed(t, func(d *db.DB) {
		docs, settings, audits = authDocRows(t, d), tableCount(t, d, "settings"), tableCount(t, d, "audit_log")
	})
	t.Setenv(testEnvAuthKeyFile, writeOtherKeyFile(t))

	var out bytes.Buffer
	err := runAuthResetCommand(nil, strings.NewReader("reset\n"), &out, &out)
	if err == nil {
		t.Fatalf("auth reset with another key file = nil error, want a refusal; output %q", out.String())
	}
	if !errors.Is(err, persist.ErrUnknownKey) {
		t.Errorf("error %v does not match persist.ErrUnknownKey", err)
	}
	wantUnknownKeyText(t, err.Error())
	if strings.Contains(out.String(), "Type reset") {
		t.Errorf("the command asked for confirmation before refusing: %q", out.String())
	}

	e.seed(t, func(d *db.DB) {
		after := authDocRows(t, d)
		for n, p := range docs {
			if after[n] != p {
				t.Errorf("the %s document changed", n)
			}
		}
		if got := tableCount(t, d, "settings"); got != settings {
			t.Errorf("settings rows = %d, was %d: auth reset must record nothing", got, settings)
		}
		if got := tableCount(t, d, "audit_log"); got != audits {
			t.Errorf("audit rows = %d, was %d: auth reset must record nothing", got, audits)
		}
	})

	// Through the real dispatcher too: non-zero exit, same words printed.
	code, printed := runAuthReset(t, "reset\n")
	if code == 0 {
		t.Errorf("exit = 0, want non-zero")
	}
	wantUnknownKeyText(t, printed)
}

// A7, server start: the restore guard, then the sign-in service, over the
// same database with the other key.
func TestServerStartWithAnotherKeyFileExplains(t *testing.T) {
	database := openTestDB(t)
	seedAccount(t, database)
	before := authDocRows(t, database)
	cfg := startupConfig{auth: auth.Config{Key: otherAuthTestKey()}}

	err := checkStartupAuthContinuity(context.Background(), cfg, database, discardLog())
	if err == nil {
		t.Fatal("restore guard with another key = nil error, want a refusal")
	}
	wantUnknownKeyText(t, err.Error())

	svc, err := auth.Open(context.Background(), database, cfg.auth, discardLog())
	if err == nil {
		svc.Close()
		t.Fatal("auth.Open with another key = nil error, want a refusal")
	}
	if !errors.Is(err, persist.ErrUnknownKey) {
		t.Errorf("error %v does not match persist.ErrUnknownKey", err)
	}
	wantUnknownKeyText(t, err.Error())

	after := authDocRows(t, database)
	for n, p := range before {
		if after[n] != p {
			t.Errorf("the %s document changed", n)
		}
	}
}

// Regression: with the right key file `auth reset` behaves as today.
func TestAuthResetWithTheRightKeyFileBehavesAsToday(t *testing.T) {
	e := newAuthResetEnv(t)
	e.seed(t, func(d *db.DB) {
		seedUsed(t, d)
		seedAccount(t, d)
	})
	code, out := runAuthReset(t, "reset\n")
	if code == 0 || !strings.Contains(out, "nothing to reset") {
		t.Errorf("exit %d, output %q; want non-zero and \"nothing to reset\"", code, out)
	}
	if err := e.guard(t); err != nil {
		t.Errorf("restore guard with the right key = %v, want nil", err)
	}
}
