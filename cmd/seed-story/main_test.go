package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// TestSeededVisitorsMatchFixtureHits runs main() in-process (os.Args set,
// restored afterwards) against a fresh database, then reads visitors and
// canaries through the store's exported API and compares them with
// min/max hit times computed from the fixture itself.
func TestSeededVisitorsMatchFixtureHits(t *testing.T) {
	fx, err := loadFixture()
	if err != nil {
		t.Fatalf("loadFixture: %v", err)
	}

	first := map[string]time.Time{}
	last := map[string]time.Time{}
	newestBeat := map[string]time.Time{}
	for _, tc := range fx.Trace.Canaries {
		for _, h := range tc.Hits {
			if f, ok := first[h.Visitor]; !ok || h.At.Before(f) {
				first[h.Visitor] = h.At
			}
			if l, ok := last[h.Visitor]; !ok || h.At.After(l) {
				last[h.Visitor] = h.At
			}
		}
		for _, b := range tc.Beats {
			if n, ok := newestBeat[tc.ID]; !ok || b.After(n) {
				newestBeat[tc.ID] = b
			}
		}
	}
	if len(first) == 0 {
		t.Fatal("fixture has no hits")
	}

	dbPath := filepath.Join(t.TempDir(), "seed.db")
	oldArgs := os.Args
	os.Args = []string{"seed-story", dbPath}
	before := time.Now().UTC()
	main()
	after := time.Now().UTC()
	os.Args = oldArgs

	// The seeder's shift is now-fx.Now with now somewhere in [before, after];
	// allow that window plus the database's one-second precision.
	shiftLo := before.Sub(fx.Trace.Now)
	shiftHi := after.Sub(fx.Trace.Now)
	const slack = 2 * time.Second
	near := func(got, fixtureAt time.Time) bool {
		return !got.Before(fixtureAt.Add(shiftLo-slack)) && !got.After(fixtureAt.Add(shiftHi+slack))
	}

	ctx := context.Background()
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	}()

	visitors, err := store.ListVisitors(ctx, database, after, store.VisitorFilter{
		Since: after.Add(-365 * 24 * time.Hour),
		Until: after.Add(time.Hour),
		Limit: 1000,
	}, nil)
	if err != nil {
		t.Fatalf("ListVisitors: %v", err)
	}
	got := map[string]store.Visitor{}
	for _, v := range visitors {
		got[v.SourceIP] = v
	}
	for ip := range first {
		v, ok := got[ip]
		if !ok {
			t.Errorf("visitor %s: missing from ListVisitors", ip)
			continue
		}
		if !near(v.LastAt, last[ip]) {
			t.Errorf("visitor %s: last seen got %s, want newest fixture hit %s shifted by %s..%s",
				ip, v.LastAt.Format(time.RFC3339), last[ip].Format(time.RFC3339), shiftLo, shiftHi)
		}
		if !near(v.FirstAt, first[ip]) {
			t.Errorf("visitor %s: first seen got %s, want oldest fixture hit %s shifted by %s..%s",
				ip, v.FirstAt.Format(time.RFC3339), first[ip].Format(time.RFC3339), shiftLo, shiftHi)
		}
	}

	canaries, err := store.ListCanaries(ctx, database, after, 24*time.Hour, "")
	if err != nil {
		t.Fatalf("ListCanaries: %v", err)
	}
	for _, c := range canaries {
		want, ok := newestBeat[c.ID]
		if !ok {
			continue
		}
		if c.LastHeartbeatAt == nil {
			t.Errorf("canary %s: no last heartbeat, want newest fixture beat %s shifted", c.ID, want.Format(time.RFC3339))
			continue
		}
		if !near(*c.LastHeartbeatAt, want) {
			t.Errorf("canary %s: last heartbeat got %s, want newest fixture beat %s shifted",
				c.ID, c.LastHeartbeatAt.Format(time.RFC3339), want.Format(time.RFC3339))
		}
	}
}
