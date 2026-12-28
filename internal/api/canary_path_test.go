package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #221: one identifier name. A canary is a path resource
// (GET /api/canaries/{id}); query filters are named "canary"; the old
// names (instance, agent_id, id) keep working for one release.

func getJSONBody(t *testing.T, h http.Handler, target string) (int, any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("GET %s: decode: %v; body=%.200s", target, err, rec.Body.String())
	}
	return rec.Code, v
}

func seedTwoCanaries(t *testing.T, database *db.DB) {
	t.Helper()
	enrolled := time.Date(2026, 9, 1, 9, 41, 0, 0, time.UTC)
	insertCanary(t, database, store.Canary{ID: "canary-iot", Name: "canary-iot", Lane: "iot", Ports: "22", HeartbeatIntervalS: 60, EnrolledAt: enrolled})
	insertCanary(t, database, store.Canary{ID: "canary-lan", Name: "canary-lan", Lane: "lan", Ports: "80", HeartbeatIntervalS: 60, EnrolledAt: enrolled})
}

func TestCanaryPathReturnsTheBodyOfTheQueryRoute(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	h := newHandler(database, fixedNow(time.Date(2026, 9, 12, 13, 0, 0, 0, time.UTC)), nil)

	for _, q := range []string{"", "?range=24h"} {
		oldCode, oldBody := getJSONBody(t, h, "/api/canary?id=canary-iot"+ampRange(q))
		newCode, newBody := getJSONBody(t, h, "/api/canaries/canary-iot"+q)
		if oldCode != http.StatusOK || newCode != http.StatusOK {
			t.Fatalf("range %q: old status %d, new status %d, want 200 both", q, oldCode, newCode)
		}
		if !reflect.DeepEqual(oldBody, newBody) {
			t.Errorf("range %q: /api/canaries/{id} body differs from /api/canary?id=:\nold %v\nnew %v", q, oldBody, newBody)
		}
	}
}

func ampRange(q string) string {
	if q == "" {
		return ""
	}
	return "&" + q[1:]
}

func TestCanaryPathUnknownIDIs404Problem(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canaries/nobody", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404; body=%.200s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type %q, want application/problem+json", ct)
	}
}

func TestCanaryPathBadRangeIs400AndMutationIs405(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canaries/canary-iot?range=forever", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad range: status %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/canaries/canary-iot", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: status %d, want 405", rec.Code)
	}
}

// The alias stays one release: ?id= answers exactly as before.
func TestCanaryQueryIDAliasStillWorks(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	h := newHandler(database, time.Now, nil)
	if code, _ := getJSONBody(t, h, "/api/canary?id=canary-iot"); code != http.StatusOK {
		t.Errorf("/api/canary?id=canary-iot: status %d, want 200", code)
	}
	if code, _ := getJSONBody(t, h, "/api/canary?id=nobody"); code != http.StatusNotFound {
		t.Errorf("/api/canary?id=nobody: status %d, want 404", code)
	}
}

// Old and new filter names give the same result, and the new one really
// filters: alerts (was instance), findings (was agent_id), history
// (already canary).
func TestFilterNamedCanaryAndOldNamesAgree(t *testing.T) {
	database := openTempDB(t)
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-01T00:00:00Z")
	insertAlert(t, database, "node-2", "198.51.100.8", 80, "http", "2026-01-02T00:00:00Z")
	for _, agent := range []string{"scanner-a", "scanner-b"} {
		if err := store.ApplyFindingSnapshot(t.Context(), database, agent,
			[]store.ObservedFinding{{Target: "deb:pkg", VulnerabilityID: "CVE-" + agent, Severity: "high"}},
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatalf("ApplyFindingSnapshot: %v", err)
		}
	}
	h := newHandler(database, time.Now, nil)

	cases := []struct {
		route, old, new, value, listKey string
		wantRows                        int
	}{
		{"/api/alerts", "instance", "canary", "node-1", "alerts", 1},
		{"/api/findings", "agent_id", "canary", "scanner-b", "findings", 1},
	}
	for _, c := range cases {
		oldCode, oldBody := getJSONBody(t, h, c.route+"?"+c.old+"="+c.value)
		newCode, newBody := getJSONBody(t, h, c.route+"?"+c.new+"="+c.value)
		if oldCode != http.StatusOK || newCode != http.StatusOK {
			t.Fatalf("%s: old status %d, new status %d, want 200", c.route, oldCode, newCode)
		}
		rows, _ := newBody.(map[string]any)[c.listKey].([]any)
		if len(rows) != c.wantRows {
			t.Errorf("%s?canary=%s: %d rows, want %d (the new name must filter)", c.route, c.value, len(rows), c.wantRows)
		}
		oldRows, _ := oldBody.(map[string]any)[c.listKey].([]any)
		if !reflect.DeepEqual(oldRows, rows) {
			t.Errorf("%s: old name %q and new name %q gave different rows", c.route, c.old, c.new)
		}
	}
}
