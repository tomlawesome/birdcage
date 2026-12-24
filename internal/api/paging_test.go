package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issues #220/#221: every list route pages one way -- ?limit= (clamped,
// non-positive or non-numeric is a 400 problem) and an opaque ?cursor=,
// answered with "next_cursor": string, or null on the last page. These
// tests decide nothing about the old fields (alerts' next_before,
// findings' and scans' truncated): they may stay one release.

// pagedRoute describes one list route to the shared helper. seed inserts
// n rows and returns their row keys newest first when the order is fully
// decided by the data (distinct timestamps), nil when rows tie and only
// "the same order whatever the page size" can be asserted. A route's
// rows are keyed by rowKey over the raw row JSON.
type pagedRoute struct {
	name    string
	path    string // path and fixed query, e.g. "/api/visitors?range=14d"
	listKey string // the response field holding the rows
	rowKey  func(row map[string]any) string
	seed    func(t *testing.T, database *db.DB, n int, tied bool) []string
}

var pagingNow = time.Date(2026, 9, 12, 13, 0, 0, 0, time.UTC)

func numKey(field string) func(map[string]any) string {
	return func(row map[string]any) string { return fmt.Sprintf("%v", row[field]) }
}

func pagedRoutes() []pagedRoute {
	return []pagedRoute{
		{
			name: "alerts", path: "/api/alerts", listKey: "alerts", rowKey: numKey("id"),
			seed: func(t *testing.T, database *db.DB, n int, tied bool) []string {
				var want []string
				for i := 0; i < n; i++ {
					at := time.Date(2026, 9, 1, 0, i, 0, 0, time.UTC)
					if tied {
						at = time.Date(2026, 9, 1, 0, i/3, 0, 0, time.UTC) // three rows per timestamp
					}
					insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", at.Format(time.RFC3339))
					want = append([]string{strconv.Itoa(i + 1)}, want...)
				}
				if tied {
					return nil
				}
				return want
			},
		},
		{
			name: "visitors", path: "/api/visitors?range=14d", listKey: "visitors", rowKey: numKey("source_ip"),
			seed: func(t *testing.T, database *db.DB, n int, tied bool) []string {
				var want []string
				for i := 0; i < n; i++ {
					ip := fmt.Sprintf("203.0.113.%d", i+1)
					at := time.Date(2026, 9, 10, 0, i, 0, 0, time.UTC)
					if tied {
						at = time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC) // every visitor last seen at once
					}
					insertAlert(t, database, "canary-lan", ip, 22, "ssh", at.Format(time.RFC3339))
					want = append([]string{ip}, want...)
				}
				if tied {
					return nil
				}
				return want
			},
		},
		{
			name: "findings", path: "/api/findings", listKey: "findings", rowKey: numKey("id"),
			seed: func(t *testing.T, database *db.DB, n int, tied bool) []string {
				// One snapshot stamps every finding with the same last_seen,
				// so findings always tie.
				applyN(t, database, n, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))
				return nil
			},
		},
		{
			name: "scans", path: "/api/scans", listKey: "scans", rowKey: numKey("id"),
			seed: func(t *testing.T, database *db.DB, n int, tied bool) []string {
				insertCanary(t, database, store.Canary{ID: "scanner-a", Name: "scanner-a", Lane: "lan", EnrolledAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
				var want []string
				for i := 0; i < n; i++ {
					at := time.Date(2026, 9, 1, 0, i, 0, 0, time.UTC)
					if tied {
						at = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
					}
					if err := store.RecordScanSnapshot(context.Background(), database, store.ScanSnapshot{
						CanaryID: "scanner-a", TakenAt: at, ReceivedAt: at, Status: store.ScanStatusFailed, Reason: "x",
					}); err != nil {
						t.Fatalf("RecordScanSnapshot %d: %v", i, err)
					}
					want = append([]string{strconv.Itoa(i + 1)}, want...)
				}
				if tied {
					return nil
				}
				return want
			},
		},
		{
			name: "runs", path: "/api/canaries/scanner-a/runs", listKey: "runs", rowKey: numKey("snapshot_id"),
			seed: func(t *testing.T, database *db.DB, n int, tied bool) []string {
				insertScannerCanary(t, database, "scanner-a", true)
				t0 := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
				var want []string
				for i := 0; i < n; i++ {
					issued := t0.Add(time.Duration(i) * time.Hour)
					if tied {
						issued = t0 // every run issued at the same instant
					}
					_, runID := mintScanRun(t, database, "scanner-a", store.TriggerProof, issued, issued.Add(30*time.Minute))
					// Inside the run's 30-minute deadline however many runs are seeded.
					at := issued.Add(time.Duration(i%29+1) * time.Minute)
					settleScanRun(t, database, "scanner-a", runID, store.ScanSnapshot{
						CanaryID: "scanner-a", TakenAt: at, ReceivedAt: at, Status: store.ScanStatusFailed, Reason: "x",
					}, at)
					want = append([]string{strconv.Itoa(i + 1)}, want...)
				}
				if tied {
					return nil
				}
				return want
			},
		},
	}
}

