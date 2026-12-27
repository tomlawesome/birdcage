package db_test

import (
	"testing"

	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// TestMigrationPhoneAlertState: the table exists on both engines with its
// columns, holds one row for each channel, and lets every fact but the
// channel be unknown.
func TestMigrationPhoneAlertState(t *testing.T) {
	for _, tgt := range dbtest.Targets(t) {
		t.Run(tgt.Name, func(t *testing.T) {
			assertTableHasColumns(t, tgt.DB, "phone_alert_state",
				"channel,last_success_at,last_failure_at,last_failure_reason,last_failure_status,failing_since,revision")
			for _, channel := range []string{"ntfy", "apprise"} {
				if _, err := tgt.DB.Exec(`INSERT INTO phone_alert_state (channel, revision) VALUES (?, 1)`, channel); err != nil {
					t.Fatalf("insert %s with nothing known yet: %v", channel, err)
				}
			}
			if _, err := tgt.DB.Exec(`INSERT INTO phone_alert_state (channel, last_failure_status, revision) VALUES (?, ?, 1)`, "ntfy", 403); err == nil {
				t.Error("a second row for ntfy was stored, want the primary key to refuse it")
			}
		})
	}
}
