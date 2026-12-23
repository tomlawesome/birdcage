package ingest

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// TestHandleHeartbeatStoresSNMPPort (#235, audit PF3-F1): a heartbeat's
// snmp_port lands in agents.agent_snmp_port, so the self-test and the
// canary page can use the port the agent really bound. A heartbeat without
// the field -- an agent built before it -- leaves NULL, never a guessed
// 161. A later heartbeat without the field clears a stored port, the way a
// missing snmp_up or opencanary_up clears its column today: the stored
// value is always the latest report.
func TestHandleHeartbeatStoresSNMPPort(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		enrollCanary(t, database, "canary-a")
		raw := mintToken(t, database, "canary-a")
		h := newHandler(database, nil, time.Now, defaultLimiterLimits, store.NewSelfTestIndex(), nil)

		post := func(extra string) {
			t.Helper()
			body := `{"queue_depth":7,"log_read_ok":true,"last_event_id":"` + validEventID1 + `","agent_version":"1.2.3"` + extra + `}`
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, ingestRequest(http.MethodPost, "/ingest/heartbeat", raw, body))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
			}
		}
		read := func() *int64 {
			t.Helper()
			var port *int64
			if err := database.QueryRow(`SELECT agent_snmp_port FROM agents WHERE id = ?`, "canary-a").Scan(&port); err != nil {
				t.Fatalf("scan agent_snmp_port: %v", err)
			}
			return port
		}

		post(`,"snmp_up":true`)
		if p := read(); p != nil {
			t.Errorf("heartbeat without snmp_port stored %d, want NULL", *p)
		}

		post(`,"snmp_up":true,"snmp_port":1161`)
		if p := read(); p == nil || *p != 1161 {
			t.Errorf("agent_snmp_port = %v, want 1161", p)
		}

		post(`,"snmp_up":true`)
		if p := read(); p != nil {
			t.Errorf("later heartbeat without snmp_port left %d, want NULL (cleared, as snmp_up is)", *p)
		}
	})
}