// page fetches one page of route and returns its row keys and next_cursor
// (nil for JSON null). It fails if next_cursor is absent or not string/null.
func (r pagedRoute) page(t *testing.T, h http.Handler, extra string) (keys []string, next *string) {
	t.Helper()
	target := r.path
	if extra != "" {
		sep := "?"
		if u, _ := url.Parse(r.path); u != nil && u.RawQuery != "" {
			sep = "&"
		}
		target += sep + extra
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200; body=%.200s", target, rec.Code, rec.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: decode: %v", target, err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(body[r.listKey], &rows); err != nil {
		t.Fatalf("GET %s: field %q: %v; body=%.200s", target, r.listKey, err, rec.Body.String())
	}
	for _, row := range rows {
		keys = append(keys, r.rowKey(row))
	}
	raw, ok := body["next_cursor"]
	if !ok {
		t.Fatalf("GET %s: no next_cursor field; body=%.200s", target, rec.Body.String())
	}
	if string(raw) != "null" {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil || s == "" {
			t.Fatalf("GET %s: next_cursor = %s, want a non-empty string or null", target, raw)
		}
		next = &s
	}
	return keys, next
}

// pageThrough follows next_cursor with the given limit until it is null,
// failing on a loop. Every page but the last must be full.
func (r pagedRoute) pageThrough(t *testing.T, h http.Handler, limit int) []string {
	t.Helper()
	var all []string
	extra := "limit=" + strconv.Itoa(limit)
	for i := 0; i < 100; i++ {
		keys, next := r.page(t, h, extra)
		all = append(all, keys...)
		if next == nil {
			return all
		}
		if len(keys) != limit {
			t.Fatalf("%s: a page of %d rows (limit %d) still had a next_cursor", r.name, len(keys), limit)
		}
		extra = "limit=" + strconv.Itoa(limit) + "&cursor=" + url.QueryEscape(*next)
	}
	t.Fatalf("%s: next_cursor never became null", r.name)
	return nil
}

// checkPaging is the shared helper: seed n rows, page with a small limit,
// assert the union is every row exactly once in the one newest-first
// order, and that the last page's next_cursor is null.
func (r pagedRoute) checkPaging(t *testing.T, n, limit int, tied bool) {
	t.Helper()
	database := openTempDB(t)
	want := r.seed(t, database, n, tied)
	h := newHandler(database, fixedNow(pagingNow), nil)

	full, next := r.page(t, h, "limit=1000")
	if len(full) != n || next != nil {
		t.Fatalf("%s: one big page = %d rows, next_cursor %v; want %d rows and null", r.name, len(full), next, n)
	}
	for i := range want {
		if full[i] != want[i] {
			t.Fatalf("%s: newest-first order = %v, want %v", r.name, full, want)
		}
	}

	got := r.pageThrough(t, h, limit)
	if len(got) != len(full) {
		t.Fatalf("%s: paged %d rows, want %d: got %v", r.name, len(got), len(full), got)
	}
	seen := map[string]bool{}
	for i, k := range got {
		if seen[k] {
			t.Fatalf("%s: row %s repeated across pages: %v", r.name, k, got)
		}
		seen[k] = true
		if k != full[i] {
			t.Fatalf("%s: paged order %v differs from the unpaged order %v", r.name, got, full)
		}
	}
}

func TestListRoutesPageByCursor(t *testing.T) {
	for _, r := range pagedRoutes() {
		t.Run(r.name, func(t *testing.T) { r.checkPaging(t, 7, 3, false) })
	}
}

// Several rows share a timestamp (and for findings always do): no row may
// fall into a gap or be served twice at a page boundary inside the tie.
func TestListRoutesPageThroughTiedTimestamps(t *testing.T) {
	for _, r := range pagedRoutes() {
		t.Run(r.name, func(t *testing.T) { r.checkPaging(t, 8, 3, true) })
	}
}

// Exactly one full page: the last page's next_cursor is null, not a
// cursor to an empty page.
func TestListRoutesExactFitHasNullCursor(t *testing.T) {
	for _, r := range pagedRoutes() {
		t.Run(r.name, func(t *testing.T) {
			database := openTempDB(t)
			r.seed(t, database, 4, false)
			h := newHandler(database, fixedNow(pagingNow), nil)
			keys, next := r.page(t, h, "limit=4")
			if len(keys) != 4 || next != nil {
				t.Errorf("%d rows, next_cursor %v; want 4 rows and null", len(keys), next)
			}
		})
	}
}

func TestListRoutesRejectBadLimitAndCursor(t *testing.T) {
	for _, r := range pagedRoutes() {
		t.Run(r.name, func(t *testing.T) {
			database := openTempDB(t)
			r.seed(t, database, 3, false)
			h := newHandler(database, fixedNow(pagingNow), nil)
			sep := "?"
			if u, _ := url.Parse(r.path); u != nil && u.RawQuery != "" {
				sep = "&"
			}
			for _, q := range []string{"limit=0", "limit=-1", "limit=abc", "cursor=not-a-cursor!!", "cursor=%00"} {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, r.path+sep+q, nil))
				if rec.Code != http.StatusBadRequest {
					t.Errorf("%s: status %d, want 400; body=%.200s", q, rec.Code, rec.Body.String())
					continue
				}
				if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
					t.Errorf("%s: Content-Type %q, want application/problem+json", q, ct)
				}
			}
		})
	}
}

