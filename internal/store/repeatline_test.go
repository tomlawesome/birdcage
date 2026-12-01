package store

import (
	"context"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49, the repeat line, server half (R1 to R5). Written from the
// specification alone, before the build.
//
// Surface assumed from the builder: Visitor gains a burst (JSON "burst",
// omitted when none) with keys hits, canary, service, until; TraceHit gains
// last_received_at, present only when repeats is above 1. These tests read
// those through JSON so no Go type name is assumed.

// repeatRow stores one fold row: an alert whose repeats is above 1, with the
// time its last counted event arrived.
func repeatRow(t *testing.T, database *db.DB, instance, ip string, port int, service, receivedAt string, repeats int, lastAt string) {
	t.Helper()
	insertAlertRaw(t, database, instance, ip, port, service, `{}`, receivedAt)
	if _, err := database.Exec(`UPDATE alerts SET repeats = ?, last_received_at = ? WHERE id = (SELECT MAX(id) FROM alerts)`, repeats, lastAt); err != nil {
		t.Fatalf("set counter: %v", err)
	}
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return m
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sameKeys(a, b []string) bool {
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

func repeatVisitors(t *testing.T, database *db.DB, now time.Time, f VisitorFilter) []Visitor {
	t.Helper()
	if f.Since.IsZero() {
		f.Since = now.Add(-14 * 24 * time.Hour)
	}
	f.Until = now
	vs, err := ListVisitors(context.Background(), database, now, f, nil)
	if err != nil {
		t.Fatalf("ListVisitors: %v", err)
	}
	return vs
}

func repeatTrace(t *testing.T, database *db.DB, now time.Time) Trace {
	t.Helper()
	tr, err := ListTrace(context.Background(), database, now, "14d", rangeDurations["14d"], nil, "")
	if err != nil {
		t.Fatalf("ListTrace: %v", err)
	}
	return tr
}

// kindsFromBoth returns the kind ListVisitors and ListTrace each give a source.
func kindsFromBoth(t *testing.T, database *db.DB, now time.Time, ip string) (VisitorKind, VisitorKind) {
	t.Helper()
	var fromVisitors, fromTrace VisitorKind
	for _, v := range repeatVisitors(t, database, now, VisitorFilter{}) {
		if v.SourceIP == ip {
			fromVisitors = v.Kind
		}
	}
	for _, c := range repeatTrace(t, database, now).Canaries {
		for _, h := range c.Hits {
			if h.Visitor == ip {
				fromTrace = h.Kind
			}
		}
	}
	return fromVisitors, fromTrace
}

func repeatCanaries(t *testing.T, database *db.DB, ids ...string) {
	t.Helper()
	for _, id := range ids {
		insertCanary(t, database, Canary{ID: id, Name: id, Lane: "lan", HeartbeatIntervalS: 60, EnrolledAt: mustParse(t, "2026-09-01T00:00:00Z")})
	}
}

func TestRepeatLineR1_FoldRowMakesAVisitorRepeat(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		fv, ft := kindsFromBoth(t, database, now, "203.0.113.250")
		if fv != KindRepeat {
			t.Errorf("ListVisitors kind = %q, want repeat", fv)
		}
		if ft != KindRepeat {
			t.Errorf("ListTrace hit kind = %q, want repeat", ft)
		}
	})
}

func TestRepeatLineR1_NoFoldRowStaysTouch(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		insertAlertRaw(t, database, "canary-lan", "192.0.2.23", 22, "ssh", `{}`, "2026-09-12T22:03:35Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		fv, ft := kindsFromBoth(t, database, now, "192.0.2.23")
		if fv != KindTouch || ft != KindTouch {
			t.Errorf("kinds = %q / %q, want touch / touch", fv, ft)
		}
	})
}

