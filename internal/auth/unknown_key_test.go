package auth_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #350, part A: opening a sealed sign-in store with a key other than
// the one it was sealed under must give birdcage's own message, not
// gauntlet's "add that key to the keyring as a read-only key" (birdcage has
// no such setting). Wording is free; these tests hold the key phrases and
// their order.

var hexKeyID = regexp.MustCompile(`[0-9a-f]{16}`)

// docRows returns every auth_documents row as name -> stored bytes.
func docRows(t *testing.T, database *db.DB) map[string][]byte {
	t.Helper()
	rows, err := database.QueryContext(context.Background(), `SELECT name, payload FROM auth_documents ORDER BY name`)
	if err != nil {
		t.Fatalf("read auth_documents: %v", err)
	}
	defer func() { _ = rows.Close() }()
	got := map[string][]byte{}
	for rows.Next() {
		var name string
		var p []byte
		if err := rows.Scan(&name, &p); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[name] = p
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return got
}

func sameRows(t *testing.T, what string, before, after map[string][]byte) {
	t.Helper()
	if len(before) != len(after) {
		t.Errorf("%s: auth_documents has %d rows, was %d", what, len(after), len(before))
	}
	for name, p := range before {
		if !bytes.Equal(p, after[name]) {
			t.Errorf("%s: the %s document changed; nothing may be written", what, name)
		}
	}
}

// sealedUnder returns a database whose three stores are version 2 documents
// sealed under key, holding one account.
func sealedUnder(t *testing.T, key []byte) *db.DB {
	t.Helper()
	database := openDatabase(t)
	seedV1Stores(t, database, key)
	if _, err := openAndClose(t, database, key); err != nil {
		t.Fatalf("seal under the first key: %v", err)
	}
	for _, s := range allStores {
		if v := storedVersion(t, database, s); v != 2 {
			t.Fatalf("store %s is version %d, want 2", s, v)
		}
	}
	return database
}

// otherKeyStore replaces the named store's row in database with one sealed
// under otherKey, so that store alone no longer opens with the first key.
func otherKeyStore(t *testing.T, database *db.DB, otherKey []byte, name string) {
	t.Helper()
	other := sealedUnder(t, otherKey)
	if _, err := database.ExecContext(context.Background(),
		`UPDATE auth_documents SET payload = ? WHERE name = ?`, docRows(t, other)[name], name); err != nil {
		t.Fatalf("swap %s: %v", name, err)
	}
}

// wantWrongKeyMessage checks requirement A2 to A5 on an error's text.
func wantWrongKeyMessage(t *testing.T, err error, keys ...[]byte) {
	t.Helper()
	if err == nil {
		t.Fatal("error = nil, want the wrong-key refusal")
	}
	text := err.Error()
	low := strings.ToLower(text)
	for _, banned := range []string{"keyring as a read-only key", "read-only key"} {
		if strings.Contains(low, banned) {
			t.Errorf("error mentions %q, which birdcage cannot do: %q", banned, text)
		}
	}
	// A3: in this order.
	phrases := []string{"different key", "original key", "damaged", "backup", "who can write"}
	at := -1
	for _, p := range phrases {
		i := strings.Index(low, p)
		if i < 0 {
			t.Errorf("error lacks %q: %q", p, text)
			continue
		}
		if i < at {
			t.Errorf("error has %q out of order: %q", p, text)
		}
		at = max(at, i)
	}
	if !strings.Contains(text, "BIRDCAGE_AUTH_KEY_FILE") {
		t.Errorf("error does not name BIRDCAGE_AUTH_KEY_FILE: %q", text)
	}
	// A4.
	if !strings.Contains(text, "docs/configuration.md") {
		t.Errorf("error does not name docs/configuration.md: %q", text)
	}
	// A5: no key, no part of one, no key id.
	for _, k := range keys {
		for _, form := range []string{string(k), string(k[:8]), hex.EncodeToString(k), base64.StdEncoding.EncodeToString(k)} {
			if strings.Contains(text, form) {
				t.Errorf("error contains key material %q", form)
			}
		}
	}
	if id := hexKeyID.FindString(text); id != "" {
		t.Errorf("error contains what looks like a key id %q: %q", id, text)
	}
}

func TestOpenWithAnotherKeyExplainsInBirdcagesTerms(t *testing.T) {
	keyA, keyB := testKey('a'), testKey('b')
	for _, name := range allStores {
		t.Run("only "+name+" sealed under another key", func(t *testing.T) {
			database := sealedUnder(t, keyA)
			otherKeyStore(t, database, keyB, name)
			before := docRows(t, database)

			logger, _ := newLogCapture()
			svc, err := auth.Open(context.Background(), database, auth.Config{Key: keyA}, logger)
			if err == nil {
				svc.Close()
				t.Fatal("auth.Open = nil error, want a refusal")
			}
			if !errors.Is(err, persist.ErrUnknownKey) {
				t.Errorf("error %v does not match persist.ErrUnknownKey", err)
			}
			wantWrongKeyMessage(t, err, keyA, keyB)
			sameRows(t, "auth.Open", before, docRows(t, database))
		})
	}
}

func TestOpenAndAccountCountWithAWholeDatabaseSealedUnderAnotherKey(t *testing.T) {
	keyA, keyB := testKey('a'), testKey('b')
	database := sealedUnder(t, keyA)
	before := docRows(t, database)

	logger, _ := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{Key: keyB}, logger)
	if err == nil {
		svc.Close()
		t.Fatal("auth.Open with another key = nil error, want a refusal")
	}
	if !errors.Is(err, persist.ErrUnknownKey) {
		t.Errorf("Open error %v does not match persist.ErrUnknownKey", err)
	}
	wantWrongKeyMessage(t, err, keyA, keyB)

	_, err = auth.AccountCount(context.Background(), database, keyB)
	if err == nil {
		t.Fatal("auth.AccountCount with another key = nil error, want a refusal")
	}
	if !errors.Is(err, persist.ErrUnknownKey) {
		t.Errorf("AccountCount error %v does not match persist.ErrUnknownKey", err)
	}
	wantWrongKeyMessage(t, err, keyA, keyB)

	sameRows(t, "wrong-key Open and AccountCount", before, docRows(t, database))
}

