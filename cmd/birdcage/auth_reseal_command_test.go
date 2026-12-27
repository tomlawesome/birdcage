package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #313 step 2: `birdcage auth reseal` is the only way sign-in data in
// the old sealed format is accepted. Every text here is word for word from
// the #313 ruling, sections 2.4 and 2.6.

// oldSealText is the old-format refusal for stores (names joined by ", ")
// when none is current.
func oldSealText(stores string) string {
	return "the stored sign-in data (" + stores + ") is in the old sealed format, which this release refuses; nothing was changed. " +
		"If you have just upgraded from a release before 0.2.1, or you put back a backup made by one, " +
		"stop birdcage and run `birdcage auth reseal` once, then start again. " +
		"If you did neither, someone else has put an old copy back: do not run it, " +
		"restore the whole database from your newest backup, and check who can write to the database. " +
		"See \"Sign-in data in the old format\" in docs/configuration.md"
}

func wantOldSealError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Error("error = nil, want the old-format refusal")
		return
	}
	if !errors.Is(err, persist.ErrSealTooOld) {
		t.Errorf("error does not match persist.ErrSealTooOld: %v", err)
	}
	if err.Error() != want {
		t.Errorf("error text:\n got %q\nwant %q", err.Error(), want)
	}
}

// resealPrompt is what `auth reseal` prints before it waits. current is
// empty unless some store is already current.
func resealPrompt(old, current string) string {
	out := "Sign-in data in the old sealed format: " + old + ".\n"
	if current != "" {
		out += "Already in the current format: " + current + ". " +
			"Release 0.2.1 or later has rewritten this database before, " +
			"so either a rewrite was interrupted or an old copy has been put back since.\n"
	}
	return out +
		"Continue only if you have just upgraded from a release before 0.2.1, or you put back a backup made by one yourself.\n" +
		"If you did neither, stop: someone has put an old copy back, and continuing makes its accounts, passwords and API tokens the current ones.\n" +
		"Type reseal to continue: "
}

// authState is what a refused or declined command must leave alone: every
// auth_documents payload and settings value, and the audit row count.
type authState struct {
	docs, settings map[string]string
	audits         int
}

func authStateOf(t *testing.T, d *db.DB) authState {
	t.Helper()
	s := authState{docs: authDocRows(t, d), settings: map[string]string{}, audits: tableCount(t, d, "audit_log")}
	rows, err := d.QueryContext(context.Background(), `SELECT key, value FROM settings`)
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		s.settings[k] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return s
}

func wantAuthState(t *testing.T, what string, before authState, d *db.DB) {
	t.Helper()
	after := authStateOf(t, d)
	if !maps.Equal(after.docs, before.docs) {
		for name, p := range before.docs {
			if after.docs[name] != p {
				t.Errorf("%s: the %s document changed; nothing may be written", what, name)
			}
		}
		if len(after.docs) != len(before.docs) {
			t.Errorf("%s: auth_documents has %d rows, was %d", what, len(after.docs), len(before.docs))
		}
	}
	if !maps.Equal(after.settings, before.settings) {
		t.Errorf("%s: settings = %v, was %v", what, after.settings, before.settings)
	}
	if after.audits != before.audits {
		t.Errorf("%s: audit rows = %d, was %d", what, after.audits, before.audits)
	}
}

