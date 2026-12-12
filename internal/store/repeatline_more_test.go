package store

import (
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49, the addendum's "R3, corrected": the trace's last_hit is the row
// with the newest of received_at and last_received_at, not the highest id;
// ties go to the highest id. Its at, canary, port, service and visitor all
// come from that row.

func lastHitOrFail(t *testing.T, database *db.DB, nowStr string) *LastHit {
	t.Helper()
	tr := repeatTrace(t, database, mustParse(t, nowStr))
	if tr.LastHit == nil {
		t.Fatal("LastHit = nil")
	}
	return tr.LastHit
}

func wantLastHit(t *testing.T, got *LastHit, at, visitor, canary string, port int, service string) {
	t.Helper()
	if !got.At.Equal(mustParse(t, at)) {
		t.Errorf("LastHit.At = %v, want %s", got.At, at)
	}
	if got.Visitor != visitor || got.Canary != canary || got.Port != port || got.Service != service {
		t.Errorf("LastHit = %+v, want visitor %s canary %s port %d service %s", got, visitor, canary, port, service)
	}
}

func TestRepeatLineR3Corrected_FoldRowWithTheNewestEventBeatsAHigherId(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		// A: lower id, folded, its last event at 22:04:29.
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		// B: higher id, an ordinary row at 22:03:50 from another address.
		insertAlertRaw(t, database, "canary-srv", "192.0.2.23", 3306, "mysql", `{}`, "2026-09-12T22:03:50Z")
		got := lastHitOrFail(t, database, "2026-09-12T22:05:00Z")
		wantLastHit(t, got, "2026-09-12T22:04:29Z", "203.0.113.250", "canary-lan", 22, "ssh")
	})
}

func TestRepeatLineR3Corrected_TieGoesToTheHigherId(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		// A (lower id) folded, newest time 22:04:29; B (higher id) received at the same time.
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		insertAlertRaw(t, database, "canary-srv", "192.0.2.23", 3306, "mysql", `{}`, "2026-09-12T22:04:29Z")
		got := lastHitOrFail(t, database, "2026-09-12T22:05:00Z")
		wantLastHit(t, got, "2026-09-12T22:04:29Z", "192.0.2.23", "canary-srv", 3306, "mysql")
	})
}

func TestRepeatLineR3Corrected_TieGoesToTheHigherIdWhenTheFoldRowIsLater(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		insertAlertRaw(t, database, "canary-srv", "192.0.2.23", 3306, "mysql", `{}`, "2026-09-12T22:04:29Z")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		got := lastHitOrFail(t, database, "2026-09-12T22:05:00Z")
		wantLastHit(t, got, "2026-09-12T22:04:29Z", "203.0.113.250", "canary-lan", 22, "ssh")
	})
}

// Guard, passes before the build: with no fold rows the newest row is the last hit.
func TestRepeatLineR3Corrected_NoFoldRowsTheNewestRowStillWins(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.250", 22, "ssh", `{}`, "2026-09-12T22:03:35Z")
		insertAlertRaw(t, database, "canary-srv", "192.0.2.23", 3306, "mysql", `{}`, "2026-09-12T22:03:50Z")
		got := lastHitOrFail(t, database, "2026-09-12T22:05:00Z")
		wantLastHit(t, got, "2026-09-12T22:03:50Z", "192.0.2.23", "canary-srv", 3306, "mysql")
	})
}
