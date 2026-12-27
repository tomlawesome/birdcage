package auth_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/gauntlet"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// Issue #189 (specification sections 2 and 3.4): a sign-in through an identity
// provider is judged like any other. From a browser the account does not
// remember it is refused, or asked for a passkey; an admin's allowance lets
// the next one in, once; and a known browser in a new country is held when
// (and only when) a country provider answers. Everything goes through
// birdcage's own Service and routes, with a local stand-in identity provider.

const (
	ssoClientID     = "birdcage-test-client"
	ssoSubjectAdmin = "subject-admin"
	ssoSubjectUser  = "subject-person"
	ssoPersonName   = "sso-person"
	ssoPasskeyHost  = "birdcage.example.net" // the host of ssoTestPublicURL
)

// fakeIDP is an identity provider on a local port: discovery, keys and a token
// endpoint that signs whatever identity the test last set. It follows no
// redirect itself; ssoSignIn drives the browser's two requests by hand.
type fakeIDP struct {
	server *httptest.Server
	key    *rsa.PrivateKey

	mu                       sync.Mutex
	subject, name, wantNonce string
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate the provider's key: %v", err)
	}
	p := &fakeIDP{key: key}
	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Errorf("fake provider: write answer: %v", err)
		}
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		base := p.server.URL
		writeJSON(w, map[string]any{
			"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
			"jwks_uri": base + "/jwks", "response_types_supported": []string{"code"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		pub := p.key.PublicKey
		writeJSON(w, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "test-key",
			"n": b64url(pub.N.Bytes()), "e": b64url(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		p.mu.Lock()
		subject, name, nonce := p.subject, p.name, p.wantNonce
		p.mu.Unlock()
		now := time.Now().Unix()
		header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "test-key"})
		if err != nil {
			t.Errorf("fake provider: %v", err)
			return
		}
		payload, err := json.Marshal(map[string]any{
			"iss": p.server.URL, "sub": subject, "aud": ssoClientID, "exp": now + 3600, "iat": now,
			"nonce": nonce, "preferred_username": name,
		})
		if err != nil {
			t.Errorf("fake provider: %v", err)
			return
		}
		input := b64url(header) + "." + b64url(payload)
		sum := sha256.Sum256([]byte(input))
		sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
		if err != nil {
			t.Errorf("fake provider: sign: %v", err)
			return
		}
		writeJSON(w, map[string]any{
			"access_token": "fake-access-token", "token_type": "Bearer", "expires_in": 3600,
			"id_token": input + "." + b64url(sig),
		})
	})
	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

// ssoSignIn is a browser signing in through the provider as subject: it starts
// at birdcage, follows the redirect to the provider's address only far enough
// to read the state and nonce, and returns to birdcage's callback. It answers
// the callback's redirect target.
func (p *fakeIDP) ssoSignIn(t *testing.T, base string, c *http.Client, subject, name string) string {
	t.Helper()
	status, header, body := doReq(t, c, http.MethodGet, base+"/api/auth/oidc/login", nil, nil)
	if status != http.StatusFound {
		t.Fatalf("start SSO: status %d, want 302; body=%s", status, body)
	}
	to, err := url.Parse(header.Get("Location"))
	if err != nil || !strings.HasPrefix(to.String(), p.server.URL+"/authorize") {
		t.Fatalf("start SSO sent the browser to %q, want the provider's authorize address (err %v)", header.Get("Location"), err)
	}
	q := to.Query()
	p.mu.Lock()
	p.subject, p.name, p.wantNonce = subject, name, q.Get("nonce")
	p.mu.Unlock()
	status, header, body = doReq(t, c, http.MethodGet, base+"/api/auth/oidc/callback?code=fake-code&state="+url.QueryEscape(q.Get("state")), nil, nil)
	if status != http.StatusFound {
		t.Fatalf("SSO callback: status %d, want 302; body=%s", status, body)
	}
	return header.Get("Location")
}

// newSSOHoldFx is a running service with single sign-on on, on a clock the test
// moves. The first admin is signed in at f.admin, the one browser that account
// remembers, and has a passkey made for this address: with passkeys working an
// admin route answers only to an admin with one. holdSecondAdmin is a second
// admin with a local password and a passkey made for targetRPID, usable at
// this address only when that is ssoPasskeyHost; it is the account the tests
// sign in to through the provider, so the first admin can read the holds route.
// The service is started with no public address first (making an admin with no
// passkey needs that) and then restarted with single sign-on, as an upgrade
// does.
func newSSOHoldFx(t *testing.T, targetRPID string) (*unlockFx, *fakeIDP) {
	t.Helper()
	idp := newFakeIDP(t)
	f := newHoldFx(t, "")
	f.clk.Advance(31 * time.Second)
	if status, body := post(t, f.admin, f.url("/api/auth/users"), map[string]string{
		"username": holdSecondAdmin, "password": holdViewerPassword, "role": "admin",
		"adminPassword": testAdminPassword, "adminCode": totpCode(t, f.secret, f.sys.counter()),
	}); status != http.StatusCreated {
		t.Fatalf("create a second admin: status %d; body=%s", status, body)
	}
	users := openAccounts(t, f.sys.database, f.key)
	for name, rpID := range map[string]string{testAdminName: ssoPasskeyHost, holdSecondAdmin: targetRPID} {
		if _, err := users.AddPasskey(f.holdUserAs(t, f.admin, name).ID, gauntlet.Passkey{
			ID: []byte("made-up-credential-" + name), PublicKey: []byte("made-up-public-key"),
			RPID: rpID, Name: "made-up key", CreatedAt: f.clk.Now(),
		}); err != nil {
			t.Fatalf("store %s's passkey: %v", name, err)
		}
	}
	database := f.sys.database
	f.sys.server.Close()
	f.sys.svc.Close()
	f.sys = startSystemWith(t, database, auth.Config{
		Key: f.key, PublicURL: ssoTestPublicURL, OIDCIssuer: idp.server.URL,
		OIDCClientID: ssoClientID, OIDCClientSecret: "fake-client-secret-for-tests",
	})
	f.sys.now = f.clk.Now
	status, body := f.adminLogin(t, f.admin)
	f.wantIn(t, "the first admin in their own browser", f.admin, status, body)
	return f, idp
}

// linkSecondAdmin links holdSecondAdmin to the provider's identity subject,
// as an admin does from the settings, through the store beside the service,
// and signs it in once from its own browser so that it remembers one.
func (f *unlockFx) linkSecondAdmin(t *testing.T, idp *fakeIDP, subject string) *http.Client {
	t.Helper()
	id := f.holdUserAs(t, f.admin, holdSecondAdmin).ID
	if err := openAccounts(t, f.sys.database, f.key).LinkOIDCIdentity(id, idp.server.URL, subject, f.clk.Now()); err != nil {
		t.Fatalf("link the second admin to the provider: %v", err)
	}
	own := newClient(t)
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), own, subject, holdSecondAdmin); got != "/" {
		t.Fatalf("first SSO sign-in is sent to %q, want /", got)
	}
	if !f.signedIn(t, own) {
		t.Fatal("the first SSO sign-in did not sign in")
	}
	return own
}

