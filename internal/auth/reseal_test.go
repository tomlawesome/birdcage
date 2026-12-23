package auth_test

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
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #313 step 1: at start-up birdcage calls Reseal on every
// gauntlet-sealed store (accounts, tokens, signins), so each stored document
// is rewritten as a version 2 envelope. These tests drive auth.Open, the
// start-up path that opens the stores, and read the auth_documents rows
// directly. Version 1 documents are made by hand, as gauntlet's own tests
// do (handSealV1 in persist/seal_v2_test.go); gauntlet v0.4.10 only ever
// writes version 2.
//
// The seam these tests assume: auth.Open does the re-seal, logs one line
// per rewritten store through the logger it is given (the line contains
// "re-seal" or "resealed", case-insensitive, and the store's name), and
// returns an error, with no setup code released, when a re-seal fails.

var allStores = []string{"accounts", "tokens", "signins"}

const (
	resealTokenName = "invented-ingest-token"
	resealSignInUA  = "invented-browser/1.0"
)

var resealLine = regexp.MustCompile(`(?i)re-?seal`)

// resealedStores returns the stores a log reports as re-sealed: a line
// matching resealLine that names the store.
func resealedStores(c *logCapture) map[string]bool {
	got := map[string]bool{}
	for _, line := range c.all() {
		if !resealLine.MatchString(line) {
			continue
		}
		for _, s := range allStores {
			if strings.Contains(strings.ToLower(line), s) {
				got[s] = true
			}
		}
	}
	return got
}

func handGCM(t *testing.T, key, salt []byte, info string) cipher.AEAD {
	t.Helper()
	derived, err := hkdf.Key(sha256.New, key, salt, info, 32)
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
	return gcm
}

