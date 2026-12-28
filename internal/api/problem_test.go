package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// requireProblem checks rec is an RFC 9457 problem document (#217) with the
// given status and returns its decoded members.
func requireProblem(t *testing.T, label string, rec *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Errorf("%s: status = %d, want %d; body=%s", label, rec.Code, status, rec.Body.String())
		return nil
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("%s: Content-Type = %q, want application/problem+json", label, ct)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("%s: Cache-Control = %q, want no-store", label, got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("%s: X-Content-Type-Options = %q, want nosniff", label, got)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Errorf("%s: decode body: %v; body=%s", label, err, rec.Body.String())
		return nil
	}
	if s, ok := body["type"].(string); !ok || s == "" {
		t.Errorf("%s: type = %v, want a non-empty string", label, body["type"])
	}
	if s, ok := body["title"].(string); !ok || s == "" {
		t.Errorf("%s: title = %v, want a non-empty string", label, body["title"])
	}
	if n, ok := body["status"].(float64); !ok || int(n) != status {
		t.Errorf("%s: status member = %v, want %d", label, body["status"], status)
	}
	if _, ok := body["detail"].(string); !ok {
		t.Errorf("%s: detail = %v, want a string", label, body["detail"])
	}
	return body
}

// concretePath fills a route's {id} wildcard.
func concretePath(p string) string { return strings.ReplaceAll(p, "{id}", "canary-x") }

// badRequestURL is a request each dashboard route answers 400 to, or ""
// for a route that has no 400. A route in neither list fails the test, so
// a new route has to decide.
var badRequestURL = map[string]string{
	"/api/alerts":        "/api/alerts?limit=x",
	"/api/canaries":      "/api/canaries?range=bogus",
	"/api/canary":        "/api/canary",
	"/api/canaries/{id}": "/api/canaries/canary-x?range=bogus",
	"/api/scans":         "/api/scans?limit=x",
	"/api/findings":      "/api/findings?state=bogus",
	"/api/visitors":      "/api/visitors?range=bogus",
	"/api/history":       "/api/history?range=bogus",
	"/api/trace":         "/api/trace?range=bogus",
}

var noBadRequest = map[string]bool{
	"/api/instances":          true,
	"/api/stats":              true,
	"/api/canaries/{id}/runs": true,
	"/api/stream":             true,
	"/api/mail":               true,
	"/api/storage":            true,
	SettingsKeepPath:          true,
	phoneAlertStatusPath:      true,
	SettingsSignInHoldsPath:   true,
}

// TestEveryDashboardRouteFailsAsProblem (#217): walk the route table and
// decode each route's 404, 405 and 400 as RFC 9457 problems.
func TestEveryDashboardRouteFailsAsProblem(t *testing.T) {
	database := openTempDB(t)
	h := newHandler(database, time.Now, nil)
	types := map[int]map[string]bool{}
	note := func(status int, body map[string]any) {
		if body == nil {
			return
		}
		if types[status] == nil {
			types[status] = map[string]bool{}
		}
		s, _ := body["type"].(string)
		types[status][s] = true
	}
	for _, spec := range dashboardRouteSpecs(&handler{}) {
		spec := spec
		t.Run(spec.path, func(t *testing.T) {
			p := concretePath(spec.path)

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p+"/no-such-child", nil))
			note(404, requireProblem(t, "404 unknown path", rec, http.StatusNotFound))

			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, p, nil))
			note(405, requireProblem(t, "405 DELETE", rec, http.StatusMethodNotAllowed))
			if !strings.Contains(rec.Header().Get("Allow"), "GET") {
				t.Errorf("405 Allow = %q, want it to list GET", rec.Header().Get("Allow"))
			}

			url, has := badRequestURL[spec.path]
			if !has && !noBadRequest[spec.path] {
				t.Fatalf("route %s is in neither badRequestURL nor noBadRequest", spec.path)
			}
			if has {
				rec = httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
				note(400, requireProblem(t, "400 "+url, rec, http.StatusBadRequest))
			}
		})
	}
	for status, set := range types {
		if len(set) != 1 {
			t.Errorf("status %d has %d distinct problem types %v, want the same type for the same kind of error", status, len(set), set)
		}
	}
}

// TestDashboardUnknownIdIsProblem (#217): an unknown canary id is a 404 problem.
func TestDashboardUnknownIdIsProblem(t *testing.T) {
	database := openTempDB(t)
	h := newHandler(database, time.Now, nil)
	for _, p := range []string{"/api/canary?id=nope", "/api/canaries/nope/runs"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		requireProblem(t, p, rec, http.StatusNotFound)
	}
}

// TestDashboard500IsProblemWithoutInternalText (#217): the generic-500 rule
// holds in the problem shape.
func TestDashboard500IsProblemWithoutInternalText(t *testing.T) {
	database, now := completedSelfTestDB(t)
	if _, err := database.Exec(`DROP TABLE self_test_targets`); err != nil {
		t.Fatalf("drop: %v", err)
	}
	captureLog(t)
	h := newHandler(database, fixedNow(now), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canaries", nil))
	body := requireProblem(t, "500", rec, http.StatusInternalServerError)
	for _, leak := range []string{"self_test", "no such table", "sql"} {
		if strings.Contains(strings.ToLower(rec.Body.String()), leak) {
			t.Errorf("500 body leaks %q: %s", leak, rec.Body.String())
		}
	}
	_ = body
}
