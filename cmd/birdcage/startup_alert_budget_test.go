package main

import (
	"bytes"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #49 slice 3b, rules B1 and B2: BIRDCAGE_ALERTS_MAX_BYTES and
// BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES. Pinned names: the constants
// envAlertsMaxBytes and envAlertsProtectedMaxBytes; startupConfig.alertsMaxBytes,
// .alertsProtectedMaxBytes (int64) and .alertsMaxBytesSource ("set",
// "measured" or "floor"); the seam measureDiskBytes(path) (int64, error),
// which loadStartupConfig calls with the database file's path or its
// directory when it needs the default on SQLite. Not tested: the Postgres
// default (the owner has not chosen one).

const (
	mb = int64(1) << 20
	gb = int64(1) << 30
)

func stubDisk(t *testing.T, size int64, err error) *string {
	t.Helper()
	var asked string
	old := measureDiskBytes
	measureDiskBytes = func(path string) (int64, error) {
		asked = path
		return size, err
	}
	t.Cleanup(func() { measureDiskBytes = old })
	return &asked
}

func loadBudget(t *testing.T, env map[string]string) (startupConfig, error) {
	t.Helper()
	return loadStartupConfig(startupEnv(t, env), discardLog(), discardLog(), discardLog(), discardLog())
}

func TestB1_SettingNamesAreTheDocumentedOnes(t *testing.T) {
	if envAlertsMaxBytes != "BIRDCAGE_ALERTS_MAX_BYTES" || envAlertsProtectedMaxBytes != "BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES" {
		t.Errorf("constants = %q, %q", envAlertsMaxBytes, envAlertsProtectedMaxBytes)
	}
}

// B1: digits, or digits then MB or GB (1,024-based); 0 turns it off.
func TestB1_AcceptedForms(t *testing.T) {
	stubDisk(t, 100*gb, nil)
	forms := []struct {
		in   string
		want int64
	}{
		{"0", 0}, {"1", 1}, {"1048576", mb}, {"007", 7},
		{"512MB", 512 * mb}, {"1MB", mb}, {"2GB", 2 * gb}, {"10GB", 10 * gb}, {"0MB", 0}, {"0GB", 0},
	}
	for _, s := range []struct {
		env string
		get func(startupConfig) int64
	}{
		{envAlertsMaxBytes, func(c startupConfig) int64 { return c.alertsMaxBytes }},
		{envAlertsProtectedMaxBytes, func(c startupConfig) int64 { return c.alertsProtectedMaxBytes }},
	} {
		for _, f := range forms {
			t.Run(s.env+"="+f.in, func(t *testing.T) {
				cfg, err := loadBudget(t, map[string]string{s.env: f.in})
				if err != nil {
					t.Fatalf("loadStartupConfig: %v", err)
				}
				if got := s.get(cfg); got != f.want {
					t.Errorf("%s=%q parsed to %d, want %d", s.env, f.in, got, f.want)
				}
			})
		}
	}
}

// B1: anything else stops startup with an error naming the setting.
func TestB1_RefusedFormsNameTheSetting(t *testing.T) {
	stubDisk(t, 100*gb, nil)
	bad := []string{"-1", "+5", "1.5GB", "512mb", "512gb", "512 MB", "5G", "5KB", "5TB", "5MiB", "MB", "GB", "abc", " 5", "5 ", "0x10", "1e3", "5MBB", "99999999999999999999", "99999999999999GB"}
	for _, env := range []string{envAlertsMaxBytes, envAlertsProtectedMaxBytes} {
		other := envAlertsProtectedMaxBytes
		if env == other {
			other = envAlertsMaxBytes
		}
		for _, v := range bad {
			t.Run(env+"="+v, func(t *testing.T) {
				_, err := loadBudget(t, map[string]string{env: v})
				if err == nil {
					t.Fatalf("loadStartupConfig with %s=%q = nil error, want a refusal", env, v)
				}
				if !strings.Contains(err.Error(), env) {
					t.Errorf("error = %q, want it to name %s", err.Error(), env)
				}
				if strings.Contains(err.Error(), other) {
					t.Errorf("error = %q names %s, but the bad setting is %s", err.Error(), other, env)
				}
			})
		}
	}
}

// B1, B2: unset or empty gives the default: a quarter of the disk the
// database file is on, at least 512 MB; the protected default is a tenth of
// the budget in force, at least 128 MB.
func TestB2_DefaultsComeFromTheMeasuredDiskWithAFloor(t *testing.T) {
	cases := []struct {
		name          string
		disk          int64
		env           map[string]string
		wantBudget    int64
		wantProtected int64
		wantSource    string
	}{
		{"big disk", 100 * gb, map[string]string{}, 25 * gb, 25 * gb / 10, "measured"},
		{"empty values", 100 * gb, map[string]string{envAlertsMaxBytes: "", envAlertsProtectedMaxBytes: ""}, 25 * gb, 25 * gb / 10, "measured"},
		{"small disk takes the floor", 1 * gb, map[string]string{}, 512 * mb, 128 * mb, "floor"},
		{"set budget, protected a tenth", 100 * gb, map[string]string{envAlertsMaxBytes: "10GB"}, 10 * gb, gb, "set"},
		{"set small budget, protected floor", 100 * gb, map[string]string{envAlertsMaxBytes: "1GB"}, gb, 128 * mb, "set"},
		{"both set", 100 * gb, map[string]string{envAlertsMaxBytes: "3GB", envAlertsProtectedMaxBytes: "5MB"}, 3 * gb, 5 * mb, "set"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			asked := stubDisk(t, c.disk, nil)
			dbPath := filepath.Join(t.TempDir(), "birdcage.db")
			env := map[string]string{envDBPath: dbPath}
			for k, v := range c.env {
				env[k] = v
			}
			cfg, err := loadBudget(t, env)
			if err != nil {
				t.Fatalf("loadStartupConfig: %v", err)
			}
			if cfg.alertsMaxBytes != c.wantBudget || cfg.alertsProtectedMaxBytes != c.wantProtected || cfg.alertsMaxBytesSource != c.wantSource {
				t.Errorf("budget %d protected %d source %q, want %d %d %q",
					cfg.alertsMaxBytes, cfg.alertsProtectedMaxBytes, cfg.alertsMaxBytesSource, c.wantBudget, c.wantProtected, c.wantSource)
			}
			if c.wantSource != "set" && *asked != dbPath && *asked != filepath.Dir(dbPath) {
				t.Errorf("the disk was measured at %q, want the database file %q or its directory", *asked, dbPath)
			}
		})
	}
}

