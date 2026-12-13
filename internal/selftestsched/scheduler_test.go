package selftestsched

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// forEachEngine mirrors internal/store's and internal/ingest's own test
// helper of the same name: every test in this package that needs a real
// database runs once per engine dbtest.Targets returns.
func forEachEngine(t *testing.T, fn func(t *testing.T, database *db.DB)) {
	t.Helper()
	for _, tgt := range dbtest.Targets(t) {
		tgt := tgt
		t.Run(tgt.Name, func(t *testing.T) {
			fn(t, tgt.DB)
		})
	}
}

// discardLogger is a *slog.Logger a test can hand to New without its
// Warn/Error lines cluttering `go test -v` output -- the tests
// themselves assert on database state, not log lines.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func mustSetSetting(t *testing.T, database *db.DB, key store.SettingKey, value string) {
	t.Helper()
	if err := store.SetSetting(context.Background(), database, key, value, time.Now().UTC()); err != nil {
		t.Fatalf("SetSetting(%s): %v", key, err)
	}
}

func insertHoneypotCanary(t *testing.T, database *db.DB, id, ports string, lastSeenAddr string) {
	t.Helper()
	if err := store.InsertCanary(context.Background(), database, store.Canary{
		ID: id, Name: id, Lane: "lan", Kind: agentkind.Honeypot, Ports: ports, EnrolledAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("InsertCanary(%s): %v", id, err)
	}
	if lastSeenAddr != "" {
		if err := store.SetCanaryLastSeenAddr(context.Background(), database, id, lastSeenAddr); err != nil {
			t.Fatalf("SetCanaryLastSeenAddr(%s): %v", id, err)
		}
	}
}

func selfTestRunCount(t *testing.T, database *db.DB, canaryID string) int {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM self_test_runs WHERE agent_id = ?`, canaryID).Scan(&n); err != nil {
		t.Fatalf("count self_test_runs for %s: %v", canaryID, err)
	}
	return n
}

// mintedTargetServices lists the service of every self_test_targets row
// minted for canaryID's most recent self_test_runs row, regardless of
// whether that run has completed yet -- store.SelfTestServiceResults
// only reports a *completed* run's results, which is the wrong tool for
// a test that only wants to see what mintForCanary decided to probe.
func mintedTargetServices(t *testing.T, database *db.DB, canaryID string) []string {
	t.Helper()
	var commandID string
	if err := database.QueryRow(`SELECT command_id FROM self_test_runs WHERE agent_id = ? ORDER BY issued_at DESC LIMIT 1`, canaryID).Scan(&commandID); err != nil {
		t.Fatalf("find latest self_test_runs command_id for %s: %v", canaryID, err)
	}
	rows, err := database.Query(`SELECT service FROM self_test_targets WHERE command_id = ? ORDER BY service`, commandID)
	if err != nil {
		t.Fatalf("query self_test_targets for %s: %v", commandID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var svc string
		if err := rows.Scan(&svc); err != nil {
			t.Fatalf("scan self_test_targets service: %v", err)
		}
		out = append(out, svc)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate self_test_targets: %v", err)
	}
	return out
}

// TestTickDisabledMintsNothing is issue #46's required test: with
// selftest_enabled = false, an eligible canary at its scheduled minute
// gets no command at all.
func TestTickDisabledMintsNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "false")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "22,80", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs for canary-a = %d, want 0 (selftest disabled)", n)
		}
	})
}

// TestTickEnabledAtScheduleMintsOnePerEligibleCanary is issue #46's
// required test: enabled at HH:MM mints exactly one command per
// eligible canary, and none for a canary with no address.
func TestTickEnabledAtScheduleMintsOnePerEligibleCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-eligible", "22,80", "192.0.2.10")
		insertHoneypotCanary(t, database, "canary-no-addr", "22", "") // never heartbeated over the ingest token

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		if n := selfTestRunCount(t, database, "canary-eligible"); n != 1 {
			t.Fatalf("self_test_runs for canary-eligible = %d, want 1", n)
		}
		if n := selfTestRunCount(t, database, "canary-no-addr"); n != 0 {
			t.Fatalf("self_test_runs for canary-no-addr = %d, want 0 (no last-seen address)", n)
		}
	})
}

// TestTickOutsideScheduledMinuteMintsNothing proves the schedule is
// exact-minute, not "at or after".
func TestTickOutsideScheduledMinuteMintsNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 13, 0, 0, time.UTC) // one minute past the schedule
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs for canary-a = %d, want 0 (not the scheduled minute)", n)
		}
	})
}

// TestTickNeverMintsTwiceInTheSameMinute is issue #46 item 5b's
// required test: two ticks landing at the same scheduled minute (e.g. a
// restart, or a ticker firing twice close together) mint only once per
// canary.
func TestTickNeverMintsTwiceInTheSameMinute(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
		s.Tick(context.Background())

		if n := selfTestRunCount(t, database, "canary-a"); n != 1 {
			t.Fatalf("self_test_runs for canary-a after two ticks = %d, want 1", n)
		}
	})
}

// TestRotationSucceededMintsWhenUsingRotationSchedule is issue #46 item
// 5c's required test: with the rotation-coupled schedule on, minting
// happens the instant RotationSucceeded fires, not on a tick.
func TestRotationSucceededMintsWhenUsingRotationSchedule(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())

		// A tick at an arbitrary time must not mint anything itself --
		// see the scheduled-time test above for the non-rotation case;
		// this proves the rotation-coupled mode leaves ticks inert too.
		s.Tick(context.Background())
		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs for canary-a after a tick (rotation-coupled mode) = %d, want 0", n)
		}

		s.RotationSucceeded(context.Background(), "canary-a", now)
		if n := selfTestRunCount(t, database, "canary-a"); n != 1 {
			t.Fatalf("self_test_runs for canary-a after RotationSucceeded = %d, want 1", n)
		}
	})
}

// TestRotationSucceededDoesNothingWhenNotUsingRotationSchedule: the
// rotation hook must stay inert when the operator has chosen the
// time-of-day schedule instead, or a rotation would mint an unwanted
// second self-test alongside the scheduled one.
func TestRotationSucceededDoesNothingWhenNotUsingRotationSchedule(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.RotationSucceeded(context.Background(), "canary-a", now)

		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs for canary-a = %d, want 0 (schedule mode is time-of-day, not rotation-coupled)", n)
		}
	})
}

// TestRotationSucceededSkipsNonHoneypotCanary: a self-test command is
// never delivered to any kind but Honeypot (internal/ingest's
// ingestRoutes), so RotationSucceeded must not mint one for a Scanner
// even when the rotation-coupled schedule is on.
func TestRotationSucceededSkipsNonHoneypotCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		if err := store.InsertCanary(context.Background(), database, store.Canary{
			ID: "scanner-a", Name: "scanner-a", Lane: "lan", Kind: agentkind.Scanner, EnrolledAt: time.Now().UTC(),
		}); err != nil {
			t.Fatalf("InsertCanary: %v", err)
		}
		if err := store.SetCanaryLastSeenAddr(context.Background(), database, "scanner-a", "192.0.2.20"); err != nil {
			t.Fatalf("SetCanaryLastSeenAddr: %v", err)
		}

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.RotationSucceeded(context.Background(), "scanner-a", now)

		if n := selfTestRunCount(t, database, "scanner-a"); n != 0 {
			t.Fatalf("self_test_runs for scanner-a = %d, want 0 (self-test is honeypot-only)", n)
		}
	})
}

// TestRotationSucceededSkipsCanaryWithNoAddressOrUnknownCanary covers
// the two remaining early-outs: a canary with no last-seen address, and
// a canary id RotationSucceeded has never heard of.
func TestRotationSucceededSkipsCanaryWithNoAddressOrUnknownCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		insertHoneypotCanary(t, database, "canary-no-addr", "22", "")

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())

		s.RotationSucceeded(context.Background(), "canary-no-addr", now)
		if n := selfTestRunCount(t, database, "canary-no-addr"); n != 0 {
			t.Fatalf("self_test_runs for canary-no-addr = %d, want 0 (no last-seen address)", n)
		}

		s.RotationSucceeded(context.Background(), "no-such-canary", now) // must not panic or error
		if n := selfTestRunCount(t, database, "no-such-canary"); n != 0 {
			t.Fatalf("self_test_runs for no-such-canary = %d, want 0", n)
		}
	})
}

// TestMintForCanarySkipsUnknownPortsButMintsKnownOnes: a port with no
// entry in store.WellKnownServiceForPort is skipped, not fatal to the
// whole mint, as long as at least one other port maps to a known
// service.
func TestMintForCanarySkipsUnknownPortsButMintsKnownOnes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		// 22 is ssh (known); 59999 maps to nothing in wellKnownPortNames.
		insertHoneypotCanary(t, database, "canary-a", "22,59999", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		if n := selfTestRunCount(t, database, "canary-a"); n != 1 {
			t.Fatalf("self_test_runs for canary-a = %d, want 1 (one known-service port is enough to mint)", n)
		}
	})
}

// TestMintForCanaryStillMintsPortscanWithNoKnownServicePorts: every port
// mapping to no known service leaves nothing from c.Ports to probe, but the
// two agent-own detectors are added unconditionally (#46 slice 3 for
// portscan, #86 slice C for poisoner -- neither is an OpenCanary module
// with a listening port), so a run is still minted from those alone.
func TestMintForCanaryStillMintsPortscanWithNoKnownServicePorts(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "59999", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		if n := selfTestRunCount(t, database, "canary-a"); n != 1 {
			t.Fatalf("self_test_runs for canary-a = %d, want 1 (the agent-own detectors are always added)", n)
		}

		// mintedTargetServices returns them ordered by service.
		services := mintedTargetServices(t, database, "canary-a")
		if len(services) != 2 || services[0] != "poisoner" || services[1] != "portscan" {
			t.Fatalf("minted target services = %v, want exactly [poisoner portscan]", services)
		}
	})
}

// TestMintForCanaryAlwaysAddsPortscanAlongsideKnownPorts proves the two
// agent-own targets are additive, not a replacement for whatever c.Ports
// itself yields.
func TestMintForCanaryAlwaysAddsPortscanAlongsideKnownPorts(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		services := mintedTargetServices(t, database, "canary-a")
		if len(services) != 3 {
			t.Fatalf("minted target services = %v, want ssh, portscan and poisoner", services)
		}
		var sawSSH, sawPortscan, sawPoisoner bool
		for _, svc := range services {
			switch svc {
			case "ssh":
				sawSSH = true
			case "portscan":
				sawPortscan = true
			case "poisoner":
				sawPoisoner = true
			}
		}
		if !sawSSH || !sawPortscan || !sawPoisoner {
			t.Fatalf("minted target services = %v, want ssh, portscan and poisoner", services)
		}
	})
}

// TestMintForCanaryAddsSMBAndSNMPOnceReported (#243): the full honeypot
// profile is ten ports plus portscan and poisoner, 12 targets; a canary
// whose agent has reported the SMB lure and SNMP adds smb and snmp, 14. A
// flag reported false still adds its target, so a lure that dies fails its
// self-test instead of silently dropping out of it.
func TestMintForCanaryAddsSMBAndSNMPOnceReported(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		name      string
		smb, snmp *bool
		want      int
		wantSMB   bool
		wantSNMP  bool
	}{
		// want is the profile's port count plus portscan and poisoner (and
		// smb/snmp when reported); the count follows the profile because
		// #141 slice 4 shrank it (no telnet, mysql, mssql, rdp, sip, tftp).
		{"neither reported", nil, nil, 2, false, false},
		{"both up", &yes, &yes, 4, true, true},
		{"both reported down", &no, &no, 4, true, true},
		{"only smb reported", &yes, nil, 3, true, false},
		{"only snmp reported", nil, &yes, 3, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
				mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
				mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
				profile, ok := agentkind.Lookup(agentkind.Honeypot)
				if !ok {
					t.Fatal("no honeypot profile")
				}
				insertHoneypotCanary(t, database, "canary-a", profile.Ports, "192.0.2.10")
				if tc.smb != nil || tc.snmp != nil {
					if err := store.RecordCanaryAgentHeartbeat(context.Background(), database, "canary-a", time.Now().UTC(), store.AgentHeartbeat{
						QueueDepth: 1, LogReadOK: true, LastEventID: "abc", SMBLureUp: tc.smb, SNMPUp: tc.snmp,
					}); err != nil {
						t.Fatalf("RecordCanaryAgentHeartbeat: %v", err)
					}
				}

				now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
				s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
				s.Tick(context.Background())

				services := mintedTargetServices(t, database, "canary-a")
				want := tc.want + len(strings.Split(profile.Ports, ","))
				if len(services) != want {
					t.Fatalf("minted %d targets %v, want %d", len(services), services, want)
				}
				has := func(svc string) bool {
					for _, x := range services {
						if x == svc {
							return true
						}
					}
					return false
				}
				if has("smb") != tc.wantSMB || has("snmp") != tc.wantSNMP {
					t.Errorf("smb=%v snmp=%v in %v, want smb=%v snmp=%v", has("smb"), has("snmp"), services, tc.wantSMB, tc.wantSNMP)
				}
			})
		})
	}
}

// TestRunTicksOnItsOwnScheduleUntilContextCanceled exercises Run's
// ticker goroutine itself (not just Tick called directly), the same way
// cmd/nightjar's own heartbeat-loop test proves the real loop, not just
// its body.
func TestRunTicksOnItsOwnScheduleUntilContextCanceled(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")

		now := time.Now().UTC()
		schedule := now.Format(scheduleTimeLayout)
		mustSetSetting(t, database, store.SettingSelfTestSchedule, schedule)
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			s.Run(ctx, 10*time.Millisecond)
			close(done)
		}()

		deadline := time.After(2 * time.Second)
		for selfTestRunCount(t, database, "canary-a") != 1 {
			select {
			case <-deadline:
				cancel()
				<-done
				t.Fatal("Run never minted a command for the eligible canary")
			case <-time.After(10 * time.Millisecond):
			}
		}

		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("Run did not return after its context was canceled")
		}
	})
}

// TestTickSweepsRunsPastTheirDeadline pins the sweep branch of Tick on
// its own: a run whose deadline has passed with a target still
// unmatched is closed as failed by the next tick, whether or not that
// tick minted anything. Without this the branch was only reached when
// TestRunTicksOnItsOwnScheduleUntilContextCanceled happened to tick a
// second time before cancel, which made the package's measured
// coverage swing by several points between runs.
func TestTickSweepsRunsPastTheirDeadline(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		issued := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		idx := store.NewSelfTestIndex()
		if _, err := store.MintSelfTestCommand(context.Background(), database, idx, "canary-a", "192.0.2.10",
			[]store.SelfTestTarget{{Service: "ssh", DestPort: 22}}, issued, issued.Add(selfTestWindow)); err != nil {
			t.Fatalf("MintSelfTestCommand: %v", err)
		}

		now := issued.Add(selfTestWindow + time.Minute)
		s := New(database, idx, func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		run, ok, err := store.LatestCompletedSelfTestRun(context.Background(), database, "canary-a")
		if err != nil {
			t.Fatalf("LatestCompletedSelfTestRun: %v", err)
		}
		if !ok {
			t.Fatal("run past its deadline was not completed by Tick")
		}
		if run.Passed == nil || *run.Passed {
			t.Errorf("Passed = %v, want false for a run nothing answered", run.Passed)
		}
	})
}

// TestSettingsUnreadableDoesNothing covers the settings-read error
// paths of Tick and RotationSucceeded deterministically: with the
// database closed under it, neither mints, neither panics, and the
// error is the only outcome (logged; the brief's "never fall back to a
// default schedule").
func TestSettingsUnreadableDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())

		if err := database.Close(); err != nil {
			t.Fatalf("close database: %v", err)
		}
		s.Tick(context.Background())
		s.RotationSucceeded(context.Background(), "canary-a", now)
		// Nothing to assert against a closed database beyond "returned
		// without panicking"; the mint paths all need it open.
	})
}

// TestTickSweepErrorIsLoggedNotFatal pins the sweep's own error path,
// which the Run-loop test otherwise reached only when cancel() landed
// mid-tick. With the runs table gone the settings still read fine, the
// tick reaches the sweep, and the sweep's failure ends the tick quietly.
func TestTickSweepErrorIsLoggedNotFatal(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		if _, err := database.ExecContext(context.Background(), `DROP TABLE self_test_runs`); err != nil {
			t.Fatalf("drop self_test_runs: %v", err)
		}
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
	})
}

// TestTickCanaryListErrorIsLoggedNotFatal pins the canary-list error
// path on the scheduled minute: with the canaries table gone the
// settings reads succeed, the minute matches, and the list failure ends
// the mint quietly -- the tick still goes on to the sweep.
func TestTickCanaryListErrorIsLoggedNotFatal(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, now.Format(scheduleTimeLayout))
		if _, err := database.ExecContext(context.Background(), `DROP TABLE agents CASCADE`); err != nil {
			// SQLite has no CASCADE; the plain form is enough there.
			if _, err := database.ExecContext(context.Background(), `DROP TABLE agents`); err != nil {
				t.Fatalf("drop canaries: %v", err)
			}
		}
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
	})
}

// nullableSettings replaces the settings table with one whose value
// column allows NULL, so a test can plant a row that GetSetting's Scan
// into a string refuses ("converting NULL to string is unsupported" on
// both engines). It is the only deterministic way to make one settings
// read fail while the reads before it succeed: the store functions take
// a *db.DB, not an interface, so there is no seam to fail the Nth query,
// and the alternative -- letting the Run-loop test's cancel land between
// two reads -- is what left this package's coverage swinging by a branch
// per run.
func nullableSettings(t *testing.T, database *db.DB, rows map[store.SettingKey]*string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`DROP TABLE settings`,
		`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT, updated_at TEXT NOT NULL)`,
	} {
		if _, err := database.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for k, v := range rows {
		if _, err := database.ExecContext(ctx,
			`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)`,
			string(k), v, "2026-09-23T00:00:00Z"); err != nil {
			t.Fatalf("insert %s: %v", k, err)
		}
	}
}

func strp(s string) *string { return &s }

// TestTickUseRotationReadErrorDoesNothing pins Tick's second settings
// read failing: enabled reads true, selftest_use_rotation_schedule fails
// to scan, and the tick does nothing -- no mint, and no sweep either.
func TestTickUseRotationReadErrorDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		nullableSettings(t, database, map[store.SettingKey]*string{
			store.SettingSelfTestEnabled:             strp("true"),
			store.SettingSelfTestUseRotationSchedule: nil,
		})
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
	})
}

// TestTickScheduleReadErrorDoesNothing pins the third read failing the
// same way: enabled true, rotation-coupling off, selftest_schedule
// unreadable -- the tick never falls back to a default schedule.
func TestTickScheduleReadErrorDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		nullableSettings(t, database, map[store.SettingKey]*string{
			store.SettingSelfTestEnabled:             strp("true"),
			store.SettingSelfTestUseRotationSchedule: strp("false"),
			store.SettingSelfTestSchedule:            nil,
		})
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
	})
}

// dropTable drops one table on either engine: Postgres needs CASCADE
// when other tables reference it, SQLite has no CASCADE at all.
func dropTable(t *testing.T, database *db.DB, name string) {
	t.Helper()
	ctx := context.Background()
	if _, err := database.ExecContext(ctx, `DROP TABLE `+name+` CASCADE`); err != nil {
		if _, err := database.ExecContext(ctx, `DROP TABLE `+name); err != nil {
			t.Fatalf("drop %s: %v", name, err)
		}
	}
}

func scheduledTickSettings(t *testing.T, database *db.DB, now time.Time) {
	t.Helper()
	mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
	mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
	mustSetSetting(t, database, store.SettingSelfTestSchedule, now.Format(scheduleTimeLayout))
}

// TestMintRecentCheckErrorSkipsCanary pins mintForCanary's first error
// branch: the canary is eligible and the minute matches, but the
// double-mint guard's read of self_test_runs fails, so nothing is
// minted and the tick carries on.
func TestMintRecentCheckErrorSkipsCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		scheduledTickSettings(t, database, now)
		insertHoneypotCanary(t, database, "canary-a", "22", "198.51.100.5")
		dropTable(t, database, "self_test_runs")
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
	})
}

// TestMintCommandErrorSkipsCanary pins mintForCanary's last error
// branch: the guard read succeeds, targets derive, and the mint itself
// fails part-way (self_test_targets is gone), leaving no run behind.
func TestMintCommandErrorSkipsCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		scheduledTickSettings(t, database, now)
		insertHoneypotCanary(t, database, "canary-a", "22", "198.51.100.5")
		dropTable(t, database, "self_test_targets")
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs after a failed mint = %d, want 0 (mint is one transaction)", n)
		}
	})
}

// TestRotationSucceededDisabledDoesNothing: self-test off means the
// rotation hook mints nothing, whatever the schedule setting says.
func TestRotationSucceededDisabledDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "false")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		insertHoneypotCanary(t, database, "canary-a", "22", "198.51.100.5")
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.RotationSucceeded(context.Background(), "canary-a", now)
		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs with self-test disabled = %d, want 0", n)
		}
	})
}

// TestRotationSucceededUseRotationReadErrorDoesNothing pins the hook's
// second settings read failing, the same NULL-value trick as Tick's.
func TestRotationSucceededUseRotationReadErrorDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		nullableSettings(t, database, map[store.SettingKey]*string{
			store.SettingSelfTestEnabled:             strp("true"),
			store.SettingSelfTestUseRotationSchedule: nil,
		})
		insertHoneypotCanary(t, database, "canary-a", "22", "198.51.100.5")
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.RotationSucceeded(context.Background(), "canary-a", now)
		if n := selfTestRunCount(t, database, "canary-a"); n != 0 {
			t.Fatalf("self_test_runs after an unreadable setting = %d, want 0", n)
		}
	})
}

// TestRotationSucceededCanaryLookupErrorDoesNothing pins the hook's
// canary lookup failing: with the canaries table gone the hook logs and
// returns rather than minting for a canary it cannot see.
func TestRotationSucceededCanaryLookupErrorDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "true")
		dropTable(t, database, "agents")
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.RotationSucceeded(context.Background(), "canary-a", now)
	})
}

// TestFirstContactMintsRegardlessOfSettings is issue #47 step 8's
// required test: enrolment proof is not the daily schedule, so
// FirstContact mints even with selftest_enabled false and with the
// rotation-coupled schedule off -- both settings RotationSucceeded
// itself is gated on.
func TestFirstContactMintsRegardlessOfSettings(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "false")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.FirstContact(context.Background(), "canary-a", now)

		if n := selfTestRunCount(t, database, "canary-a"); n != 1 {
			t.Fatalf("self_test_runs for canary-a after FirstContact = %d, want 1 (selftest_enabled=false, rotation-coupled=false must not stop it)", n)
		}
	})
}

// TestFirstContactMintsScanForScanner: issue #116 (ADR-0012 decision 3)
// -- a scanner's first contact mints its ordered scan, one "scan"
// command and one run at stage ordered with the 30-minute cap, and needs
// no address or ports to do it.
func TestFirstContactMintsScanForScanner(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if err := store.InsertCanary(context.Background(), database, store.Canary{
			ID: "scanner-a", Name: "scanner-a", Lane: "lan", Kind: agentkind.Scanner, EnrolledAt: time.Now().UTC(), Pending: true,
		}); err != nil {
			t.Fatalf("InsertCanary: %v", err)
		}

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.FirstContact(context.Background(), "scanner-a", now)

		if n := selfTestRunCount(t, database, "scanner-a"); n != 1 {
			t.Fatalf("self_test_runs for scanner-a = %d, want 1", n)
		}
		var kind, deadline, stage string
		if err := database.QueryRow(`
			SELECT c.kind, r.deadline_at, r.stage FROM self_test_runs r JOIN agent_commands c ON c.id = r.command_id
			WHERE r.agent_id = ?`, "scanner-a").Scan(&kind, &deadline, &stage); err != nil {
			t.Fatalf("read run: %v", err)
		}
		if kind != string(store.CommandScan) || stage != string(store.StageOrdered) {
			t.Errorf("command kind/stage = %q/%q, want scan/ordered", kind, stage)
		}
		d, err := time.Parse(time.RFC3339Nano, deadline)
		if err != nil || !d.Equal(now.Add(scanRunWindow)) {
			t.Errorf("deadline = %q, want %s", deadline, now.Add(scanRunWindow))
		}

		// A second first contact while the run is open mints nothing.
		s.FirstContact(context.Background(), "scanner-a", now.Add(5*time.Minute))
		if n := selfTestRunCount(t, database, "scanner-a"); n != 1 {
			t.Fatalf("self_test_runs after second contact = %d, want 1", n)
		}
	})
}

// TestFirstContactSkipsCanaryWithNoAddressOrUnknownCanary mirrors
// TestRotationSucceededSkipsCanaryWithNoAddressOrUnknownCanary: a canary
// with no last-seen address, and a canary id FirstContact has never
// heard of, are both silent no-ops, never a panic or a mint.
func TestFirstContactSkipsCanaryWithNoAddressOrUnknownCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertHoneypotCanary(t, database, "canary-no-addr", "22", "")

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())

		s.FirstContact(context.Background(), "canary-no-addr", now)
		if n := selfTestRunCount(t, database, "canary-no-addr"); n != 0 {
			t.Fatalf("self_test_runs for canary-no-addr = %d, want 0 (no last-seen address)", n)
		}

		s.FirstContact(context.Background(), "no-such-canary", now) // must not panic or error
		if n := selfTestRunCount(t, database, "no-such-canary"); n != 0 {
			t.Fatalf("self_test_runs for no-such-canary = %d, want 0", n)
		}
	})
}

// TestFirstContactNeverMintsTwice: FirstContact reuses mintForCanary's
// own double-mint guard, so a caller invoking it more than once for the
// same canary (should never happen in production -- "first use" can only
// fire once per canary -- but nothing here relies on the caller getting
// that right) still leaves exactly one run.
func TestFirstContactNeverMintsTwice(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertHoneypotCanary(t, database, "canary-a", "22", "192.0.2.10")

		now := time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.FirstContact(context.Background(), "canary-a", now)
		s.FirstContact(context.Background(), "canary-a", now)

		if n := selfTestRunCount(t, database, "canary-a"); n != 1 {
			t.Fatalf("self_test_runs for canary-a after two FirstContact calls = %d, want 1", n)
		}
	})
}

// TestFirstContactCanaryLookupErrorDoesNothing mirrors
// TestRotationSucceededCanaryLookupErrorDoesNothing: with the canaries
// table gone, FirstContact logs and returns rather than minting for a
// canary it cannot see.
func TestFirstContactCanaryLookupErrorDoesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		dropTable(t, database, "agents")
		now := time.Date(2026, 9, 23, 4, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.FirstContact(context.Background(), "canary-a", now)
	})
}

func insertPendingHoneypotCanary(t *testing.T, database *db.DB, id, ports, lastSeenAddr string) {
	t.Helper()
	if err := store.InsertCanary(context.Background(), database, store.Canary{
		ID: id, Name: id, Lane: "lan", Kind: agentkind.Honeypot, Ports: ports, EnrolledAt: time.Now().UTC(), Pending: true,
	}); err != nil {
		t.Fatalf("InsertCanary(%s): %v", id, err)
	}
	if err := store.SetCanaryLastSeenAddr(context.Background(), database, id, lastSeenAddr); err != nil {
		t.Fatalf("SetCanaryLastSeenAddr(%s): %v", id, err)
	}
}

// TestTickRetriesPendingCanaryOncePerWindowWhateverTheSettings is issue
// #47 step 9's "retried the same way over the command channel": with
// the daily self-test switched off, a pending canary still gets a run
// minted, that run is still swept when it expires, and the next run is
// minted only once the window has passed -- never every tick. A
// registered canary beside it gets nothing.
func TestTickRetriesPendingCanaryOncePerWindowWhateverTheSettings(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "false")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertPendingHoneypotCanary(t, database, "pending", "22", "192.0.2.10")
		insertHoneypotCanary(t, database, "registered", "22", "192.0.2.11")

		start := time.Date(2026, 9, 23, 4, 12, 0, 0, time.UTC)
		now := start
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())

		s.Tick(context.Background())
		if n := selfTestRunCount(t, database, "pending"); n != 1 {
			t.Fatalf("runs for pending after first tick = %d, want 1 (retry must not depend on selftest_enabled)", n)
		}
		if n := selfTestRunCount(t, database, "registered"); n != 0 {
			t.Fatalf("runs for registered canary = %d, want 0 (daily self-test is off)", n)
		}

		now = start.Add(time.Minute)
		s.Tick(context.Background())
		if n := selfTestRunCount(t, database, "pending"); n != 1 {
			t.Fatalf("runs for pending one minute later = %d, want still 1 (one run per window)", n)
		}

		now = start.Add(selfTestWindow + time.Minute)
		s.Tick(context.Background())
		run, ok, err := store.LatestCompletedSelfTestRun(context.Background(), database, "pending")
		if err != nil {
			t.Fatalf("LatestCompletedSelfTestRun: %v", err)
		}
		if !ok || run.Passed == nil || *run.Passed {
			t.Fatalf("first run was not swept as failed with the daily self-test off: ok=%v run=%+v", ok, run)
		}
		if n := selfTestRunCount(t, database, "pending"); n != 2 {
			t.Fatalf("runs for pending after the window = %d, want 2 (re-minted once the first expired)", n)
		}
	})
}

// setAgentFlags records an agent heartbeat carrying the given listener flags.
func setAgentFlags(t *testing.T, database *db.DB, id string, smb, snmp *bool) {
	t.Helper()
	if smb == nil && snmp == nil {
		return
	}
	if err := store.RecordCanaryAgentHeartbeat(context.Background(), database, id, time.Now().UTC(), store.AgentHeartbeat{
		QueueDepth: 1, LogReadOK: true, LastEventID: "abc", SMBLureUp: smb, SNMPUp: snmp,
	}); err != nil {
		t.Fatalf("RecordCanaryAgentHeartbeat: %v", err)
	}
}

func hasService(services []string, svc string) bool {
	for _, x := range services {
		if x == svc {
			return true
		}
	}
	return false
}

// TestPendingRetryAddsSMBAndSNMPOnceReported (#253): a pending honeypot whose
// first run expired gets a retry run whose targets follow the agent's
// reported smb and snmp flags exactly as the scheduled run's do.
func TestPendingRetryAddsSMBAndSNMPOnceReported(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		name      string
		smb, snmp *bool
		want      int
		wantSMB   bool
		wantSNMP  bool
	}{
		{"neither reported", nil, nil, 2, false, false},
		{"both up", &yes, &yes, 4, true, true},
		{"both reported down", &no, &no, 4, true, true},
		{"only smb reported down", &no, nil, 3, true, false},
		{"only snmp reported", nil, &yes, 3, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				mustSetSetting(t, database, store.SettingSelfTestEnabled, "false")
				mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
				mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
				profile, ok := agentkind.Lookup(agentkind.Honeypot)
				if !ok {
					t.Fatal("no honeypot profile")
				}
				insertPendingHoneypotCanary(t, database, "pending", profile.Ports, "192.0.2.10")
				setAgentFlags(t, database, "pending", tc.smb, tc.snmp)

				start := time.Date(2026, 9, 23, 4, 12, 0, 0, time.UTC)
				now := start
				s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
				s.Tick(context.Background()) // first run
				now = start.Add(selfTestWindow + time.Minute)
				s.Tick(context.Background()) // sweeps the first run, retry mints the second
				if n := selfTestRunCount(t, database, "pending"); n != 2 {
					t.Fatalf("runs = %d, want 2 (first expired, retry minted)", n)
				}

				services := mintedTargetServices(t, database, "pending")
				want := tc.want + len(strings.Split(profile.Ports, ","))
				if len(services) != want {
					t.Fatalf("retry minted %d targets %v, want %d", len(services), services, want)
				}
				if hasService(services, "smb") != tc.wantSMB || hasService(services, "snmp") != tc.wantSNMP {
					t.Errorf("smb=%v snmp=%v in %v, want smb=%v snmp=%v", hasService(services, "smb"), hasService(services, "snmp"), services, tc.wantSMB, tc.wantSNMP)
				}
			})
		})
	}
}

// TestScheduledAndPendingRetryMintTheSameTargets (#253): for the same canary
// state, the scheduled run and the pending retry build the same target set.
func TestScheduledAndPendingRetryMintTheSameTargets(t *testing.T) {
	yes, no := true, false
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		profile, ok := agentkind.Lookup(agentkind.Honeypot)
		if !ok {
			t.Fatal("no honeypot profile")
		}
		// Same state on both: ports, address, smb down, snmp up.
		insertHoneypotCanary(t, database, "registered", profile.Ports, "192.0.2.11")
		insertPendingHoneypotCanary(t, database, "pending", profile.Ports, "192.0.2.12")
		setAgentFlags(t, database, "registered", &no, &yes)
		setAgentFlags(t, database, "pending", &no, &yes)

		// 05:00 is off the scheduled minute: only the pending retry mints,
		// for the pending canary. The next day's 04:12 is the scheduled run,
		// which mints for the registered canary. The retry's targets are read
		// before that tick, since the scheduled run also mints for pending
		// canaries.
		now := time.Date(2026, 9, 23, 5, 0, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())
		if n := selfTestRunCount(t, database, "registered"); n != 0 {
			t.Fatalf("registered canary got %d runs at 05:00, want 0", n)
		}
		retry := mintedTargetServices(t, database, "pending")
		now = time.Date(2026, 9, 24, 4, 12, 0, 0, time.UTC)
		s.Tick(context.Background())

		scheduled := mintedTargetServices(t, database, "registered")
		// profile ports + portscan, poisoner, smb and snmp.
		if want := len(strings.Split(profile.Ports, ",")) + 4; len(scheduled) != want {
			t.Fatalf("scheduled targets = %d %v, want %d", len(scheduled), scheduled, want)
		}
		if strings.Join(scheduled, ",") != strings.Join(retry, ",") {
			t.Errorf("pending retry targets %v differ from scheduled targets %v", retry, scheduled)
		}
	})
}

// TestMintForCanaryWithOnlyFtpSshHttp (#141 slice 4): a canary registered
// with 21,22,80 mints exactly ftp, http and ssh plus the two agent-own
// detectors, and no telnet, mysql, mssql or rdp target.
func TestMintForCanaryWithOnlyFtpSshHttp(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "21,22,80", "192.0.2.10")

		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		got := strings.Join(mintedTargetServices(t, database, "canary-a"), ",")
		if want := "ftp,http,poisoner,portscan,ssh"; got != want {
			t.Fatalf("minted target services = %s, want %s", got, want)
		}
	})
}

// TestHoneypotProfilePortsDropTheSixLures (#141 slice 4): the default
// honeypot profile no longer carries 23, 69, 1433, 3306, 3389 or 5060.
func TestHoneypotProfilePortsDropTheSixLures(t *testing.T) {
	profile, ok := agentkind.Lookup(agentkind.Honeypot)
	if !ok {
		t.Fatal("no honeypot profile")
	}
	for _, port := range strings.Split(profile.Ports, ",") {
		switch port {
		case "23", "69", "1433", "3306", "3389", "5060":
			t.Errorf("honeypot profile ports %q still carry %s", profile.Ports, port)
		}
	}
}

// A canary enrolled before #141 (v0.1.0) holds the old ten-port list and no
// persona fields beyond what migration 0033 defaults ('nas'). After the
// upgrade the lure serves only the nas persona's ports (21, 22, 80), so the
// self-test must follow the persona and not mint or probe the ports it no
// longer serves -- telnet, mysql, mssql, rdp, sip, tftp -- which would fail
// forever on a canary that is working.
const preLureTenPorts = "21,22,23,69,80,1433,3306,3389,5060,6379"

func TestSelfTestOfAPreLureCanaryOnlyTargetsThePersonaPorts(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-old", preLureTenPorts, "192.0.2.10")
		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
		s.Tick(context.Background())

		got := mintedTargetServices(t, database, "canary-old")
		for _, svc := range got {
			switch svc {
			case "telnet", "mysql", "mssql", "rdp", "sip", "tftp", "redis":
				t.Errorf("the nas persona does not serve %s, but a target was minted for it (minted: %s)", svc, strings.Join(got, ","))
			}
		}
		if want := "ftp,http,poisoner,portscan,ssh"; strings.Join(got, ",") != want {
			t.Errorf("minted targets = %s, want %s (the nas persona's ports plus the always-on checks)", strings.Join(got, ","), want)
		}
	})
}

// TestMintForCanaryWarnsAndSkipsAServedPortWithNoKnownService covers the
// skip the persona filter now sits in front of: a canary whose persona is
// unknown to this build serves everything (store.PersonaServesPort), so a
// port with no entry in store.WellKnownServiceForPort reaches the
// well-known lookup. It must be skipped with a warning naming the port, and
// the known port beside it must still be probed. (The older test of the
// same skip uses the default nas persona, which filters 59999 out before
// the lookup is ever reached.)
func TestMintForCanaryWarnsAndSkipsAServedPortWithNoKnownService(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
		mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
		mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
		insertHoneypotCanary(t, database, "canary-a", "22,59999", "192.0.2.10")
		if _, err := database.Exec(`UPDATE agents SET persona = ? WHERE id = ?`, "persona-from-a-newer-build", "canary-a"); err != nil {
			t.Fatalf("set persona: %v", err)
		}

		var logs strings.Builder
		log := slog.New(slog.NewTextHandler(&logs, nil))
		now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
		s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, log)
		s.Tick(context.Background())

		if got, want := strings.Join(mintedTargetServices(t, database, "canary-a"), ","), "poisoner,portscan,ssh"; got != want {
			t.Errorf("minted targets = %s, want %s (59999 skipped, ssh kept)", got, want)
		}
		if out := logs.String(); !strings.Contains(out, "maps to no known service") || !strings.Contains(out, "port=59999") {
			t.Errorf("no warning naming port 59999; log:\n%s", out)
		}
	})
}

// TestMintForCanaryLeavesPort445ToTheSMBLureHeartbeat: 445 sits in a
// persona's port list (#141) but is the SMB lure, not an OpenCanary module,
// so the port list alone must never produce an smb target -- only the
// agent's heartbeat reporting the lure does, and then exactly once, not
// once for the port and once for the heartbeat.
func TestMintForCanaryLeavesPort445ToTheSMBLureHeartbeat(t *testing.T) {
	yes := true
	tests := []struct {
		name    string
		smb     *bool
		wantSMB int
	}{
		{"lure never reported", nil, 0},
		{"lure reported up", &yes, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
				mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
				mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
				// The default nas persona serves 21, 22, 80 and 445.
				insertHoneypotCanary(t, database, "canary-a", "22,445", "192.0.2.10")
				setAgentFlags(t, database, "canary-a", tc.smb, nil)

				now := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
				s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
				s.Tick(context.Background())

				services := mintedTargetServices(t, database, "canary-a")
				n := 0
				for _, svc := range services {
					if svc == "smb" {
						n++
					}
				}
				if n != tc.wantSMB {
					t.Errorf("smb targets = %d in %v, want %d", n, services, tc.wantSMB)
				}
				if !hasService(services, "ssh") {
					t.Errorf("ssh missing from %v: skipping 445 must not drop the other ports", services)
				}
			})
		})
	}
}
