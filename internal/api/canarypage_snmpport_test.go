package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// TestHandleCanaryListensRowNamesTheReportedSNMPPort (#235, audit PF3-F1):
// the listening row names the SNMP port the agent reported, not a fixed
// 161, so an operator who moved the listener sees where it really is. An
// agent that reports no port keeps "snmp 161".
func TestHandleCanaryListensRowNamesTheReportedSNMPPort(t *testing.T) {
	port1161 := 1161
	tests := []struct {
		name    string
		port    *int
		want    string
		notWant string
	}{
		{"port reported 1161", &port1161, "snmp 1161", "snmp 161"},
		{"no port reported", nil, "snmp 161", "snmp 1161"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			database := openTempDB(t)
			ctx := context.Background()
			enrolledAt := time.Date(2026, 9, 1, 9, 41, 0, 0, time.UTC)
			insertCanary(t, database, store.Canary{
				ID: "canary-a", Name: "canary-a", Lane: "lan",
				Ports: "22", HeartbeatIntervalS: 60, EnrolledAt: enrolledAt,
			})
			now := enrolledAt.Add(time.Minute)
			up := true
			if err := store.RecordCanaryAgentHeartbeat(ctx, database, "canary-a", now, store.AgentHeartbeat{
				QueueDepth: 1, LogReadOK: true, LastEventID: "abc", SNMPUp: &up, SNMPPort: tc.port,
			}); err != nil {
				t.Fatalf("RecordCanaryAgentHeartbeat: %v", err)
			}

			h := newHandler(database, fixedNow(now), nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canary?id=canary-a&range=14d", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			var resp canaryPageResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}

			// Compare whole " · "-separated entries: "snmp 161" is a
			// substring of "snmp 1161".
			entries := strings.Split(resp.Facts.Ports, " · ")
			has := func(s string) bool {
				for _, e := range entries {
					if strings.TrimSpace(e) == s {
						return true
					}
				}
				return false
			}
			if !has(tc.want) {
				t.Errorf("facts.ports = %q, want an entry %q", resp.Facts.Ports, tc.want)
			}
			if has(tc.notWant) {
				t.Errorf("facts.ports = %q, must not name %q", resp.Facts.Ports, tc.notWant)
			}
		})
	}
}
