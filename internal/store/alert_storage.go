package store

import (
	"context"
	"fmt"

	"github.com/tomlawesome/birdcage/internal/db"
)

// AlertRowOverheadBytes is the size one alert row takes on top of its raw
// text: what the disk budget counts per row. Measured on SQLite, 2026-12-01:
// 349 bytes for a row with no detail, 730 with an average one (348 bytes of
// detail). Postgres is not yet measured.
const AlertRowOverheadBytes = 400

// AlertStorageTotals is the one row of alert_storage (migration 0038): a
// running count of the alerts stored, kept by database triggers. Rows and
// RawBytes count alerts with protected = 0; the Protected pair counts the
// rest. RawBytes is the encoded length of raw, not characters.
type AlertStorageTotals struct {
	Rows              int64
	RawBytes          int64
	ProtectedRows     int64
	ProtectedRawBytes int64
}

// Bytes is the counted size of the unprotected alerts: rows x
// AlertRowOverheadBytes plus raw bytes.
func (t AlertStorageTotals) Bytes() int64 {
	return t.Rows*AlertRowOverheadBytes + t.RawBytes
}

// ProtectedBytes is the counted size of the protected alerts, worked out as
// Bytes is.
func (t AlertStorageTotals) ProtectedBytes() int64 {
	return t.ProtectedRows*AlertRowOverheadBytes + t.ProtectedRawBytes
}

// AlertStorage reads the running totals in one statement.
func AlertStorage(ctx context.Context, database *db.DB) (AlertStorageTotals, error) {
	var t AlertStorageTotals
	err := database.QueryRowContext(ctx,
		`SELECT rows, raw_bytes, protected_rows, protected_raw_bytes FROM alert_storage WHERE id = 1`,
	).Scan(&t.Rows, &t.RawBytes, &t.ProtectedRows, &t.ProtectedRawBytes)
	if err != nil {
		return AlertStorageTotals{}, fmt.Errorf("read alert storage totals: %w", err)
	}
	return t, nil
}
