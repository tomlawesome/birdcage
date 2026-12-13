package store

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/selftest"
)

func mintSelfTestCommand(t *testing.T, database *db.DB, idx *SelfTestIndex, canaryID string, createdAt time.Time, ttl time.Duration) CanaryCommand {
	t.Helper()
	cmd, err := MintSelfTestCommand(context.Background(), database, idx, canaryID, "192.0.2.10",
		[]SelfTestTarget{{Service: "ssh", DestPort: 22}}, createdAt, createdAt.Add(ttl))
	if err != nil {
		t.Fatalf("MintSelfTestCommand(%s): %v", canaryID, err)
	}
	return cmd
}

func mustDecodeParams(t *testing.T, cmd CanaryCommand) selftest.Params {
	t.Helper()
	p, err := selftest.DecodeParams([]byte(cmd.Params))
	if err != nil {
		t.Fatalf("decode minted params: %v", err)
	}
	return p
}

// TestMintSelfTestCommandGeneratesUnguessableMarkers is #46 settled
// decision 4 in test form: markers come from crypto/rand, one per
// target, never repeated -- an attacker who could predict one could get
// their own traffic classified as a test and kept off the dashboard.
func TestMintSelfTestCommandGeneratesUnguessableMarkers(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		cmd, err := MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
			[]SelfTestTarget{{Service: "ssh", DestPort: 22}, {Service: "ftp", DestPort: 21}},
			now, now.Add(time.Hour))
		if err != nil {
			t.Fatalf("MintSelfTestCommand: %v", err)
		}
		params := mustDecodeParams(t, cmd)
		if len(params.Targets) != 2 {
			t.Fatalf("targets = %d, want 2", len(params.Targets))
		}
		if params.Targets[0].Marker == "" || params.Targets[1].Marker == "" {
			t.Fatal("marker was left empty")
		}
		if params.Targets[0].Marker == params.Targets[1].Marker {
			t.Fatal("two targets in the same run share a marker")
		}
		if len(params.Targets[0].Marker) != selftest.MarkerBytes*2 { // hex-encoded
			t.Fatalf("marker length = %d, want %d hex chars", len(params.Targets[0].Marker), selftest.MarkerBytes*2)
		}

		// A second mint must never reuse a marker from the first.
		cmd2, err := MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
			[]SelfTestTarget{{Service: "ssh", DestPort: 22}}, now, now.Add(time.Hour))
		if err != nil {
			t.Fatalf("MintSelfTestCommand (second): %v", err)
		}
		params2 := mustDecodeParams(t, cmd2)
		if params2.Targets[0].Marker == params.Targets[0].Marker {
			t.Fatal("marker reused across separate mints")
		}
	})
}

// TestMatchSelfTestRecognisesAnIssuedMarker: an alert carrying a marker
// birdcage actually planted, for the canary it was planted on, before
// expiry, is a self-test hit.
func TestMatchSelfTestRecognisesAnIssuedMarker(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		cmd := mintSelfTestCommand(t, database, idx, "canary-a", now, time.Hour)
		marker := mustDecodeParams(t, cmd).Targets[0].Marker

		alert := AlertInsert{
			InstanceID: "canary-a",
			DestPort:   22,
			Service:    "ssh",
			Raw:        `{"logdata":{"probe":"` + marker + `"}}`,
		}
		matched, err := MatchSelfTest(context.Background(), database, idx, alert, now)
		if err != nil {
			t.Fatalf("MatchSelfTest: %v", err)
		}
		if !matched {
			t.Fatal("issued marker on the right canary before expiry did not match")
		}
	})
}

// TestMatchSelfTestExpiredCommandDoesNotMatch: expiry is judged in Go on
// parsed RFC3339Nano, never in SQL (ClaimNextCanaryCommand's own rule) --
// a marker from a command that has since expired must not suppress a
// real alert forever.
func TestMatchSelfTestExpiredCommandDoesNotMatch(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		createdAt := time.Now().Add(-time.Hour)
		cmd := mintSelfTestCommand(t, database, idx, "canary-a", createdAt, time.Minute) // expires 59 minutes ago
		marker := mustDecodeParams(t, cmd).Targets[0].Marker

		alert := AlertInsert{InstanceID: "canary-a", Raw: `{"probe":"` + marker + `"}`}
		matched, err := MatchSelfTest(context.Background(), database, idx, alert, time.Now())
		if err != nil {
			t.Fatalf("MatchSelfTest: %v", err)
		}
		if matched {
			t.Fatal("a marker from an expired command was treated as a live self-test")
		}
	})
}

