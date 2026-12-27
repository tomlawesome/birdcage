package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

func phoneAlertRow(t *testing.T, p *PhoneAlerts, channel string) PhoneAlertState {
	t.Helper()
	rows, err := p.LoadPhoneAlertStates(context.Background())
	if err != nil {
		t.Fatalf("LoadPhoneAlertStates: %v", err)
	}
	for _, r := range rows {
		if r.Channel == channel {
			return r
		}
	}
	t.Fatalf("no row for %s in %+v", channel, rows)
	return PhoneAlertState{}
}

// TestPhoneAlertStateRefusesAStaleSave: a save lands only when the caller
// holds the stored revision, and every save that lands raises it by one.
func TestPhoneAlertStateRefusesAStaleSave(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		if _, err := database.ExecContext(ctx, `DELETE FROM phone_alert_state`); err != nil {
			t.Fatalf("clear: %v", err)
		}
		p := NewPhoneAlerts(database)
		at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		reason := "server-error"

		if err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: "ntfy", LastSuccessAt: &at}); err != nil {
			t.Fatalf("first save, holding 0 with no row: %v", err)
		}
		if got := phoneAlertRow(t, p, "ntfy").Revision; got != 1 {
			t.Fatalf("revision after the first save = %d, want 1", got)
		}

		// Holding 0 again: another process has written since.
		err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: "ntfy", LastFailureAt: &at, LastFailureReason: &reason, FailingSince: &at})
		if !errors.Is(err, ErrPhoneAlertStale) {
			t.Fatalf("save holding 0 over a row: err = %v, want ErrPhoneAlertStale", err)
		}
		if row := phoneAlertRow(t, p, "ntfy"); row.Revision != 1 || row.LastFailureAt != nil || row.LastSuccessAt == nil {
			t.Fatalf("a refused save changed the row: %+v", row)
		}

		if err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: "ntfy", Revision: 1, LastFailureAt: &at, LastFailureReason: &reason, FailingSince: &at}); err != nil {
			t.Fatalf("save holding 1: %v", err)
		}
		row := phoneAlertRow(t, p, "ntfy")
		if row.Revision != 2 || row.LastFailureAt == nil || row.LastSuccessAt != nil {
			t.Fatalf("row after the save holding 1 = %+v, want revision 2 with the new fields only", row)
		}
		if err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: "ntfy", Revision: 1, LastSuccessAt: &at}); !errors.Is(err, ErrPhoneAlertStale) {
			t.Fatalf("second save holding 1: err = %v, want ErrPhoneAlertStale", err)
		}

		// Each channel has its own revision.
		if err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: "apprise", LastSuccessAt: &at}); err != nil {
			t.Fatalf("save of another channel holding 0: %v", err)
		}
	})
}

// TestPhoneAlertStateSkipsAnUnreadableRow: the good rows come back with an
// error, and the bad row is reported with the revision it holds, so a save
// that holds that revision repairs it.
func TestPhoneAlertStateSkipsAnUnreadableRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		if _, err := database.ExecContext(ctx, `DELETE FROM phone_alert_state`); err != nil {
			t.Fatalf("clear: %v", err)
		}
		p := NewPhoneAlerts(database)
		at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		for _, channel := range []string{"ntfy", "apprise"} {
			if err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: channel, LastSuccessAt: &at}); err != nil {
				t.Fatalf("save %s: %v", channel, err)
			}
		}
		if _, err := database.ExecContext(ctx, `UPDATE phone_alert_state SET last_failure_at = 'not a time' WHERE channel = 'ntfy'`); err != nil {
			t.Fatalf("spoil: %v", err)
		}

		rows, err := p.LoadPhoneAlertStates(ctx)
		if err == nil {
			t.Fatal("LoadPhoneAlertStates: no error for an unreadable row")
		}
		var bad, good *PhoneAlertState
		for i := range rows {
			switch rows[i].Channel {
			case "ntfy":
				bad = &rows[i]
			case "apprise":
				good = &rows[i]
			}
		}
		if good == nil || good.Unreadable || good.LastSuccessAt == nil {
			t.Fatalf("the good row is missing or damaged: %+v", rows)
		}
		if bad == nil || !bad.Unreadable || bad.Revision != 1 {
			t.Fatalf("the unreadable row = %+v, want it flagged with revision 1", bad)
		}

		if err := p.SavePhoneAlertState(ctx, PhoneAlertState{Channel: "ntfy", Revision: bad.Revision, LastSuccessAt: &at}); err != nil {
			t.Fatalf("repairing save: %v", err)
		}
		if _, err := p.LoadPhoneAlertStates(ctx); err != nil {
			t.Fatalf("load after the repair: %v", err)
		}
	})
}
