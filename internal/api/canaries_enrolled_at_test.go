package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// #257 spec amendment (gap 1): every GET /api/canaries entry carries
// enrolled_at, serialised exactly as GET /api/canary?id= serialises it, and
// non-zero for a provisioned canary. The Visitors page draws "the cage goes
// up" from the minimum of these. Decoded as raw JSON so the test pins the
// wire shape, not a Go field name.
func TestCanariesEntriesCarryEnrolledAtMatchingCanaryRead(t *testing.T) {
	database := openTempDB(t)
	ctx := context.Background()
	enrolled := map[string]time.Time{
		"canary-lan": time.Date(2026, 8, 12, 14, 0, 0, 0, time.UTC),
		"canary-iot": time.Date(2026, 9, 1, 9, 41, 0, 0, time.UTC),
	}
	for id, at := range enrolled {
		insertCanary(t, database, store.Canary{ID: id, Name: id, Lane: id[len("canary-"):], Ports: "22", HeartbeatIntervalS: 60, EnrolledAt: at})
	}
	now := time.Date(2026, 9, 12, 22, 0, 0, 0, time.UTC)
	h := newHandler(database, fixedNow(now), nil)
	get := func(url string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", url, rec.Code, rec.Body.String())
		}
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("decode %s: %v", url, err)
		}
		return m
	}
	_ = ctx
	list := get("/api/canaries")["canaries"].([]any)
	if len(list) != len(enrolled) {
		t.Fatalf("got %d canaries, want %d", len(list), len(enrolled))
	}
	for _, e := range list {
		entry := e.(map[string]any)
		id := entry["id"].(string)
		got, ok := entry["enrolled_at"].(string)
		if !ok {
			t.Fatalf("%s: /api/canaries entry has no enrolled_at string: %v", id, entry["enrolled_at"])
		}
		parsed, err := time.Parse(time.RFC3339, got)
		if err != nil || parsed.IsZero() || parsed.Year() < 2000 {
			t.Errorf("%s: enrolled_at = %q, want a non-zero RFC3339 time", id, got)
		}
		if !parsed.Equal(enrolled[id]) {
			t.Errorf("%s: enrolled_at = %v, want %v", id, parsed, enrolled[id])
		}
		page := get("/api/canary?id=" + id)
		var single any
		for _, v := range []any{page["facts"], page["canary"]} {
			if m, ok := v.(map[string]any); ok {
				if s, ok := m["enrolled_at"]; ok {
					single = s
				}
			}
		}
		if single != got {
			t.Errorf("%s: /api/canaries enrolled_at %v != /api/canary enrolled_at %v", id, got, single)
		}
	}
}