// TestMatchSelfTestNeverIssuedMarkerIsReal is #46's core security
// property: an intruder producing something test-shaped -- here, a
// plausible-looking marker that birdcage never actually minted -- must
// still raise a real alert, not be waved through as a self-test.
func TestMatchSelfTestNeverIssuedMarkerIsReal(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		mintSelfTestCommand(t, database, idx, "canary-a", now, time.Hour) // issues its own, unrelated marker

		// Same shape and length as a real hex marker, but never minted.
		guessed := "0123456789abcdef0123456789abcdef"[:selftest.MarkerBytes*2]
		alert := AlertInsert{InstanceID: "canary-a", Raw: `{"probe":"` + guessed + `"}`}
		matched, err := MatchSelfTest(context.Background(), database, idx, alert, now)
		if err != nil {
			t.Fatalf("MatchSelfTest: %v", err)
		}
		if matched {
			t.Fatal("an unissued, merely plausible-looking marker was treated as a self-test")
		}
	})
}

// TestMatchSelfTestDifferentCanaryDoesNotMatch: a marker issued for one
// canary must not suppress an alert arriving on another, even though
// nothing about the marker itself reveals which canary it belongs to.
func TestMatchSelfTestDifferentCanaryDoesNotMatch(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		insertCanary(t, database, Canary{ID: "canary-b", Name: "b", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		cmd := mintSelfTestCommand(t, database, idx, "canary-a", now, time.Hour)
		marker := mustDecodeParams(t, cmd).Targets[0].Marker

		alert := AlertInsert{InstanceID: "canary-b", Raw: `{"probe":"` + marker + `"}`}
		matched, err := MatchSelfTest(context.Background(), database, idx, alert, now)
		if err != nil {
			t.Fatalf("MatchSelfTest: %v", err)
		}
		if matched {
			t.Fatal("a marker issued for canary-a matched an alert from canary-b")
		}
	})
}

// TestMatchSelfTestUnknownCanaryIsReal: an alert naming a canary with no
// commands at all (unknown, or simply never issued a self-test) has
// nothing to match against, so it stays real -- the same fail-closed
// answer as an expired or never-issued marker.
func TestMatchSelfTestUnknownCanaryIsReal(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		idx := NewSelfTestIndex()
		alert := AlertInsert{InstanceID: "no-such-canary", Raw: `{"probe":"anything"}`}
		matched, err := MatchSelfTest(context.Background(), database, idx, alert, time.Now())
		if err != nil {
			t.Fatalf("MatchSelfTest: %v", err)
		}
		if matched {
			t.Fatal("an unknown canary with no issued commands matched")
		}
	})
}

// TestSelfTestIndexShrinksAsRunsExpire is the fix for the review finding
// on this file's first version: MatchSelfTest used to decode every
// selftest command a canary had ever been issued, on every arriving
// alert -- unbounded, attacker-paced work, the same defect class #57's
// audit-log coalescer fixed. The in-memory index that replaced it must
// not just avoid the per-alert query; it must actually stop growing.
// This mints several short-lived runs, lets them expire, and shows the
// live set for that canary go back down to nothing once a match pass
// visits it -- not "history", "what's live right now".
func TestSelfTestIndexShrinksAsRunsExpire(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "ssh 22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		const runs = 5
		for i := 0; i < runs; i++ {
			mintSelfTestCommand(t, database, idx, "canary-a", now, time.Minute)
		}

		idx.mu.Lock()
		live := len(idx.byCanary["canary-a"])
		idx.mu.Unlock()
		if live != runs {
			t.Fatalf("live markers after minting = %d, want %d", live, runs)
		}

		// Well past every run's expiry. A miss on unrelated raw content
		// still has to walk the bucket to notice it's all expired --
		// exactly the cleanup match performs on every call.
		later := now.Add(time.Hour)
		alert := AlertInsert{InstanceID: "canary-a", Raw: "no marker in here"}
		if _, err := MatchSelfTest(context.Background(), database, idx, alert, later); err != nil {
			t.Fatalf("MatchSelfTest: %v", err)
		}

		idx.mu.Lock()
		_, stillPresent := idx.byCanary["canary-a"]
		idx.mu.Unlock()
		if stillPresent {
			t.Fatal("canary-a's bucket survived a match pass after every marker expired")
		}
	})
}