// seedCurrentStores writes real accounts, tokens and signins documents with
// invented data under the test key, in version 2, and leaves settings and
// the audit log empty.
func seedCurrentStores(t *testing.T, d *db.DB) {
	t.Helper()
	quiet, now := slog.New(slog.DiscardHandler), time.Now().UTC()
	sealed := func(name string) persist.Backend {
		b, err := persist.Encrypt(authstore.NewBackend(d, name), authTestKey(), persist.EncryptOptions{Label: name})
		if err != nil {
			t.Fatalf("persist.Encrypt %s: %v", name, err)
		}
		return b
	}
	users, err := gauntlet.OpenStore(sealed("accounts"), gauntlet.Options{
		Log: quiet, ProductName: "birdcage",
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		t.Fatalf("open accounts: %v", err)
	}
	user, err := users.Register("erebus-admin", authTestPassword, now)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	tokens, err := gauntlet.OpenTokenStore(sealed("tokens"), gauntlet.TokenOptions{Log: quiet, Kinds: []gauntlet.TokenKind{gauntlet.TokenKindAPI}})
	if err != nil {
		t.Fatalf("open tokens: %v", err)
	}
	if _, _, err := tokens.Create("invented-token", gauntlet.TokenKindAPI, "", user, now); err != nil {
		t.Fatalf("create token: %v", err)
	}
	history, err := gauntlet.OpenSignInHistory(sealed("signins"), gauntlet.SignInHistoryOptions{Log: quiet})
	if err != nil {
		t.Fatalf("open sign-in history: %v", err)
	}
	history.Record(gauntlet.SignInEvent{
		UserID: user.ID, Username: "erebus-admin", Outcome: gauntlet.SignInSuccess, Method: gauntlet.SignInMethodPassword,
		Client: gauntlet.SessionClient{Address: "192.0.2.7", UserAgent: "invented-browser/1.0"},
	}, now)
	if err := history.Close(); err != nil {
		t.Fatalf("close sign-in history: %v", err)
	}
}

var authStores = []string{"accounts", "tokens", "signins"}

// seedOldStores is seedCurrentStores with every row then put into version 1.
func seedOldStores(t *testing.T, d *db.DB) {
	t.Helper()
	seedCurrentStores(t, d)
	for _, name := range authStores {
		storeAsVersion1(t, d, authTestKey(), name)
	}
}

// wantAllCurrent checks that every store's row is a version 2 envelope:
// byte 4 of {"sealed": base64("MVS1" version ...)}.
func wantAllCurrent(t *testing.T, d *db.DB) {
	t.Helper()
	docs := authDocRows(t, d)
	for _, name := range authStores {
		var text struct {
			Sealed []byte `json:"sealed"`
		}
		if err := json.Unmarshal([]byte(docs[name]), &text); err != nil || len(text.Sealed) < 5 || string(text.Sealed[:4]) != "MVS1" {
			t.Errorf("the %s document is not a sealed envelope (%v): %.20q", name, err, docs[name])
			continue
		}
		if v := text.Sealed[4]; v != 2 {
			t.Errorf("the %s document is envelope version %d, want 2", name, v)
		}
	}
}

// authCLIResult is one run of `birdcage auth ...`: its exit code, what it
// printed, and anything it logged (the logger writes to the process's own
// stdout, which this keeps apart from the command's).
type authCLIResult struct {
	code                   int
	stdout, stderr, logged string
}

func runAuthCLI(t *testing.T, stdin string, args ...string) authCLIResult {
	t.Helper()
	dir := t.TempDir()
	open := func(name, content string) *os.File {
		f, err := os.CreateTemp(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		if _, err := f.WriteString(content); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		return f
	}
	in, logOut, errOut := open("stdin", stdin), open("logged", ""), open("stderr", "")

	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	defer func() { os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr }()
	os.Stdin, os.Stdout, os.Stderr = in, logOut, errOut
	var stdout bytes.Buffer
	handled, code := runSubcommand(append([]string{"birdcage", "auth"}, args...), &stdout)
	if !handled {
		t.Fatalf("runSubcommand(auth %q) handled = false, want true", args)
	}
	read := func(f *os.File) string {
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	return authCLIResult{code, stdout.String(), read(errOut), read(logOut)}
}

// T15: the confirmed command prints what is old, waits, rewrites all three
// stores, records one audit row, and the server then starts.
func TestAuthResealConfirmedRewritesOldStores(t *testing.T) {
	ctx := context.Background()
	e := newAuthResetEnv(t)
	var before authState
	e.seed(t, func(d *db.DB) {
		seedOldStores(t, d)
		// The reset acknowledgement is not this command's to spend.
		if err := store.RecordAccountsReset(ctx, d, time.Now()); err != nil {
			t.Fatalf("RecordAccountsReset: %v", err)
		}
		before = authStateOf(t, d)
	})

	r := runAuthCLI(t, "reseal\n", "reseal")
	if r.code != 0 {
		t.Fatalf("auth reseal exit = %d, want 0; stdout %q, stderr %q, log %q", r.code, r.stdout, r.stderr, r.logged)
	}
	want := resealPrompt("accounts, tokens, signins", "") +
		"re-sealed the accounts store in the current format\n" +
		"re-sealed the tokens store in the current format\n" +
		"re-sealed the signins store in the current format\n" +
		"done; start birdcage again\n"
	if r.stdout != want {
		t.Errorf("stdout:\n got %q\nwant %q", r.stdout, want)
	}
	if authSetupCodeLine.MatchString(r.stdout + r.stderr + r.logged) {
		t.Error("auth reseal released a setup code")
	}

	e.seed(t, func(d *db.DB) {
		wantAllCurrent(t, d)
		after := authStateOf(t, d)
		for _, name := range authStores {
			if after.docs[name] == before.docs[name] {
				t.Errorf("the %s document was not rewritten", name)
			}
		}
		if !maps.Equal(after.settings, before.settings) {
			t.Errorf("auth reseal changed settings: %v, was %v", after.settings, before.settings)
		}
		if after.audits != before.audits+1 {
			t.Errorf("audit rows = %d, was %d; want exactly one more", after.audits, before.audits)
		}
		var target, reason, by string
		if err := d.QueryRow(`SELECT target, reason, triggered_by FROM audit_log WHERE action = 'auth.reseal'`).Scan(&target, &reason, &by); err != nil {
			t.Fatalf("read the auth.reseal audit row: %v", err)
		}
		if target != "sign-in data" || by != "cli" {
			t.Errorf("audit row target %q, triggered_by %q; want \"sign-in data\" and \"cli\"", target, by)
		}
		if want := "sign-in data in the old sealed format (accounts, tokens, signins) rewritten in the current format; operator confirmed"; reason != want {
			t.Errorf("audit reason = %q, want %q", reason, want)
		}

		svc, err := auth.Open(ctx, d, authCfg().auth, discardLog())
		if err != nil {
			t.Fatalf("server start after auth reseal: %v", err)
		}
		svc.Close()
		if err := checkStartupAuthContinuity(ctx, authCfg(), d, discardLog()); err != nil {
			t.Errorf("restore guard after auth reseal: %v", err)
		}
		if n, err := auth.AccountCount(ctx, d, authTestKey()); err != nil || n != 1 {
			t.Errorf("AccountCount after auth reseal = %d, %v; want 1, nil", n, err)
		}
	})
}

// T16: any answer but `reseal` changes nothing, exits 1 and logs nothing;
// `reset`, the word the other two commands take, is not accepted here.
func TestAuthResealNotConfirmedChangesNothing(t *testing.T) {
	for name, stdin := range map[string]string{"reset": "reset\n", "empty": "", "yes": "yes\n"} {
		t.Run(name, func(t *testing.T) {
			e := newAuthResetEnv(t)
			var before authState
			e.seed(t, func(d *db.DB) { seedOldStores(t, d); before = authStateOf(t, d) })

			r := runAuthCLI(t, stdin, "reseal")
			if r.code != 1 {
				t.Errorf("exit = %d, want 1", r.code)
			}
			if want := resealPrompt("accounts, tokens, signins", ""); r.stdout != want {
				t.Errorf("stdout:\n got %q\nwant %q", r.stdout, want)
			}
			if want := "\nnot confirmed; nothing changed\n"; r.stderr != want {
				t.Errorf("stderr = %q, want %q", r.stderr, want)
			}
			if r.logged != "" {
				t.Errorf("a declined command logged %q, want no log line", r.logged)
			}
			e.seed(t, func(d *db.DB) { wantAuthState(t, "declined auth reseal", before, d) })
		})
	}
}

// T17: with everything current there is nothing to ask or record.
func TestAuthResealOverCurrentStoresHasNothingToDo(t *testing.T) {
	e := newAuthResetEnv(t)
	var before authState
	e.seed(t, func(d *db.DB) { seedCurrentStores(t, d); before = authStateOf(t, d) })

	r := runAuthCLI(t, "", "reseal")
	if r.code != 0 {
		t.Errorf("exit = %d, want 0; stderr %q, log %q", r.code, r.stderr, r.logged)
	}
	if want := "nothing to re-seal: the sign-in data is already in the current format\n"; r.stdout != want {
		t.Errorf("stdout = %q, want %q", r.stdout, want)
	}
	e.seed(t, func(d *db.DB) { wantAuthState(t, "auth reseal over current stores", before, d) })
}

// T18: one old store among current ones is named, the current ones are
// listed, and only the old one is rewritten.
func TestAuthResealOverMixedStoresRewritesOnlyTheOldOne(t *testing.T) {
	e := newAuthResetEnv(t)
	var before authState
	e.seed(t, func(d *db.DB) {
		seedCurrentStores(t, d)
		storeAsVersion1(t, d, authTestKey(), "tokens")
		before = authStateOf(t, d)
	})

	r := runAuthCLI(t, "reseal\n", "reseal")
	if r.code != 0 {
		t.Errorf("exit = %d, want 0; stderr %q, log %q", r.code, r.stderr, r.logged)
	}
	want := resealPrompt("tokens", "accounts, signins") +
		"re-sealed the tokens store in the current format\n" +
		"done; start birdcage again\n"
	if r.stdout != want {
		t.Errorf("stdout:\n got %q\nwant %q", r.stdout, want)
	}
	e.seed(t, func(d *db.DB) {
		wantAllCurrent(t, d)
		after := authDocRows(t, d)
		for _, name := range []string{"accounts", "signins"} {
			if after[name] != before.docs[name] {
				t.Errorf("the %s document was already current but changed", name)
			}
		}
	})
}

// T19: the wrong key file is refused before the prompt, with a word the
// docs promise ("did not decrypt"), and nothing is written.
func TestAuthResealWithAnotherKeyFileRefusesBeforeThePrompt(t *testing.T) {
	e := newAuthResetEnv(t)
	var before authState
	e.seed(t, func(d *db.DB) { seedOldStores(t, d); before = authStateOf(t, d) })
	t.Setenv(testEnvAuthKeyFile, writeOtherKeyFile(t))

	r := runAuthCLI(t, "reseal\n", "reseal")
	if r.code != 1 {
		t.Errorf("exit = %d, want 1", r.code)
	}
	if r.stdout != "" {
		t.Errorf("printed %q before refusing, want nothing", r.stdout)
	}
	if !strings.Contains(r.logged, "did not decrypt") {
		t.Errorf("logged %q, want it to say a store \"did not decrypt\"", r.logged)
	}
	e.seed(t, func(d *db.DB) { wantAuthState(t, "auth reseal with another key", before, d) })
}

// T20, T21: usage and key file errors.
func TestAuthUsageErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		keyEnv string
		want   string
	}{
		{"no subcommand", nil, "", "usage: birdcage auth reset | reseal | forget-browsers <account>"},
		{"unknown subcommand", []string{"nope"}, "", `unknown auth subcommand "nope" (want reset, reseal or forget-browsers)`},
		{"reseal with an argument", []string{"reseal", "now"}, "", "usage: birdcage auth reseal"},
		{"reseal with no key file set", []string{"reseal"}, "", "BIRDCAGE_AUTH_KEY_FILE is not set: auth reseal needs the sign-in key to read the sign-in data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			newAuthResetEnv(t)
			t.Setenv(testEnvAuthKeyFile, tc.keyEnv)
			var stdout bytes.Buffer
			err := runAuth(tc.args, strings.NewReader("reseal\n"), &stdout, io.Discard)
			if err == nil || err.Error() != tc.want {
				t.Errorf("runAuth(%q) = %v, want %q", tc.args, err, tc.want)
			}
			if stdout.Len() != 0 {
				t.Errorf("printed %q, want nothing", stdout.String())
			}
		})
	}
}

