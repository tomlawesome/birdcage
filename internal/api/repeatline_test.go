package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49, the repeat line, server half (R1 to R5) through the handlers.

func repeatDB(t *testing.T) (h http.Handler) {
	t.Helper()
	database := openTempDB(t)
	insertCanary(t, database, store.Canary{ID: "canary-lan", Name: "canary-lan", Lane: "lan",
		HeartbeatIntervalS: 60, EnrolledAt: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)})
	insertAlert(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z")
	if _, err := database.Exec(`UPDATE alerts SET repeats = 1496, last_received_at = ? WHERE id = (SELECT MAX(id) FROM alerts)`, "2026-09-12T22:04:29Z"); err != nil {
		t.Fatalf("set counter: %v", err)
	}
	insertAlert(t, database, "canary-lan", "192.0.2.23", 22, "ssh", "2026-09-12T22:04:40Z")
	return newHandler(database, fixedNow(time.Date(2026, 9, 12, 22, 5, 0, 0, time.UTC)), nil)
}

func getJSON(t *testing.T, h http.Handler, path string, into any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s status = %d; body=%s", path, rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
}

func apiKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func equalKeys(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRepeatLineR2_VisitorsJSONCarriesTheBurst(t *testing.T) {
	h := repeatDB(t)
	var resp struct {
		Visitors []map[string]any `json:"visitors"`
	}
	getJSON(t, h, "/api/visitors?range=14d", &resp)
	if len(resp.Visitors) != 2 {
		t.Fatalf("visitors = %v, want 2", resp.Visitors)
	}
	for _, v := range resp.Visitors {
		burst, has := v["burst"]
		switch v["source_ip"] {
		case "203.0.113.250":
			if v["kind"] != "repeat" {
				t.Errorf("kind = %v, want repeat", v["kind"])
			}
			b, ok := burst.(map[string]any)
			if !has || !ok {
				t.Fatalf("burst missing or not an object: %v", burst)
			}
			if !equalKeys(apiKeys(b), []string{"canary", "hits", "service", "until"}) {
				t.Errorf("burst keys = %v", apiKeys(b))
			}
			if b["hits"] != float64(1500) || b["canary"] != "canary-lan" || b["service"] != "ssh" {
				t.Errorf("burst = %v, want 1500 canary-lan ssh", b)
			}
			s, _ := b["until"].(string)
			got, err := time.Parse(time.RFC3339Nano, s)
			if err != nil || !got.Equal(time.Date(2026, 9, 12, 22, 4, 29, 0, time.UTC)) {
				t.Errorf("burst until = %v, want 22:04:29Z", b["until"])
			}
			last, _ := v["last_at"].(string)
			lt, _ := time.Parse(time.RFC3339Nano, last)
			if !lt.Equal(time.Date(2026, 9, 12, 22, 4, 29, 0, time.UTC)) {
				t.Errorf("last_at = %v, want 22:04:29Z", v["last_at"])
			}
		case "192.0.2.23":
			if has {
				t.Errorf("visitor without a fold row has burst %v; the key must be left out", burst)
			}
			want := []string{"canaries", "clients", "first_at", "hits", "kind", "last_at", "latest_client", "services", "source_ip", "still_arriving", "tried"}
			if !equalKeys(apiKeys(v), want) {
				t.Errorf("plain visitor keys = %v, want %v", apiKeys(v), want)
			}
		}
	}
}

func TestRepeatLineR1_TheTwoRoutesAgreeOnKind(t *testing.T) {
	h := repeatDB(t)
	var vr struct {
		Visitors []struct {
			SourceIP string `json:"source_ip"`
			Kind     string `json:"kind"`
		} `json:"visitors"`
	}
	getJSON(t, h, "/api/visitors?range=14d", &vr)
	var tr struct {
		Canaries []struct {
			Hits []struct {
				Visitor string `json:"visitor"`
				Kind    string `json:"kind"`
			} `json:"hits"`
		} `json:"canaries"`
	}
	getJSON(t, h, "/api/trace?range=14d", &tr)
	kinds := map[string]string{}
	for _, v := range vr.Visitors {
		kinds[v.SourceIP] = v.Kind
	}
	if kinds["203.0.113.250"] != "repeat" || kinds["192.0.2.23"] != "touch" {
		t.Errorf("visitor kinds = %v, want repeat and touch", kinds)
	}
	n := 0
	for _, c := range tr.Canaries {
		for _, hit := range c.Hits {
			n++
			if hit.Kind != kinds[hit.Visitor] {
				t.Errorf("trace says %s is %q, visitors say %q", hit.Visitor, hit.Kind, kinds[hit.Visitor])
			}
		}
	}
	if n != 2 {
		t.Errorf("trace hits = %d, want 2", n)
	}
}

func TestRepeatLineR4_TraceHitLastReceivedAtOnlyWhenFolded(t *testing.T) {
	h := repeatDB(t)
	var tr struct {
		Canaries []struct {
			Hits []map[string]any `json:"hits"`
		} `json:"canaries"`
		LastHit map[string]any `json:"last_hit"`
	}
	getJSON(t, h, "/api/trace?range=14d", &tr)
	seen := 0
	for _, c := range tr.Canaries {
		for _, hit := range c.Hits {
			last, has := hit["last_received_at"]
			switch hit["visitor"] {
			case "203.0.113.250":
				seen++
				s, _ := last.(string)
				got, err := time.Parse(time.RFC3339Nano, s)
				if !has || err != nil || !got.Equal(time.Date(2026, 9, 12, 22, 4, 29, 0, time.UTC)) {
					t.Errorf("fold hit last_received_at = %v, want 22:04:29Z", last)
				}
			case "192.0.2.23":
				seen++
				if has {
					t.Errorf("repeats-1 hit has last_received_at %v; key must be absent", last)
				}
				want := []string{"at", "client", "kind", "repeats", "service", "tried", "visitor"}
				if !equalKeys(apiKeys(hit), want) {
					t.Errorf("plain hit keys = %v, want %v", apiKeys(hit), want)
				}
			}
		}
	}
	if seen != 2 {
		t.Errorf("saw %d of 2 hits", seen)
	}
}