// TestSweepExpiredSelfTestRunsMarksFailedAndCanaryReportsSelfTestFailed
// is issue #46's required test: a run past its deadline with one target
// still unmatched is swept to completed/failed, and ListCanaries then
// reports StateTestFailed naming exactly the services that never
// answered.
func TestSweepExpiredSelfTestRunsMarksFailedAndCanaryReportsSelfTestFailed(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22,80", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now().UTC()
		cmd, err := MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
			[]SelfTestTarget{{Service: "ssh", DestPort: 22}, {Service: "http", DestPort: 80}},
			now, now.Add(10*time.Minute))
		if err != nil {
			t.Fatalf("MintSelfTestCommand: %v", err)
		}
		params := mustDecodeParams(t, cmd)

		// ssh answers; http never does.
		alert := AlertInsert{InstanceID: "canary-a", Service: "ssh", DestPort: 22, Raw: `{"probe":"` + params.Targets[0].Marker + `"}`}
		if matched, err := MatchSelfTest(context.Background(), database, idx, alert, now); err != nil || !matched {
			t.Fatalf("MatchSelfTest(ssh) = %v, %v, want true, nil", matched, err)
		}

		afterDeadline := now.Add(11 * time.Minute)
		n, err := SweepExpiredSelfTestRuns(context.Background(), database, afterDeadline)
		if err != nil {
			t.Fatalf("SweepExpiredSelfTestRuns: %v", err)
		}
		if n != 1 {
			t.Fatalf("swept %d runs, want 1", n)
		}

		// A fresh heartbeat right at afterDeadline keeps Status off
		// "silent" (StateSilent outranks StateTestFailed), so the
		// self-test signal this test actually cares about is what
		// surfaces as the worst active state.
		if err := RecordHeartbeat(context.Background(), database, "canary-a", afterDeadline); err != nil {
			t.Fatalf("RecordHeartbeat: %v", err)
		}

		canaries, err := ListCanaries(context.Background(), database, afterDeadline, 24*time.Hour, "")
		if err != nil {
			t.Fatalf("ListCanaries: %v", err)
		}
		c := findCanary(t, canaries, "canary-a")
		if c.Status != string(StateTestFailed) {
			t.Fatalf("Status = %q, want %q", c.Status, StateTestFailed)
		}
		if c.LastSelfTestAt == nil {
			t.Fatal("LastSelfTestAt = nil, want set")
		}
		if c.LastSelfTestPassed == nil || *c.LastSelfTestPassed {
			t.Fatalf("LastSelfTestPassed = %v, want false", c.LastSelfTestPassed)
		}
		if len(c.SelfTestFailedServices) != 1 || c.SelfTestFailedServices[0] != "http 80" {
			t.Fatalf("SelfTestFailedServices = %v, want [\"http 80\"]", c.SelfTestFailedServices)
		}
	})
}

// TestSelfTestFullyMatchedRunPassesAndHealthIsOK is the deadline
// sweep test's other half: every target matching before the deadline
// marks the run passed, and the canary's health stays ok, naming no
// failed services.
func TestSelfTestFullyMatchedRunPassesAndHealthIsOK(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now().UTC()
		cmd, err := MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
			[]SelfTestTarget{{Service: "ssh", DestPort: 22}}, now, now.Add(10*time.Minute))
		if err != nil {
			t.Fatalf("MintSelfTestCommand: %v", err)
		}
		params := mustDecodeParams(t, cmd)

		alert := AlertInsert{InstanceID: "canary-a", Service: "ssh", DestPort: 22, Raw: `{"probe":"` + params.Targets[0].Marker + `"}`}
		if matched, err := MatchSelfTest(context.Background(), database, idx, alert, now); err != nil || !matched {
			t.Fatalf("MatchSelfTest = %v, %v, want true, nil", matched, err)
		}

		// A deadline sweep run well after the match must not touch an
		// already-completed run.
		afterDeadline := now.Add(11 * time.Minute)
		if _, err := SweepExpiredSelfTestRuns(context.Background(), database, afterDeadline); err != nil {
			t.Fatalf("SweepExpiredSelfTestRuns: %v", err)
		}
		if err := RecordHeartbeat(context.Background(), database, "canary-a", afterDeadline); err != nil {
			t.Fatalf("RecordHeartbeat: %v", err)
		}

		canaries, err := ListCanaries(context.Background(), database, afterDeadline, 24*time.Hour, "")
		if err != nil {
			t.Fatalf("ListCanaries: %v", err)
		}
		c := findCanary(t, canaries, "canary-a")
		if c.Status != string(StateOK) {
			t.Fatalf("Status = %q, want %q", c.Status, StateOK)
		}
		if c.LastSelfTestPassed == nil || !*c.LastSelfTestPassed {
			t.Fatalf("LastSelfTestPassed = %v, want true", c.LastSelfTestPassed)
		}
		if len(c.SelfTestFailedServices) != 0 {
			t.Fatalf("SelfTestFailedServices = %v, want none", c.SelfTestFailedServices)
		}
	})
}

