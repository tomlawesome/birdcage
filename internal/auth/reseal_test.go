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
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #313 step 2: birdcage refuses a gauntlet-sealed store (accounts,
// tokens, signins) whose document is a version 1 envelope, and writes
// nothing when it does. Only auth.ResealOld, which `birdcage auth reseal`
// runs, rewrites one. These tests drive auth.Open, the start-up path that
// opens the stores, auth.AccountCount, auth.CheckSeals and auth.ResealOld,
// and read the auth_documents rows directly. Version 1 documents are made
// by hand, as gauntlet's own tests do (handSealV1 in
// persist/seal_v2_test.go); gauntlet only ever writes version 2.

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

// seedV2Stores writes real accounts, tokens and signins documents with
// invented data, as version 2 envelopes under key, the way gauntlet writes
// them. only limits which stores are seeded; empty means all three.
func seedV2Stores(t *testing.T, database *db.DB, key []byte, only ...string) {
	t.Helper()
	want := func(s string) bool { return len(only) == 0 || slices.Contains(only, s) }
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
}

// putBackV1 rewrites the named store's row as a version 1 envelope under
// key, holding the data the row holds now (which must open under key).
func putBackV1(t *testing.T, database *db.DB, key []byte, name string) {
	t.Helper()
	setRow(t, database, name, handSealV1(t, key, name, plainOf(t, database, key, name)))
	if v := storedVersion(t, database, name); v != 1 {
		t.Fatalf("seeded %s is envelope version %d, want 1", name, v)
	}
}

func setRow(t *testing.T, database *db.DB, name string, payload []byte) {
	t.Helper()
	if _, err := database.ExecContext(context.Background(), `UPDATE auth_documents SET payload = ? WHERE name = ?`, payload, name); err != nil {
		t.Fatalf("write the %s row: %v", name, err)
	}
}

