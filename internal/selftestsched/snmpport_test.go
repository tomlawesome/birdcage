package selftestsched

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// mintedSNMPPort is the dest_port of the snmp target in canaryID's newest
// self-test run; ok is false when that run has no snmp target.
func mintedSNMPPort(t *testing.T, database *db.DB, canaryID string) (port int, ok bool) {
	t.Helper()
	var commandID string
	if err := database.QueryRow(`SELECT command_id FROM self_test_runs WHERE agent_id = ? ORDER BY issued_at DESC LIMIT 1`, canaryID).Scan(&commandID); err != nil {
		t.Fatalf("find latest self_test_runs command_id for %s: %v", canaryID, err)
	}
	rows, err := database.Query(`SELECT dest_port FROM self_test_targets WHERE command_id = ? AND service = 'snmp'`, commandID)
	if err != nil {
		t.Fatalf("query snmp target: %v", err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		if err := rows.Scan(&port); err != nil {
			t.Fatalf("scan snmp dest_port: %v", err)
		}
		n++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate snmp targets: %v", err)
	}
	if n > 1 {
		t.Fatalf("%d snmp targets minted, want at most one", n)
	}
	return port, n == 1
}

// TestMintForCanaryProbesTheReportedSNMPPort (#235, audit PF3-F1): an
// operator can move the agent's SNMP listener off 161; the self-test must
// probe the port the agent reported, or a healthy canary fails its
// self-test (and a new one never leaves pending). An agent that reports no
// port -- one built before the field existed -- keeps today's 161.
func TestMintForCanaryProbesTheReportedSNMPPort(t *testing.T) {
	up := true
	port1161 := 1161
	tests := []struct {
		name     string
		port     *int
		wantPort int
	}{
		{"port reported 1161", &port1161, 1161},
		{"no port reported", nil, 161},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, pending := range []bool{false, true} {
				name := "scheduled"
				if pending {
					name = "pending retry"
				}
				t.Run(name, func(t *testing.T) {
					forEachEngine(t, func(t *testing.T, database *db.DB) {
						mustSetSetting(t, database, store.SettingSelfTestEnabled, "true")
						mustSetSetting(t, database, store.SettingSelfTestUseRotationSchedule, "false")
						mustSetSetting(t, database, store.SettingSelfTestSchedule, "04:12")
						if pending {
							mustSetSetting(t, database, store.SettingSelfTestEnabled, "false")
						}
						profile, ok := agentkind.Lookup(agentkind.Honeypot)
						if !ok {
							t.Fatal("no honeypot profile")
						}
						if pending {
							insertPendingHoneypotCanary(t, database, "canary-a", profile.Ports, "192.0.2.10")
						} else {
							insertHoneypotCanary(t, database, "canary-a", profile.Ports, "192.0.2.10")
						}
						if err := store.RecordCanaryAgentHeartbeat(context.Background(), database, "canary-a", time.Now().UTC(), store.AgentHeartbeat{
							QueueDepth: 1, LogReadOK: true, LastEventID: "abc", SNMPUp: &up, SNMPPort: tc.port,
						}); err != nil {
							t.Fatalf("RecordCanaryAgentHeartbeat: %v", err)
						}

						start := time.Date(2026, 1, 1, 4, 12, 0, 0, time.UTC)
						now := start
						s := New(database, store.NewSelfTestIndex(), func() time.Time { return now }, discardLogger())
						s.Tick(context.Background())
						if pending {
							now = start.Add(selfTestWindow + time.Minute)
							s.Tick(context.Background()) // sweeps the first run, retry mints the second
							if n := selfTestRunCount(t, database, "canary-a"); n != 2 {
								t.Fatalf("runs = %d, want 2 (first expired, retry minted)", n)
							}
						}

						got, ok := mintedSNMPPort(t, database, "canary-a")
						if !ok {
							t.Fatal("no snmp target minted for a canary reporting SNMP up")
						}
						if got != tc.wantPort {
							t.Errorf("snmp target dest_port = %d, want %d", got, tc.wantPort)
						}
					})
				})
			}
		})
	}
}
