package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #221: a by-id canary read, so GET /api/canaries/{id} no longer
// loads every canary and scans for the match. GetCanary is the sibling of
// ListCanaries: same arguments plus the id, same Canary for that id.
func TestGetCanaryMatchesListCanaries(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		enrolled := time.Date(2026, 9, 1, 9, 41, 0, 0, time.UTC)
		insertCanary(t, database, Canary{ID: "canary-iot", Name: "canary-iot", Lane: "iot", Ports: "22", HeartbeatIntervalS: 60, EnrolledAt: enrolled})
		insertCanary(t, database, Canary{ID: "canary-lan", Name: "canary-lan", Lane: "lan", Ports: "80", HeartbeatIntervalS: 60, EnrolledAt: enrolled})
		now := enrolled.Add(2 * time.Hour)
		window := 24 * time.Hour

		got, err := GetCanary(context.Background(), database, "canary-lan", now, window, "")
		if err != nil {
			t.Fatalf("GetCanary: %v", err)
		}
		want := findCanary(t, listCanaries(t, database, now, window), "canary-lan")
		if got.ID != want.ID || got.Name != want.Name || got.Status != want.Status || got.Lane != want.Lane || got.Ports != want.Ports {
			t.Errorf("GetCanary = %+v, want the ListCanaries entry %+v", got, want)
		}
	})
}

func TestGetCanaryUnknownIsErrCanaryNotFound(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		_, err := GetCanary(context.Background(), database, "nobody", time.Now(), time.Hour, "")
		if !errors.Is(err, ErrCanaryNotFound) {
			t.Errorf("err = %v, want ErrCanaryNotFound", err)
		}
	})
}
