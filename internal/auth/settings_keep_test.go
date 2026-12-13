package auth_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49, the keep-for screen (spec note 80852): TK4's refusals (K6) and
// TK9 (K8). GET /api/settings/keep is admin only (a session whose account
// is an admin; no read API token) and PUT /api/admin/settings/keep/{kind} is
// behind adminGuard, as every admin write route is.
//
// Names pinned: api.NewAdminHandlerWithKeep (see internal/api/settings_keep_test.go);
// GET /api/settings/keep is served by api.NewHandler and guarded in internal/auth.

const (
	keepGet = "/api/settings/keep"
	keepPut = "/api/admin/settings/keep/alerts"
)

func startKeepSystem(t *testing.T, database dbHandle) *system {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	publicURL := "http://" + server.Listener.Addr().String()
	logger, capture := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{Key: testKey('a'), PublicURL: publicURL}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()
	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandler(database, nil, "test"))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "<!doctype html>") })
	admin := api.NewAdminHandlerWithKeep(database, nil, &recordingRunner{}, svc.StepUp,
		api.StorageConfig{Retention: store.RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}})
	server.Config.Handler = svc.WrapWithAdmin(mux, admin)
	server.Start()
	t.Cleanup(server.Close)
	return &system{svc: svc, log: capture, server: server, database: database}
}

func keepRows(t *testing.T, database dbHandle) int {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE '%_keep_days'`).Scan(&n); err != nil {
		t.Fatalf("count keep rows: %v", err)
	}
	return n
}

// TK4: GET is admin only.
func TestTK4_GetKeepIsAdminOnly(t *testing.T) {
	database := openDatabase(t)
	sys := startKeepSystem(t, database)
	admin := sys.signInFirstAdmin(t)
	token := sys.mintReadToken(t, admin)
	plain := sys.signInPlainUser(t, admin)
	url := sys.server.URL + keepGet

	if status, body := call(t, admin, http.MethodGet, url, nil, nil); status != http.StatusOK {
		t.Errorf("admin: status %d, want 200; body=%s", status, body)
	}
	if status, body := call(t, plain, http.MethodGet, url, nil, nil); status != http.StatusForbidden {
		t.Errorf("non-admin account: status %d, want 403; body=%s", status, body)
	}
	if status, body := call(t, newClient(t), http.MethodGet, url, nil, map[string]string{"Authorization": "Bearer " + token}); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("read token: status %d, want 403 or 404 (never the body); body=%s", status, body)
	}
	if status, body := call(t, newClient(t), http.MethodGet, url, nil, nil); status != http.StatusUnauthorized {
		t.Errorf("no credential: status %d, want 401; body=%s", status, body)
	}
}

// TK9: the admin guard in front of PUT; every refusal stores nothing.
func TestTK9_PutKeepIsGuardedLikeEveryAdminRoute(t *testing.T) {
	database := openDatabase(t)
	sys := startKeepSystem(t, database)
	admin := sys.signInFirstAdmin(t)
	token := sys.mintReadToken(t, admin)
	plain := sys.signInPlainUser(t, admin)
	url := sys.server.URL + keepPut
	body := map[string]any{"days": 365, "from": 180}

	check := func(name string, c *http.Client, header map[string]string, want int) {
		t.Helper()
		if status, b := call(t, c, http.MethodPut, url, body, header); status != want {
			t.Errorf("%s: status %d, want %d; body=%s", name, status, want, b)
		}
	}
	tokenHeader := originOf(sys)
	tokenHeader["Authorization"] = "Bearer " + token
	check("read token", newClient(t), tokenHeader, http.StatusNotFound)
	check("no credential", newClient(t), originOf(sys), http.StatusUnauthorized)
	check("non-admin account", plain, originOf(sys), http.StatusForbidden)
	check("admin without X-Requested-With", admin, map[string]string{"Origin": sys.server.URL}, http.StatusForbidden)
	check("admin with a foreign Origin", admin, map[string]string{csrfHeader: csrfValue, "Origin": "https://evil.example.net"}, http.StatusForbidden)
	check("admin, cross-site, no Origin", admin, map[string]string{csrfHeader: csrfValue, "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden)
	if n := keepRows(t, database); n != 0 {
		t.Fatalf("keep rows after refused requests = %d, want 0", n)
	}

	// The same request, well formed, from an admin: accepted and stored.
	check("admin, same origin", admin, originOf(sys), http.StatusOK)
	if n := keepRows(t, database); n != 1 {
		t.Errorf("keep rows after the accepted save = %d, want 1", n)
	}
}
