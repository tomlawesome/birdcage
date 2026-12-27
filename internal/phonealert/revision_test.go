package phonealert

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// beforeSave runs hook once, just before the first save reaches the store.
type beforeSave struct {
	*store.PhoneAlerts
	hook func()
}

func (b *beforeSave) SavePhoneAlertState(ctx context.Context, s store.PhoneAlertState) error {
	if hook := b.hook; hook != nil {
		b.hook = nil
		hook()
	}
	return b.PhoneAlerts.SavePhoneAlertState(ctx, s)
}

// TestClockSetBackDoesNotHideANewerResult: results are ordered by the store's
// revision, not by wall time. The command's accepted test is stamped an hour
// before the server's failure, and is still the newer result.
func TestClockSetBackDoesNotHideANewerResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		l.serve(ntfyHost, answer(403), answer(200))
		database := dbtest.SQLite(t)
		clock := time.Now()
		boot := func(now func() time.Time) *running {
			return start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Store: store.NewPhoneAlerts(database), Now: now})
		}
		server := boot(func() time.Time { return clock })
		if _, err := server.Test(t.Context(), database, "admin"); err != nil {
			t.Fatalf("server Test: %v", err)
		}
		clock = clock.Add(-time.Hour)
		command := boot(func() time.Time { return clock })
		commandTest(t, command, database, "accepted")

		clock = clock.Add(3 * time.Hour)
		c := server.Status(clock).Ntfy
		wantHealthy(t, "server after the clock was set back", c)
	})
}

// TestSaveRaceKeepsTheNewerStoredResult: the command saves an accepted test
// between the server's read and its save, so the server's save is refused
// and the stored row, not the server's older failure, is what stands.
func TestSaveRaceKeepsTheNewerStoredResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		l.serve(ntfyHost, answer(403), answer(200))
		database := dbtest.SQLite(t)
		command := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Store: store.NewPhoneAlerts(database)})
		racing := &beforeSave{PhoneAlerts: store.NewPhoneAlerts(database)}
		racing.hook = func() { commandTest(t, command, database, "accepted") }
		server := start(t, mustLoad(t, ntfyEnv(t)), Options{Transport: l.transport(), Store: racing})

		if _, err := server.Test(t.Context(), database, "admin"); err != nil {
			t.Fatalf("server Test: %v", err)
		}
		wantHealthy(t, "server after the lost save", server.Status(time.Now()).Ntfy)
		wantHealthy(t, "stored row after the lost save", rowStatus(ntfyRow(t, database)))
	})
}

// rowStatus is what a stored row says, in the shape the checks read.
func rowStatus(r store.PhoneAlertState) ChannelStatus {
	return ChannelStatus{LastSuccessAt: r.LastSuccessAt, LastFailureAt: r.LastFailureAt, FailingSince: r.FailingSince}
}

// TestUnreadableRowIsSkippedThenRepaired: one row that cannot be read costs
// only its own channel, is logged, and the channel's next save mends it.
func TestUnreadableRowIsSkippedThenRepaired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		l.serve(ntfyHost, answer(403))
		l.serve(appriseHost, answer(200))
		database := dbtest.SQLite(t)
		states := store.NewPhoneAlerts(database)

		accepted := time.Now().UTC()
		for _, channel := range []string{"ntfy", "apprise"} {
			if err := states.SavePhoneAlertState(t.Context(), store.PhoneAlertState{Channel: channel, LastSuccessAt: &accepted}); err != nil {
				t.Fatalf("save %s: %v", channel, err)
			}
		}
		if _, err := database.ExecContext(t.Context(), `UPDATE phone_alert_state SET last_failure_at = 'not a time' WHERE channel = 'ntfy'`); err != nil {
			t.Fatalf("spoil the ntfy row: %v", err)
		}

		s := start(t, mustLoad(t, bothEnv(t)), Options{Transport: l.transport(), Store: states})
		got := s.Status(time.Now())
		wantTime(t, "apprise: last_success_at, from the good row", got.Apprise.LastSuccessAt, accepted)
		wantTime(t, "ntfy: last_success_at, from no row", got.Ntfy.LastSuccessAt, time.Time{})
		if len(s.log.linesWith("could not read the stored phone alert state")) == 0 {
			t.Errorf("the unreadable row is not in the log:\n%s", s.log.String())
		}

		failed := time.Now()
		s.Offer(reuse("a"))
		synctest.Wait()
		row := ntfyRow(t, database)
		wantTime(t, "ntfy row: last_failure_at, after the repair", row.LastFailureAt, failed)
		wantTime(t, "ntfy row: failing_since, after the repair", row.FailingSince, failed)
		wantFailing(t, "ntfy", s.Status(time.Now()).Ntfy, "token-refused")
	})
}