// seedV1Stores is seedV2Stores with every seeded row then rewritten as a
// version 1 envelope under key.
func seedV1Stores(t *testing.T, database *db.DB, key []byte, only ...string) {
	t.Helper()
	seedV2Stores(t, database, key, only...)
	for _, name := range allStores {
		if len(only) == 0 || slices.Contains(only, name) {
			putBackV1(t, database, key, name)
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

// The two texts of the old-format refusal, word for word from the #313
// ruling, section 2.4. stores is the old store names joined by ", ".
func oldSealText(stores string) string {
	return "the stored sign-in data (" + stores + ") is in the old sealed format, which this release refuses; nothing was changed. " +
		"If you have just upgraded from a release before 0.2.1, or you put back a backup made by one, " +
		"stop birdcage and run `birdcage auth reseal` once, then start again. " +
		"If you did neither, someone else has put an old copy back: do not run it, " +
		"restore the whole database from your newest backup, and check who can write to the database. " +
		"See \"Sign-in data in the old format\" in docs/configuration.md"
}

func oldSealMixedText(stores string) string {
	return "the stored sign-in data (" + stores + ") is in the old sealed format, which this release refuses; nothing was changed. " +
		"The rest is already in the current format, so release 0.2.1 or later has rewritten this database before: " +
		"either a rewrite was interrupted, or an old copy has been put back since. " +
		"Run `birdcage auth reseal` only if you put that copy back yourself or a rewrite was interrupted. " +
		"Otherwise do not run it: restore the whole database from your newest backup, " +
		"and check who can write to the database. " +
		"See \"Sign-in data in the old format\" in docs/configuration.md"
}

// wantOldSeal checks an error against the exact old-format text and the
// gauntlet error it must still match.
func wantOldSeal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatal("error = nil, want the old-format refusal")
	}
	if !errors.Is(err, persist.ErrSealTooOld) {
		t.Errorf("error does not match persist.ErrSealTooOld: %v", err)
	}
	if err.Error() != want {
		t.Errorf("error text:\n got %q\nwant %q", err.Error(), want)
	}
}

// dbState is everything a refusal must leave alone: every auth_documents
// payload, and the number of settings and audit rows.
type dbState struct {
	docs             map[string][]byte
	settings, audits int
}

func stateOf(t *testing.T, database *db.DB) dbState {
	t.Helper()
	s := dbState{docs: docRows(t, database)}
	if err := database.QueryRow(`SELECT COUNT(*) FROM settings`).Scan(&s.settings); err != nil {
		t.Fatalf("count settings: %v", err)
	}
	if err := database.QueryRow(`SELECT COUNT(*) FROM audit_log`).Scan(&s.audits); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	return s
}

func wantUntouched(t *testing.T, what string, before dbState, database *db.DB) {
	t.Helper()
	after := stateOf(t, database)
	sameRows(t, what, before.docs, after.docs)
	if after.settings != before.settings {
		t.Errorf("%s: settings rows = %d, was %d", what, after.settings, before.settings)
	}
	if after.audits != before.audits {
		t.Errorf("%s: audit rows = %d, was %d", what, after.audits, before.audits)
	}
}

// wantQuietRefusal checks a refused start's log: no setup code, and no
// store reported as re-sealed.
func wantQuietRefusal(t *testing.T, capture *logCapture) {
	t.Helper()
	if codes := capture.setupCodes(); len(codes) != 0 {
		t.Errorf("setup codes logged by a refused start = %v, want none", codes)
	}
	if got := resealedStores(capture); len(got) != 0 {
		t.Errorf("a refused start reported re-sealing %v, want none; log:\n%s", got, strings.Join(capture.all(), "\n"))
	}
}

// T1: a start over version 1 stores is refused, names all three, and
// writes nothing.
func TestStartUpRefusesVersion1Stores(t *testing.T) {
	database := openDatabase(t)
	key := testKey('v')
	seedV1Stores(t, database, key)
	before := stateOf(t, database)

	capture, err := openAndClose(t, database, key)
	wantUntouched(t, "refused start", before, database)
	wantQuietRefusal(t, capture)
	wantOldSeal(t, err, "auth: "+oldSealText("accounts, tokens, signins"))
	for _, banned := range []string{"Reseal", "floor", "already in the current format"} {
		if strings.Contains(err.Error(), banned) {
			t.Errorf("error contains %q: %q", banned, err)
		}
	}
}

// T2: one old copy put back over a database already in version 2 is
// refused, and the error names only that store and says the rest is
// current.
func TestStartUpRefusesOneOldCopyPutBack(t *testing.T) {
	for _, old := range allStores {
		t.Run(old, func(t *testing.T) {
			key := testKey('v')
			database := sealedUnder(t, key)
			if _, err := openAndClose(t, database, key); err != nil {
				t.Fatalf("normal start: %v", err)
			}
			putBackV1(t, database, key, old)
			before := stateOf(t, database)

			capture, err := openAndClose(t, database, key)
			wantUntouched(t, "refused start", before, database)
			wantQuietRefusal(t, capture)
			wantOldSeal(t, err, "auth: "+oldSealMixedText(old))
		})
	}
}

// T5: a start over stores already in version 2 rewrites and reports
// nothing, the first time or the second.
func TestStartUpTwiceOverCurrentStoresRewritesNothing(t *testing.T) {
	key := testKey('w')
	database := sealedUnder(t, key)
	for _, start := range []string{"first start", "second start"} {
		before := docRows(t, database)
		capture, err := openAndClose(t, database, key)
		if err != nil {
			t.Fatalf("%s: %v", start, err)
		}
		if got := resealedStores(capture); len(got) != 0 {
			t.Errorf("%s reported re-sealing %v, want none; log:\n%s", start, got, strings.Join(capture.all(), "\n"))
		}
		sameRows(t, start, before, docRows(t, database))
	}
}

// T3: a store never written is neither old nor current, so with only
// accounts stored the error names accounts alone and is not the mixed one.
func TestStartUpDoesNotNameStoresNeverWritten(t *testing.T) {
	database := openDatabase(t)
	key := testKey('x')
	seedV1Stores(t, database, key, "accounts")
	before := stateOf(t, database)

	capture, err := openAndClose(t, database, key)
	wantUntouched(t, "refused start", before, database)
	wantQuietRefusal(t, capture)
	wantOldSeal(t, err, "auth: "+oldSealText("accounts"))
}

// T4: an empty database starts as before: the setup code is held until
// ReleaseCodes, and nothing is reported as re-sealed.
func TestStartUpOverAnEmptyDatabaseHoldsTheSetupCode(t *testing.T) {
	database := openDatabase(t)
	logger, capture := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{Key: testKey('x')}, logger)
	if err != nil {
		t.Fatalf("auth.Open over an empty database: %v", err)
	}
	defer svc.Close()
	if codes := capture.setupCodes(); len(codes) != 0 {
		t.Errorf("setup codes before ReleaseCodes = %v, want none", codes)
	}
	svc.ReleaseCodes()
	if codes := capture.setupCodes(); len(codes) != 1 {
		t.Errorf("setup codes after ReleaseCodes = %v, want exactly one", codes)
	}
	if got := resealedStores(capture); len(got) != 0 {
		t.Errorf("start over an empty database reported re-sealing %v", got)
	}
}

