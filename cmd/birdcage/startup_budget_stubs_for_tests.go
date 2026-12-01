package main

// Issue #49 slice 3b: stubs so startup_alert_budget_test.go compiles. The
// builder replaces this file with the real code and keeps the names. The
// stubbed seam reports that the disk cannot be measured.

import "errors"

const (
	envAlertsMaxBytes          = "BIRDCAGE_ALERTS_MAX_BYTES"
	envAlertsProtectedMaxBytes = "BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES"
)

// measureDiskBytes returns the size in bytes of the disk the file or
// directory at path is on. A variable so a test can stub it (B2).
var measureDiskBytes = func(path string) (int64, error) {
	return 0, errors.New("measureDiskBytes: not implemented")
}
