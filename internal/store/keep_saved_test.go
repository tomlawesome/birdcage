package store

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49, the keep-for screen (spec note 80852), server side in the
// store: K1-K5, tests TK1-TK3, written from the specification alone.
//
// Names these tests pin (the builder adds them in non-test code):
//
//	const SettingAlertsKeepDays, SettingMailKeepDays, SettingHistoryKeepDays SettingKey
//	    = "alerts_keep_days", "mail_keep_days", "history_keep_days"
//	    (valid keys for GetSetting/SetSetting; value the decimal days, "0" = for good)
//	RetentionPolicy.AlertsFromHost, MailFromHost, HistoryFromHost bool
//	    true when the host's variable set that period (K2). AlertsDays etc. are then
//	    the host's value; when false they are the built-in default (180, 30, 365).
//	type KeepSource string; KeepSourceHost = "host", KeepSourceSaved = "saved",
//	    KeepSourceDefault = "default"
//	type KeepPeriod struct { Days int; Source KeepSource }
//	type KeepInForce struct { Alerts, Mail, History KeepPeriod }
//	func ResolveKeep(ctx context.Context, conn db.Conn, p RetentionPolicy) (KeepInForce, error)
//	    the one place the period in force is resolved (K3); RunRetention calls it
//	    on every run, so no restart is needed after a save.

func putKeepRow(t *testing.T, database *db.DB, key, value string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)`,
		key, value, ts(keepClock(t))); err != nil {
		t.Fatalf("insert settings row %s: %v", key, err)
	}
}

func saveKeep(t *testing.T, database *db.DB, key SettingKey, value string) {
	t.Helper()
	if err := SetSetting(context.Background(), database, key, value, keepClock(t)); err != nil {
		t.Fatalf("SetSetting(%s, %s): %v", key, value, err)
	}
}

// TK1 (K1, K2): host if the variable is non-empty, else saved if a row
// exists (0 included), else the default.
func TestTK1_KeepInForceHostThenSavedThenDefault(t *testing.T) {
	type period struct {
		name string
		key  SettingKey
		def  int
		pol  func(p *RetentionPolicy, days int, host bool)
		got  func(k KeepInForce) KeepPeriod
	}
	periods := []period{
		{"alerts", SettingAlertsKeepDays, 180,
			func(p *RetentionPolicy, d int, h bool) { p.AlertsDays, p.AlertsFromHost = d, h },
			func(k KeepInForce) KeepPeriod { return k.Alerts }},
		{"mail", SettingMailKeepDays, 30,
			func(p *RetentionPolicy, d int, h bool) { p.MailDays, p.MailFromHost = d, h },
			func(k KeepInForce) KeepPeriod { return k.Mail }},
		{"history", SettingHistoryKeepDays, 365,
			func(p *RetentionPolicy, d int, h bool) { p.HistoryDays, p.HistoryFromHost = d, h },
			func(k KeepInForce) KeepPeriod { return k.History }},
	}
	vars := []struct {
		name string
		host bool
		days int // -1: use the default
	}{
		{"unset", false, -1}, {"empty", false, -1}, {"90", true, 90}, {"0", true, 0},
	}
	rows := []struct {
		name  string
		value string // "" = no row
		days  int
	}{
		{"no row", "", 0}, {"row 30", "30", 30}, {"row 0", "0", 0},
	}
	for _, per := range periods {
		for _, v := range vars {
			for _, r := range rows {
				per, v, r := per, v, r
				t.Run(per.name+"/var "+v.name+"/"+r.name, func(t *testing.T) {
					forEachEngine(t, func(t *testing.T, database *db.DB) {
						if r.value != "" {
							saveKeep(t, database, per.key, r.value)
						}
						pol := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
						days := per.def
						if v.host {
							days = v.days
						}
						per.pol(&pol, days, v.host)
						got, err := ResolveKeep(context.Background(), database, pol)
						if err != nil {
							t.Fatalf("ResolveKeep: %v", err)
						}
						want := KeepPeriod{Days: per.def, Source: KeepSourceDefault}
						switch {
						case v.host:
							want = KeepPeriod{Days: v.days, Source: KeepSourceHost}
						case r.value != "":
							want = KeepPeriod{Days: r.days, Source: KeepSourceSaved}
						}
						if g := per.got(got); g != want {
							t.Errorf("in force = %+v, want %+v", g, want)
						}
					})
				})
			}
		}
	}
}

// TK2 (K3): a save is used by the next RunRetention with no restart, and a
// later save by the run after that.
func TestTK2_SavedAlertPeriodIsUsedByTheNextRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlertAt(t, database, "d31", keepAgo(t, 31, 0))
		seedAlertAt(t, database, "d29", keepAgo(t, 29, 0))
		saveKeep(t, database, SettingAlertsKeepDays, "30")
		res := runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if alertPresent(t, database, "d31") {
			t.Error("the 31-day-old alert survived a saved 30-day period")
		}
		if !alertPresent(t, database, "d29") {
			t.Error("the 29-day-old alert was removed under a saved 30-day period")
		}
		if res.Alerts != 1 {
			t.Errorf("RetentionResult.Alerts = %d, want 1", res.Alerts)
		}
		saveKeep(t, database, SettingAlertsKeepDays, "7")
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if alertPresent(t, database, "d29") {
			t.Error("a second save (7 days) was not used by the next run")
		}
	})
}

// K5: while the host sets a period its saved row has no effect.
func TestTK2_HostValueBeatsASavedRowInTheRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlertAt(t, database, "d31", keepAgo(t, 31, 0))
		saveKeep(t, database, SettingAlertsKeepDays, "30")
		runKeep(t, database, RetentionPolicy{AlertsDays: 90, AlertsFromHost: true, MailDays: 30, HistoryDays: 365})
		if !alertPresent(t, database, "d31") {
			t.Error("a saved 30 days removed an alert although the host set 90")
		}
		var n int
		if err := database.QueryRow(`SELECT COUNT(*) FROM settings WHERE key = 'alerts_keep_days'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("saved row count = %d (%v), want it kept", n, err)
		}
	})
}

