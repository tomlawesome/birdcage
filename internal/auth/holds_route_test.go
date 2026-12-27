package auth_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"
	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/authstore"
)

// Issue #189, slice 2 (specification 3.4, tests 14a to 14c): GET
// /api/settings/sign-in-holds is the data of the band under the top bar. It is
// an admin's read, it names every hold an account has (an account with two
// holds twice), it never says what browser or from where, and when the
// dashboard marks it as a background request it does not move the session's
// idle expiry.

const (
	holdsPath      = "/api/settings/sign-in-holds"
	holdsPassword  = "pebble garnet sorrel 44 lantern"
	holdsWrong     = "wrong-holds-guess-zz91"
	holdsAgentMark = "Mozilla/5.0 (X11; Linux x86_64) InventedBrowser/9.9 holds-marker"
	holdsCountry   = "PT"
)

// holdEntry is one entry of the answer.
type holdEntry struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Kind     string `json:"kind"`
	Until    string `json:"until"`
	At       string `json:"at"`
	SSO      bool   `json:"sso"`
	Country  bool   `json:"country"`
}

type holdsFx struct {
	sys    *system
	clk    *fakeClock
	secret string
	admin  *http.Client
	ids    map[string]string // account name to id
	heldAt time.Time
}

func (f *holdsFx) url(path string) string { return f.sys.server.URL + path }

func (f *holdsFx) wrong(t *testing.T, name string, n int) {
	t.Helper()
	for range n {
		call(t, newClient(t), http.MethodPost, f.url("/api/auth/login"), map[string]string{"username": name, "password": holdsWrong}, withCSRF)
	}
}