// Regression: the right key opens and counts as before, and writes nothing
// once the documents are current.
func TestRightKeyStillOpensAndCounts(t *testing.T) {
	keyA := testKey('a')
	database := sealedUnder(t, keyA)
	before := docRows(t, database)
	if n, err := auth.AccountCount(context.Background(), database, keyA); err != nil || n != 1 {
		t.Errorf("AccountCount with the right key = %d, %v; want 1, nil", n, err)
	}
	if _, err := openAndClose(t, database, keyA); err != nil {
		t.Errorf("auth.Open with the right key: %v", err)
	}
	sameRows(t, "right key", before, docRows(t, database))
}

// Regression: failures that are not an unknown key keep today's text, with
// gauntlet's own advice and none of the wrong-key wording.
func TestOtherOpenFailuresKeepTodaysText(t *testing.T) {
	keyA := testKey('a')
	tests := []struct {
		name   string
		break_ func(t *testing.T, database *db.DB)
	}{
		{"a version 1 document under another key", func(t *testing.T, database *db.DB) {
			plain := plainOf(t, database, keyA, "accounts")
			row := handSealV1(t, testKey('b'), "accounts", plain)
			if _, err := database.ExecContext(context.Background(), `UPDATE auth_documents SET payload = ? WHERE name = 'accounts'`, row); err != nil {
				t.Fatal(err)
			}
		}},
		{"a document that is not sealed", func(t *testing.T, database *db.DB) {
			if _, err := database.ExecContext(context.Background(), `UPDATE auth_documents SET payload = ? WHERE name = 'accounts'`, []byte(`{"users":[]}`)); err != nil {
				t.Fatal(err)
			}
		}},
		{"a damaged sealed document", func(t *testing.T, database *db.DB) {
			p := append([]byte(nil), docRows(t, database)["accounts"]...)
			// Flip a character inside the base64 body, near its end: the
			// key id near the front stays intact.
			i := len(p) - 8
			if p[i] == 'A' {
				p[i] = 'B'
			} else {
				p[i] = 'A'
			}
			if _, err := database.ExecContext(context.Background(), `UPDATE auth_documents SET payload = ? WHERE name = 'accounts'`, p); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			database := sealedUnder(t, keyA)
			tc.break_(t, database)
			before := docRows(t, database)

			_, err := auth.AccountCount(context.Background(), database, keyA)
			if err == nil {
				t.Fatal("AccountCount = nil error, want a failure")
			}
			if errors.Is(err, persist.ErrUnknownKey) {
				t.Skipf("this damage reads as an unknown key: %v", err)
			}
			low := strings.ToLower(err.Error())
			if !strings.Contains(low, "auth: open accounts") {
				t.Errorf("error lost its prefix: %q", err)
			}
			if strings.Contains(low, "different key") || strings.Contains(low, "original key") {
				t.Errorf("error uses the wrong-key wording: %q", err)
			}
			if !strings.Contains(low, "refusing to start") {
				t.Errorf("error lost gauntlet's own text (\"refusing to start\"): %q", err)
			}
			sameRows(t, tc.name, before, docRows(t, database))
		})
	}
}

// #350: a store sealed under another key in the current format stops
// start-up with persist.ErrUnknownKey before any store is rewritten, so the
// other stores, still in version 1 under the configured key, stay byte for
// byte as they were. With the right key for all three, they are re-sealed.
func TestUnknownKeyStoreLeavesVersion1StoresUntouched(t *testing.T) {
	for _, bad := range allStores {
		t.Run(bad, func(t *testing.T) {
			database := openDatabase(t)
			key, other := testKey('y'), testKey('z')
			seedV1Stores(t, database, key)
			otherKeyStore(t, database, other, bad)
			before := docRows(t, database)

			capture, err := openAndClose(t, database, key)
			if !errors.Is(err, persist.ErrUnknownKey) {
				t.Fatalf("auth.Open with the %s store sealed under another key: error = %v, want persist.ErrUnknownKey", bad, err)
			}
			if codes := capture.setupCodes(); len(codes) != 0 {
				t.Errorf("setup codes logged by a refused start = %v, want none", codes)
			}
			sameRows(t, "refused start, "+bad+" under another key", before, docRows(t, database))
			for _, s := range allStores {
				if s != bad {
					if v := storedVersion(t, database, s); v != 1 {
						t.Errorf("the %s document is envelope version %d, want it left at 1", s, v)
					}
				}
			}
		})
	}
}

func TestRightKeyForAllStoresResealsVersion1(t *testing.T) {
	database := openDatabase(t)
	key := testKey('y')
	seedV1Stores(t, database, key)
	if _, err := openAndClose(t, database, key); err != nil {
		t.Fatalf("auth.Open with the right key: %v", err)
	}
	for _, s := range allStores {
		if v := storedVersion(t, database, s); v != 2 {
			t.Errorf("the %s document is envelope version %d, want 2", s, v)
		}
	}
}
