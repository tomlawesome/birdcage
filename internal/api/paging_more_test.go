package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// Review follow-ups for #220/#221: ties on runs, a clamp that cuts,
// canary hits by id, the decided 400s, and an unreadable scan row.

// The alerts maximum is 1000: with 1001 rows, a huge limit gives exactly
// 1000 and a cursor for the one left over.
func TestAlertsClampCutsAtTheMaximum(t *testing.T) {
	database := openTempDB(t)
	tx, err := database.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1001; i++ {
		if _, err := tx.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"node-1", "203.0.113.9", 22, "ssh", "raw", time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i)*time.Second).Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	h := newHandler(database, fixedNow(pagingNow), nil)
	r := pagedRoutes()[0]
	keys, next := r.page(t, h, "limit=999999")
	if len(keys) != 1000 || next == nil {
		t.Errorf("%d rows, next_cursor %v; want 1000 rows and a cursor", len(keys), next)
	}
}

func TestCanaryByIDHitsMatchTheListRoute(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	for i := 0; i < 3; i++ {
		insertAlert(t, database, "canary-iot", "203.0.113.9", 22, "ssh", "2026-09-12T10:0"+strconv.Itoa(i)+":00Z")
	}
	insertAlert(t, database, "canary-lan", "203.0.113.8", 80, "http", "2026-09-12T11:00:00Z")
	h := newHandler(database, fixedNow(time.Date(2026, 9, 12, 13, 0, 0, 0, time.UTC)), nil)

	_, list := getJSONBody(t, h, "/api/canaries?range=24h")
	listed := map[string]float64{}
	for _, c := range list.(map[string]any)["canaries"].([]any) {
		m := c.(map[string]any)
		listed[m["id"].(string)], _ = m["hits"].(float64)
	}
	for id, want := range map[string]float64{"canary-iot": 3, "canary-lan": 1} {
		if listed[id] != want {
			t.Errorf("list route hits for %s = %v, want %v", id, listed[id], want)
		}
		_, page := getJSONBody(t, h, "/api/canaries/"+id+"?range=24h")
		got, _ := page.(map[string]any)["canary"].(map[string]any)["hits"].(float64)
		if got != want {
			t.Errorf("/api/canaries/%s hits = %v, want %v", id, got, want)
		}
	}
}

func TestGetCanaryHitsAreItsOwn(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	for i := 0; i < 3; i++ {
		insertAlert(t, database, "canary-iot", "203.0.113.9", 22, "ssh", "2026-09-12T10:0"+strconv.Itoa(i)+":00Z")
	}
	insertAlert(t, database, "canary-lan", "203.0.113.8", 80, "http", "2026-09-12T11:00:00Z")
	now := time.Date(2026, 9, 12, 13, 0, 0, 0, time.UTC)
	for id, want := range map[string]int64{"canary-iot": 3, "canary-lan": 1} {
		c, err := store.GetCanary(t.Context(), database, id, now, 24*time.Hour, "")
		if err != nil {
			t.Fatalf("GetCanary %s: %v", id, err)
		}
		if c.Hits != want {
			t.Errorf("GetCanary(%s).Hits = %d, want %d", id, c.Hits, want)
		}
	}
}

func problem400(t *testing.T, h http.Handler, target string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("GET %s: status %d, want 400; body=%.200s", target, rec.Code, rec.Body.String())
		return
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("GET %s: Content-Type %q, want application/problem+json", target, ct)
	}
}

// Decided: the new filter name beside an old one with a different value
// is a 400, not a silent pick.
func TestNewAndOldFilterNamesDisagreeIs400(t *testing.T) {
	h := newHandler(openTempDB(t), time.Now, nil)
	problem400(t, h, "/api/alerts?canary=node-1&instance=node-2")
	problem400(t, h, "/api/findings?canary=scanner-a&agent_id=scanner-b")
}

// Decided: cursor beside the old before is a 400.
func TestCursorWithOldBeforeIs400(t *testing.T) {
	database := openTempDB(t)
	routes := pagedRoutes()
	routes[0].seed(t, database, 4, false)
	routes[1].seed(t, database, 4, false)
	h := newHandler(database, fixedNow(pagingNow), nil)
	_, next := routes[0].page(t, h, "limit=2")
	problem400(t, h, "/api/alerts?limit=2&before=1&cursor="+url.QueryEscape(*next))
	_, next = routes[1].page(t, h, "limit=2")
	problem400(t, h, "/api/visitors?range=14d&limit=2&before=2026-09-12T00:00:00Z&cursor="+url.QueryEscape(*next))
}

// Decided: an empty cursor= is no cursor, so the first page.
func TestEmptyCursorIsTheFirstPage(t *testing.T) {
	for _, r := range pagedRoutes() {
		t.Run(r.name, func(t *testing.T) {
			database := openTempDB(t)
			r.seed(t, database, 4, false)
			h := newHandler(database, fixedNow(pagingNow), nil)
			first, _ := r.page(t, h, "limit=2")
			empty, _ := r.page(t, h, "limit=2&cursor=")
			if len(first) != len(empty) || (len(first) > 0 && first[0] != empty[0]) {
				t.Errorf("cursor= gave %v, want the first page %v", empty, first)
			}
		})
	}
}

func TestCanaryPathDeleteAdvertisesGetAndHead(t *testing.T) {
	database := openTempDB(t)
	seedTwoCanaries(t, database)
	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/canaries/canary-iot", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d, want 405", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q, want %q", got, "GET, HEAD")
	}
}

// One scan row whose received_at is unreadable is skipped by the store.
// Paging must still reach every readable older row: a page that loses a
// row must not look like the last page.
func TestScansPagingSurvivesAnUnreadableRow(t *testing.T) {
	database := openTempDB(t)
	r := pagedRoutes()[3]
	r.seed(t, database, 7, false)
	if _, err := database.Exec(`UPDATE scan_snapshots SET received_at = 'not-a-time' WHERE id = 6`); err != nil {
		t.Fatal(err)
	}
	h := newHandler(database, fixedNow(pagingNow), nil)
	got := r.pageThrough(t, h, 3)
	want := []string{"7", "5", "4", "3", "2", "1"}
	if len(got) != len(want) {
		t.Fatalf("paged %v, want every readable row %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("paged %v, want %v", got, want)
		}
	}
}