// read returns the raw body and the decoded entries of the holds route as the admin.
func (f *holdsFx) read(t *testing.T) (string, []holdEntry) {
	t.Helper()
	status, body := call(t, f.admin, http.MethodGet, f.url(holdsPath), nil, marked)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200; body=%s", holdsPath, status, body)
	}
	var out struct {
		Holds []holdEntry `json:"holds"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("GET %s: not JSON: %v; body=%s", holdsPath, err, body)
	}
	return string(body), out.Holds
}

// listed is what GET /api/auth/users says about one account's times.
func (f *holdsFx) listed(t *testing.T, name string) (locked, disabled time.Time) {
	t.Helper()
	status, body := call(t, f.admin, http.MethodGet, f.url("/api/auth/users"), nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list users: status %d; body=%s", status, body)
	}
	var users []struct {
		Username      string    `json:"username"`
		LockedUntil   time.Time `json:"lockedUntil"`
		DisabledUntil time.Time `json:"disabledUntil"`
	}
	if err := json.Unmarshal(body, &users); err != nil {
		t.Fatalf("list users: %v; body=%s", err, body)
	}
	for _, u := range users {
		if u.Username == name {
			return u.LockedUntil, u.DisabledUntil
		}
	}
	t.Fatalf("no account named %q", name)
	return
}

// Names of the accounts (invented). In the order the answer must list them:
// bryn disabled (and locked too, which must not show); then held: cole, elm,
// fern; then locked: ash, elm. dara's lock has run out; gil has nothing.
const (
	hAsh, hBryn, hCole, hDara, hElm, hFern, hGil = "ash-locked", "bryn-disabled", "cole-held", "dara-expired", "elm-both", "fern-held", "gil-quiet"
)

// newHoldsFx builds the gate's own states, on a clock the test moves: ash and
// elm locked out by five wrong passwords; bryn disabled by fifty in a row and
// locked as the fiftieth lands; dara's lockout already over; cole, elm and
// fern holding a held sign-in (written through a second handle on the accounts
// document, as `birdcage auth forget-browsers` is, because the gate holds
// sign-ins only under the policy slice 4 switches on).
func newHoldsFx(t *testing.T) *holdsFx {
	t.Helper()
	clk := newFakeClock()
	key := testKey(7)
	sys := startSystemOnClock(t, openDatabase(t), key, clk)
	f := &holdsFx{sys: sys, clk: clk, ids: map[string]string{}}
	first := newClient(t)
	f.secret = sys.registerFirstAdmin(t, first)
	for _, name := range []string{hAsh, hBryn, hCole, hDara, hElm, hFern, hGil} {
		if status, body := post(t, first, f.url("/api/auth/users"), map[string]string{"username": name, "password": holdsPassword, "role": "user"}); status != http.StatusCreated {
			t.Fatalf("create %s: status %d; body=%s", name, status, body)
		}
	}
	f.admin = first
	clk.Advance(2 * time.Minute)
	f.admin = sys.signIn(t, f.secret)
	status, body := call(t, f.admin, http.MethodGet, f.url("/api/auth/users"), nil, nil)
	var users []struct{ ID, Username string }
	if status != http.StatusOK || json.Unmarshal(body, &users) != nil {
		t.Fatalf("list users: status %d; body=%s", status, body)
	}
	for _, u := range users {
		f.ids[u.Username] = u.ID
	}

	// dara: locked out once, and it is over.
	f.wrong(t, hDara, 5)
	clk.Advance(61 * time.Minute)
	// bryn: forty-five wrong passwords in nine rounds an hour apart, then the
	// last five at once: disabled, and locked out as that round lands.
	for range 9 {
		f.wrong(t, hBryn, 5)
		clk.Advance(61 * time.Minute)
	}
	f.wrong(t, hBryn, 5)
	clk.Advance(2 * time.Minute)
	f.admin = sys.signIn(t, f.secret)
	// ash and elm: two lockouts each (1 minute, then 3), a minute apart so the
	// address's own brake never refuses a round. Both are locked at the end.
	for range 2 {
		f.wrong(t, hAsh, 5)
		clk.Advance(61 * time.Second)
		f.wrong(t, hElm, 5)
		clk.Advance(61 * time.Second)
	}

	if l, d := f.listed(t, hBryn); l.IsZero() || d.IsZero() {
		t.Fatalf("fixture: bryn lockedUntil=%v disabledUntil=%v, want both set", l, d)
	}
	if l, _ := f.listed(t, hAsh); l.IsZero() {
		t.Fatal("fixture: ash is not locked out")
	}
	if l, _ := f.listed(t, hElm); l.IsZero() {
		t.Fatal("fixture: elm is not locked out")
	}
	if l, d := f.listed(t, hDara); !l.IsZero() || !d.IsZero() {
		t.Fatalf("fixture: dara lockedUntil=%v disabledUntil=%v, want neither (her lockout is over)", l, d)
	}

	sealed, err := persist.Encrypt(authstore.NewBackend(sys.database, "accounts"), key, persist.EncryptOptions{Label: "accounts"})
	if err != nil {
		t.Fatalf("persist.Encrypt: %v", err)
	}
	users2, err := gauntlet.OpenStore(sealed, gauntlet.Options{
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), ProductName: "birdcage",
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		t.Fatalf("open accounts: %v", err)
	}
	f.heldAt = clk.Now().Add(-10 * time.Minute).UTC().Truncate(time.Second)
	for name, country := range map[string]string{hCole: "", hElm: "", hFern: holdsCountry} {
		held := gauntlet.HeldSignIn{At: f.heldAt, Outcome: "refused", UserAgent: holdsAgentMark, Country: country}
		if name == hFern {
			held.At = f.heldAt.Add(time.Minute)
		}
		if err := users2.HoldSignIn(f.ids[name], held); err != nil {
			t.Fatalf("hold a sign-in for %s: %v", name, err)
		}
	}
	return f
}

// 14a: with nothing held the answer is exactly this, the poll's usual 12 bytes.
func TestHoldsRouteWithNothingHeldIsAnEmptyList(t *testing.T) {
	sys := startSystem(t, openDatabase(t), testKey('a'))
	admin := sys.signInFirstAdmin(t)
	status, body := call(t, admin, http.MethodGet, sys.server.URL+holdsPath, nil, marked)
	if status != http.StatusOK || strings.TrimSpace(strings.ReplaceAll(string(body), " ", "")) != `{"holds":[]}` {
		t.Fatalf("no holds: status %d, body %q, want 200 and {\"holds\":[]}", status, body)
	}
}

// 14a: the three kinds, in order, with the right times; an account with two
// holds twice; a disabled account that is also locked once; an expired lock
// absent; and the answer follows the clock.
func TestHoldsRouteListsEachHoldInOrder(t *testing.T) {
	f := newHoldsFx(t)
	_, got := f.read(t)
	type want struct{ name, kind string }
	order := []want{{hBryn, "disabled"}, {hCole, "held"}, {hElm, "held"}, {hFern, "held"}, {hAsh, "locked"}, {hElm, "locked"}}
	var names []want
	for _, e := range got {
		names = append(names, want{e.Username, e.Kind})
	}
	if !slices.Equal(names, order) {
		t.Fatalf("entries (name, kind) = %v, want %v (disabled, held, locked; then by username; elm twice; bryn once; dara and gil not at all)", names, order)
	}
	for _, e := range got {
		if e.ID != f.ids[e.Username] {
			t.Errorf("%s %s: id %q, want the account's id %q", e.Username, e.Kind, e.ID, f.ids[e.Username])
		}
		lockedUntil, disabledUntil := f.listed(t, e.Username)
		switch e.Kind {
		case "disabled":
			if u, err := time.Parse(time.RFC3339Nano, e.Until); err != nil || !u.Equal(disabledUntil) {
				t.Errorf("%s disabled: until %q, want %v", e.Username, e.Until, disabledUntil)
			}
			if e.At != "" {
				t.Errorf("%s disabled: carries at %q", e.Username, e.At)
			}
		case "locked":
			if u, err := time.Parse(time.RFC3339Nano, e.Until); err != nil || !u.Equal(lockedUntil) {
				t.Errorf("%s locked: until %q, want %v", e.Username, e.Until, lockedUntil)
			}
			if e.At != "" {
				t.Errorf("%s locked: carries at %q", e.Username, e.At)
			}
		case "held":
			wantAt := f.heldAt
			if e.Username == hFern {
				wantAt = f.heldAt.Add(time.Minute)
			}
			if a, err := time.Parse(time.RFC3339Nano, e.At); err != nil || !a.Equal(wantAt) {
				t.Errorf("%s held: at %q, want %v", e.Username, e.At, wantAt)
			}
			if e.Until != "" {
				t.Errorf("%s held: carries until %q", e.Username, e.Until)
			}
			if wantCountry := e.Username == hFern; e.Country != wantCountry {
				t.Errorf("%s held: country %v, want %v (true only when one was looked up)", e.Username, e.Country, wantCountry)
			}
		}
	}

	// The answer follows the clock: two hours on, every lockout is over, the
	// day's disable and the held notes are not.
	f.clk.Advance(2 * time.Hour)
	f.admin = f.sys.signIn(t, f.secret)
	_, later := f.read(t)
	names = nil
	for _, e := range later {
		names = append(names, want{e.Username, e.Kind})
	}
	if wantLater := []want{{hBryn, "disabled"}, {hCole, "held"}, {hElm, "held"}, {hFern, "held"}}; !slices.Equal(names, wantLater) {
		t.Errorf("two hours later entries = %v, want %v (locks have run out, so they are gone)", names, wantLater)
	}
}

// 14b: the answer holds no browser description and no address, and the
// country is a yes or no.
func TestHoldsRouteSaysNothingOfTheBrowser(t *testing.T) {
	f := newHoldsFx(t)
	body, _ := f.read(t)
	for _, leak := range []string{"InventedBrowser", "Mozilla", "holds-marker", "X11", "userAgent", "127.0.0.1", `"` + holdsCountry + `"`} {
		if strings.Contains(body, leak) {
			t.Errorf("the answer holds %q: %s", leak, body)
		}
	}
	var raw struct {
		Holds []map[string]any `json:"holds"`
	}
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	allowed := map[string]bool{"id": true, "username": true, "kind": true, "until": true, "at": true, "sso": true, "country": true}
	for _, h := range raw.Holds {
		for k, v := range h {
			if !allowed[k] {
				t.Errorf("entry %v has a field %q the specification does not list", h["username"], k)
			}
			if k == "country" || k == "sso" {
				if _, ok := v.(bool); !ok {
					t.Errorf("entry %v: %s is %v (%T), want a boolean", h["username"], k, v, v)
				}
			}
		}
	}
}

// 14b: admin only, as the other /api/settings/ reads.
func TestHoldsRouteIsAdminOnly(t *testing.T) {
	sys := startSystem(t, openDatabase(t), testKey('a'))
	admin := sys.signInFirstAdmin(t)
	token := sys.mintReadToken(t, admin)
	plain := sys.signInPlainUser(t, admin)
	for _, r := range []struct {
		name   string
		client *http.Client
		header map[string]string
		want   int
	}{
		{"admin", admin, nil, http.StatusOK},
		{"non-admin", plain, nil, http.StatusForbidden},
		{"read token", newClient(t), map[string]string{"Authorization": "Bearer " + token}, http.StatusNotFound},
		{"no session", newClient(t), nil, http.StatusUnauthorized},
	} {
		status, body := call(t, r.client, http.MethodGet, sys.server.URL+holdsPath, nil, r.header)
		if status != r.want {
			t.Errorf("%s: status %d, want %d; body=%s", r.name, status, r.want, body)
		}
		if r.want != http.StatusOK && strings.Contains(string(body), `"holds"`) {
			t.Errorf("%s: a refusal that carries a holds list: %s", r.name, body)
		}
	}
}

// 14c: a marked background read does not move the idle expiry; an unmarked
// one does (the control).
func TestHoldsRouteMarkedReadDoesNotMoveTheIdleExpiry(t *testing.T) {
	for _, c := range []struct {
		name   string
		header map[string]string
		want   int
	}{
		{"marked", marked, http.StatusUnauthorized},
		{"unmarked", unmarked, http.StatusOK},
	} {
		t.Run(c.name, func(t *testing.T) {
			auth.SetSessionIdle(t, testIdleLimit)
			clk := newFakeClock()
			sys := startSystemOnClock(t, openDatabase(t), testKey('a'), clk)
			admin := sys.signInFirstAdmin(t)
			base := sys.server.URL

			clk.Advance(testIdleLimit / 2)
			if status, body := call(t, admin, http.MethodGet, base+holdsPath, nil, c.header); status != http.StatusOK {
				t.Fatalf("%s GET %s at half the idle limit: status %d, want 200; body=%s", c.name, holdsPath, status, body)
			}
			clk.Advance(testIdleLimit/2 + time.Second)
			if status, body := call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked); status != c.want {
				t.Errorf("unmarked GET /api/stats just past the limit counted from sign-in, after one %s read of the holds: status %d, want %d; body=%s", c.name, status, c.want, body)
			}
		})
	}
}