// TestHasRecentSelfTestRun is internal/selftestsched's double-mint
// guard, tested directly at the store layer: a run issued within the
// window reads true, one issued before it reads false, and a canary
// with no runs at all reads false.
func TestHasRecentSelfTestRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now().UTC()
		mintSelfTestCommand(t, database, idx, "canary-a", now, 10*time.Minute)

		recent, err := HasRecentSelfTestRun(context.Background(), database, "canary-a", now.Add(-2*time.Minute))
		if err != nil {
			t.Fatalf("HasRecentSelfTestRun: %v", err)
		}
		if !recent {
			t.Fatal("a run issued inside the window was not seen as recent")
		}

		notRecent, err := HasRecentSelfTestRun(context.Background(), database, "canary-a", now.Add(time.Minute))
		if err != nil {
			t.Fatalf("HasRecentSelfTestRun: %v", err)
		}
		if notRecent {
			t.Fatal("a run issued before the window start was seen as recent")
		}

		none, err := HasRecentSelfTestRun(context.Background(), database, "no-such-canary", now.Add(-2*time.Minute))
		if err != nil {
			t.Fatalf("HasRecentSelfTestRun: %v", err)
		}
		if none {
			t.Fatal("a canary with no runs at all was seen as having a recent one")
		}
	})
}

// mintAttributedSelfTestCommand mints one portscan target (attributed
// grade) for canaryID, and sets its last-seen address to addr --
// matchSelfTestClaim's own "source" check reads that column, the same
// one selftest.Params.Address supplied and every carrier in a real run
// would have dialed.
func mintAttributedSelfTestCommand(t *testing.T, database *db.DB, idx *SelfTestIndex, canaryID, addr string, createdAt time.Time, ttl time.Duration) string {
	t.Helper()
	if err := SetCanaryLastSeenAddr(context.Background(), database, canaryID, addr); err != nil {
		t.Fatalf("SetCanaryLastSeenAddr(%s): %v", canaryID, err)
	}
	cmd, err := MintSelfTestCommand(context.Background(), database, idx, canaryID, addr,
		[]SelfTestTarget{{Service: "portscan", DestPort: 0}}, createdAt, createdAt.Add(ttl))
	if err != nil {
		t.Fatalf("MintSelfTestCommand(%s): %v", canaryID, err)
	}
	return mustDecodeParams(t, cmd).Targets[0].Marker
}