func TestRepeatLineR1_InsideStaysInside(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", privateLAN(), 22, "ssh", "2026-09-12T22:03:35Z", 50, "2026-09-12T22:04:29Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		fv, ft := kindsFromBoth(t, database, now, privateLAN())
		if fv != KindInside || ft != KindInside {
			t.Errorf("kinds = %q / %q, want inside / inside", fv, ft)
		}
	})
}

func TestRepeatLineR1_SweepStaysSweep(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		repeatRow(t, database, "canary-lan", "203.0.113.42", 22, "ssh", "2026-09-12T21:55:40Z", 50, "2026-09-12T21:56:10Z")
		insertAlertRaw(t, database, "canary-srv", "203.0.113.42", 3306, "mysql", `{}`, "2026-09-12T21:57:22Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		fv, ft := kindsFromBoth(t, database, now, "203.0.113.42")
		if fv != KindSweep || ft != KindSweep {
			t.Errorf("kinds = %q / %q, want sweep / sweep", fv, ft)
		}
	})
}

func TestRepeatLineR2_NoFoldRowMeansNoBurst(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		insertAlertRaw(t, database, "canary-lan", "192.0.2.23", 22, "ssh", `{}`, "2026-09-12T22:03:35Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		vs := repeatVisitors(t, database, now, VisitorFilter{})
		if len(vs) != 1 {
			t.Fatalf("visitors = %+v, want one", vs)
		}
		if _, has := asMap(t, vs[0])["burst"]; has {
			t.Errorf("visitor JSON has a burst key with no fold row: %v", asMap(t, vs[0]))
		}
	})
}

func burstOf(t *testing.T, v Visitor) (hits float64, canary, service string, until time.Time) {
	t.Helper()
	raw, ok := asMap(t, v)["burst"].(map[string]any)
	if !ok {
		t.Fatalf("visitor JSON has no burst object: %v", asMap(t, v))
	}
	if !sameKeys(keysOf(raw), []string{"canary", "hits", "service", "until"}) {
		t.Errorf("burst keys = %v, want canary, hits, service, until", keysOf(raw))
	}
	hits, _ = raw["hits"].(float64)
	canary, _ = raw["canary"].(string)
	service, _ = raw["service"].(string)
	s, _ := raw["until"].(string)
	var err error
	until, err = time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("burst until %q: %v", s, err)
	}
	return
}

func TestRepeatLineR2_BurstIsRepeatsPlusFour(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		vs := repeatVisitors(t, database, now, VisitorFilter{})
		if len(vs) != 1 {
			t.Fatalf("visitors = %+v, want one", vs)
		}
		hits, canary, service, until := burstOf(t, vs[0])
		if hits != 1500 || canary != "canary-lan" || service != "ssh" {
			t.Errorf("burst = %v %q %q, want 1500 canary-lan ssh", hits, canary, service)
		}
		if !until.Equal(mustParse(t, "2026-09-12T22:04:29Z")) {
			t.Errorf("burst until = %v, want the fold row's last_received_at", until)
		}
	})
}

func TestRepeatLineR2_TwoBurstsTheLargerWins(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T21:00:00Z", 100, "2026-09-12T21:00:50Z")
		repeatRow(t, database, "canary-srv", "203.0.113.250", 3306, "mysql", "2026-09-12T22:00:00Z", 20, "2026-09-12T22:00:30Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		hits, canary, service, until := burstOf(t, repeatVisitors(t, database, now, VisitorFilter{})[0])
		if hits != 104 || canary != "canary-lan" || service != "ssh" || !until.Equal(mustParse(t, "2026-09-12T21:00:50Z")) {
			t.Errorf("burst = %v %q %q %v, want the 104-hit ssh burst", hits, canary, service, until)
		}
	})
}

