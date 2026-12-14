package store

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #336: the trace response names each canary, so the activity band's
// hit label can show the name instead of the 32-hex id.
func TestTraceCarriesCanaryName(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "8439fe0ae3e29b509d3fe98aa58326ed", Name: "office-nas", Lane: "lan", HeartbeatIntervalS: 60, EnrolledAt: mustParse(t, "2026-09-01T00:00:00Z")})
		now := mustParse(t, "2026-09-12T22:04:31Z")
		trace, err := ListTrace(context.Background(), database, now, "90d", rangeDurations["90d"], nil, "")
		if err != nil {
			t.Fatalf("ListTrace: %v", err)
		}
		c := findTraceCanary(t, trace, "8439fe0ae3e29b509d3fe98aa58326ed")
		if c.Name != "office-nas" {
			t.Errorf("TraceCanary.Name = %q, want office-nas", c.Name)
		}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		var wire map[string]any
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if wire["name"] != "office-nas" {
			t.Errorf("wire name = %v, want office-nas", wire["name"])
		}
	})
}