// TestMatchSelfTestClaim_GoodClaimMarksSynthetic is #46 slice 3's
// positive case: a claim naming a live attributed-grade marker, the
// right service and the canary's own last-seen address as source_ip is
// corroborated -- matched, no refusal.
func TestMatchSelfTestClaim_GoodClaimMarksSynthetic(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		marker := mintAttributedSelfTestCommand(t, database, idx, "canary-a", "192.0.2.10", now, time.Hour)

		alert := AlertInsert{InstanceID: "canary-a", Service: "portscan", SourceIP: "192.0.2.10", EventID: "evt-1"}
		matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
		if err != nil {
			t.Fatalf("MatchSelfTestClaim: %v", err)
		}
		if !matched {
			t.Fatalf("a good claim was refused: %q", refusal)
		}
		if refusal != "" {
			t.Errorf("matched claim carries a refusal reason: %q", refusal)
		}

		// The same event presented again (a retried batch) is still the
		// one claim, not a second.
		matched, _, err = MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
		if err != nil {
			t.Fatalf("retried MatchSelfTestClaim: %v", err)
		}
		if !matched {
			t.Fatal("the same event retried was refused")
		}

		// Note 19855's "at most one claim per target per run": a
		// different event carrying the same marker is refused and stays
		// real.
		other := alert
		other.EventID = "evt-2"
		matched, refusal, err = MatchSelfTestClaim(context.Background(), database, idx, other, marker, now)
		if err != nil {
			t.Fatalf("second MatchSelfTestClaim: %v", err)
		}
		if matched || refusal == "" {
			t.Fatalf("a second event's claim on the same marker was accepted (matched=%v, refusal=%q)", matched, refusal)
		}
	})
}

// TestMatchSelfTestClaim_ConcurrentClaimsBindOnce: two different events
// carrying the same marker, corroborated at the same moment, must not
// both be filed as synthetic. The early ClaimedBy read and the final
// claim are separate lock acquisitions with a database round trip
// between them, so both can pass the read; only a check-and-set at the
// claim itself keeps note 19855's one claim per target. Run with -race.
func TestMatchSelfTestClaim_ConcurrentClaimsBindOnce(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		for round := 0; round < 20; round++ {
			marker := mintAttributedSelfTestCommand(t, database, idx, "canary-a", "192.0.2.10", now, time.Hour)
			var wg sync.WaitGroup
			start := make(chan struct{})
			matched := make([]bool, 2)
			for i := range matched {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					<-start
					alert := AlertInsert{InstanceID: "canary-a", Service: "portscan", SourceIP: "192.0.2.10", EventID: fmt.Sprintf("evt-%d-%d", round, i)}
					m, _, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
					if err != nil {
						t.Errorf("MatchSelfTestClaim: %v", err)
					}
					matched[i] = m
				}(i)
			}
			close(start)
			wg.Wait()
			if matched[0] && matched[1] {
				t.Fatalf("round %d: both events were filed as synthetic on one marker", round)
			}
			if !matched[0] && !matched[1] {
				t.Fatalf("round %d: neither event was matched", round)
			}
		}
	})
}

// TestMatchSelfTestClaim_WrongSourceAddressRefused: a claim whose
// event's source_ip does not equal the canary's own last-seen address is
// refused -- corroboration never trusts the agent's own claim, so a
// claim that could only have come from somewhere else is real.
func TestMatchSelfTestClaim_WrongSourceAddressRefused(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		marker := mintAttributedSelfTestCommand(t, database, idx, "canary-a", "192.0.2.10", now, time.Hour)

		alert := AlertInsert{InstanceID: "canary-a", Service: "portscan", SourceIP: "198.51.100.7"}
		matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
		if err != nil {
			t.Fatalf("MatchSelfTestClaim: %v", err)
		}
		if matched {
			t.Fatal("a claim with the wrong source address was corroborated")
		}
		if refusal == "" {
			t.Error("a refused claim carries no reason")
		}
	})
}

// TestMatchSelfTestClaim_MarkedGradeTargetRefused: a self_test_marker
// naming a marked-grade target (proves itself with raw, never a claim)
// is refused rather than silently treated as attributed.
func TestMatchSelfTestClaim_MarkedGradeTargetRefused(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		if err := SetCanaryLastSeenAddr(context.Background(), database, "canary-a", "192.0.2.10"); err != nil {
			t.Fatalf("SetCanaryLastSeenAddr: %v", err)
		}
		// ftp, marked grade: since #239 only ssh may be claimed this way.
		cmd, err := MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
			[]SelfTestTarget{{Service: "ftp", DestPort: 21}}, now, now.Add(time.Hour))
		if err != nil {
			t.Fatalf("MintSelfTestCommand: %v", err)
		}
		marker := mustDecodeParams(t, cmd).Targets[0].Marker

		alert := AlertInsert{InstanceID: "canary-a", Service: "ftp", SourceIP: "192.0.2.10"}
		matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
		if err != nil {
			t.Fatalf("MatchSelfTestClaim: %v", err)
		}
		if matched {
			t.Fatal("a claim naming a marked-grade target was corroborated")
		}
		if refusal == "" {
			t.Error("a refused claim carries no reason")
		}
	})
}

