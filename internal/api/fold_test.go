package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// F7 (issue #49 slice 2): GET /api/alerts returns "repeats" on every row and
// "last_received_at" on the counter row only (omitted when unset).
//
// Surface assumed: columns alerts.repeats and alerts.last_received_at, and
// JSON keys "repeats" and "last_received_at" (the latter omitted when empty).
func TestFoldF7_AlertsAPIReturnsRepeatsAndLastReceivedAt(t *testing.T) {
	database := openTempDB(t)
	for i := 0; i < 5; i++ {
		at := time.Date(2026, 3, 1, 12, 0, i, 0, time.UTC).Format(time.RFC3339Nano)
		insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", at)
	}
	last := time.Date(2026, 3, 1, 12, 0, 7, 0, time.UTC).Format(time.RFC3339Nano)
	if _, err := database.Exec(`UPDATE alerts SET repeats = 4, last_received_at = ? WHERE id = (SELECT MAX(id) FROM alerts)`, last); err != nil {
		t.Fatalf("set counter: %v", err)
	}

	h := newHandler(database, time.Now, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/alerts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Alerts []map[string]any `json:"alerts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	if len(resp.Alerts) != 5 {
		t.Fatalf("alerts = %d, want 5; body=%s", len(resp.Alerts), rec.Body.String())
	}
	counters := 0
	for _, a := range resp.Alerts {
		rep, ok := a["repeats"].(float64)
		if !ok {
			t.Errorf("alert %v has no numeric repeats key: %v", a["id"], a)
			continue
		}
		lr, hasLast := a["last_received_at"]
		if rep == 4 {
			counters++
			s, _ := lr.(string)
			got, err := time.Parse(time.RFC3339Nano, s)
			if !hasLast || err != nil || !got.Equal(time.Date(2026, 3, 1, 12, 0, 7, 0, time.UTC)) {
				t.Errorf("counter row last_received_at = %v, want 2026-03-01T12:00:07Z", lr)
			}
			continue
		}
		if rep != 1 {
			t.Errorf("alert %v repeats = %v, want 1", a["id"], rep)
		}
		if hasLast {
			t.Errorf("alert %v carries last_received_at %v; it must be omitted when unset", a["id"], lr)
		}
	}
	if counters != 1 {
		t.Errorf("rows with repeats 4 = %d, want 1", counters)
	}
}

// F16 (issue #49 slice 2 addendum): each hit in GET /api/trace carries
// "repeats", a whole number of 1 or more: a folded row reports its count, an
// unfolded one reports 1. The JSON key is read from a generic map so the Go
// field name is not assumed.
func TestFoldF16_TraceHitsCarryRepeats(t *testing.T) {
	database := openTempDB(t)
	insertCanary(t, database, store.Canary{
		ID: "canary-lan", Name: "canary-lan", Lane: "lan",
		HeartbeatIntervalS: 60, EnrolledAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
	})
	for i := 0; i < 5; i++ {
		at := time.Date(2026, 9, 12, 21, 55, i, 0, time.UTC).Format(time.RFC3339Nano)
		insertAlert(t, database, "canary-lan", "203.0.113.42", 22, "ssh", at)
	}
	if _, err := database.Exec(`UPDATE alerts SET repeats = 4, last_received_at = ? WHERE id = (SELECT MAX(id) FROM alerts)`,
		time.Date(2026, 9, 12, 21, 55, 7, 0, time.UTC).Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("set counter: %v", err)
	}

	h := newHandler(database, fixedNow(time.Date(2026, 9, 12, 22, 4, 31, 0, time.UTC)), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/trace?range=14d", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Canaries []struct {
			Hits []map[string]any `json:"hits"`
		} `json:"canaries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	if len(resp.Canaries) != 1 || len(resp.Canaries[0].Hits) != 5 {
		t.Fatalf("want 1 canary with 5 hits; body=%s", rec.Body.String())
	}
	counters := 0
	for _, hit := range resp.Canaries[0].Hits {
		rep, ok := hit["repeats"].(float64)
		if !ok {
			t.Errorf("hit %v has no numeric repeats key", hit)
			continue
		}
		if rep == 4 {
			counters++
		} else if rep != 1 {
			t.Errorf("hit %v repeats = %v, want 1", hit, rep)
		}
	}
	if counters != 1 {
		t.Errorf("hits with repeats 4 = %d, want 1", counters)
	}
}