// The faults below are SQLite triggers: the write itself is refused, as a
// full disk or a locked table would refuse it.
const (
	rewriteFault = "injected fault: rewrite refused"
	auditFault   = "injected fault: audit row refused"
)

func execSQL(t *testing.T, d *db.DB, q string) {
	t.Helper()
	if _, err := d.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func breakRewriteOf(t *testing.T, d *db.DB, name string) {
	t.Helper()
	execSQL(t, d, `CREATE TRIGGER test_rewrite_fault BEFORE UPDATE ON auth_documents WHEN OLD.name = '`+name+`'
		BEGIN SELECT RAISE(ABORT, '`+rewriteFault+`'); END`)
}

func breakAuditRow(t *testing.T, d *db.DB) {
	t.Helper()
	execSQL(t, d, `CREATE TRIGGER test_audit_fault BEFORE INSERT ON audit_log
		BEGIN SELECT RAISE(ABORT, '`+auditFault+`'); END`)
}

func resealedLines(names []string) (out string) {
	for _, n := range names {
		out += "re-sealed the " + n + " store in the current format\n"
	}
	return out
}

// resealReasons returns the reason of every auth.reseal audit row, oldest
// first.
func resealReasons(t *testing.T, d *db.DB) []string {
	t.Helper()
	rows, err := d.QueryContext(context.Background(), `SELECT reason FROM audit_log WHERE action = 'auth.reseal' ORDER BY id`)
	if err != nil {
		t.Fatalf("read audit rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func resealReason(names []string) string {
	return "sign-in data in the old sealed format (" + strings.Join(names, ", ") + ") rewritten in the current format; operator confirmed"
}

// confirmReseal runs `auth reseal` with `reseal` typed and returns its
// stdout and error.
func confirmReseal(t *testing.T) (string, error) {
	t.Helper()
	var stdout bytes.Buffer
	err := runAuth([]string{"reseal"}, strings.NewReader("reseal\n"), &stdout, io.Discard)
	return stdout.String(), err
}

// A rewrite that fails part-way reports and records exactly the stores
// already rewritten, leaves the rest alone, and a second run finishes them.
func TestAuthResealPartWayFailureRecordsWhatWasRewritten(t *testing.T) {
	for i, bad := range authStores {
		done, rest := authStores[:i], authStores[i:]
		t.Run(bad+" cannot be rewritten", func(t *testing.T) {
			e := newAuthResetEnv(t)
			var before authState
			e.seed(t, func(d *db.DB) {
				seedOldStores(t, d)
				breakRewriteOf(t, d, bad)
				before = authStateOf(t, d)
			})

			stdout, err := confirmReseal(t)
			if err == nil || !strings.HasPrefix(err.Error(), "auth: re-seal the "+bad+" store: ") || !strings.Contains(err.Error(), rewriteFault) {
				t.Errorf("error = %v, want \"auth: re-seal the %s store: ...\" with the cause", err, bad)
			}
			if want := resealPrompt("accounts, tokens, signins", "") + resealedLines(done); stdout != want {
				t.Errorf("stdout:\n got %q\nwant %q", stdout, want)
			}

			var wantRows []string
			if len(done) > 0 {
				wantRows = []string{resealReason(done)}
			}
			e.seed(t, func(d *db.DB) {
				after := authStateOf(t, d)
				for _, name := range done {
					if after.docs[name] == before.docs[name] {
						t.Errorf("the %s document was not rewritten", name)
					}
				}
				for _, name := range rest {
					if after.docs[name] != before.docs[name] {
						t.Errorf("the %s document changed; the run stopped before it", name)
					}
				}
				if got := resealReasons(t, d); !slices.Equal(got, wantRows) {
					t.Errorf("auth.reseal audit reasons = %q, want %q", got, wantRows)
				}
				if after.audits != before.audits+len(wantRows) {
					t.Errorf("audit rows = %d, was %d; want %d more", after.audits, before.audits, len(wantRows))
				}
				execSQL(t, d, `DROP TRIGGER test_rewrite_fault`)
			})

			stdout, err = confirmReseal(t)
			if err != nil {
				t.Fatalf("second run: %v", err)
			}
			if want := resealPrompt(strings.Join(rest, ", "), strings.Join(done, ", ")) + resealedLines(rest) + "done; start birdcage again\n"; stdout != want {
				t.Errorf("second run stdout:\n got %q\nwant %q", stdout, want)
			}
			e.seed(t, func(d *db.DB) {
				wantAllCurrent(t, d)
				if got, want := resealReasons(t, d), append(wantRows, resealReason(rest)); !slices.Equal(got, want) {
					t.Errorf("auth.reseal audit reasons after the second run = %q, want %q", got, want)
				}
			})
		})
	}
}

// When the audit row for a part-way rewrite fails too, the error reports
// both failures.
func TestAuthResealPartWayFailureWithNoAuditRowReportsBoth(t *testing.T) {
	e := newAuthResetEnv(t)
	e.seed(t, func(d *db.DB) {
		seedOldStores(t, d)
		breakRewriteOf(t, d, "tokens")
		breakAuditRow(t, d)
	})

	stdout, err := confirmReseal(t)
	if err == nil {
		t.Fatal("error = nil, want both failures")
	}
	for _, want := range []string{"auth: re-seal the tokens store: ", rewriteFault, "the audit entry could not be written", auditFault} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %q", want, err)
		}
	}
	if want := resealPrompt("accounts, tokens, signins", "") + resealedLines([]string{"accounts"}); stdout != want {
		t.Errorf("stdout:\n got %q\nwant %q", stdout, want)
	}
	e.seed(t, func(d *db.DB) {
		if got := resealReasons(t, d); len(got) != 0 {
			t.Errorf("auth.reseal audit reasons = %q, want none: the row was refused", got)
		}
	})
}

// When only the audit row fails, the error says the data was re-sealed all
// the same.
func TestAuthResealSaysSoWhenOnlyTheAuditRowFails(t *testing.T) {
	e := newAuthResetEnv(t)
	e.seed(t, func(d *db.DB) { seedOldStores(t, d); breakAuditRow(t, d) })

	stdout, err := confirmReseal(t)
	if err == nil || !strings.HasPrefix(err.Error(), "the sign-in data was re-sealed, but the audit entry could not be written: ") || !strings.Contains(err.Error(), auditFault) {
		t.Errorf("error = %v, want it to say the data was re-sealed but the audit entry was not written, and why", err)
	}
	if want := resealPrompt("accounts, tokens, signins", "") + resealedLines(authStores); stdout != want {
		t.Errorf("stdout:\n got %q\nwant %q", stdout, want)
	}
	e.seed(t, func(d *db.DB) { wantAllCurrent(t, d) })
}

func TestHelpListsAuthReseal(t *testing.T) {
	r := runBirdcage(t, "--help")
	if r.exitCode != 0 || !strings.Contains(r.stdout, "auth reseal") {
		t.Errorf("birdcage --help exit %d, want 0 and \"auth reseal\" listed:\n%s", r.exitCode, r.stdout)
	}
}

// A database no sign-in store was ever written to is most likely the wrong
// one, so the command says so instead of reporting nothing to do.
func TestAuthResealOverADatabaseWithNoSignInDataIsAnError(t *testing.T) {
	const want = "no sign-in data in this database: check that this command uses the same BIRDCAGE_DB_PATH or DATABASE_URL as the server"
	for name, prepare := range map[string]func(*testing.T, authResetEnv){
		"empty migrated database": func(t *testing.T, e authResetEnv) { e.seed(t, func(*db.DB) {}) },
		"path that did not exist": func(t *testing.T, e authResetEnv) {
			if _, err := os.Stat(e.dbPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("precondition: stat %s = %v, want it missing", e.dbPath, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAuthResetEnv(t)
			prepare(t, e)
			stdout, err := confirmReseal(t)
			if err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want nothing", stdout)
			}
			if r := runAuthCLI(t, "reseal\n", "reseal"); r.code != 1 || r.stdout != "" {
				t.Errorf("birdcage auth reseal exit %d, stdout %q; want 1 and nothing", r.code, r.stdout)
			}
			e.seed(t, func(d *db.DB) { wantAuthState(t, "auth reseal with no sign-in data", authState{}, d) })
		})
	}
}

// One store written and current is sign-in data: there is nothing to
// re-seal, and the stores never written are no error.
func TestAuthResealWithOnlyCurrentAccountsHasNothingToDo(t *testing.T) {
	e := newAuthResetEnv(t)
	var before authState
	e.seed(t, func(d *db.DB) {
		seedCurrentStores(t, d)
		execSQL(t, d, `DELETE FROM auth_documents WHERE name <> 'accounts'`)
		before = authStateOf(t, d)
		if len(before.docs) != 1 {
			t.Fatalf("seeded %d documents, want only accounts", len(before.docs))
		}
	})
	r := runAuthCLI(t, "", "reseal")
	if r.code != 0 {
		t.Errorf("exit = %d, want 0; stderr %q, log %q", r.code, r.stderr, r.logged)
	}
	if want := "nothing to re-seal: the sign-in data is already in the current format\n"; r.stdout != want {
		t.Errorf("stdout = %q, want %q", r.stdout, want)
	}
	e.seed(t, func(d *db.DB) { wantAuthState(t, "auth reseal over current accounts", before, d) })
}
