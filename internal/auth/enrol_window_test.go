package auth_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// firstFactorWindow is gauntlet's five-minute first-factor enrolment window
// (ADR-0019). The "after the window" test moves the gate clock past it.
const firstFactorWindow = 5 * time.Minute

// registerNoSecondStep creates the first admin and signs out, leaving an
// account with no second step.
func (s *system) registerNoSecondStep(t *testing.T) {
	t.Helper()
	codes := s.log.setupCodes()
	if len(codes) != 1 {
		t.Fatalf("setup codes in the log = %v, want exactly one", codes)
	}
	c := newClient(t)
	s.browser = c
	status, body := post(t, c, s.server.URL+"/api/auth/register", map[string]string{
		"username": testAdminName, "password": testAdminPassword, "setupCode": codes[0],
	})
	if status != http.StatusCreated {
		t.Fatalf("register: status %d; body=%s", status, body)
	}
}

// passwordSignIn signs the account in with its password only, from the
// browser it was set up in.
func (s *system) passwordSignIn(t *testing.T) *http.Client {
	t.Helper()
	c := signedOutBrowser(t, s.server.URL, s.browser)
	status, body := post(t, c, s.server.URL+"/api/auth/login", map[string]string{"username": testAdminName, "password": testAdminPassword})
	if status != http.StatusOK {
		t.Fatalf("password sign-in: status %d; body=%s", status, body)
	}
	return c
}

// 1. Straight after a password sign-in, enrolment needs no password.
func TestEnrolWindowSignInThenEnrolWithoutPassword(t *testing.T) {
	s := startSystem(t, openDatabase(t), testKey(1))
	s.registerNoSecondStep(t)
	c := s.passwordSignIn(t)
	status, body := post(t, c, s.server.URL+"/api/auth/totp/enrol", struct{}{})
	if status != http.StatusOK || !strings.Contains(string(body), "secret") {
		t.Fatalf("totp/enrol without password after sign-in: status %d, want 200 with a secret; body=%s", status, body)
	}
}

// 4. The session register itself issues carries the window too.
func TestEnrolWindowAfterRegisterWithoutPassword(t *testing.T) {
	s := startSystem(t, openDatabase(t), testKey(2))
	codes := s.log.setupCodes()
	if len(codes) != 1 {
		t.Fatalf("setup codes = %v", codes)
	}
	c := newClient(t)
	status, body := post(t, c, s.server.URL+"/api/auth/register", map[string]string{
		"username": testAdminName, "password": testAdminPassword, "setupCode": codes[0],
	})
	if status != http.StatusCreated {
		t.Fatalf("register: status %d; body=%s", status, body)
	}
	status, body = post(t, c, s.server.URL+"/api/auth/totp/enrol", struct{}{})
	if status != http.StatusOK {
		t.Fatalf("totp/enrol without password right after register: status %d, want 200; body=%s", status, body)
	}
}

// 2. After the window, enrolment without the password is 401 password-required.
func TestEnrolWindowClosesAfterFiveMinutes(t *testing.T) {
	// The gate clock is package state, so this test is not parallel. It
	// moves 5m05s on, well inside the one-hour session idle limit, so the
	// session stays valid and only the enrolment window has closed.
	var mu sync.Mutex
	offset := time.Duration(0)
	auth.SetGateClock(t, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return time.Now().Add(offset)
	})
	s := startSystem(t, openDatabase(t), testKey(3))
	s.registerNoSecondStep(t)
	c := s.passwordSignIn(t)
	mu.Lock()
	offset = firstFactorWindow + 5*time.Second
	mu.Unlock()
	status, body := post(t, c, s.server.URL+"/api/auth/totp/enrol", struct{}{})
	if status != http.StatusUnauthorized || problemType(body) == "" || !strings.Contains(problemType(body), "password-required") {
		t.Fatalf("totp/enrol without password after the window: status %d type %q, want 401 password-required; body=%s", status, problemType(body), body)
	}
	status, body = post(t, c, s.server.URL+"/api/auth/totp/enrol", map[string]string{"password": testAdminPassword})
	if status != http.StatusOK {
		t.Fatalf("totp/enrol with password after the window: status %d, want 200; body=%s", status, body)
	}
}

// 3. GET /api/auth/session carries passwordFresh while enrolment is required.
func TestSessionCarriesPasswordFresh(t *testing.T) {
	s := startSystem(t, openDatabase(t), testKey(4))
	s.registerNoSecondStep(t)
	c := s.passwordSignIn(t)
	status, body := call(t, c, http.MethodGet, s.server.URL+"/api/auth/session", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("GET session: status %d; body=%s", status, body)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("session body: %v; %s", err, body)
	}
	if got["mustEnrolSecondFactor"] != true {
		t.Fatalf("mustEnrolSecondFactor = %v, want true; body=%s", got["mustEnrolSecondFactor"], body)
	}
	if got["passwordFresh"] != true {
		t.Fatalf("passwordFresh = %v, want true; body=%s", got["passwordFresh"], body)
	}
}
