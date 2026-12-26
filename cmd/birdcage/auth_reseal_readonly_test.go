package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #313: only `birdcage auth reseal` re-seals the sign-in stores. The
// paths that only read them (`birdcage auth reset` and the restore guard,
// through auth.AccountCount) refuse a version 1 document and leave it as
// it is.

// storeAsVersion1 rewrites the named store's row as a version 1 envelope
// under key, built by hand as gauntlet's own tests do (gauntlet only writes
// version 2).
func storeAsVersion1(t *testing.T, database *db.DB, key []byte, name string) {
	t.Helper()
	ctx := context.Background()
	b, err := persist.Encrypt(authstore.NewBackend(database, name), key, persist.EncryptOptions{Label: name})
	if err != nil {
		t.Fatalf("persist.Encrypt: %v", err)
	}
	snap, err := b.Load(ctx)
	if err != nil || !snap.Exists {
		t.Fatalf("load %s: exists=%v err=%v", name, snap.Exists, err)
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
	env = gcm.Seal(env, nonce, snap.Payload, []byte(name))
	row, err := json.Marshal(map[string]string{"sealed": base64.StdEncoding.EncodeToString(env)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `UPDATE auth_documents SET payload = ? WHERE name = ?`, row, name); err != nil {
		t.Fatalf("write version 1 %s: %v", name, err)
	}
}

// T14: `auth reset` over version 1 accounts gives the old-format refusal
// before its prompt, even with `reset` waiting on stdin, and records
// nothing.
func TestAuthResetRefusesVersion1Accounts(t *testing.T) {
	e := newAuthResetEnv(t)
	var before authState
	e.seed(t, func(d *db.DB) {
		seedUsed(t, d)
		seedAccount(t, d)
		storeAsVersion1(t, d, authTestKey(), "accounts")
		before = authStateOf(t, d)
	})

	var stdout, stderr bytes.Buffer
	err := runAuth([]string{"reset"}, strings.NewReader("reset\n"), &stdout, &stderr)
	wantOldSealError(t, err, "auth: open accounts: "+oldSealText("accounts"))
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("auth reset printed before refusing: stdout %q, stderr %q", stdout.String(), stderr.String())
	}
	e.seed(t, func(d *db.DB) {
		wantAuthState(t, "auth reset", before, d)
		if acked, err := store.AccountsResetAcknowledged(context.Background(), d); err != nil || acked {
			t.Errorf("reset acknowledged = %v, %v; want false", acked, err)
		}
	})

	if r := runAuthCLI(t, "reset\n", "reset"); r.code != 1 {
		t.Errorf("birdcage auth reset exit = %d, want 1", r.code)
	}
}

// T13: the server start path over version 1 stores. The sign-in service and
// the restore guard both refuse; no marker is written and no code logged.
func TestServerStartRefusesVersion1Stores(t *testing.T) {
	database := openTestDB(t)
	seedOldStores(t, database)
	before := authStateOf(t, database)

	var logged bytes.Buffer
	svc, err := auth.Open(context.Background(), database, authCfg().auth, slog.New(slog.NewTextHandler(&logged, nil)))
	if err == nil {
		svc.ReleaseCodes()
		svc.Close()
		t.Error("auth.Open over version 1 stores = nil error, want a refusal")
	} else {
		wantOldSealError(t, err, "auth: "+oldSealText("accounts, tokens, signins"))
	}
	if authSetupCodeLine.MatchString(logged.String()) {
		t.Errorf("a refused start logged a setup code:\n%s", logged.String())
	}
	wantAuthState(t, "auth.Open", before, database)
}

func TestRestoreGuardRefusesVersion1Accounts(t *testing.T) {
	database := openTestDB(t)
	seedOldStores(t, database)
	before := authStateOf(t, database)

	err := checkStartupAuthContinuity(context.Background(), authCfg(), database, discardLog())
	if want := "auth: open accounts: " + oldSealText("accounts"); err == nil || err.Error() != want {
		t.Errorf("restore guard over version 1 accounts:\n got %v\nwant %s", err, want)
	}
	wantAuthState(t, "the restore guard", before, database)
	if h, err := store.ReadAccountHistory(context.Background(), database); err != nil || h.Initialised {
		t.Errorf("accounts-initialised marker = %v, %v; want not written", h.Initialised, err)
	}
}
