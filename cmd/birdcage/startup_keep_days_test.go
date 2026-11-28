package main

import (
	"strings"
	"testing"
)

// Issue #49 slice 1, Configuration and acceptance 6: three keep-period
// settings, validated as BIRDCAGE_FINDINGS_RETENTION_DAYS is. Unset or
// empty gives the default (alerts 180, mail 30, history 365); digits
// only; 0 keeps for good; over 366000 counts as 0 (accepted, not an
// error); anything else stops startup with an error naming the setting.
// Tests are written against startupConfig.alertsKeepDays, mailKeepDays
// and historyKeepDays and the constants envAlertsKeepDays,
// envMailKeepDays and envHistoryKeepDays.

type keepSetting struct {
	env  string
	def  int
	get  func(startupConfig) int
	name string
}

func keepSettings() []keepSetting {
	return []keepSetting{
		{envAlertsKeepDays, 180, func(c startupConfig) int { return c.alertsKeepDays }, "BIRDCAGE_ALERTS_KEEP_DAYS"},
		{envMailKeepDays, 30, func(c startupConfig) int { return c.mailKeepDays }, "BIRDCAGE_MAIL_KEEP_DAYS"},
		{envHistoryKeepDays, 365, func(c startupConfig) int { return c.historyKeepDays }, "BIRDCAGE_HISTORY_KEEP_DAYS"},
	}
}

func TestKeepDaysSettingNamesAreTheDocumentedOnes(t *testing.T) {
	for _, s := range keepSettings() {
		if s.env != s.name {
			t.Errorf("constant = %q, want %q", s.env, s.name)
		}
	}
}

func TestLoadStartupConfigKeepDaysDefaultsAndValidValues(t *testing.T) {
	for _, s := range keepSettings() {
		cases := []struct {
			name string
			env  map[string]string
			want int
		}{
			{"unset gives the default", map[string]string{}, s.def},
			{"empty gives the default", map[string]string{s.env: ""}, s.def},
			{"explicit", map[string]string{s.env: "30"}, 30},
			{"zero keeps for good", map[string]string{s.env: "0"}, 0},
			{"one", map[string]string{s.env: "1"}, 1},
		}
		for _, c := range cases {
			t.Run(s.name+" "+c.name, func(t *testing.T) {
				cfg, err := loadStartupConfig(startupEnv(t, c.env), discardLog(), discardLog(), discardLog(), discardLog())
				if err != nil {
					t.Fatalf("loadStartupConfig: %v", err)
				}
				if got := s.get(cfg); got != c.want {
					t.Errorf("%s parsed to %d, want %d", s.name, got, c.want)
				}
			})
		}
	}
}

// Acceptance 6: over 366000 counts as 0 -- it starts, it is not an error.
func TestLoadStartupConfigKeepDaysOver366000IsAcceptedNotRefused(t *testing.T) {
	for _, s := range keepSettings() {
		for _, v := range []string{"366000", "366001"} {
			t.Run(s.name+"="+v, func(t *testing.T) {
				if _, err := loadStartupConfig(startupEnv(t, map[string]string{s.env: v}), discardLog(), discardLog(), discardLog(), discardLog()); err != nil {
					t.Fatalf("loadStartupConfig with %s=%q: %v, want it accepted", s.name, v, err)
				}
			})
		}
	}
}

// Acceptance 6: each invalid value stops startup, naming the setting.
func TestLoadStartupConfigRefusesBadKeepDays(t *testing.T) {
	for _, s := range keepSettings() {
		for _, v := range []string{"-1", "-30", "+30", "+0", "abc", "1.5", "90d", " 30", "30 ", "1e3"} {
			t.Run(s.name+"="+v, func(t *testing.T) {
				_, err := loadStartupConfig(startupEnv(t, map[string]string{s.env: v}), discardLog(), discardLog(), discardLog(), discardLog())
				if err == nil {
					t.Fatalf("loadStartupConfig with %s=%q = nil error, want a refusal", s.name, v)
				}
				if !strings.Contains(err.Error(), s.name) {
					t.Errorf("error = %q, want it to name %s", err.Error(), s.name)
				}
				for _, other := range keepSettings() {
					if other.name != s.name && strings.Contains(err.Error(), other.name) {
						t.Errorf("error = %q names %s, but the bad setting is %s", err.Error(), other.name, s.name)
					}
				}
			})
		}
	}
}
