package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #189, slice 1 (server), section 3.2: unlocking ANOTHER account asks
// for the calling admin's own password, on the sign-in limiter's re-check
// budget. Gauntlet v0.4.12 answers the same route with no body at all.

const (
	unlockLockedName   = "locked-user"
	unlockDisabledName = "disabled-user"
	unlockUserPassword = "pebble garnet sorrel 44 lantern"
	unlockWrongGuess   = "wrong-recheck-guess-zz91"
	unlockTooMany      = "too many attempts, try again later"
	unlockNoPassword   = "Set a password on your account to unlock others."
)

// listedUser is the part of GET /api/auth/users these tests read.
type listedUser struct {
	ID               string `json:"id"`
	Username         string `json:"username"`
	LockedUntil      string `json:"lockedUntil"`
	DisabledUntil    string `json:"disabledUntil"`
	HasLocalPassword bool   `json:"hasLocalPassword"`
}

type unlockAnswer struct {
	Username     string `json:"username"`
	WasDisabled  bool   `json:"wasDisabled"`
	WasLockedOut bool   `json:"wasLockedOut"`
}

// unlockFx is a running service with an admin, one account locked out by
// wrong passwords and one disabled by fifty in a row. The gate reads a
// clock the test moves, so the fifty need no waiting.
type unlockFx struct {
	sys        *system
	clk        *fakeClock
	key        []byte
	secret     string
	admin      *http.Client
	second     *http.Client // another session of the same admin
	plain      *http.Client // signed in as an ordinary (role user) account
	lockedID   string
	disabledID string
}

func (f *unlockFx) url(path string) string { return f.sys.server.URL + path }

func (f *unlockFx) users(t *testing.T, c *http.Client) []listedUser {
	t.Helper()
	status, body := call(t, c, http.MethodGet, f.url("/api/auth/users"), nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list users: status %d; body=%s", status, body)
	}
	var out []listedUser
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("list users: not a JSON list: %v; body=%s", err, body)
	}
	return out
}

func (f *unlockFx) user(t *testing.T, name string) listedUser {
	t.Helper()
	for _, u := range f.users(t, f.admin) {
		if u.Username == name {
			return u
		}
	}
	t.Fatalf("no account named %q in the user list", name)
	return listedUser{}
}

func (f *unlockFx) wrongLogins(t *testing.T, name string, n int) {
	t.Helper()
	for range n {
		call(t, newClient(t), http.MethodPost, f.url("/api/auth/login"),
			map[string]string{"username": name, "password": unlockWrongGuess}, withCSRF)
	}
}

func newUnlockFx(t *testing.T) *unlockFx {
	t.Helper()
	clk := newFakeClock()
	key := testKey(7)
	sys := startSystemOnClock(t, openDatabase(t), key, clk)
	f := &unlockFx{sys: sys, clk: clk, key: key}

	first := newClient(t)
	f.secret = sys.registerFirstAdmin(t, first)
	for _, name := range []string{unlockLockedName, unlockDisabledName} {
		status, body := post(t, first, f.url("/api/auth/users"), map[string]string{
			"username": name, "password": unlockUserPassword, "role": "user",
		})
		if status != http.StatusCreated {
			t.Fatalf("create %s: status %d; body=%s", name, status, body)
		}
	}
	f.admin = first
	f.disabledID, f.lockedID = f.user(t, unlockDisabledName).ID, f.user(t, unlockLockedName).ID

	// Fifty wrong passwords in a row disable a sign-in; five at a time start
	// a lockout, so each round waits the lockout out first.
	for range 11 {
		f.wrongLogins(t, unlockDisabledName, 5)
		clk.Advance(61 * time.Minute)
	}
	clk.Advance(2 * time.Minute) // the address's own short window
	f.admin = sys.signIn(t, f.secret)
	clk.Advance(31 * time.Second) // a code is single-use: the next step's
	f.second = sys.signIn(t, f.secret)
	f.plain = f.signInPlain(t)
	f.wrongLogins(t, unlockLockedName, 5)

	if f.user(t, unlockLockedName).LockedUntil == "" {
		t.Fatal("fixture: five wrong passwords did not lock the account")
	}
	if f.user(t, unlockDisabledName).DisabledUntil == "" {
		t.Fatal("fixture: fifty wrong passwords did not disable the account")
	}
	return f
}