// P-S2 (batch b4 design-keep.md; replaces TK3 / spec K4): a saved row that
// does not parse fails closed. It resolves to kept for good ({0, saved}),
// stays in the bad list (one ERROR line per run naming the key) and nothing
// of that kind is pruned by age until the row is saved again.

func errLinesNaming(buf *bytes.Buffer, key string) int {
	var n int
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "level=ERROR") && strings.Contains(line, key) {
			n++
		}
	}
	return n
}

func historySum(r RetentionResult) int64 {
	var n int64
	for _, v := range r.History {
		n += v
	}
	return n
}

// S2-a: for every bad value and every kind, the period reads as for good,
// two runs each log one ERROR line, and nothing is removed.
func TestS2a_UnparsableSavedRowKeepsForGoodAndLogsOncePerRun(t *testing.T) {
	bad := []string{"abc", "", "007", "-1", "366001", " 30"}
	pol := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
	for _, v := range bad {
		t.Run("alerts/"+strconv.Quote(v), func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				buf := captureDefaultLog(t)
				putKeepRow(t, database, "alerts_keep_days", v)
				seedAlertAt(t, database, "d181", keepAgo(t, 181, 0))
				seedAlertAt(t, database, "d179", keepAgo(t, 179, 0))

				got, err := ResolveKeep(context.Background(), database, pol)
				if err != nil {
					t.Fatalf("ResolveKeep with a bad row: %v, want no error", err)
				}
				if want := (KeepPeriod{Days: 0, Source: KeepSourceSaved}); got.Alerts != want {
					t.Errorf("alerts in force = %+v, want %+v (kept for good, saved)", got.Alerts, want)
				}
				for run := 1; run <= 2; run++ {
					buf.Reset()
					res := runKeep(t, database, pol)
					if n := errLinesNaming(buf, "alerts_keep_days"); n != 1 {
						t.Errorf("run %d: ERROR lines naming alerts_keep_days = %d, want 1\n%s", run, n, buf.String())
					}
					if res.Alerts != 0 {
						t.Errorf("run %d: RetentionResult.Alerts = %d, want 0", run, res.Alerts)
					}
				}
				if !alertPresent(t, database, "d181") {
					t.Error("the 181-day-old alert was removed under an unparsable saved row")
				}
				if !alertPresent(t, database, "d179") {
					t.Error("the 179-day-old alert was removed")
				}
				if rows := keepAuditRows(t, database, "alerts.retention_pruned"); len(rows) != 0 {
					t.Errorf("alerts.retention_pruned rows = %v, want none", rows)
				}
			})
		})
	}

	t.Run("mail", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			buf := captureDefaultLog(t)
			putKeepRow(t, database, "mail_keep_days", "abc")
			seedMail(t, database, "sent-31", keepAgo(t, 31, 0), ptr(ts(keepAgo(t, 31, 0))))
			got, err := ResolveKeep(context.Background(), database, pol)
			if err != nil {
				t.Fatalf("ResolveKeep: %v", err)
			}
			if want := (KeepPeriod{Days: 0, Source: KeepSourceSaved}); got.Mail != want {
				t.Errorf("mail in force = %+v, want %+v", got.Mail, want)
			}
			for run := 1; run <= 2; run++ {
				buf.Reset()
				res := runKeep(t, database, pol)
				if n := errLinesNaming(buf, "mail_keep_days"); n != 1 {
					t.Errorf("run %d: ERROR lines naming mail_keep_days = %d, want 1\n%s", run, n, buf.String())
				}
				if res.Mail != 0 {
					t.Errorf("run %d: RetentionResult.Mail = %d, want 0", run, res.Mail)
				}
			}
			if rowCount(t, database, "mail_outbox", "subject", "sent-31") != 1 {
				t.Error("sent mail 31 days old was removed under an unparsable saved row")
			}
			if rows := keepAuditRows(t, database, "mail.retention_pruned"); len(rows) != 0 {
				t.Errorf("mail.retention_pruned rows = %v, want none", rows)
			}
		})
	})

	t.Run("history", func(t *testing.T) {
		forEachEngine(t, func(t *testing.T, database *db.DB) {
			buf := captureDefaultLog(t)
			putKeepRow(t, database, "history_keep_days", "abc")
			seedPeriod(t, database, "p-366", keepAgo(t, 400, 0), ptr(ts(keepAgo(t, 366, 0))))
			got, err := ResolveKeep(context.Background(), database, pol)
			if err != nil {
				t.Fatalf("ResolveKeep: %v", err)
			}
			if want := (KeepPeriod{Days: 0, Source: KeepSourceSaved}); got.History != want {
				t.Errorf("history in force = %+v, want %+v", got.History, want)
			}
			for run := 1; run <= 2; run++ {
				buf.Reset()
				res := runKeep(t, database, pol)
				if n := errLinesNaming(buf, "history_keep_days"); n != 1 {
					t.Errorf("run %d: ERROR lines naming history_keep_days = %d, want 1\n%s", run, n, buf.String())
				}
				if historySum(res) != 0 {
					t.Errorf("run %d: RetentionResult.History = %v, want nothing removed", run, res.History)
				}
			}
			if rowCount(t, database, "agent_state_periods", "agent_id", "p-366") != 1 {
				t.Error("a state period ended 366 days ago was removed under an unparsable saved row")
			}
			if rows := keepAuditRows(t, database, "history.retention_pruned"); len(rows) != 0 {
				t.Errorf("history.retention_pruned rows = %v, want none", rows)
			}
		})
	})
}

