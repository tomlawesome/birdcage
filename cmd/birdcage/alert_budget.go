package main

// Issue #49 slice 3b (ADR-0022): the alert disk budget's two settings,
// BIRDCAGE_ALERTS_MAX_BYTES and BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES, read and
// checked at start-up as the keep periods are.

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	envAlertsMaxBytes          = "BIRDCAGE_ALERTS_MAX_BYTES"
	envAlertsProtectedMaxBytes = "BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES"
)

const (
	byteMB = int64(1) << 20
	byteGB = int64(1) << 30

	// alertsBudgetFloor is the smallest default budget; alertsProtectedFloor
	// the smallest default for the protected-store warnings.
	alertsBudgetFloor    = 512 * byteMB
	alertsProtectedFloor = 128 * byteMB
)

// measureDiskBytes returns the size in bytes of the disk the file or
// directory at path is on. A variable so a test can stub it (B2).
var measureDiskBytes = diskSizeBytes

// parseByteSize reads one budget setting (B1): whole bytes in digits, or
// digits followed by MB or GB (1,024-based, no space). 0 turns it off.
// Anything else, or a value that does not fit, is refused naming the setting.
func parseByteSize(name, raw string) (int64, error) {
	bad := fmt.Errorf("%s=%q must be whole bytes in digits, or digits followed by MB or GB (1,024-based, no space); 0 turns it off; refusing to start", name, raw)
	digits, unit := raw, int64(1)
	switch {
	case strings.HasSuffix(raw, "MB"):
		digits, unit = strings.TrimSuffix(raw, "MB"), byteMB
	case strings.HasSuffix(raw, "GB"):
		digits, unit = strings.TrimSuffix(raw, "GB"), byteGB
	}
	if digits == "" || strings.TrimLeft(digits, "0123456789") != "" {
		return 0, bad
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > (1<<63-1)/unit {
		return 0, bad
	}
	return n * unit, nil
}

// postgresDefaultAlertsBudget is the default budget on Postgres, where the
// server cannot see the size of the database server's disk.
// Postgres has no default budget (owner 120a, #49 note 78333)
func postgresDefaultAlertsBudget() (bytes int64, source string) {
	return 0, "none"
}

// sqliteDatabasePath is the SQLite file the server will open, for the
// default budget; ok is false when DATABASE_URL names Postgres.
func sqliteDatabasePath(databaseURL, dbPath string) (path string, ok bool) {
	switch {
	case strings.HasPrefix(databaseURL, "postgres://"), strings.HasPrefix(databaseURL, "postgresql://"):
		return "", false
	case strings.HasPrefix(databaseURL, "sqlite:"):
		return strings.TrimPrefix(databaseURL, "sqlite:"), true
	case databaseURL != "":
		return databaseURL, true
	}
	return dbPath, true
}

// loadAlertBudget fills cfg.alertsMaxBytes, cfg.alertsMaxBytesSource and
// cfg.alertsProtectedMaxBytes (B1, B2) and logs the budget in force.
func loadAlertBudget(cfg *startupConfig, getenv func(string) string, configLog *slog.Logger) error {
	if raw := getenv(envAlertsMaxBytes); raw != "" {
		n, err := parseByteSize(envAlertsMaxBytes, raw)
		if err != nil {
			return err
		}
		cfg.alertsMaxBytes, cfg.alertsMaxBytesSource = n, "set"
	} else if path, ok := sqliteDatabasePath(getenv(envDatabaseURL), cfg.dbPath); !ok {
		cfg.alertsMaxBytes, cfg.alertsMaxBytesSource = postgresDefaultAlertsBudget()
	} else {
		size, err := measureDiskBytes(filepath.Dir(path))
		switch {
		case err != nil:
			configLog.Warn(fmt.Sprintf("could not measure the disk the database is on (%v); using the %d MB floor for %s",
				err, alertsBudgetFloor/byteMB, envAlertsMaxBytes))
			cfg.alertsMaxBytes, cfg.alertsMaxBytesSource = alertsBudgetFloor, "floor"
		case size/4 < alertsBudgetFloor:
			cfg.alertsMaxBytes, cfg.alertsMaxBytesSource = alertsBudgetFloor, "floor"
		default:
			cfg.alertsMaxBytes, cfg.alertsMaxBytesSource = size/4, "measured"
		}
	}
	if cfg.alertsMaxBytes == 0 {
		why := "no default on Postgres: set " + envAlertsMaxBytes + " to turn it on"
		if cfg.alertsMaxBytesSource == "set" {
			why = "set to 0"
		}
		configLog.Info(fmt.Sprintf("%s=0 (%s): the alert disk budget is off, %s; no alerts are removed for size", envAlertsMaxBytes, cfg.alertsMaxBytesSource, why))
	} else {
		configLog.Info(fmt.Sprintf("%s=%d (%s)", envAlertsMaxBytes, cfg.alertsMaxBytes, cfg.alertsMaxBytesSource))
	}

	if raw := getenv(envAlertsProtectedMaxBytes); raw != "" {
		n, err := parseByteSize(envAlertsProtectedMaxBytes, raw)
		if err != nil {
			return err
		}
		cfg.alertsProtectedMaxBytes = n
	} else if cfg.alertsMaxBytes > 0 {
		cfg.alertsProtectedMaxBytes = max(cfg.alertsMaxBytes/10, alertsProtectedFloor)
	} else {
		// No budget, no protected warning unless one is set (owner 4a, #49 note 80582).
		cfg.alertsProtectedMaxBytes = 0
	}
	configLog.Info(fmt.Sprintf("%s=%d", envAlertsProtectedMaxBytes, cfg.alertsProtectedMaxBytes))
	return nil
}