// TestMatchSelfTestClaim_ExpiredRunRefused: a claim presented after its
// run's deadline has passed finds no live marker -- the marker index's
// own expiry, which a run's deadline_at shares (both derive from the
// same MintSelfTestCommand call), and the safe direction: stored real.
func TestMatchSelfTestClaim_ExpiredRunRefused(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		createdAt := time.Now().Add(-time.Hour)
		marker := mintAttributedSelfTestCommand(t, database, idx, "canary-a", "192.0.2.10", createdAt, time.Minute) // expired 59 minutes ago

		alert := AlertInsert{InstanceID: "canary-a", Service: "portscan", SourceIP: "192.0.2.10"}
		matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, time.Now())
		if err != nil {
			t.Fatalf("MatchSelfTestClaim: %v", err)
		}
		if matched {
			t.Fatal("a claim on an expired run was corroborated")
		}
		if refusal == "" {
			t.Error("a refused claim carries no reason")
		}
	})
}

// TestMatchSelfTestClaim_UnknownMarkerRefused mirrors
// TestMatchSelfTestNeverIssuedMarkerIsReal for the claim path: a
// plausible-looking marker birdcage never minted is refused, not
// corroborated.
func TestMatchSelfTestClaim_UnknownMarkerRefused(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		mintAttributedSelfTestCommand(t, database, idx, "canary-a", "192.0.2.10", now, time.Hour)

		guessed := "0123456789abcdef0123456789abcdef"[:selftest.MarkerBytes*2]
		alert := AlertInsert{InstanceID: "canary-a", Service: "portscan", SourceIP: "192.0.2.10"}
		matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, guessed, now)
		if err != nil {
			t.Fatalf("MatchSelfTestClaim: %v", err)
		}
		if matched {
			t.Fatal("an unissued marker was corroborated as a claim")
		}
		if refusal == "" {
			t.Error("a refused claim carries no reason")
		}
	})
}

// mintSSHClaimTarget mints one ssh target (marked grade) for canaryID,
// sets the canary's last-seen address to addr, and returns the marker.
// #239: ssh's own events 4000 and 4001 never carry the marker, so the
// agent claims them by the probe's connection (same src_host and
// src_port) and birdcage must accept those claims for ssh.
func mintSSHClaimTarget(t *testing.T, database *db.DB, idx *SelfTestIndex, canaryID, addr string, createdAt time.Time, ttl time.Duration) string {
	t.Helper()
	if err := SetCanaryLastSeenAddr(context.Background(), database, canaryID, addr); err != nil {
		t.Fatalf("SetCanaryLastSeenAddr(%s): %v", canaryID, err)
	}
	cmd, err := MintSelfTestCommand(context.Background(), database, idx, canaryID, addr,
		[]SelfTestTarget{{Service: "ssh", DestPort: 22}}, createdAt, createdAt.Add(ttl))
	if err != nil {
		t.Fatalf("MintSelfTestCommand(%s): %v", canaryID, err)
	}
	return mustDecodeParams(t, cmd).Targets[0].Marker
}

// TestMatchSelfTestClaim_SSHClaimsUpToCapThenRefused is #239's cap: one
// ssh marker corroborates several claims (an ssh connection makes three
// events), but no more than selfTestClaimCap of them; the next is
// refused and stays real. The same event presented again is not a new
// claim.
func TestMatchSelfTestClaim_SSHClaimsUpToCapThenRefused(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		marker := mintSSHClaimTarget(t, database, idx, "canary-a", "192.0.2.10", now, time.Hour)

		if selfTestClaimCap < 3 {
			t.Fatalf("selfTestClaimCap = %d, want at least 3 (an ssh connection makes three events)", selfTestClaimCap)
		}
		claim := func(n int) (bool, string) {
			t.Helper()
			alert := AlertInsert{InstanceID: "canary-a", Service: "ssh", SourceIP: "192.0.2.10", EventID: fmt.Sprintf("evt-%d", n)}
			matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
			if err != nil {
				t.Fatalf("MatchSelfTestClaim(evt-%d): %v", n, err)
			}
			return matched, refusal
		}
		for n := 1; n <= selfTestClaimCap; n++ {
			if matched, refusal := claim(n); !matched {
				t.Fatalf("claim %d of %d on an ssh marker was refused: %q", n, selfTestClaimCap, refusal)
			}
		}
		if matched, _ := claim(1); !matched {
			t.Error("a retried claim of an already-claimed event was refused")
		}
		matched, refusal := claim(selfTestClaimCap + 1)
		if matched {
			t.Fatalf("claim %d (over the cap of %d) was corroborated", selfTestClaimCap+1, selfTestClaimCap)
		}
		if refusal == "" {
			t.Error("a refused claim carries no reason")
		}
		if strings.Contains(refusal, marker) {
			t.Error("the refusal reason contains the marker")
		}
	})
}

