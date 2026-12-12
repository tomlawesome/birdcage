package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// #141 slice 1 (ADR-0019), the API half. Names chosen for the builder:
// "persona" on each canary of GET /api/canaries (store.Canary.Persona's
// JSON tag) and "persona" in the facts block of GET /api/canary, the
// source of the canary page's THIS AGENT row.
func TestAPIShowsEachCanarysPersona(t *testing.T) {
	database := openTempDB(t)
	enrolledAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	insertCanary(t, database, store.Canary{ID: "c-nas", Name: "c-nas", Lane: "lan", Ports: "21,22,80,445", HeartbeatIntervalS: 60, EnrolledAt: enrolledAt})
	insertCanary(t, database, store.Canary{ID: "c-server", Name: "c-server", Lane: "lan", Ports: "21,22,80,445,6379", Persona: "server", HeartbeatIntervalS: 60, EnrolledAt: enrolledAt})
	h := newHandler(database, fixedNow(enrolledAt.Add(time.Minute)), nil)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canaries", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var list struct {
		Canaries []map[string]any `json:"canaries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := map[string]any{}
	for _, c := range list.Canaries {
		got[c["id"].(string)] = c["persona"]
	}
	if got["c-nas"] != "nas" || got["c-server"] != "server" {
		t.Errorf(`"persona" per canary = %v, want c-nas=nas c-server=server`, got)
	}

	for id, want := range map[string]string{"c-nas": "nas", "c-server": "server"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canary?id="+id+"&range=14d", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d; body=%s", id, rec.Code, rec.Body.String())
		}
		var page struct {
			Facts map[string]any `json:"facts"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if page.Facts["persona"] != want {
			t.Errorf(`%s: facts.persona = %v, want %q`, id, page.Facts["persona"], want)
		}
	}
}
