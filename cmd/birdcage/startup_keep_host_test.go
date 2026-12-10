package main

import "testing"

// Issue #49, the keep-for screen, K1/K2/TK1: start-up records, per keep
// period, whether the host set it (its variable present and not empty),
// beside the parsed value.
//
// Names pinned: startupConfig.alertsKeepFromHost, mailKeepFromHost,
// historyKeepFromHost bool. main.go copies them to
// store.RetentionPolicy.AlertsFromHost, MailFromHost, HistoryFromHost.
func TestTK1_StartupRecordsWhetherTheHostSetEachKeepPeriod(t *testing.T) {
	periods := []struct {
		env  string
		def  int
		days func(startupConfig) int
		host func(startupConfig) bool
	}{
		{envAlertsKeepDays, 180, func(c startupConfig) int { return c.alertsKeepDays }, func(c startupConfig) bool { return c.alertsKeepFromHost }},
		{envMailKeepDays, 30, func(c startupConfig) int { return c.mailKeepDays }, func(c startupConfig) bool { return c.mailKeepFromHost }},
		{envHistoryKeepDays, 365, func(c startupConfig) int { return c.historyKeepDays }, func(c startupConfig) bool { return c.historyKeepFromHost }},
	}
	for _, p := range periods {
		cases := []struct {
			name     string
			env      map[string]string
			wantDays int
			wantHost bool
		}{
			{"unset", map[string]string{}, p.def, false},
			{"empty", map[string]string{p.env: ""}, p.def, false},
			{"90", map[string]string{p.env: "90"}, 90, true},
			{"0", map[string]string{p.env: "0"}, 0, true},
		}
		for _, c := range cases {
			t.Run(p.env+" "+c.name, func(t *testing.T) {
				cfg, err := loadStartupConfig(startupEnv(t, c.env), discardLog(), discardLog(), discardLog(), discardLog())
				if err != nil {
					t.Fatalf("loadStartupConfig: %v", err)
				}
				if got := p.days(cfg); got != c.wantDays {
					t.Errorf("days = %d, want %d", got, c.wantDays)
				}
				if got := p.host(cfg); got != c.wantHost {
					t.Errorf("set on the host = %v, want %v", got, c.wantHost)
				}
			})
		}
	}
}