// TestMatchSelfTestClaim_SSHWrongSourceRefused: the ssh multi-event claim
// is still corroborated against the canary's last-seen address.
func TestMatchSelfTestClaim_SSHWrongSourceRefused(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now()
		marker := mintSSHClaimTarget(t, database, idx, "canary-a", "192.0.2.10", now, time.Hour)

		alert := AlertInsert{InstanceID: "canary-a", Service: "ssh", SourceIP: "198.51.100.7", EventID: "evt-1"}
		matched, _, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
		if err != nil {
			t.Fatalf("MatchSelfTestClaim: %v", err)
		}
		if matched {
			t.Fatal("an ssh claim from a source other than the canary's last-seen address was corroborated")
		}
	})
}

// TestMatchSelfTestClaim_ClaimedSiblingsDoNotPassTheTarget: a claim only
// marks an event synthetic. Claiming 4000 and 4001 (no marker in raw)
// must not pass the ssh target; only the marker inside 4002's raw does.
func TestMatchSelfTestClaim_ClaimedSiblingsDoNotPassTheTarget(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now().UTC()
		marker := mintSSHClaimTarget(t, database, idx, "canary-a", "192.0.2.10", now, 10*time.Minute)

		for _, id := range []string{"evt-4000", "evt-4001"} {
			alert := AlertInsert{InstanceID: "canary-a", Service: "ssh", SourceIP: "192.0.2.10", EventID: id, Raw: `{"logtype": 4000}`}
			matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, alert, marker, now)
			if err != nil || !matched {
				t.Fatalf("claim %s = %v, %q, %v, want matched", id, matched, refusal, err)
			}
		}

		afterDeadline := now.Add(11 * time.Minute)
		if _, err := SweepExpiredSelfTestRuns(context.Background(), database, afterDeadline); err != nil {
			t.Fatalf("SweepExpiredSelfTestRuns: %v", err)
		}
		canaries, err := ListCanaries(context.Background(), database, afterDeadline, 24*time.Hour, "")
		if err != nil {
			t.Fatalf("ListCanaries: %v", err)
		}
		c := findCanary(t, canaries, "canary-a")
		if c.LastSelfTestPassed != nil && *c.LastSelfTestPassed {
			t.Fatal("the run passed on claimed siblings alone; only the raw marker in 4002 may pass the target")
		}
		if len(c.SelfTestFailedServices) != 1 || c.SelfTestFailedServices[0] != "ssh 22" {
			t.Fatalf("SelfTestFailedServices = %v, want [ssh 22]", c.SelfTestFailedServices)
		}
	})
}

// TestMatchSelfTest_RawMarkerPassesAfterClaimedSiblings: the same run
// does pass once 4002's raw carries the marker, whether or not siblings
// were claimed first.
func TestMatchSelfTest_RawMarkerPassesAfterClaimedSiblings(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		idx := NewSelfTestIndex()
		now := time.Now().UTC()
		marker := mintSSHClaimTarget(t, database, idx, "canary-a", "192.0.2.10", now, 10*time.Minute)

		sibling := AlertInsert{InstanceID: "canary-a", Service: "ssh", SourceIP: "192.0.2.10", EventID: "evt-4000"}
		if matched, refusal, err := MatchSelfTestClaim(context.Background(), database, idx, sibling, marker, now); err != nil || !matched {
			t.Fatalf("sibling claim = %v, %q, %v, want matched", matched, refusal, err)
		}
		target := AlertInsert{InstanceID: "canary-a", Service: "ssh", DestPort: 22, SourceIP: "192.0.2.10", EventID: "evt-4002", Raw: `{"USERNAME":"` + marker + `"}`}
		if matched, err := MatchSelfTest(context.Background(), database, idx, target, now); err != nil || !matched {
			t.Fatalf("MatchSelfTest(4002) = %v, %v, want true, nil", matched, err)
		}
		afterDeadline := now.Add(11 * time.Minute)
		if _, err := SweepExpiredSelfTestRuns(context.Background(), database, afterDeadline); err != nil {
			t.Fatalf("SweepExpiredSelfTestRuns: %v", err)
		}
		canaries, err := ListCanaries(context.Background(), database, afterDeadline, 24*time.Hour, "")
		if err != nil {
			t.Fatalf("ListCanaries: %v", err)
		}
		c := findCanary(t, canaries, "canary-a")
		if c.LastSelfTestPassed == nil || !*c.LastSelfTestPassed {
			t.Fatalf("LastSelfTestPassed = %v, want true", c.LastSelfTestPassed)
		}
	})
}

