package store

import (
	"context"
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

// TK3 (K4): a row that does not parse: the default applies, one ERROR line
// per run naming the key, nothing stops, and it never counts as 0.
func TestTK3_UnparsableSavedRowFallsBackToTheDefaultAndLogsOncePerRun(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		buf := captureDefaultLog(t)
		putKeepRow(t, database, "alerts_keep_days", "abc")
		seedAlertAt(t, database, "d181", keepAgo(t, 181, 0))
		seedAlertAt(t, database, "d179", keepAgo(t, 179, 0))
		pol := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}

		got, err := ResolveKeep(context.Background(), database, pol)
		if err != nil {
			t.Fatalf("ResolveKeep with a bad row: %v, want the default and no error", err)
		}
		if want := (KeepPeriod{Days: 180, Source: KeepSourceDefault}); got.Alerts != want {
			t.Errorf("alerts in force = %+v, want %+v", got.Alerts, want)
		}
		buf.Reset()

		for run := 1; run <= 2; run++ {
			buf.Reset()
			runKeep(t, database, pol)
			var errLines int
			for _, line := range strings.Split(buf.String(), "\n") {
				if strings.Contains(line, "level=ERROR") && strings.Contains(line, "alerts_keep_days") {
					errLines++
				}
			}
			if errLines != 1 {
				t.Errorf("run %d: ERROR lines naming alerts_keep_days = %d, want 1\n%s", run, errLines, buf.String())
			}
		}
		if alertPresent(t, database, "d181") {
			t.Error("the 181-day-old alert survived: the default 180 did not apply")
		}
		if !alertPresent(t, database, "d179") {
			t.Error("the 179-day-old alert was removed: a bad row must not count as 0 or as a short period")
		}
	})
}