func TestRepeatLineR2_EqualBurstsTheNewestWins(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan", "canary-srv")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T21:00:00Z", 30, "2026-09-12T21:00:50Z")
		repeatRow(t, database, "canary-srv", "203.0.113.250", 3306, "mysql", "2026-09-12T22:00:00Z", 30, "2026-09-12T22:00:30Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		hits, canary, service, until := burstOf(t, repeatVisitors(t, database, now, VisitorFilter{})[0])
		if hits != 34 || canary != "canary-srv" || service != "mysql" || !until.Equal(mustParse(t, "2026-09-12T22:00:30Z")) {
			t.Errorf("burst = %v %q %q %v, want the newer mysql burst", hits, canary, service, until)
		}
	})
}

func TestRepeatLineR3_LastAtIsTheFoldRowsLastTime(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T21:55:00Z", 100, "2026-09-12T21:59:00Z")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.250", 22, "ssh", `{}`, "2026-09-12T21:56:00Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		vs := repeatVisitors(t, database, now, VisitorFilter{})
		if !vs[0].LastAt.Equal(mustParse(t, "2026-09-12T21:59:00Z")) {
			t.Errorf("LastAt = %v, want 21:59:00 (the fold row's last_received_at)", vs[0].LastAt)
		}
	})
}

func TestRepeatLineR3_LastAtStaysReceivedAtWhenThatIsNewer(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T21:55:00Z", 100, "2026-09-12T21:55:50Z")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.250", 22, "ssh", `{}`, "2026-09-12T21:58:00Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		vs := repeatVisitors(t, database, now, VisitorFilter{})
		if !vs[0].LastAt.Equal(mustParse(t, "2026-09-12T21:58:00Z")) {
			t.Errorf("LastAt = %v, want 21:58:00 (the newer received_at)", vs[0].LastAt)
		}
	})
}

func TestRepeatLineR3_StillArrivingFollowsLastAt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		// received_at is 8 minutes before now, last_received_at 4 minutes.
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T21:55:00Z", 100, "2026-09-12T21:59:00Z")
		now := mustParse(t, "2026-09-12T22:03:00Z")
		vs := repeatVisitors(t, database, now, VisitorFilter{})
		if !vs[0].StillArriving {
			t.Error("StillArriving = false, want true (the burst's last event is inside the window)")
		}
		// Past 5 minutes from the last event it is over.
		later := mustParse(t, "2026-09-12T22:04:01Z")
		vs = repeatVisitors(t, database, later, VisitorFilter{})
		if vs[0].StillArriving {
			t.Error("StillArriving = true past 5 minutes after the last event, want false")
		}
	})
}

func TestRepeatLineR3_NewestFirstOrderUsesLastAt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.1", 22, "ssh", "2026-09-12T10:00:00Z", 100, "2026-09-12T13:00:00Z")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.2", 22, "ssh", `{}`, "2026-09-12T12:00:00Z")
		now := mustParse(t, "2026-09-12T14:00:00Z")
		vs := repeatVisitors(t, database, now, VisitorFilter{})
		if len(vs) != 2 || vs[0].SourceIP != "203.0.113.1" || vs[1].SourceIP != "203.0.113.2" {
			t.Errorf("order = %+v, want 203.0.113.1 (last 13:00) before 203.0.113.2 (12:00)", vs)
		}
	})
}

func TestRepeatLineR3_PagingCursorCutsOnLastAt(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.1", 22, "ssh", "2026-09-12T10:00:00Z", 100, "2026-09-12T13:00:00Z")
		insertAlertRaw(t, database, "canary-lan", "203.0.113.2", 22, "ssh", `{}`, "2026-09-12T12:00:00Z")
		now := mustParse(t, "2026-09-12T14:00:00Z")

		page1 := repeatVisitors(t, database, now, VisitorFilter{Limit: 1})
		if len(page1) != 1 || page1[0].SourceIP != "203.0.113.1" {
			t.Fatalf("page1 = %+v, want the burst visitor", page1)
		}
		page2 := repeatVisitors(t, database, now, VisitorFilter{Limit: 1, Before: page1[0].LastAt})
		if len(page2) != 1 || page2[0].SourceIP != "203.0.113.2" {
			t.Errorf("page2 = %+v, want 203.0.113.2 only", page2)
		}
		// A cursor between the two last times leaves out the burst visitor,
		// whose received_at (10:00) is before it but last_at (13:00) is not.
		cut := repeatVisitors(t, database, now, VisitorFilter{Before: mustParse(t, "2026-09-12T12:30:00Z")})
		if len(cut) != 1 || cut[0].SourceIP != "203.0.113.2" {
			t.Errorf("cut = %+v, want only 203.0.113.2", cut)
		}
	})
}

