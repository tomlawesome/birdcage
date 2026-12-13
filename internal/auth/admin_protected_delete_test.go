package auth_test

import (
	"net/http"
	"testing"
)

// Issue #49 slice 2b, D3: DELETE /api/admin/alerts/protected sits behind
// the same admin guard as every admin route: a read token finds nothing, no
// credential is 401, a non-admin is 403, a cookie request without the
// X-Requested-With header or with a foreign Origin is 403. Each refusal
// leaves the protected alert in place.

const protectedDeletePath = "/api/admin/alerts/protected"

func protectedDeleteBody() map[string]any {
	return map[string]any{"before": "2020-01-01T00:00:00Z", "password": "x", "code": "000000"}
}

func protectedAlerts(t *testing.T, s *system) int {
	t.Helper()
	var n int
	if err := s.database.QueryRow(`SELECT COUNT(*) FROM alerts WHERE protected = 1`).Scan(&n); err != nil {
		t.Fatalf("count protected alerts: %v", err)
	}
	return n
}

func TestProtectedDeleteIsGuardedLikeEveryAdminRoute(t *testing.T) {
	database := openDatabase(t)
	seedCanary(t, database)
	if _, err := database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected)
		VALUES ('p', '203.0.113.9', 22, 'ssh', 'raw', '2019-01-01T00:00:00Z', 0, 1)`); err != nil {
		t.Fatalf("seed protected alert: %v", err)
	}
	sys, _ := startAdminSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	token := sys.mintReadToken(t, admin)
	plain := sys.signInPlainUser(t, admin)

	url := sys.server.URL + protectedDeletePath
	check := func(name string, c *http.Client, header map[string]string, want int) {
		t.Helper()
		if status, body := call(t, c, http.MethodDelete, url, protectedDeleteBody(), header); status != want {
			t.Errorf("%s: status %d, want %d; body=%s", name, status, want, body)
		}
	}
	tokenHeader := originOf(sys)
	tokenHeader["Authorization"] = "Bearer " + token
	check("read token", newClient(t), tokenHeader, http.StatusNotFound)
	check("no credential", newClient(t), originOf(sys), http.StatusUnauthorized)
	check("non-admin account", plain, originOf(sys), http.StatusForbidden)
	check("admin without X-Requested-With", admin, map[string]string{"Origin": sys.server.URL}, http.StatusForbidden)
	check("admin with a foreign Origin", admin, map[string]string{csrfHeader: csrfValue, "Origin": "https://evil.example.net"}, http.StatusForbidden)

	if got := protectedAlerts(t, sys); got != 1 {
		t.Errorf("protected alerts after refused requests = %d, want 1", got)
	}
}