// TestSelfTestGradeIsUnchangedWithOnlyFtpSshHttp (#141 slice 4): a canary
// serving only 21/22/80, the ports every persona keeps, reaches the same
// grade, health and per-service results a canary with the old ten-port
// set did. Telnet and mysql (the proofs that went away) were GradeMarked
// like ftp, ssh and http, so nothing weaker takes their place.
func TestSelfTestGradeIsUnchangedWithOnlyFtpSshHttp(t *testing.T) {
	ports := map[string][]SelfTestTarget{
		"full":    {{"ftp", 21}, {"ssh", 22}, {"telnet", 23}, {"http", 80}, {"mysql", 3306}},
		"reduced": {{"ftp", 21}, {"ssh", 22}, {"http", 80}},
	}
	type outcome struct {
		health  string
		passed  bool
		grades  map[string]Grade
		allPass bool
	}
	got := map[string]outcome{}
	for label, targets := range ports {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "21,22,80", EnrolledAt: time.Now()})
			idx := NewSelfTestIndex()
			now := time.Now().UTC()
			cmd, err := MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
				targets, now, now.Add(10*time.Minute))
			if err != nil {
				t.Fatalf("MintSelfTestCommand: %v", err)
			}
			for _, tg := range mustDecodeParams(t, cmd).Targets {
				alert := AlertInsert{InstanceID: "canary-a", Service: tg.Service, DestPort: tg.DestPort, Raw: `{"probe":"` + tg.Marker + `"}`}
				if matched, err := MatchSelfTest(context.Background(), database, idx, alert, now); err != nil || !matched {
					t.Fatalf("MatchSelfTest(%s) = %v, %v, want true, nil", tg.Service, matched, err)
				}
			}
			after := now.Add(time.Minute)
			if err := RecordHeartbeat(context.Background(), database, "canary-a", after); err != nil {
				t.Fatalf("RecordHeartbeat: %v", err)
			}
			canaries, err := ListCanaries(context.Background(), database, after, 24*time.Hour, "")
			if err != nil {
				t.Fatalf("ListCanaries: %v", err)
			}
			c := findCanary(t, canaries, "canary-a")
			results, ok, err := SelfTestServiceResults(context.Background(), database, "canary-a")
			if err != nil || !ok {
				t.Fatalf("SelfTestServiceResults = %v, %v", ok, err)
			}
			o := outcome{health: c.Status, passed: c.LastSelfTestPassed != nil && *c.LastSelfTestPassed, grades: map[string]Grade{}, allPass: true}
			for _, r := range results {
				o.grades[r.Service] = r.Grade
				o.allPass = o.allPass && r.Passed
			}
			got[label] = o
		})
	}
	for _, label := range []string{"full", "reduced"} {
		o := got[label]
		if o.health != string(StateOK) || !o.passed || !o.allPass {
			t.Errorf("%s: health=%q passed=%v allPass=%v, want ok, true, true", label, o.health, o.passed, o.allPass)
		}
	}
	for _, svc := range []string{"ftp", "ssh", "http"} {
		if got["reduced"].grades[svc] != got["full"].grades[svc] || got["reduced"].grades[svc] != GradeMarked {
			t.Errorf("%s grade: reduced %q, full %q, want both %q", svc, got["reduced"].grades[svc], got["full"].grades[svc], GradeMarked)
		}
	}
}