// S2-b: fail closed is per kind; the other kinds still prune.
func TestS2b_BadAlertsRowDoesNotStopMailOrHistory(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		putKeepRow(t, database, "alerts_keep_days", "abc")
		seedAlertAt(t, database, "d181", keepAgo(t, 181, 0))
		seedMail(t, database, "sent-31", keepAgo(t, 31, 0), ptr(ts(keepAgo(t, 31, 0))))
		seedPeriod(t, database, "p-366", keepAgo(t, 400, 0), ptr(ts(keepAgo(t, 366, 0))))
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if rowCount(t, database, "mail_outbox", "subject", "sent-31") != 0 {
			t.Error("sent mail 31 days old survived: a bad alerts row must not stop the mail prune")
		}
		if rowCount(t, database, "agent_state_periods", "agent_id", "p-366") != 0 {
			t.Error("a state period ended 366 days ago survived: a bad alerts row must not stop the history prune")
		}
		if !alertPresent(t, database, "d181") {
			t.Error("the 181-day-old alert was removed under a bad alerts row")
		}
	})
}

func alertsKeepKind(t *testing.T) KeepKind {
	t.Helper()
	for _, k := range KeepKinds() {
		if k.Kind == RetentionKindAlerts {
			return k
		}
	}
	t.Fatal("no alerts keep kind")
	return KeepKind{}
}

// S2-d: a bad row can be repaired from the screen's path: the period in
// force reads 0, so a save from 0 succeeds and a save from the default
// 180 is the stale one.
func TestS2d_BadRowCanBeRepairedByASaveFromZero(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		pol := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
		kind := alertsKeepKind(t)
		putKeepRow(t, database, "alerts_keep_days", "abc")
		seedAlertAt(t, database, "d181", keepAgo(t, 181, 0))

		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = SaveKeepDays(ctx, tx, pol, kind, 180, 90, keepClock(t))
		_ = tx.Rollback()
		if !errors.Is(err, ErrKeepChanged) {
			t.Fatalf("SaveKeepDays from 180 on a bad row = %v, want ErrKeepChanged (0 is in force)", err)
		}

		tx, err = database.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		old, err := SaveKeepDays(ctx, tx, pol, kind, 0, 90, keepClock(t))
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("SaveKeepDays from 0 on a bad row: %v, want success", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if want := (KeepPeriod{Days: 0, Source: KeepSourceSaved}); old != want {
			t.Errorf("SaveKeepDays returned %+v, want %+v", old, want)
		}
		got, err := ResolveKeep(ctx, database, pol)
		if err != nil {
			t.Fatal(err)
		}
		if want := (KeepPeriod{Days: 90, Source: KeepSourceSaved}); got.Alerts != want {
			t.Errorf("alerts in force after the repair = %+v, want %+v", got.Alerts, want)
		}
		runKeep(t, database, pol)
		if alertPresent(t, database, "d181") {
			t.Error("the 181-day-old alert survived the run after a repair to 90 days")
		}
	})
}
