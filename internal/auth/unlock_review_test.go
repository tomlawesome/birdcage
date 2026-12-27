package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/authstore"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #189, slice 1: findings from the review of the unlock route. Same
// fixture as unlock_password_test.go.

// doReq sends one request and returns status, headers and body.
func doReq(t *testing.T, c *http.Client, method, url string, body io.Reader, header map[string]string) (int, http.Header, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testStepLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, raw
}

// editAccount sets fields on the named account's record in the sealed
// accounts document the running service reads (it re-reads a document that
// changed).
func editAccount(t *testing.T, database *db.DB, key []byte, username string, set map[string]any) {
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
				for k, val := range set {
					x[k] = val
				}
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
		t.Fatalf("found %d records for %q, want 1", changed, username)
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sealed.Save(ctx, out, snap.Version); err != nil {
		t.Fatalf("save accounts: %v", err)
	}
}

// Finding 1: who the caller is is judged when the request is acted on, not
// when its headers arrived. The body is held open on a pipe; the session is
// ended (or the role removed) once the gate has let the request in; then the
// right password arrives. The request is refused as gauntlet refuses a
// caller of that state, and the target stays locked.
func TestUnlockCallerChangesWhileTheBodyIsStillComing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, f *unlockFx)
		want   int
	}{
		{"session ends", func(t *testing.T, f *unlockFx) {
			if status, body := post(t, f.second, f.url("/api/auth/logout"), struct{}{}); status != http.StatusOK && status != http.StatusNoContent {
				t.Fatalf("sign out: status %d; body=%s", status, body)
			}
		}, http.StatusUnauthorized},
		{"admin role removed", func(t *testing.T, f *unlockFx) {
			// The store refuses a document with no admin, so another account
			// is made one first.
			editAccount(t, f.sys.database, f.key, testPlainName, map[string]any{"role": "admin"})
			editAccount(t, f.sys.database, f.key, testAdminName, map[string]any{"role": "user"})
		}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newUnlockFx(t)
			pr, pw := io.Pipe()
			t.Cleanup(func() { _ = pw.Close() })

			reads := f.clk.readCount()
			type result struct {
				status int
				body   []byte
			}
			done := make(chan result, 1)
			go func() {
				status, _, body := doReq(t, f.second, http.MethodPost, f.url("/api/auth/users/"+f.lockedID+"/unlock"), pr, withCSRF)
				done <- result{status, body}
			}()
			first := make(chan struct{})
			go func() {
				_, _ = pw.Write([]byte(`{"password":"`))
				close(first)
			}()
			<-first
			// The gate reads its clock to admit a request: once it has, this
			// request is past the gate and waiting on its body.
			if !f.clk.waitReads(reads, 1, testEventWithin) {
				t.Fatal("the request never reached the gate")
			}
			tc.change(t, f)
			_, _ = pw.Write([]byte(testAdminPassword + `"}`))
			_ = pw.Close()

			got := <-done
			if tc.want == http.StatusForbidden { // so the list can be read again
				editAccount(t, f.sys.database, f.key, testAdminName, map[string]any{"role": "admin"})
			}
			if got.status != tc.want {
				t.Errorf("status %d, want %d; body=%s", got.status, tc.want, got.body)
			}
			f.stillLocked(t, "after a request whose caller changed mid-body")
			if n := f.unlockRows(t); n != 0 {
				t.Errorf("%d user.unlock rows, want 0", n)
			}
		})
	}
}

var unlockLogLine = regexp.MustCompile(`(?i)unlock|re-?check`)

// Finding 2: the warning for a refused unlock is written once a minute per
// client address, as gauntlet's warnRefused does; the refusals still answer
// 429; after a minute it is written again.
func TestUnlock429WarningIsLoggedOncePerMinute(t *testing.T) {
	f := newUnlockFx(t)
	countRefusalLines := func(from int) (n int) {
		for _, l := range f.sys.log.all()[from:] {
			if unlockLogLine.MatchString(l) {
				n++
			}
		}
		return n
	}
	spend := func() {
		for i := range 5 {
			if status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": unlockWrongGuess}); status != http.StatusUnauthorized {
				t.Fatalf("guess %d: status %d, want 401; body=%s", i+1, status, body)
			}
		}
	}
	refused := func(n int) {
		for i := range n {
			if status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": testAdminPassword}); status != http.StatusTooManyRequests {
				t.Fatalf("refusal %d: status %d, want 429; body=%s", i+1, status, body)
			}
		}
	}

	mark := len(f.sys.log.all())
	spend()
	refused(4)
	if n := countRefusalLines(mark); n != 1 {
		t.Errorf("%d warning lines for 4 refusals inside one minute, want 1", n)
	}

	f.clk.Advance(61 * time.Second) // the budget's window and the log's minute both pass
	mark = len(f.sys.log.all())
	spend()
	refused(2)
	if n := countRefusalLines(mark); n != 1 {
		t.Errorf("%d warning lines after a minute, want 1 more", n)
	}
}

// Finding 3: the body limit is 64 KiB as on gauntlet's auth routes. A
// password of 5 KiB is judged as a password; one past the limit is 413.
func TestUnlockBodyLimitIs64KiB(t *testing.T) {
	f := newUnlockFx(t)
	long := strings.Repeat("a", 5<<10)
	status, body := f.unlock(t, f.admin, f.lockedID, map[string]string{"password": long})
	if status != http.StatusUnauthorized {
		t.Errorf("5 KiB password: status %d, want 401 (a wrong password); body=%.200s", status, body)
	}
	status, body = f.unlock(t, f.admin, f.lockedID, map[string]string{"password": strings.Repeat("a", 70<<10)})
	if status != http.StatusRequestEntityTooLarge {
		t.Errorf("70 KiB body: status %d, want 413; body=%.200s", status, body)
	}
	f.stillLocked(t, "after oversize and wrong bodies")
	if n := f.unlockRows(t); n != 0 {
		t.Errorf("%d user.unlock rows, want 0", n)
	}
}

// Finding 4: the 401 for a wrong password carries the WWW-Authenticate
// header gauntlet's own 401 at a re-check carries.
func TestUnlockWrongPasswordCarriesGauntletsAuthenticateHeader(t *testing.T) {
	f := newUnlockFx(t)
	adminID := f.user(t, testAdminName).ID

	// Gauntlet's own: the admin's own-account unlock with a wrong password.
	status, theirs, body := doReq(t, f.admin, http.MethodPost, f.url("/api/auth/users/"+adminID+"/unlock"),
		strings.NewReader(`{"password":"`+unlockWrongGuess+`","code":"000000"}`), withCSRF)
	if status != http.StatusUnauthorized {
		t.Fatalf("gauntlet's own re-check refusal: status %d, want 401; body=%s", status, body)
	}
	want := theirs.Get("WWW-Authenticate")
	if want == "" {
		t.Fatal("setup: gauntlet's 401 carries no WWW-Authenticate header")
	}

	status, ours, body := doReq(t, f.admin, http.MethodPost, f.url("/api/auth/users/"+f.lockedID+"/unlock"),
		strings.NewReader(`{"password":"`+unlockWrongGuess+`"}`), withCSRF)
	if status != http.StatusUnauthorized {
		t.Fatalf("wrong password: status %d, want 401; body=%s", status, body)
	}
	if got := ours.Get("WWW-Authenticate"); got != want {
		t.Errorf("WWW-Authenticate = %q, want gauntlet's %q", got, want)
	}
}
