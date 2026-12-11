package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// openTempDB mirrors internal/db's openTempDB helper (migrate_test.go),
// migrated so the alerts table exists -- the same extension
// internal/store's own openTempDB makes, for the same reason.
func openTempDB(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "birdcage-test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if err := db.Migrate(context.Background(), database); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return database
}

func insertAlert(t *testing.T, database *db.DB, instanceID, sourceIP string, destPort int, service, receivedAt string) {
	t.Helper()
	_, err := database.Exec(
		`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		instanceID, sourceIP, destPort, service, "raw", receivedAt,
	)
	if err != nil {
		t.Fatalf("insert alert: %v", err)
	}
}

func fixedNow(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func TestHandleAlertsFilters(t *testing.T) {
	database := openTempDB(t)
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-01T00:00:00Z")
	insertAlert(t, database, "node-2", "198.51.100.8", 80, "http", "2026-01-02T00:00:00Z")

	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/alerts?instance=node-2", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp alertsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v; body=%s", err, rec.Body.String())
	}
	if len(resp.Alerts) != 1 || resp.Alerts[0].InstanceID != "node-2" {
		t.Errorf("alerts = %+v, want exactly the node-2 alert", resp.Alerts)
	}
	if resp.NextBefore != nil {
		t.Errorf("next_before = %v, want nil (page shorter than limit)", *resp.NextBefore)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestHandleAlertsNextBeforeSetOnFullPage(t *testing.T) {
	database := openTempDB(t)
	for i := 0; i < 3; i++ {
		insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-01T00:00:00Z")
	}

	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/alerts?limit=2", nil)
	h.ServeHTTP(rec, req)

	var resp alertsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Alerts) != 2 {
		t.Fatalf("got %d alerts, want 2", len(resp.Alerts))
	}
	if resp.NextBefore == nil {
		t.Fatal("next_before = nil, want the last row's id (page filled the limit)")
	}
	if *resp.NextBefore != resp.Alerts[1].ID {
		t.Errorf("next_before = %d, want %d (last row on this page)", *resp.NextBefore, resp.Alerts[1].ID)
	}
}

func TestHandleAlertsBadQueryParams(t *testing.T) {
	database := openTempDB(t)
	h := newHandler(database, time.Now, nil)

	cases := []string{
		"/api/alerts?since=not-a-time",
		"/api/alerts?until=not-a-time",
		"/api/alerts?limit=abc",
		"/api/alerts?before=abc",
	}
	for _, target := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400; body=%s", target, rec.Code, rec.Body.String())
			continue
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Errorf("%s: decode body: %v", target, err)
			continue
		}
		if d, _ := body["detail"].(string); d == "" {
			t.Errorf("%s: body = %v, want a non-empty problem \"detail\" (#217)", target, body)
		}
	}
}

func TestHandleInstances(t *testing.T) {
	database := openTempDB(t)
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-01T00:00:00Z")
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-02T00:00:00Z")

	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/instances", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp instancesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Instances) != 1 || resp.Instances[0].InstanceID != "node-1" || resp.Instances[0].Count != 2 {
		t.Errorf("instances = %+v, want one node-1 entry with count 2", resp.Instances)
	}
}

func TestHandleStatsUsesInjectedNow(t *testing.T) {
	database := openTempDB(t)
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-01T00:00:00Z")

	pinned := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	h := newHandler(database, fixedNow(pinned), nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var stats store.Stats
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := store.Stats{Total: 1, Last24h: 1, DistinctSources: 1, Instances: 1}
	if stats != want {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
}

// TestReadOnlyRoutesRejectMutatingMethods walks dashboardRouteSpecs (not a
// literal list, so a new route is covered at once) and requires every
// mutating method to be refused as a 405 problem (#217) with the Allow
// header the dashboard routes advertise (GET, HEAD) (#225).
func TestReadOnlyRoutesRejectMutatingMethods(t *testing.T) {
	database := openTempDB(t)
	h := newHandler(database, time.Now, nil)

	for _, spec := range dashboardRouteSpecs(&handler{}) {
		path := concretePath(spec.path)
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			label := method + " " + spec.path
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s: status = %d, want 405", label, rec.Code)
			}
			if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
				t.Errorf("%s: Allow = %q, want %q", label, got, "GET, HEAD")
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("%s: Content-Type = %q, want application/problem+json", label, ct)
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Errorf("%s: decode body: %v; body=%s", label, err, rec.Body.String())
			} else if body["status"] != float64(http.StatusMethodNotAllowed) {
				t.Errorf("%s: problem status = %v, want 405", label, body["status"])
			}
		}
	}
}

func TestUnknownAPIPathReturnsJSON404(t *testing.T) {
	database := openTempDB(t)
	h := newHandler(database, time.Now, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/nope", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json (#217)", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v; body=%s", err, rec.Body.String())
	}
	if body["type"] != "/docs/api/errors.md#not-found" {
		t.Errorf(`body = %v, want the not-found problem`, body)
	}
}

// TestDashboardRoutesAllReadOnly is the owner's 2026-09-26 rule enforced
// in code: the dashboard API stays read-only. Login exists now (#8), but
// a read API token is answered by this same handler (internal/auth's
// Service.Wrap), so a mutating route here would let a token meant only
// to read change birdcage's state. Issue
// #124 briefly registered POST /api/canary/settings and was told to take
// it back out; issue #135 removed the one mutating route that did exist,
// POST /api/heartbeat, because it required no credential at all -- a
// real agent's heartbeat now travels over the ingest listener's own
// POST /ingest/heartbeat (mTLS + token) instead. This test reads
// dashboardRouteSpecs directly -- the same list dashboardRoutes registers
// from, not a second copy -- so a mutating route added there fails this
// test too, not just a memory of this rule.
//
// h is a zero-value *handler: dashboardRouteSpecs only takes method
// values off it (closures, never called here), so a nil db and friends
// are never dereferenced.
func TestDashboardRoutesAllReadOnly(t *testing.T) {
	h := &handler{}
	for _, spec := range dashboardRouteSpecs(h) {
		if spec.method != http.MethodGet {
			t.Errorf("dashboardRoutes registers %s %s -- only GET routes may be registered here (read API tokens are served by this handler)", spec.method, spec.path)
		}
	}
}

// TestSecurityDocListsEveryDashboardRoute: SECURITY.md's "Network
// exposure" table is what an operator firewalls or proxies from, so
// every route dashboardRouteSpecs registers needs a row there. The table
// once drifted to 8 of the 12 routes, leaving /api/scans -- the fleet's
// vulnerability findings -- unlisted.
func TestSecurityDocListsEveryDashboardRoute(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "SECURITY.md"))
	if err != nil {
		t.Fatalf("read SECURITY.md: %v", err)
	}
	for _, spec := range dashboardRouteSpecs(&handler{}) {
		if !strings.Contains(string(doc), "| `"+spec.path+"`") {
			t.Errorf("SECURITY.md's dashboard route table has no row for %s %s", spec.method, spec.path)
		}
	}
}

func TestNewHandlerServesThroughPublicConstructor(t *testing.T) {
	database := openTempDB(t)
	h := NewHandler(database, nil, "")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/stats", nil)
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}
