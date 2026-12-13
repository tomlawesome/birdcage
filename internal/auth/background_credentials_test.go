package auth_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// SEC-8 (#258): X-Birdcage-Background: 1 skips use recording, and was honoured
// for any caller. The mark is only meaningful on a GET with no Authorization
// header (the dashboard's own cookie-session polling); on anything else it is
// ignored and the request counts as use. The existing tests in
// background_idle_test.go fix the cookie-session GET behaviour and must keep
// passing unchanged.

func mergeHeaders(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, p := range parts {
		for k, v := range p {
			out[k] = v
		}
	}
	return out
}

// tokenLastUsed reads /api/tokens as the admin and returns the named token's
// lastUsedAt as the server reports it ("" when it is unset or zero).
func tokenLastUsed(t *testing.T, admin *http.Client, base, id string) string {
	t.Helper()
	status, body := call(t, admin, http.MethodGet, base+"/api/tokens", nil, unmarked)
	if status != http.StatusOK {
		t.Fatalf("GET /api/tokens as the admin: status %d, want 200; body=%s", status, body)
	}
	var list []struct {
		ID         string `json:"id"`
		LastUsedAt string `json:"lastUsedAt"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		var wrapped struct {
			Tokens []struct {
				ID         string `json:"id"`
				LastUsedAt string `json:"lastUsedAt"`
			} `json:"tokens"`
		}
		if err2 := json.Unmarshal(body, &wrapped); err2 != nil {
			t.Fatalf("GET /api/tokens: unreadable body: %v; body=%s", err, body)
		}
		for _, tk := range wrapped.Tokens {
			list = append(list, struct {
				ID         string `json:"id"`
				LastUsedAt string `json:"lastUsedAt"`
			}{tk.ID, tk.LastUsedAt})
		}
	}
	for _, tk := range list {
		if tk.ID == id {
			if tk.LastUsedAt == "0001-01-01T00:00:00Z" {
				return ""
			}
			return tk.LastUsedAt
		}
	}
	t.Fatalf("token %s is not in GET /api/tokens: %s", id, body)
	return ""
}

// TestMarkedBearerRequestRecordsTokenUse: an API token used with the
// background mark is still a use of that token: lastUsedAt is set.
func TestMarkedBearerRequestRecordsTokenUse(t *testing.T) {
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL
	id, value := sys.createToken(t, admin, "marked-bearer")

	if got := tokenLastUsed(t, admin, base, id); got != "" {
		t.Fatalf("a fresh token already has lastUsedAt %q, want it unset", got)
	}
	status, body := call(t, newClient(t), http.MethodGet, base+"/api/canaries", nil,
		mergeHeaders(marked, map[string]string{"Authorization": "Bearer " + value}))
	if status != http.StatusOK {
		t.Fatalf("GET /api/canaries with Bearer and the mark: status %d, want 200; body=%s", status, body)
	}
	if got := tokenLastUsed(t, admin, base, id); got == "" {
		t.Errorf("lastUsedAt is unset after a Bearer GET /api/canaries carrying %s: 1; a credentialed request must record use whatever the mark says", backgroundHeader)
	}
}

// TestUnmarkedBearerRequestRecordsTokenUse: the control for the test above.
func TestUnmarkedBearerRequestRecordsTokenUse(t *testing.T) {
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	base := sys.server.URL
	id, value := sys.createToken(t, admin, "unmarked-bearer")

	status, body := call(t, newClient(t), http.MethodGet, base+"/api/canaries", nil, map[string]string{"Authorization": "Bearer " + value})
	if status != http.StatusOK {
		t.Fatalf("GET /api/canaries with Bearer: status %d, want 200; body=%s", status, body)
	}
	if got := tokenLastUsed(t, admin, base, id); got == "" {
		t.Errorf("lastUsedAt is unset after an unmarked Bearer request, want it set")
	}
}

// TestMarkedPostMovesTheIdleExpiry: the mark counts only on a GET. A POST with
// a cookie session and the mark is real activity, so it moves the idle expiry
// exactly as an unmarked request does (compare TestMarkedRequestDoesNotMoveTheIdleExpiry).
func TestMarkedPostMovesTheIdleExpiry(t *testing.T) {
	idle := auth.NewIdleClock(t)
	database := openDatabase(t)
	sys := startSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	idle.Arm(testIdleLimit) // set-up is done: only now does the short limit count
	base := sys.server.URL
	signed := time.Now()

	sleepUntil(signed.Add(testIdleLimit / 2))
	status, body := call(t, admin, http.MethodPost, base+"/api/tokens",
		map[string]string{"name": "marked-post", "password": testAdminPassword},
		mergeHeaders(marked, withCSRF))
	if status != http.StatusCreated && status != http.StatusOK {
		t.Fatalf("marked POST /api/tokens at half the idle limit: status %d, want 201; body=%s", status, body)
	}

	sleepUntil(signed.Add(testIdleLimit + time.Second))
	status, body = call(t, admin, http.MethodGet, base+"/api/stats", nil, unmarked)
	if status != http.StatusOK {
		t.Errorf("unmarked GET /api/stats %s after sign-in, %s after a marked POST, inside the %s idle limit: status %d, want 200 (a marked POST is real activity); body=%s",
			time.Since(signed).Round(time.Millisecond), testIdleLimit/2, testIdleLimit, status, body)
	}
}
