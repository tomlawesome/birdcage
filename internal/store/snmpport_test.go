package store

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

func intp(v int) *int { return &v }

func fmtPort(p *int) any {
	if p == nil {
		return "nil"
	}
	return *p
}

// TestAgentSNMPPortStoredAndCarried (#235, audit PF3-F1): the agent's
// reported SNMP port lands in agents.agent_snmp_port and reaches every
// reader the scheduler and the canary page use. Without it the server
// probes 161 whatever port the agent actually bound, and a healthy canary
// on another port shows self_test_failed. A heartbeat with no port leaves
// NULL, as the neighbouring listener flags do, so an older agent keeps the
// 161 default rather than a fabricated port.
func TestAgentSNMPPortStoredAndCarried(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		insertCanary(t, database, Canary{ID: "canary-a", Name: "a", Lane: "l", Ports: "22", EnrolledAt: time.Now(), Pending: true})

		sc, ok, err := SelfTestCanaryByID(ctx, database, "canary-a")
		if err != nil || !ok {
			t.Fatalf("SelfTestCanaryByID = %v, %v", ok, err)
		}
		if sc.SNMPPort != nil {
			t.Errorf("before any heartbeat SNMPPort = %v, want nil", fmtPort(sc.SNMPPort))
		}

		up := true
		now := time.Now().UTC()
		if err := RecordCanaryAgentHeartbeat(ctx, database, "canary-a", now, AgentHeartbeat{
			QueueDepth: 1, LogReadOK: true, LastEventID: "abc", SNMPUp: &up, SNMPPort: intp(1161),
		}); err != nil {
			t.Fatalf("RecordCanaryAgentHeartbeat: %v", err)
		}

		var col *int64
		if err := database.QueryRow(`SELECT agent_snmp_port FROM agents WHERE id = ?`, "canary-a").Scan(&col); err != nil {
			t.Fatalf("scan agent_snmp_port: %v", err)
		}
		if col == nil || *col != 1161 {
			t.Errorf("agent_snmp_port = %v, want 1161", col)
		}

		c := findCanary(t, listCanaries(t, database, now, rangeDurations[DefaultRange]), "canary-a")
		if c.AgentSNMPPort == nil || *c.AgentSNMPPort != 1161 {
			t.Errorf("Canary.AgentSNMPPort = %v, want 1161", fmtPort(c.AgentSNMPPort))
		}

		sc, ok, err = SelfTestCanaryByID(ctx, database, "canary-a")
		if err != nil || !ok {
			t.Fatalf("SelfTestCanaryByID after heartbeat = %v, %v", ok, err)
		}
		if sc.SNMPPort == nil || *sc.SNMPPort != 1161 {
			t.Errorf("SelfTestCanaryByID SNMPPort = %v, want 1161", fmtPort(sc.SNMPPort))
		}

		list, err := ListHoneypotCanariesForSelfTest(ctx, database)
		if err != nil {
			t.Fatalf("ListHoneypotCanariesForSelfTest: %v", err)
		}
		pending, err := ListPendingCanariesForSelfTest(ctx, database)
		if err != nil {
			t.Fatalf("ListPendingCanariesForSelfTest: %v", err)
		}
		for name, l := range map[string][]SelfTestCanary{"honeypot list": list, "pending list": pending} {
			var found bool
			for _, x := range l {
				if x.ID != "canary-a" {
					continue
				}
				found = true
				if x.SNMPPort == nil || *x.SNMPPort != 1161 {
					t.Errorf("%s SNMPPort = %v, want 1161", name, fmtPort(x.SNMPPort))
				}
			}
			if !found {
				t.Errorf("canary-a missing from the %s", name)
			}
		}

		// A later heartbeat with no port clears it, as a nil SNMPUp does.
		if err := RecordCanaryAgentHeartbeat(ctx, database, "canary-a", now.Add(time.Minute), AgentHeartbeat{
			QueueDepth: 1, LogReadOK: true, LastEventID: "abc", SNMPUp: &up,
		}); err != nil {
			t.Fatalf("RecordCanaryAgentHeartbeat (no port): %v", err)
		}
		if err := database.QueryRow(`SELECT agent_snmp_port FROM agents WHERE id = ?`, "canary-a").Scan(&col); err != nil {
			t.Fatalf("scan agent_snmp_port: %v", err)
		}
		if col != nil {
			t.Errorf("agent_snmp_port after a port-less heartbeat = %v, want NULL", *col)
		}
	})
}
