package store

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// P-R1 lock tests (batch b4 design-keep.md, R1-h..R1-j). They are written
// against names the design adds, so this file does not compile until they
// exist:
//
//	retentionBatchChecked func(kind string)   package-level seam, called in the
//	    batch transaction after the lock and the check pass, before the
//	    candidates are read
//	func (t *db.Tx) LockKey(ctx context.Context, key int64) error
//	SaveKeepDays(ctx, tx *db.Tx, ...)          (compiles either way today)
//
// The behavioural tests are in keep_midrun_test.go and keep_saved_test.go.
// The lock only bites on Postgres (BIRDCAGE_TEST_DATABASE_URL); on SQLite the
// one connection serialises everything.

func hookChecked(t *testing.T, fn func(kind string)) {
	t.Helper()
	retentionBatchChecked = fn
	t.Cleanup(func() { retentionBatchChecked = nil })
}

// writeWhileBatchHeld runs the run with a hook that, on the first alerts
// batch, starts write on another goroutine, waits 300 ms and asserts it has
// not finished (it is queued behind the batch), then returns.
func writeWhileBatchHeld(t *testing.T, database *db.DB, seedRow string, write func(ctx context.Context) error) {
	t.Helper()
	if seedRow != "" {
		putKeepRow(t, database, "alerts_keep_days", seedRow)
	}
	seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
	done := make(chan error, 1)
	started := false
	hookChecked(t, func(kind string) {
		if kind != "alerts" || started {
			return
		}
		started = true
		go func() { done <- write(context.Background()) }()
		select {
		case err := <-done:
			t.Errorf("the save answered (err=%v) while a batch held the lock; it should wait", err)
			done <- err
		case <-time.After(300 * time.Millisecond):
		}
	})
	res := runKeep(t, database, keepPol)
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the waiting save failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the save did not complete within 10 s of the run")
	}
	if left := rowCount(t, database, "alerts", "instance_id", "old"); left != 700 {
		t.Errorf("rows left = %d, want 700", left)
	}
	if res.Alerts != 500 {
		t.Errorf("RetentionResult.Alerts = %d, want 500", res.Alerts)
	}
	got, err := ResolveKeep(context.Background(), database, keepPol)
	if err != nil {
		t.Fatal(err)
	}
	if want := (KeepPeriod{Days: 0, Source: KeepSourceSaved}); got.Alerts != want {
		t.Errorf("alerts in force = %+v, want %+v", got.Alerts, want)
	}
}

func saveKeepInTx(database *db.DB, kind KeepKind, from, days int) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		tx, err := database.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := SaveKeepDays(ctx, tx, keepPol, kind, from, days, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Commit()
	}
}

// R1-h: SaveKeepDays waits for a batch in flight, with no row (INSERT path)
// and with a saved row (UPDATE path).
func TestR1h_SaveKeepDaysWaitsForABatchInFlight(t *testing.T) {
	for _, c := range []struct {
		name, row string
		from      int
	}{{"no row", "", 180}, {"saved row", "180", 180}} {
		t.Run(c.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				writeWhileBatchHeld(t, database, c.row, saveKeepInTx(database, alertsKeepKind(t), c.from, 0))
			})
		})
	}
}

// R1-i: the CLI's writer (SetSetting on the *db.DB) waits too.
func TestR1i_SetSettingOnTheDBWaitsForABatchInFlight(t *testing.T) {
	for _, c := range []struct{ name, row string }{{"no row", ""}, {"saved row", "180"}} {
		t.Run(c.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				writeWhileBatchHeld(t, database, c.row, func(ctx context.Context) error {
					return SetSetting(ctx, database, SettingAlertsKeepDays, "0", keepClock(t))
				})
			})
		})
	}
}

// R1-j: with no run, saves are not held up; other keys and other kinds are
// not held up by a batch (Postgres only for the second half).
func TestR1j_SavesAreNotHeldUpWithoutARun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := saveKeepInTx(database, alertsKeepKind(t), 180, 90)(ctx); err != nil {
			t.Fatalf("SaveKeepDays with no run: %v", err)
		}
		if err := SetSetting(ctx, database, SettingMailKeepDays, "60", keepClock(t)); err != nil {
			t.Fatalf("SetSetting on a keep key with no run: %v", err)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM settings WHERE key IN ('alerts_keep_days','mail_keep_days')`); n != 2 {
			t.Errorf("keep rows written = %d, want 2", n)
		}
	})
}

func TestR1j_OtherKeysAndKindsAreNotHeldUpByABatch(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.Postgres {
			t.Skip("SQLite has one connection: every writer waits for a batch")
		}
		seedManyAlerts(t, database, 1200, "old", keepAgo(t, 400, 0))
		started := false
		hookChecked(t, func(kind string) {
			if kind != "alerts" || started {
				return
			}
			started = true
			done := make(chan error, 2)
			go func() {
				done <- SetSetting(context.Background(), database, SettingMailKeepDays, "60", keepClock(t))
			}()
			go func() {
				done <- SetSetting(context.Background(), database, SettingHistoryLastTick, ts(keepClock(t)), keepClock(t))
			}()
			for i := 0; i < 2; i++ {
				select {
				case err := <-done:
					if err != nil {
						t.Errorf("write inside the batch: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Error("a write for another kind or key waited on the alerts batch")
					return
				}
			}
		})
		runKeep(t, database, keepPol)
	})
}

// LockKey exists on a transaction and is callable (a no-op on SQLite).
func TestR1_LockKeyIsCallableInATransaction(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := tx.LockKey(ctx, 7_000_001); err != nil {
			t.Errorf("LockKey: %v", err)
		}
	})
}