// handSealV1 builds the version 1 envelope by hand, in the text form
// persist.Encrypt stores: {"sealed": base64("MVS1" 0x01 salt(16) nonce(12)
// ciphertext+tag)}, with the label as associated data.
func handSealV1(t *testing.T, key []byte, label string, plaintext []byte) []byte {
	t.Helper()
	salt, nonce := make([]byte, 16), make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	env := append([]byte("MVS1"), 0x01)
	env = append(env, salt...)
	env = append(env, nonce...)
	env = handGCM(t, key, salt, "mikroview/state-store/v1/").Seal(env, nonce, plaintext, []byte(label))
	out, err := json.Marshal(map[string]string{"sealed": base64.StdEncoding.EncodeToString(env)})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sealedBackend(t *testing.T, database *db.DB, key []byte, name string) persist.Backend {
	t.Helper()
	b, err := persist.Encrypt(authstore.NewBackend(database, name), key, persist.EncryptOptions{Label: name})
	if err != nil {
		t.Fatalf("persist.Encrypt %s: %v", name, err)
	}
	return b
}

// storedVersion reads the envelope version byte of a store's row: byte 4
// of the binary envelope ("MVS1" then the version), which the row holds
// base64-encoded in the {"sealed": ...} text form. It returns 0 when there
// is no row.
func storedVersion(t *testing.T, database *db.DB, name string) int {
	t.Helper()
	var payload []byte
	err := database.QueryRowContext(context.Background(), `SELECT payload FROM auth_documents WHERE name = ?`, name).Scan(&payload)
	if err != nil {
		return 0
	}
	var text struct {
		Sealed []byte `json:"sealed"`
	}
	env := payload
	if err := json.Unmarshal(payload, &text); err == nil && text.Sealed != nil {
		env = text.Sealed
	}
	if len(env) < 5 || string(env[:4]) != "MVS1" {
		t.Fatalf("auth document %q is not a sealed envelope: %.20q", name, payload)
	}
	return int(env[4])
}

// plainOf opens a store's current document under key.
func plainOf(t *testing.T, database *db.DB, key []byte, name string) []byte {
	t.Helper()
	snap, err := sealedBackend(t, database, key, name).Load(context.Background())
	if err != nil || !snap.Exists {
		t.Fatalf("load %s: exists=%v err=%v", name, snap.Exists, err)
	}
	return snap.Payload
}

// seedStores writes real accounts, tokens and signins documents (version 2,
// as gauntlet writes them) with invented data, then rewrites every row as a
// version 1 envelope under key. only limits which stores are seeded; empty
// means all three.
func seedV1Stores(t *testing.T, database *db.DB, key []byte, only ...string) {
	t.Helper()
	ctx := context.Background()
	want := func(s string) bool {
		if len(only) == 0 {
			return true
		}
		for _, o := range only {
			if o == s {
				return true
			}
		}
		return false
	}
	now := time.Now().UTC()
	quiet := slog.New(slog.DiscardHandler)

	users, err := gauntlet.OpenStore(sealedBackend(t, database, key, "accounts"), gauntlet.Options{
		Log: quiet, ProductName: "birdcage",
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		t.Fatalf("open accounts: %v", err)
	}
	user, err := users.Register(testAdminName, testAdminPassword, now)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if want("tokens") {
		tokens, err := gauntlet.OpenTokenStore(sealedBackend(t, database, key, "tokens"), gauntlet.TokenOptions{
			Log: quiet, Kinds: []gauntlet.TokenKind{gauntlet.TokenKindAPI},
		})
		if err != nil {
			t.Fatalf("open tokens: %v", err)
		}
		if _, _, err := tokens.Create(resealTokenName, gauntlet.TokenKindAPI, "", user, now); err != nil {
			t.Fatalf("create token: %v", err)
		}
	}
	if want("signins") {
		history, err := gauntlet.OpenSignInHistory(sealedBackend(t, database, key, "signins"), gauntlet.SignInHistoryOptions{Log: quiet})
		if err != nil {
			t.Fatalf("open sign-in history: %v", err)
		}
		history.Record(gauntlet.SignInEvent{
			UserID: user.ID, Username: testAdminName, Outcome: gauntlet.SignInSuccess, Method: gauntlet.SignInMethodPassword,
			Client: gauntlet.SessionClient{Address: "192.0.2.7", UserAgent: resealSignInUA},
		}, now)
		if err := history.Close(); err != nil {
			t.Fatalf("close sign-in history: %v", err)
		}
	}

	for _, name := range allStores {
		if !want(name) {
			continue
		}
		plain := plainOf(t, database, key, name)
		if _, err := database.ExecContext(ctx, `UPDATE auth_documents SET payload = ? WHERE name = ?`, handSealV1(t, key, name, plain), name); err != nil {
			t.Fatalf("write v1 %s: %v", name, err)
		}
		if v := storedVersion(t, database, name); v != 1 {
			t.Fatalf("seeded %s is envelope version %d, want 1", name, v)
		}
	}
}

func openAndClose(t *testing.T, database *db.DB, key []byte) (*logCapture, error) {
	t.Helper()
	logger, capture := newLogCapture()
	ctx, cancel := context.WithTimeout(context.Background(), testStepLimit)
	defer cancel()
	svc, err := auth.Open(ctx, database, auth.Config{Key: key}, logger)
	if err != nil {
		return capture, err
	}
	svc.ReleaseCodes()
	svc.Close()
	return capture, nil
}

// Done when (#313): a start from version 1 stores finds every one in
// version 2, still holding the same data.
func TestStartUpResealsVersion1StoresToVersion2(t *testing.T) {
	database := openDatabase(t)
	key := testKey('v')
	seedV1Stores(t, database, key)
	before := map[string][]byte{}
	for _, s := range allStores {
		before[s] = plainOf(t, database, key, s)
	}

	if _, err := openAndClose(t, database, key); err != nil {
		t.Fatalf("auth.Open over version 1 stores: %v", err)
	}

	for _, s := range allStores {
		if v := storedVersion(t, database, s); v != 2 {
			t.Errorf("store %s is envelope version %d after start-up, want 2", s, v)
		}
	}
	after := map[string][]byte{}
	for _, s := range allStores {
		after[s] = plainOf(t, database, key, s)
	}
	if !bytes.Contains(after["accounts"], []byte(testAdminName)) {
		t.Errorf("accounts document lost the admin %q after the re-seal", testAdminName)
	}
	if !bytes.Contains(after["tokens"], []byte(resealTokenName)) {
		t.Errorf("tokens document lost %q after the re-seal", resealTokenName)
	}
	if !bytes.Contains(after["signins"], []byte(resealSignInUA)) {
		t.Errorf("signins document lost the recorded sign-in after the re-seal")
	}
	if n, err := auth.AccountCount(context.Background(), database, key); err != nil || n != 1 {
		t.Errorf("AccountCount after the re-seal = %d, %v; want 1, nil", n, err)
	}
}

// The log says which stores were rewritten, and a second start-up, with
// every store already in version 2, rewrites and reports nothing.
func TestStartUpLogsResealedStoresAndSecondStartRewritesNothing(t *testing.T) {
	database := openDatabase(t)
	key := testKey('w')
	seedV1Stores(t, database, key)

	first, err := openAndClose(t, database, key)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	got := resealedStores(first)
	for _, s := range allStores {
		if !got[s] {
			t.Errorf("first start: no re-seal log line names store %q; log:\n%s", s, strings.Join(first.all(), "\n"))
		}
	}

	var rowsBefore = map[string][]byte{}
	for _, s := range allStores {
		var p []byte
		if err := database.QueryRowContext(context.Background(), `SELECT payload FROM auth_documents WHERE name = ?`, s).Scan(&p); err != nil {
			t.Fatalf("read %s: %v", s, err)
		}
		rowsBefore[s] = p
	}
	second, err := openAndClose(t, database, key)
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	if got := resealedStores(second); len(got) != 0 {
		t.Errorf("second start reported re-sealing %v, want none; log:\n%s", got, strings.Join(second.all(), "\n"))
	}
	for _, s := range allStores {
		var p []byte
		if err := database.QueryRowContext(context.Background(), `SELECT payload FROM auth_documents WHERE name = ?`, s).Scan(&p); err != nil {
			t.Fatalf("read %s: %v", s, err)
		}
		if !bytes.Equal(p, rowsBefore[s]) {
			t.Errorf("second start rewrote the %s document, want it left as it was", s)
		}
	}
}

// A store never written is not reported as rewritten, and only the stores
// that were in version 1 are named.
func TestStartUpDoesNotReportStoresNeverWritten(t *testing.T) {
	database := openDatabase(t)
	key := testKey('x')
	seedV1Stores(t, database, key, "accounts")

	capture, err := openAndClose(t, database, key)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got := resealedStores(capture)
	if !got["accounts"] {
		t.Errorf("accounts was in version 1 but no re-seal line names it; log:\n%s", strings.Join(capture.all(), "\n"))
	}
	if got["tokens"] || got["signins"] {
		t.Errorf("re-seal reported for a store never written: %v", got)
	}
	if v := storedVersion(t, database, "accounts"); v != 2 {
		t.Errorf("accounts is envelope version %d after start-up, want 2", v)
	}
}

// A document sealed under another key makes start-up fail and release no
// setup code. (The accounts store opening already refuses a wrong key, so
// this may hold before the change; it pins the behaviour for the re-seal
// path.) A version 1 document under another key in the signins store must
// fail too, and must not be left half-converted.
func TestStartUpFailsWhenAStoreIsSealedUnderAnotherKey(t *testing.T) {
	for _, bad := range allStores {
		t.Run(bad, func(t *testing.T) {
			database := openDatabase(t)
			key, other := testKey('y'), testKey('z')
			seedV1Stores(t, database, key)
			// Put the one store under a different key, in version 1.
			plain := plainOf(t, database, key, bad)
			if _, err := database.ExecContext(context.Background(), `UPDATE auth_documents SET payload = ? WHERE name = ?`, handSealV1(t, other, bad, plain), bad); err != nil {
				t.Fatalf("write %s under another key: %v", bad, err)
			}

			capture, err := openAndClose(t, database, key)
			if err == nil {
				t.Fatalf("auth.Open with the %s store sealed under another key: error = nil, want a refusal", bad)
			}
			if codes := capture.setupCodes(); len(codes) != 0 {
				t.Errorf("setup codes logged by a refused start = %v, want none", codes)
			}
			if v := storedVersion(t, database, bad); v != 1 {
				t.Errorf("the %s document is envelope version %d after the refused start, want it left at 1", bad, v)
			}
		})
	}
}

// restore.go opens accounts a second time (AccountCount); it only reads,
// so a version 1 document is counted and left in version 1.
func TestAccountCountReadsVersion1AccountsWithoutResealing(t *testing.T) {
	database := openDatabase(t)
	key := testKey('q')
	seedV1Stores(t, database, key, "accounts")

	if n, err := auth.AccountCount(context.Background(), database, key); err != nil || n != 1 {
		t.Fatalf("AccountCount over a version 1 accounts document = %d, %v; want 1, nil", n, err)
	}
	if v := storedVersion(t, database, "accounts"); v != 1 {
		t.Errorf("accounts is envelope version %d after AccountCount, want it left at 1 (read only)", v)
	}
}