// signInPlain is signInPlainUser on this fixture's clock: it makes an
// ordinary account and returns a client signed in as it, with the codes of
// the clock the gate reads.
func (f *unlockFx) signInPlain(t *testing.T) *http.Client {
	t.Helper()
	base := f.url("")
	if status, body := post(t, f.admin, base+"/api/auth/users", map[string]string{
		"username": testPlainName, "password": testPlainPassword, "role": "user",
	}); status != http.StatusCreated {
		t.Fatalf("create ordinary user: status %d; body=%s", status, body)
	}
	c := newClient(t)
	if status, body := post(t, c, base+"/api/auth/login", map[string]string{"username": testPlainName, "password": testPlainPassword}); status != http.StatusOK {
		t.Fatalf("ordinary user first sign-in: status %d; body=%s", status, body)
	}
	status, body := post(t, c, base+"/api/auth/totp/enrol", map[string]string{"password": testPlainPassword})
	var enrol struct {
		Secret string `json:"secret"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &enrol) != nil || enrol.Secret == "" {
		t.Fatalf("ordinary user enrol: status %d; body=%s", status, body)
	}
	if status, body = post(t, c, base+"/api/auth/totp/confirm", map[string]string{"code": totpCode(t, enrol.Secret, f.sys.counter())}); status != http.StatusOK {
		t.Fatalf("ordinary user confirm: status %d; body=%s", status, body)
	}
	if status, body = post(t, c, base+"/api/auth/recovery-codes/confirm", struct{}{}); status != http.StatusOK {
		t.Fatalf("ordinary user recovery codes: status %d; body=%s", status, body)
	}
	in := signedOutBrowser(t, base, c)
	if status, body = post(t, in, base+"/api/auth/login", map[string]string{"username": testPlainName, "password": testPlainPassword}); status != http.StatusOK {
		t.Fatalf("ordinary user password step: status %d; body=%s", status, body)
	}
	if status, body = post(t, in, base+"/api/auth/login/factor", map[string]string{"code": totpCode(t, enrol.Secret, f.sys.counter()+1)}); status != http.StatusOK {
		t.Fatalf("ordinary user factor step: status %d; body=%s", status, body)
	}
	return in
}

func (f *unlockFx) unlock(t *testing.T, c *http.Client, id string, body any) (int, []byte) {
	t.Helper()
	return post(t, c, f.url("/api/auth/users/"+id+"/unlock"), body)
}

func (f *unlockFx) stillLocked(t *testing.T, when string) {
	t.Helper()
	if f.user(t, unlockLockedName).LockedUntil == "" {
		t.Errorf("%s: the locked account is no longer locked", when)
	}
}

func (f *unlockFx) stillDisabled(t *testing.T, when string) {
	t.Helper()
	if f.user(t, unlockDisabledName).DisabledUntil == "" {
		t.Errorf("%s: the disabled account is no longer disabled", when)
	}
}

func auditCount(t *testing.T, d *db.DB, where string, args ...any) (n int) {
	t.Helper()
	if err := d.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatalf("count audit rows where %s: %v", where, err)
	}
	return n
}

func (f *unlockFx) unlockRows(t *testing.T) int {
	return auditCount(t, f.sys.database, `action = 'user.unlock'`)
}

func (f *unlockFx) recheckFailedRows(t *testing.T) int {
	return auditCount(t, f.sys.database, `action = 'user.login_failed' AND reason LIKE '%step=recheck%'`)
}

// wantNoSecret fails when any of secrets is in a captured log line or any
// column of any audit row.
func (f *unlockFx) wantNoSecret(t *testing.T, secrets ...string) {
	t.Helper()
	var text strings.Builder
	for _, line := range f.sys.log.all() {
		text.WriteString(line + "\n")
	}
	rows, err := f.sys.database.QueryContext(context.Background(), `SELECT action, target, reason, triggered_by FROM audit_log`)
	if err != nil {
		t.Fatalf("read audit rows: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var a, tg, r, by string
		if err := rows.Scan(&a, &tg, &r, &by); err != nil {
			t.Fatal(err)
		}
		text.WriteString(a + " " + tg + " " + r + " " + by + "\n")
	}
	for _, s := range secrets {
		if strings.Contains(text.String(), s) {
			t.Errorf("a log line or audit row holds the password %q", s)
		}
	}
}

func problemKind(t *testing.T, body []byte) (string, string) {
	t.Helper()
	r, _ := decodeRefusal(t, string(body))
	return r.kind(), r.Detail
}

// Test 1: another account's unlock with no password, or a body that is not
// the password, is 400 and does nothing, and spends none of the budget.
func TestUnlockAnotherAccountWithoutPasswordIs400(t *testing.T) {
	f := newUnlockFx(t)
	cases := []struct {
		name string
		body any
	}{
		{"no body", nil},
		{"empty object", map[string]string{}},
		{"misspelt field", map[string]string{"passwrd": testAdminPassword}},
		{"unknown extra field", map[string]string{"password": testAdminPassword, "note": "x"}},
	}
	for _, id := range []string{f.lockedID, f.disabledID} {
		for _, c := range cases {
			if status, body := f.unlock(t, f.admin, id, c.body); status != http.StatusBadRequest {
				t.Errorf("%s: status %d, want 400; body=%s", c.name, status, body)
			}
		}
	}
	f.stillLocked(t, "after unlock requests with no password")
	f.stillDisabled(t, "after unlock requests with no password")
	if n := f.unlockRows(t); n != 0 {
		t.Errorf("%d user.unlock rows, want 0", n)
	}
	if n := f.recheckFailedRows(t); n != 0 {
		t.Errorf("%d re-check failures recorded for requests that carried no password, want 0", n)
	}
	// None of those cost a try: five wrong guesses are still all answered 401.
	for i := range 5 {
		if status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": unlockWrongGuess}); status != http.StatusUnauthorized {
			t.Fatalf("wrong guess %d after the 400s: status %d, want 401; body=%s", i+1, status, body)
		}
	}
}

// Test 2: a wrong password is 401 invalid-credentials "incorrect password",
// one user.login_failed row marked step=recheck, no unlock.
func TestUnlockWithWrongPasswordIs401AndUnlocksNothing(t *testing.T) {
	f := newUnlockFx(t)
	for _, id := range []string{f.lockedID, f.disabledID} {
		before := f.recheckFailedRows(t)
		status, body := f.unlock(t, f.admin, id, map[string]string{"password": unlockWrongGuess})
		if status != http.StatusUnauthorized {
			t.Fatalf("status %d, want 401; body=%s", status, body)
		}
		if kind, detail := problemKind(t, body); kind != "invalid-credentials" || detail != "incorrect password" {
			t.Errorf("kind %q detail %q, want invalid-credentials / incorrect password", kind, detail)
		}
		if got := f.recheckFailedRows(t) - before; got != 1 {
			t.Errorf("%d user.login_failed rows with step=recheck added, want 1", got)
		}
	}
	f.stillLocked(t, "after a wrong password")
	f.stillDisabled(t, "after a wrong password")
	if n := f.unlockRows(t); n != 0 {
		t.Errorf("%d user.unlock rows after wrong passwords, want 0", n)
	}
	f.wantNoSecret(t, unlockWrongGuess)
}

// Test 3: the right password unlocks; the answer and the one user.unlock row
// are gauntlet's; the account then signs in. Locked, and disabled.
func TestUnlockWithRightPasswordUnlocksAnAccount(t *testing.T) {
	for _, tc := range []struct {
		name         string
		target       string
		wantDisabled bool
	}{
		{"locked account", unlockLockedName, false},
		{"disabled account", unlockDisabledName, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newUnlockFx(t)
			id := f.user(t, tc.target).ID
			status, body := f.unlock(t, f.admin, id, map[string]string{"password": testAdminPassword})
			if status != http.StatusOK {
				t.Fatalf("status %d, want 200; body=%s", status, body)
			}
			var got unlockAnswer
			if err := json.Unmarshal(body, &got); err != nil {
				t.Fatalf("answer is not JSON: %v; body=%s", err, body)
			}
			if got.Username != tc.target || got.WasDisabled != tc.wantDisabled || (!tc.wantDisabled && !got.WasLockedOut) {
				t.Errorf("answer %+v, want %s, wasDisabled=%t, and wasLockedOut for the locked one", got, tc.target, tc.wantDisabled)
			}
			if n := f.unlockRows(t); n != 1 {
				t.Errorf("%d user.unlock rows, want 1", n)
			}
			if n := auditCount(t, f.sys.database, `action = 'user.unlock' AND target = ?`, tc.target); n != 1 {
				t.Errorf("%d user.unlock rows for %s, want 1", n, tc.target)
			}
			u := f.user(t, tc.target)
			if u.LockedUntil != "" || u.DisabledUntil != "" {
				t.Errorf("after the unlock the list still shows lockedUntil=%q disabledUntil=%q", u.LockedUntil, u.DisabledUntil)
			}
			f.clk.Advance(2 * time.Minute) // the address's own short window, not the account's
			status, body = post(t, newClient(t), f.url("/api/auth/login"), map[string]string{"username": tc.target, "password": unlockUserPassword})
			if status != http.StatusOK {
				t.Errorf("the unlocked account's sign-in: status %d, want 200; body=%s", status, body)
			}
			f.wantNoSecret(t, testAdminPassword)
		})
	}
}

// A right password hands its try back: many unlocks in a row are all
// answered, where the budget is five spent tries.
func TestUnlockWithRightPasswordDoesNotSpendTheBudget(t *testing.T) {
	f := newUnlockFx(t)
	for i := range 8 {
		if status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": testAdminPassword}); status != http.StatusOK {
			t.Fatalf("unlock %d: status %d, want 200; body=%s", i+1, status, body)
		}
	}
}

// Test 4: with the re-check budget spent, even the right password is 429
// with gauntlet's own 429 body, and nothing is unlocked.
func TestUnlockWithTheBudgetSpentIs429(t *testing.T) {
	f := newUnlockFx(t)
	for i := range 5 {
		if status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": unlockWrongGuess}); status != http.StatusUnauthorized {
			t.Fatalf("guess %d: status %d, want 401; body=%s", i+1, status, body)
		}
	}
	status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": testAdminPassword})
	if status != http.StatusTooManyRequests {
		t.Fatalf("status %d with the budget spent, want 429; body=%s", status, body)
	}
	if kind, detail := problemKind(t, body); kind != "rate-limited" || detail != unlockTooMany {
		t.Errorf("kind %q detail %q, want rate-limited / %q", kind, detail, unlockTooMany)
	}
	f.stillLocked(t, "after the 429")
	f.stillDisabled(t, "after the 429")
	if n := f.unlockRows(t); n != 0 {
		t.Errorf("%d user.unlock rows, want 0", n)
	}
}

// dropLocalPassword makes the account's record say it has no local password,
// as an SSO-only admin's does, by rewriting the sealed accounts document the
// running service reads (it re-reads a document that changed).
func dropLocalPassword(t *testing.T, database *db.DB, key []byte, username string) {
	t.Helper()
	keys, err := persist.NewKeyring(key)
	if err != nil {
		t.Fatalf("keyring: %v", err)
	}
	sealed, err := persist.EncryptWithKeys(authstore.NewBackend(database, "accounts"), keys, persist.EncryptOptions{Label: "accounts"})
	if err != nil {
		t.Fatalf("seal accounts: %v", err)
	}
	ctx := context.Background()
	snap, err := sealed.Load(ctx)
	if err != nil || !snap.Exists {
		t.Fatalf("load accounts: %v (exists %t)", err, snap.Exists)
	}
	dec := json.NewDecoder(strings.NewReader(string(snap.Payload)))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("accounts document is not JSON: %v", err)
	}
	changed := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["username"] == username {
				x["hasLocalPassword"] = false
				changed++
			}
			for _, c := range x {
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(doc)
	if changed != 1 {
		t.Fatalf("found %d records for %q in the accounts document, want 1", changed, username)
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sealed.Save(ctx, out, snap.Version); err != nil {
		t.Fatalf("save accounts: %v", err)
	}
}

// Test 5: an admin with no local password is told to set one: 409, kind
// no-local-password, the sentence of the spec; nothing unlocked.
func TestUnlockByAnAdminWithNoLocalPasswordIs409(t *testing.T) {
	f := newUnlockFx(t)
	dropLocalPassword(t, f.sys.database, f.key, testAdminName)
	if f.user(t, testAdminName).HasLocalPassword {
		t.Fatal("fixture: the running service did not pick up the rewritten account record")
	}

	status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": testAdminPassword})
	if status != http.StatusConflict {
		t.Fatalf("status %d, want 409; body=%s", status, body)
	}
	if kind, detail := problemKind(t, body); kind != "no-local-password" || detail != unlockNoPassword {
		t.Errorf("kind %q detail %q, want no-local-password / %q", kind, detail, unlockNoPassword)
	}
	f.stillLocked(t, "after the 409")
	if n := f.unlockRows(t); n != 0 {
		t.Errorf("%d user.unlock rows, want 0", n)
	}
	if n := f.recheckFailedRows(t); n != 0 {
		t.Errorf("%d re-check failures recorded for an account that has no password to check, want 0", n)
	}
}

// Test 6: the admin's own account, a non-admin caller and a signed-out
// caller get gauntlet's own answer, not the password question.
func TestUnlockOwnAccountAndNonAdminCallersGetGauntletsAnswer(t *testing.T) {
	f := newUnlockFx(t)
	adminID := f.user(t, testAdminName).ID

	// Own account: gauntlet wants the password AND a second step, so the
	// password alone is its 400; a wrapper would have answered 200.
	if status, body := f.unlock(t, f.admin, adminID, map[string]string{"password": testAdminPassword}); status != http.StatusBadRequest {
		t.Errorf("own account, password only: status %d, want gauntlet's 400; body=%s", status, body)
	}

	plain := f.plain
	if status, body := f.unlock(t, plain, f.lockedID, map[string]string{"password": testPlainPassword}); status != http.StatusForbidden {
		t.Errorf("non-admin caller: status %d, want gauntlet's 403; body=%s", status, body)
	}
	if status, body := f.unlock(t, plain, adminID, map[string]string{"password": testPlainPassword}); status != http.StatusForbidden {
		t.Errorf("non-admin caller, admin's id: status %d, want 403; body=%s", status, body)
	}
	if status, body := f.unlock(t, newClient(t), f.lockedID, map[string]string{"password": testAdminPassword}); status != http.StatusUnauthorized {
		t.Errorf("signed-out caller: status %d, want 401; body=%s", status, body)
	}

	f.stillLocked(t, "after refused callers")
	f.stillDisabled(t, "after refused callers")
	if n := f.unlockRows(t); n != 0 {
		t.Errorf("%d user.unlock rows, want 0", n)
	}
	if n := f.recheckFailedRows(t); n != 0 {
		t.Errorf("%d re-check failures recorded for callers that were not asked for a password, want 0", n)
	}
}

// Test 12: the password the admin typed, right or wrong, is in no log line
// and no audit row, whichever way the request went.
func TestUnlockPasswordIsNeverLoggedOrAudited(t *testing.T) {
	f := newUnlockFx(t)
	f.unlock(t, f.admin, f.lockedID, map[string]string{"password": unlockWrongGuess})
	f.unlock(t, f.admin, f.lockedID, map[string]string{"password": testAdminPassword})
	f.unlock(t, f.admin, f.disabledID, map[string]string{"password": testAdminPassword})
	f.wantNoSecret(t, unlockWrongGuess, testAdminPassword)
}
