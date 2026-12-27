package ingest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// requireIngestProblem checks rec is an RFC 9457 problem (#217) that also
// keeps the legacy "error" member, equal to detail, for one release (the
// agent's own client still reads {"error": ...}).
func requireIngestProblem(t *testing.T, label string, rec *httptest.ResponseRecorder, status int) map[string]any {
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
	detail, ok := body["detail"].(string)
	if !ok {
		t.Errorf("%s: detail = %v, want a string", label, body["detail"])
	}
	if e, ok := body["error"].(string); !ok || e != detail {
		t.Errorf("%s: error = %v, want the same text as detail %q (kept one release for the agent client)", label, body["error"], detail)
	}
	return body
}

// TestEveryIngestRouteFailsAsProblem (#217): walk ingestRoutes and decode
// each route's 401, 404 and 405 as problems; the routes that parse a JSON
// body also get a 400.
func TestEveryIngestRouteFailsAsProblem(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		token := mintToken(t, database, "canary-a")
		h := newHandler(database, nil, time.Now, defaultLimiterLimits, store.NewSelfTestIndex(), nil)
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
		badBody := map[string]bool{"/ingest/events": true, "/ingest/heartbeat": true, "/ingest/commands": true}
		for _, route := range ingestRoutes(&ingestHandler{}) {
			path := strings.TrimPrefix(route.pattern, "POST ")
			t.Run(path, func(t *testing.T) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`)))
				note(401, requireIngestProblem(t, "401 no token", rec, http.StatusUnauthorized))

				rec = httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path+"/no-such-child", nil))
				note(404, requireIngestProblem(t, "404 unknown path", rec, http.StatusNotFound))

				rec = httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
				note(405, requireIngestProblem(t, "405 GET", rec, http.StatusMethodNotAllowed))
				if !strings.Contains(rec.Header().Get("Allow"), "POST") {
					t.Errorf("405 Allow = %q, want it to list POST", rec.Header().Get("Allow"))
				}

				if badBody[path] {
					req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{not json`))
					req.Header.Set("Authorization", "Bearer "+token)
					rec = httptest.NewRecorder()
					h.ServeHTTP(rec, req)
					note(400, requireIngestProblem(t, "400 malformed body", rec, http.StatusBadRequest))
				}
			})
		}
		for status, set := range types {
			if len(set) != 1 {
				t.Errorf("status %d has %d distinct problem types %v, want one per kind of error", status, len(set), set)
			}
		}
	})
}

// TestIngestUnavailableIsProblem (#217): the retryable 503 from a database
// fault is a problem too, and its detail does not leak the fault.
func TestIngestUnavailableIsProblem(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		token := mintToken(t, database, "canary-a")
		h := newHandler(database, nil, time.Now, defaultLimiterLimits, store.NewSelfTestIndex(), nil)
		if err := database.Close(); err != nil {
			t.Fatalf("close database: %v", err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, batchRequest(token, `{"events":[]}`))
		requireIngestProblem(t, "503", rec, http.StatusServiceUnavailable)
		if low := strings.ToLower(rec.Body.String()); strings.Contains(low, "sql") || strings.Contains(low, "closed") {
			t.Errorf("503 body leaks the database fault: %s", rec.Body.String())
		}
	})
}