// A limit above the route's maximum is clamped, not refused.
func TestListRoutesClampHugeLimit(t *testing.T) {
	for _, r := range pagedRoutes() {
		t.Run(r.name, func(t *testing.T) {
			database := openTempDB(t)
			r.seed(t, database, 3, false)
			h := newHandler(database, fixedNow(pagingNow), nil)
			keys, next := r.page(t, h, "limit=999999999")
			if len(keys) != 3 || next != nil {
				t.Errorf("%d rows, next_cursor %v; want 3 rows and null", len(keys), next)
			}
		})
	}
}

// The clamp is proved to cut, not just to allow: with one row more than
// the route's maximum, a huge limit gives exactly the maximum and a cursor
// for the rest. The test above passes with no maximum at all. alerts and
// scans are proved in TestAlertsClampCutsAtTheMaximum and
// TestHandleScansLimitClampsAtMaximum; this covers the other routes.
func TestListRoutesClampCutsAtTheMaximum(t *testing.T) {
	maxima := map[string]int{
		"visitors": visitorsPageLimits.max,
		"findings": findingsPageLimits.max,
		"runs":     runsPageLimits.max,
	}
	for _, r := range pagedRoutes() {
		max, ok := maxima[r.name]
		if !ok {
			continue
		}
		t.Run(r.name, func(t *testing.T) {
			database := openTempDB(t)
			r.seed(t, database, max+1, false)
			h := newHandler(database, fixedNow(pagingNow), nil)
			keys, next := r.page(t, h, "limit=999999999")
			if len(keys) != max || next == nil {
				t.Errorf("%d rows, next_cursor %v; want exactly %d rows and a cursor", len(keys), next, max)
			}
		})
	}
}

// A cursor from one route is not a cursor for another: replaying a
// visitors cursor on alerts is a 400, not silently a wrong page.
func TestCursorFromAnotherRouteIsRefused(t *testing.T) {
	database := openTempDB(t)
	routes := pagedRoutes()
	routes[0].seed(t, database, 5, false) // alerts
	routes[1].seed(t, database, 5, false) // visitors
	h := newHandler(database, fixedNow(pagingNow), nil)
	_, next := routes[1].page(t, h, "limit=2")
	if next == nil {
		t.Fatal("visitors page 1 had no next_cursor")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/alerts?limit=2&cursor="+url.QueryEscape(*next), nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("alerts with a visitors cursor: status %d, want 400", rec.Code)
	}
}

// Time filters accept RFC3339Nano (alerts used to parse RFC3339 only).
func TestAlertsTimeFiltersAcceptRFC3339Nano(t *testing.T) {
	database := openTempDB(t)
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-02T00:00:00Z")
	h := newHandler(database, time.Now, nil)
	for _, q := range []string{"since=2026-01-01T00:00:00.123456789Z", "until=2026-01-03T00:00:00.5Z"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/alerts?"+q, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d, want 200; body=%.200s", q, rec.Code, rec.Body.String())
		}
	}
}
