package store

import (
	"context"
	"errors"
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

// RecountAlertStorage sets the four totals from a fresh count of alerts and
// returns them as they were and as they are now. One transaction; on
// Postgres it takes the table lock migration 0038 takes, so no concurrent
// insert or delete is missed or counted twice. The row is rewritten with an
// UPDATE, never an insert.
func RecountAlertStorage(ctx context.Context, database *db.DB) (before, after AlertStorageTotals, err error) {
	tx, err := database.Begin(ctx)
	if err != nil {
		return before, after, fmt.Errorf("recount alert storage: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if database.Engine == db.Postgres {
		if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return before, after, fmt.Errorf("recount alert storage: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `SET LOCAL statement_timeout = '10min'`); err != nil {
			return before, after, fmt.Errorf("recount alert storage: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `LOCK TABLE alerts IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return before, after, fmt.Errorf("recount alert storage: lock: %w", err)
		}
	}
	err = tx.QueryRowContext(ctx,
		`SELECT rows, raw_bytes, protected_rows, protected_raw_bytes FROM alert_storage WHERE id = 1`,
	).Scan(&before.Rows, &before.RawBytes, &before.ProtectedRows, &before.ProtectedRawBytes)
	if err != nil {
		return AlertStorageTotals{}, AlertStorageTotals{}, fmt.Errorf("recount alert storage: read old totals: %w", err)
	}
	length := `LENGTH(CAST(raw AS BLOB))`
	if database.Engine == db.Postgres {
		length = `octet_length(raw)`
	}
	err = tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FILTER (WHERE protected = 0),
		        COALESCE(SUM(`+length+`) FILTER (WHERE protected = 0), 0),
		        COUNT(*) FILTER (WHERE protected <> 0),
		        COALESCE(SUM(`+length+`) FILTER (WHERE protected <> 0), 0)
		 FROM alerts`,
	).Scan(&after.Rows, &after.RawBytes, &after.ProtectedRows, &after.ProtectedRawBytes)
	if err != nil {
		return AlertStorageTotals{}, AlertStorageTotals{}, fmt.Errorf("recount alert storage: count: %w", err)
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE alert_storage SET rows = ?, raw_bytes = ?, protected_rows = ?, protected_raw_bytes = ? WHERE id = 1`,
		after.Rows, after.RawBytes, after.ProtectedRows, after.ProtectedRawBytes); err != nil {
		return AlertStorageTotals{}, AlertStorageTotals{}, fmt.Errorf("recount alert storage: write: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return AlertStorageTotals{}, AlertStorageTotals{}, fmt.Errorf("recount alert storage: commit: %w", err)
	}
	return before, after, nil
}