func TestRepeatLineR3_TraceLastHitUsesTheFoldRowsLastTime(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		tr := repeatTrace(t, database, now)
		if tr.LastHit == nil {
			t.Fatal("LastHit = nil")
		}
		if !tr.LastHit.At.Equal(mustParse(t, "2026-09-12T22:04:29Z")) {
			t.Errorf("LastHit.At = %v, want 22:04:29 (the fold row's last_received_at)", tr.LastHit.At)
		}
	})
}

func TestRepeatLineR4_TraceHitCarriesLastReceivedAtOnlyWhenFolded(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		repeatRow(t, database, "canary-lan", "203.0.113.250", 22, "ssh", "2026-09-12T22:03:35Z", 1496, "2026-09-12T22:04:29Z")
		insertAlertRaw(t, database, "canary-lan", "192.0.2.23", 22, "ssh", `{}`, "2026-09-12T22:04:40Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")
		tr := repeatTrace(t, database, now)
		seen := 0
		for _, c := range tr.Canaries {
			for _, h := range c.Hits {
				m := asMap(t, h)
				last, has := m["last_received_at"]
				switch h.Visitor {
				case "203.0.113.250":
					seen++
					s, _ := last.(string)
					got, err := time.Parse(time.RFC3339Nano, s)
					if !has || err != nil || !got.Equal(mustParse(t, "2026-09-12T22:04:29Z")) {
						t.Errorf("fold hit last_received_at = %v, want 2026-09-12T22:04:29Z", last)
					}
				case "192.0.2.23":
					seen++
					if has {
						t.Errorf("repeats-1 hit carries last_received_at %v, want the key absent", last)
					}
				}
			}
		}
		if seen != 2 {
			t.Errorf("saw %d of the two hits", seen)
		}
	})
}

// R5: a visitor and a trace hit with no fold row look exactly as before.
func TestRepeatLineR5_RowsWithoutAFoldKeepTheirShape(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		repeatCanaries(t, database, "canary-lan")
		insertAlertRaw(t, database, "canary-lan", "192.0.2.23", 22, "ssh", `{}`, "2026-09-12T22:04:40Z")
		now := mustParse(t, "2026-09-12T22:05:00Z")

		vs := repeatVisitors(t, database, now, VisitorFilter{})
		wantV := []string{"canaries", "clients", "first_at", "hits", "kind", "last_at", "latest_client", "services", "source_ip", "still_arriving", "tried"}
		if got := keysOf(asMap(t, vs[0])); !sameKeys(got, wantV) {
			t.Errorf("visitor keys = %v, want %v", got, wantV)
		}
		if !vs[0].LastAt.Equal(mustParse(t, "2026-09-12T22:04:40Z")) || vs[0].Hits != 1 {
			t.Errorf("visitor = %+v, want last_at 22:04:40 and 1 hit", vs[0])
		}

		tr := repeatTrace(t, database, now)
		wantH := []string{"at", "client", "kind", "repeats", "service", "tried", "visitor"}
		for _, c := range tr.Canaries {
			for _, h := range c.Hits {
				if got := keysOf(asMap(t, h)); !sameKeys(got, wantH) {
					t.Errorf("trace hit keys = %v, want %v", got, wantH)
				}
			}
		}
	})
}
