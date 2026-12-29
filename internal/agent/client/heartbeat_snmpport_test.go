package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestSendHeartbeatWireCarriesSNMPPortOnlyWhenKnown (#235, audit PF3-F1):
// the heartbeat tells birdcage which port the SNMP listener bound, as a
// number, so the server stops assuming 161. When the port is unknown the
// key is absent, not 0 or null: a server storing 0 would probe port 0.
func TestSendHeartbeatWireCarriesSNMPPortOnlyWhenKnown(t *testing.T) {
	port := 1161
	up := true
	tests := []struct {
		name     string
		report   SelfReport
		wantPort any // nil means the key must be absent
	}{
		{"port known", SelfReport{AgentVersion: "1.2.3", SNMPUp: &up, SNMPPort: &port}, float64(1161)},
		{"port unknown", SelfReport{AgentVersion: "1.2.3", SNMPUp: &up}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]any
			ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
					t.Errorf("decode request body: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer ts.Close()
			c := newTestClient(t, ts)

			if _, err := c.SendHeartbeat(ctx(), "tok", tc.report); err != nil {
				t.Fatalf("SendHeartbeat: %v", err)
			}
			got, present := gotBody["snmp_port"]
			if tc.wantPort == nil {
				if present {
					t.Errorf("snmp_port = %v present in %v, want the key absent", got, gotBody)
				}
				return
			}
			if !present || got != tc.wantPort {
				t.Errorf("snmp_port = %v (present %v), want %v as a JSON number", got, present, tc.wantPort)
			}
		})
	}
}
