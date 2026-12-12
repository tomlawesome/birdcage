package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #313: only the server start re-seals the sign-in stores. The
// read-only paths that open the accounts store (`birdcage auth reset` and
// the restore guard, through auth.AccountCount) must leave a version 1
// document as it is.

// accountsAsVersion1 rewrites the accounts row as a version 1 envelope under
// key, built by hand as gauntlet's own tests do (gauntlet v0.4.10 only
// writes version 2), and returns the stored bytes.
func accountsAsVersion1(t *testing.T, database *db.DB, key []byte) []byte {
	t.Helper()
	ctx := context.Background()
	b, err := persist.Encrypt(authstore.NewBackend(database, "accounts"), key, persist.EncryptOptions{Label: "accounts"})
	if err != nil {
		t.Fatalf("persist.Encrypt: %v", err)
	}
	snap, err := b.Load(ctx)
	if err != nil || !snap.Exists {
		t.Fatalf("load accounts: exists=%v err=%v", snap.Exists, err)
	}
	salt, nonce := make([]byte, 16), make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	derived, err := hkdf.Key(sha256.New, key, salt, "mikroview/state-store/v1/", 32)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(derived)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	env := append([]byte("MVS1"), 0x01)
	env = append(env, salt...)
	env = append(env, nonce...)
	env = gcm.Seal(env, nonce, snap.Payload, []byte("accounts"))
	row, err := json.Marshal(map[string]string{"sealed": base64.StdEncoding.EncodeToString(env)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE auth_documents SET payload = ? WHERE name = 'accounts'`, row); err != nil {
		t.Fatalf("write version 1 accounts: %v", err)
	}
	return row
}

func storedAccountsRow(t *testing.T, database *db.DB) []byte {
	t.Helper()
	var p []byte
	if err := database.QueryRowContext(context.Background(), `SELECT payload FROM auth_documents WHERE name = 'accounts'`).Scan(&p); err != nil {
		t.Fatalf("read accounts row: %v", err)
	}
	return p
}

func TestAuthResetLeavesVersion1AccountsAlone(t *testing.T) {
	e := newAuthResetEnv(t)
	var want []byte
	e.seed(t, func(d *db.DB) {
		seedUsed(t, d)
		seedAccount(t, d)
		want = accountsAsVersion1(t, d, authTestKey())
	})

	code, out := runAuthReset(t, "reset\n")
	if code == 0 {
		t.Fatalf("exit = 0 with an account present, want non-zero; output %q", out)
	}
	e.seed(t, func(d *db.DB) {
		if got := storedAccountsRow(t, d); string(got) != string(want) {
			t.Error("`birdcage auth reset` rewrote the accounts document; it must only read")
		}
	})
}

func TestRestoreGuardLeavesVersion1AccountsAlone(t *testing.T) {
	database := openTestDB(t)
	seedAccount(t, database)
	want := accountsAsVersion1(t, database, authTestKey())

	if err := checkStartupAuthContinuity(context.Background(), authCfg(), database, discardLog()); err != nil {
		t.Fatalf("checkStartupAuthContinuity over version 1 accounts = %v, want nil (the account is counted)", err)
	}
	if got := storedAccountsRow(t, database); string(got) != string(want) {
		t.Error("the restore guard rewrote the accounts document; it must only read")
	}
}