// B2: a disk that cannot be measured gives the 512 MB floor and one WARN line.
func TestB2_UnmeasurableDiskGivesTheFloorAndOneWarn(t *testing.T) {
	stubDisk(t, 0, errors.New("statfs failed"))
	var buf bytes.Buffer
	cfgLog := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg, err := loadStartupConfig(startupEnv(t, map[string]string{envDBPath: filepath.Join(t.TempDir(), "birdcage.db")}), cfgLog, discardLog(), discardLog(), discardLog())
	if err != nil {
		t.Fatalf("loadStartupConfig: %v", err)
	}
	if cfg.alertsMaxBytes != 512*mb || cfg.alertsProtectedMaxBytes != 128*mb || cfg.alertsMaxBytesSource != "floor" {
		t.Errorf("budget %d protected %d source %q, want 512 MB, 128 MB, floor", cfg.alertsMaxBytes, cfg.alertsProtectedMaxBytes, cfg.alertsMaxBytesSource)
	}
	warns := 0
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "level=WARN") {
			warns++
			if !strings.Contains(strings.ToLower(l), "disk") {
				t.Errorf("the WARN line does not say the disk could not be measured: %s", l)
			}
		}
	}
	if warns != 1 {
		t.Errorf("%d WARN lines, want exactly 1; log:\n%s", warns, buf.String())
	}
}

// B2: the budget in force is logged at startup with where it came from.
func TestB2_TheBudgetInForceIsLoggedWithItsSource(t *testing.T) {
	for _, c := range []struct {
		name   string
		disk   int64
		env    map[string]string
		source string
	}{
		{"measured", 100 * gb, nil, "measured"},
		{"floor", gb, nil, "floor"},
		{"set", 100 * gb, map[string]string{envAlertsMaxBytes: "2GB"}, "set"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubDisk(t, c.disk, nil)
			var buf bytes.Buffer
			cfgLog := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			env := map[string]string{envDBPath: filepath.Join(t.TempDir(), "birdcage.db")}
			for k, v := range c.env {
				env[k] = v
			}
			if _, err := loadStartupConfig(startupEnv(t, env), cfgLog, discardLog(), discardLog(), discardLog()); err != nil {
				t.Fatalf("loadStartupConfig: %v", err)
			}
			found := false
			for _, l := range strings.Split(buf.String(), "\n") {
				if strings.Contains(l, envAlertsMaxBytes) && strings.Contains(l, c.source) {
					found = true
				}
			}
			if !found {
				t.Errorf("no log line names %s and the source %q; log:\n%s", envAlertsMaxBytes, c.source, buf.String())
			}
		})
	}
}

// Owner decision 4a (#49 note 80582): with no budget (unset on Postgres, or
// set to 0) the protected default is 0, unless the protected variable is set;
// with a budget it is a tenth of it, at least 128 MB.
func TestOwner4a_NoProtectedDefaultWithoutABudget(t *testing.T) {
	cases := []struct {
		name          string
		env           map[string]string
		wantBudget    int64
		wantProtected int64
	}{
		{"postgres, no budget", map[string]string{envDatabaseURL: "postgres://u@h/d"}, 0, 0},
		{"budget set to 0", map[string]string{envAlertsMaxBytes: "0"}, 0, 0},
		{"budget 0, protected set", map[string]string{envAlertsMaxBytes: "0", envAlertsProtectedMaxBytes: "300MB"}, 0, 300 * mb},
		{"20 GB budget", map[string]string{envAlertsMaxBytes: "20GB"}, 20 * gb, 2 * gb},
		{"600 MB budget", map[string]string{envAlertsMaxBytes: "600MB"}, 600 * mb, 128 * mb},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := &startupConfig{dbPath: filepath.Join(t.TempDir(), "birdcage.db")}
			getenv := func(k string) string { return c.env[k] }
			if err := loadAlertBudget(cfg, getenv, discardLog()); err != nil {
				t.Fatalf("loadAlertBudget: %v", err)
			}
			if cfg.alertsMaxBytes != c.wantBudget || cfg.alertsProtectedMaxBytes != c.wantProtected {
				t.Errorf("budget %d protected %d, want %d %d", cfg.alertsMaxBytes, cfg.alertsProtectedMaxBytes, c.wantBudget, c.wantProtected)
			}
		})
	}
}