// A version 1 document under another key is refused for its format, before
// the key is tried, so a start reports it like any other old store.
func TestStartUpRefusesAVersion1StoreUnderAnotherKeyAsOld(t *testing.T) {
	for _, bad := range allStores {
		t.Run(bad, func(t *testing.T) {
			database := openDatabase(t)
			key, other := testKey('y'), testKey('z')
			seedV1Stores(t, database, key)
			setRow(t, database, bad, handSealV1(t, other, bad, plainOf(t, database, key, bad)))
			before := stateOf(t, database)

			capture, err := openAndClose(t, database, key)
			wantUntouched(t, "refused start", before, database)
			wantQuietRefusal(t, capture)
			wantOldSeal(t, err, "auth: "+oldSealText("accounts, tokens, signins"))
		})
	}
}

// T6: AccountCount opens accounts a second time (restore.go). It refuses a
// version 1 document too, under the right key or another, names only
// accounts, and writes nothing.
func TestAccountCountRefusesVersion1Accounts(t *testing.T) {
	key := testKey('q')
	for name, seed := range map[string]func(*testing.T, *db.DB){
		"only accounts written": func(t *testing.T, d *db.DB) { seedV1Stores(t, d, key, "accounts") },
		"other stores current": func(t *testing.T, d *db.DB) {
			seedV2Stores(t, d, key)
			putBackV1(t, d, key, "accounts")
		},
		"sealed under another key": func(t *testing.T, d *db.DB) {
			seedV2Stores(t, d, key, "accounts")
			setRow(t, d, "accounts", handSealV1(t, testKey('b'), "accounts", plainOf(t, d, key, "accounts")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			database := openDatabase(t)
			seed(t, database)
			before := stateOf(t, database)
			_, err := auth.AccountCount(context.Background(), database, key)
			wantUntouched(t, "AccountCount", before, database)
			wantOldSeal(t, err, "auth: open accounts: "+oldSealText("accounts"))
		})
	}
}

// wantReport compares a SealReport's lists, in order; nil and empty are the
// same.
func wantReport(t *testing.T, got auth.SealReport, old, current []string) {
	t.Helper()
	if !slices.Equal(got.Old, old) {
		t.Errorf("CheckSeals Old = %q, want %q", got.Old, old)
	}
	if !slices.Equal(got.Current, current) {
		t.Errorf("CheckSeals Current = %q, want %q", got.Current, current)
	}
}

// T7: CheckSeals lists old and current stores in order and writes nothing;
// a store never written is in neither list.
func TestCheckSealsListsOldAndCurrentStores(t *testing.T) {
	key := testKey('c')
	for _, tc := range []struct {
		name         string
		seed         func(*testing.T, *db.DB)
		old, current []string
	}{
		{"all old", func(t *testing.T, d *db.DB) { seedV1Stores(t, d, key) }, allStores, nil},
		{"all current", func(t *testing.T, d *db.DB) { seedV2Stores(t, d, key) }, nil, allStores},
		{"tokens put back", func(t *testing.T, d *db.DB) {
			seedV2Stores(t, d, key)
			putBackV1(t, d, key, "tokens")
		}, []string{"tokens"}, []string{"accounts", "signins"}},
		{"only accounts written", func(t *testing.T, d *db.DB) { seedV1Stores(t, d, key, "accounts") }, []string{"accounts"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := openDatabase(t)
			tc.seed(t, database)
			before := stateOf(t, database)
			got, err := auth.CheckSeals(context.Background(), database, key)
			if err != nil {
				t.Fatalf("CheckSeals: %v", err)
			}
			wantReport(t, got, tc.old, tc.current)
			wantUntouched(t, "CheckSeals", before, database)
		})
	}
}

// T8: ResealOld rewrites every old store in version 2 with the same data,
// after which birdcage starts and counts the account; a second run rewrites
// nothing.
func TestResealOldRewritesVersion1StoresOnce(t *testing.T) {
	ctx := context.Background()
	database := openDatabase(t)
	key := testKey('v')
	seedV1Stores(t, database, key)
	plain := map[string][]byte{}
	for _, s := range allStores {
		plain[s] = plainOf(t, database, key, s)
	}

	names, err := auth.ResealOld(ctx, database, key)
	if err != nil {
		t.Fatalf("ResealOld: %v", err)
	}
	if !slices.Equal(names, allStores) {
		t.Errorf("ResealOld = %q, want %q", names, allStores)
	}
	for _, s := range allStores {
		if v := storedVersion(t, database, s); v != 2 {
			t.Errorf("store %s is envelope version %d after ResealOld, want 2", s, v)
		}
		if !bytes.Equal(plainOf(t, database, key, s), plain[s]) {
			t.Errorf("the %s document's data changed in the re-seal", s)
		}
	}

	if _, err := openAndClose(t, database, key); err != nil {
		t.Errorf("auth.Open after ResealOld: %v", err)
	}
	if n, err := auth.AccountCount(ctx, database, key); err != nil || n != 1 {
		t.Errorf("AccountCount after ResealOld = %d, %v; want 1, nil", n, err)
	}

	before := stateOf(t, database)
	names, err = auth.ResealOld(ctx, database, key)
	if err != nil || len(names) != 0 {
		t.Errorf("second ResealOld = %q, %v; want none, nil", names, err)
	}
	wantUntouched(t, "second ResealOld", before, database)
}

// checkAndReseal runs both new functions as the same kind of call.
var checkAndReseal = map[string]func(context.Context, *db.DB, []byte) error{
	"CheckSeals": func(ctx context.Context, d *db.DB, key []byte) error {
		_, err := auth.CheckSeals(ctx, d, key)
		return err
	},
	"ResealOld": func(ctx context.Context, d *db.DB, key []byte) error {
		_, err := auth.ResealOld(ctx, d, key)
		return err
	},
}

// T9: one old store under another key stops both functions, and none of the
// three rows is rewritten.
func TestCheckSealsAndResealOldRefuseAnOldStoreUnderAnotherKey(t *testing.T) {
	key, other := testKey('y'), testKey('z')
	for call, run := range checkAndReseal {
		for _, bad := range allStores {
			t.Run(call+" "+bad, func(t *testing.T) {
				database := openDatabase(t)
				seedV1Stores(t, database, key)
				setRow(t, database, bad, handSealV1(t, other, bad, plainOf(t, database, key, bad)))
				before := stateOf(t, database)
				err := run(context.Background(), database, key)
				if err == nil {
					t.Errorf("%s with the %s store under another key = nil error, want a refusal", call, bad)
				} else if !strings.Contains(err.Error(), "did not decrypt") {
					t.Errorf("%s error does not say the store \"did not decrypt\": %q", call, err)
				}
				wantUntouched(t, call, before, database)
			})
		}
	}
}

// A current store under another key gives both functions the wrong-key
// wording Open gives, and the old stores beside it stay as they were.
func TestCheckSealsAndResealOldExplainACurrentStoreUnderAnotherKey(t *testing.T) {
	key, other := testKey('y'), testKey('z')
	for call, run := range checkAndReseal {
		t.Run(call, func(t *testing.T) {
			database := openDatabase(t)
			seedV1Stores(t, database, key)
			otherKeyStore(t, database, other, "signins")
			before := stateOf(t, database)
			err := run(context.Background(), database, key)
			wantUntouched(t, call, before, database)
			if !errors.Is(err, persist.ErrUnknownKey) {
				t.Errorf("%s error = %v, want persist.ErrUnknownKey", call, err)
			}
			wantWrongKeyMessage(t, err, key, other)
		})
	}
}

// T11: a key under the minimum length is refused with AccountCount's text.
// The closed database shows nothing is read first: a read there would give
// a database error instead.
func TestCheckSealsAndResealOldRefuseAShortKey(t *testing.T) {
	key := testKey('s')
	short := key[:persist.MinKeyBytes-1]
	want := fmt.Sprintf("auth: the sign-in key is %d bytes; it must be at least %d (BIRDCAGE_AUTH_KEY_FILE)", len(short), persist.MinKeyBytes)
	for call, run := range checkAndReseal {
		t.Run(call, func(t *testing.T) {
			database := openDatabase(t)
			seedV1Stores(t, database, key)
			before := stateOf(t, database)
			if err := run(context.Background(), database, short); err == nil || err.Error() != want {
				t.Errorf("%s with a short key = %v, want %q", call, err, want)
			}
			wantUntouched(t, call, before, database)

			closed := openDatabase(t)
			if err := closed.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			if err := run(context.Background(), closed, short); err == nil || err.Error() != want {
				t.Errorf("%s with a short key over a closed database = %v, want %q", call, err, want)
			}
		})
	}
}