// heldEntries reads the holds route as the signed-in first admin and returns
// the entries of kind held.
func (f *unlockFx) heldEntries(t *testing.T) []holdEntry {
	t.Helper()
	status, body := call(t, f.admin, http.MethodGet, f.url(holdsPath), nil, marked)
	var out struct {
		Holds []holdEntry `json:"holds"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &out) != nil {
		t.Fatalf("GET %s: status %d; body=%s", holdsPath, status, body)
	}
	var held []holdEntry
	for _, e := range out.Holds {
		if e.Kind == "held" {
			held = append(held, e)
		}
	}
	return held
}

func (f *unlockFx) wantNoEscapeCode(t *testing.T, what string) {
	t.Helper()
	for _, line := range f.sys.log.all() {
		if strings.Contains(line, "escape code") {
			t.Errorf("%s: an escape code was written: %q", what, line)
		}
	}
}

// Cases 1 and 2: the account already remembers a browser, and a new browser
// signs in through the provider. With no passkey that works at this address
// the sign-in is refused; with one, the browser is sent to prove it. Either
// way nobody is signed in, no escape code is written (the sign-in came by SSO),
// and birdcage's holds route shows the hold, with `sso` true only for an
// account with no local password.
func TestSSOUnknownBrowserIsRefusedOrAskedForAPasskey(t *testing.T) {
	for _, tc := range []struct {
		name         string
		rpID         string
		noPassword   bool
		wantRedirect string
	}{
		{"passkey not for this address, local password too", "other.example.net", false, "/?ssoError=refused"},
		{"passkey not for this address, no local password", "other.example.net", true, "/?ssoError=refused"},
		{"usable passkey, local password too", ssoPasskeyHost, false, "/?prove=1"},
		{"usable passkey, no local password", ssoPasskeyHost, true, "/?prove=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, idp := newSSOHoldFx(t, tc.rpID)
			if tc.noPassword {
				dropLocalPassword(t, f.sys.database, f.key, holdSecondAdmin)
			}
			f.linkSecondAdmin(t, idp, ssoSubjectAdmin)

			f.clk.Advance(time.Second)
			fresh := newClient(t)
			if got := idp.ssoSignIn(t, f.url(""), fresh, ssoSubjectAdmin, holdSecondAdmin); got != tc.wantRedirect {
				t.Errorf("the browser is sent to %q, want %q", got, tc.wantRedirect)
			}
			if f.signedIn(t, fresh) {
				t.Error("the new browser is signed in")
			}
			f.wantNoEscapeCode(t, "held SSO sign-in")

			held := f.heldEntries(t)
			if len(held) != 1 || held[0].Username != holdSecondAdmin {
				t.Fatalf("holds route: %+v, want one held entry for %s", held, holdSecondAdmin)
			}
			if held[0].SSO != tc.noPassword {
				t.Errorf("held entry sso = %v, want %v (true only with no local password)", held[0].SSO, tc.noPassword)
			}
			if held[0].Country {
				t.Error("held entry says it was held for its country; it was a new browser")
			}
		})
	}
}

// Case 3: after an admin allows it, the next provider sign-in from that
// browser gets in, and the one after it is held again.
func TestSSOAllowedByAnAdminGetsInOnce(t *testing.T) {
	f, idp := newSSOHoldFx(t, "other.example.net")
	own := newClient(t)
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), own, ssoSubjectUser, ssoPersonName); got != "/" {
		t.Fatalf("first SSO sign-in is sent to %q, want /", got)
	}
	if !f.signedIn(t, own) {
		t.Fatal("the first SSO sign-in did not sign in")
	}
	id := f.holdUserAs(t, f.admin, ssoPersonName).ID

	other := newClient(t)
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), other, ssoSubjectUser, ssoPersonName); got != "/?ssoError=refused" {
		t.Fatalf("sign-in from a new browser is sent to %q, want /?ssoError=refused", got)
	}
	if f.signedIn(t, other) {
		t.Fatal("the new browser is signed in before an admin allowed it")
	}
	held := f.heldEntries(t)
	if len(held) != 1 || held[0].Username != ssoPersonName || !held[0].SSO {
		t.Fatalf("holds route: %+v, want one held entry for %s with sso true", held, ssoPersonName)
	}

	if status, body := post(t, f.admin, f.url("/api/auth/users/"+id+"/allow-sign-in"), map[string]string{"password": testAdminPassword}); status != http.StatusOK {
		t.Fatalf("allow: status %d, want 200; body=%s", status, body)
	}
	if held := f.heldEntries(t); len(held) != 0 {
		t.Errorf("holds route after the allowance: %+v, want none", held)
	}
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), other, ssoSubjectUser, ssoPersonName); got != "/" {
		t.Fatalf("the allowed sign-in is sent to %q, want /", got)
	}
	if !f.signedIn(t, other) {
		t.Fatal("the allowed browser is not signed in")
	}

	third := newClient(t)
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), third, ssoSubjectUser, ssoPersonName); got != "/?ssoError=refused" {
		t.Errorf("the sign-in after the allowed one is sent to %q, want /?ssoError=refused", got)
	}
	if f.signedIn(t, third) {
		t.Error("a second new browser got in on one allowance")
	}
	f.wantNoSecret(t, testAdminPassword)
}

// Case 4, the parts birdcage lets a test reach: the country is looked up only
// when a country provider is configured. With none, an account that remembers
// another country within 90 days is not held for a sign-in from its own
// browser, by password or through the provider.
//
// Not covered here: the held-for-its-country case, and a provider that is
// configured but does not know the address. Birdcage builds its country
// lookup from a downloaded provider file (Config.IPinfoToken or MaxMind keys,
// fetched from the provider's own address on start), has no seam for local
// data or for the download address, and gauntlet looks up only public
// addresses, never an RFC 5737 or loopback one.
func TestNoCountryProviderMeansNoHoldForACountry(t *testing.T) {
	f, idp := newSSOHoldFx(t, "other.example.net")
	f.createViewer(t)
	viewerID := f.holdUserAs(t, f.admin, holdViewerName).ID
	own := newClient(t)
	status, body := f.viewerLogin(t, own)
	f.wantIn(t, "first password sign-in", own, status, body)
	ssoOwn := newClient(t)
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), ssoOwn, ssoSubjectUser, ssoPersonName); got != "/" {
		t.Fatalf("first SSO sign-in is sent to %q, want /", got)
	}
	ssoID := f.holdUserAs(t, f.admin, ssoPersonName).ID

	// Both accounts remember another country, seen a day ago.
	users := openAccounts(t, f.sys.database, f.key)
	f.clk.Advance(24 * time.Hour)
	for _, id := range []string{viewerID, ssoID} {
		if _, err := users.RememberSignIn(id, "", "PT", nil, f.clk.Now().Add(-24*time.Hour)); err != nil {
			t.Fatalf("remember a country: %v", err)
		}
	}

	status, body = f.viewerLogin(t, own)
	f.wantIn(t, "password sign-in from the known browser with another country on record", own, status, body)
	f.clk.Advance(time.Second)
	if got := idp.ssoSignIn(t, f.url(""), ssoOwn, ssoSubjectUser, ssoPersonName); got != "/" {
		t.Errorf("SSO sign-in from the known browser is sent to %q, want /", got)
	}
	status, body = f.adminLogin(t, f.admin) // the day's wait ended their session
	f.wantIn(t, "the first admin again", f.admin, status, body)
	if held := f.heldEntries(t); len(held) != 0 {
		t.Errorf("holds route: %+v, want none with no country provider", held)
	}
}
