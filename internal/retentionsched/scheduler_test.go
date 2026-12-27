package retentionsched

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 1, "When it runs" and acceptance 13: the prune runs in
// the server process with no external scheduler, an item that becomes
// eligible is gone within one hour while the server runs even with no new
// data, and a run happens within ten minutes of startup.
//
// Pinned (invented, from the spec's sentence):
//
//	StartupDelay (<= 10 min) and Interval (<= 1 hour) are exported constants.
//	New(db, store.RetentionPolicy, now func() time.Time, log *slog.Logger) *Scheduler
//	(*Scheduler).Tick(ctx)                              one retention pass; never panics, never returns an error
//	(*Scheduler).Run(ctx, startupDelay, interval)       Tick once after startupDelay, then every interval, until ctx is done
//
// Tick logs one INFO line when a pass removed anything, ERROR naming the
// kind (alerts, mail or history) when that kind failed, and no INFO when it
// removed nothing.

var base = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

func forEachEngine(t *testing.T, fn func(t *testing.T, database *db.DB)) {
	t.Helper()
	for _, tgt := range dbtest.Targets(t) {
		tgt := tgt
		t.Run(tgt.Name, func(t *testing.T) { fn(t, tgt.DB) })
	}
}

var policy = store.RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}

func seedAlert(t *testing.T, database *db.DB, label string, at time.Time, protected bool) {
	t.Helper()
	at8 := at.UTC().Format(time.RFC3339Nano)
	var err error
	if protected {
		_, err = database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected)
			VALUES (?, '203.0.113.9', 22, 'ssh', 'hit', ?, 0, 1)`, label, at8)
	} else {
		_, err = database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic)
			VALUES (?, '203.0.113.9', 22, 'ssh', 'hit', ?, 0)`, label, at8)
	}
	if err != nil {
		t.Fatalf("seed alert %s: %v", label, err)
	}
}

func present(t *testing.T, database *db.DB, label string) bool {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM alerts WHERE instance_id = ?`, label).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", label, err)
	}
	return n == 1
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	// Generous: a busy runner can take seconds over one tick on Postgres.
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func logger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestAcceptance13_StartupDelayWithinTenMinutesAndIntervalWithinAnHour(t *testing.T) {
	if StartupDelay <= 0 || StartupDelay > 10*time.Minute {
		t.Errorf("StartupDelay = %s, want within (0, 10m]", StartupDelay)
	}
	if Interval <= 0 || Interval > time.Hour {
		t.Errorf("Interval = %s, want within (0, 1h]", Interval)
	}
}

func TestTickRemovesEligibleRowsAndNeverProtectedOnes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlert(t, database, "old", base.AddDate(0, 0, -181), false)
		seedAlert(t, database, "young", base.AddDate(0, 0, -179), false)
		seedAlert(t, database, "protected-old", base.AddDate(0, 0, -1000), true)
		var buf bytes.Buffer
		New(database, policy, func() time.Time { return base }, logger(&buf)).Tick(context.Background())
		if present(t, database, "old") {
			t.Error("an eligible alert survived Tick")
		}
		if !present(t, database, "young") || !present(t, database, "protected-old") {
			t.Error("Tick removed a young or a protected alert")
		}
	})
}

// Acceptance 13, startup half: the first run happens after startupDelay
// with nothing else triggering it.
func TestAcceptance13_RunPrunesOnceAfterStartupWithNoIngest(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlert(t, database, "old", base.AddDate(0, 0, -400), false)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var buf bytes.Buffer
		go New(database, policy, func() time.Time { return base }, logger(&buf)).Run(ctx, 20*time.Millisecond, time.Hour)
		waitUntil(t, "the startup run to remove the eligible alert", func() bool { return !present(t, database, "old") })
	})
}

// Acceptance 13, hourly half: a row that becomes eligible later (the clock
// moves on, nothing is ingested) goes at a later tick.
func TestAcceptance13_RunPrunesRowsThatBecomeEligibleLaterWithNoIngest(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlert(t, database, "ripening", base.AddDate(0, 0, -179), false)
		var mu sync.Mutex
		clock := base
		now := func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var buf bytes.Buffer
		go New(database, policy, now, logger(&buf)).Run(ctx, 10*time.Millisecond, 30*time.Millisecond)

		time.Sleep(150 * time.Millisecond) // several ticks while the row is 179 days old
		if !present(t, database, "ripening") {
			t.Fatal("a 179-day-old alert was removed")
		}
		mu.Lock()
		clock = base.AddDate(0, 0, 3) // now 182 days old
		mu.Unlock()
		waitUntil(t, "a later tick to remove the alert that became eligible", func() bool { return !present(t, database, "ripening") })
	})
}

func TestTickLogsOneInfoLineWhenItRemovedSomethingAndNoneWhenItDidNot(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlert(t, database, "old", base.AddDate(0, 0, -400), false)
		var buf bytes.Buffer
		s := New(database, policy, func() time.Time { return base }, logger(&buf))
		s.Tick(context.Background())
		if n := strings.Count(buf.String(), "level=INFO"); n != 1 {
			t.Errorf("INFO lines after a run that removed something = %d, want 1; log:\n%s", n, buf.String())
		}
		buf.Reset()
		s.Tick(context.Background())
		if strings.Contains(buf.String(), "level=INFO") {
			t.Errorf("a run that removed nothing logged at INFO:\n%s", buf.String())
		}
	})
}

// "One kind failing stops neither the others nor the server": Tick returns
// normally, still prunes the other kinds, and logs ERROR naming the kind.
func TestTickLogsErrorNamingTheFailedKindAndStillPrunesTheOthers(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine == db.Postgres {
			t.Skip("failure injection by trigger is written for sqlite here")
		}
		if _, err := database.Exec(`INSERT INTO mail_outbox (kind, subject, body, created_at, next_attempt_at, sent_at)
			VALUES ('alert', 'old', 'b', ?, ?, ?)`, base.AddDate(0, 0, -300).Format(time.RFC3339Nano), base.Format(time.RFC3339Nano), base.AddDate(0, 0, -300).Format(time.RFC3339Nano)); err != nil {
			t.Fatalf("seed mail: %v", err)
		}
		if _, err := database.Exec(`CREATE TRIGGER block_mail_delete BEFORE DELETE ON mail_outbox BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`); err != nil {
			t.Fatalf("trigger: %v", err)
		}
		seedAlert(t, database, "old", base.AddDate(0, 0, -400), false)
		var buf bytes.Buffer
		New(database, policy, func() time.Time { return base }, logger(&buf)).Tick(context.Background())

		if present(t, database, "old") {
			t.Error("the alerts prune did not run after the mail prune failed")
		}
		var errLine string
		for _, l := range strings.Split(buf.String(), "\n") {
			if strings.Contains(l, "level=ERROR") {
				errLine = l
			}
		}
		if errLine == "" || !strings.Contains(strings.ToLower(errLine), "mail") {
			t.Errorf("want an ERROR line naming mail; log:\n%s", buf.String())
		}
	})
}
