// Package store: this file is the read and write path for phone_alert_state
// (issue #60, migration 0043): each phone alert channel's last results, kept
// over a restart. internal/phonealert decides what goes in it.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// ErrPhoneAlertStale is what SavePhoneAlertState returns when the row has
// been saved by someone else since the caller read it.
var ErrPhoneAlertStale = errors.New("the phone alert state was saved by someone else since it was read")

// PhoneAlertState is one row of phone_alert_state. A nil field is not known,
// or, for FailingSince, not failing.
type PhoneAlertState struct {
	Channel           string // "ntfy" or "apprise"
	LastSuccessAt     *time.Time
	LastFailureAt     *time.Time
	LastFailureReason *string // one of internal/phonealert's fixed codes
	LastFailureStatus *int    // nil when the server gave no answer
	FailingSince      *time.Time
	// Revision is the row's version as last read or written by the holder,
	// 0 when there is no row. A save needs it to still be the stored one.
	Revision int64
	// Unreadable marks a row that could not be read: only Channel and
	// Revision are set, so a holder can still save over it.
	Unreadable bool
}

// PhoneAlerts reads and writes phone_alert_state.
type PhoneAlerts struct{ database *db.DB }

// NewPhoneAlerts returns a PhoneAlerts on database.
func NewPhoneAlerts(database *db.DB) *PhoneAlerts { return &PhoneAlerts{database} }

// LoadPhoneAlertStates returns the row of every channel that has one. A row
// that cannot be read is returned flagged Unreadable, with its revision, and
// reported in the error, which comes together with the rows that could be
// read: one bad row costs only its own channel.
func (p *PhoneAlerts) LoadPhoneAlertStates(ctx context.Context) ([]PhoneAlertState, error) {
	rows, err := p.database.QueryContext(ctx, `
		SELECT channel, revision, last_success_at, last_failure_at, last_failure_reason, last_failure_status, failing_since
		FROM phone_alert_state`)
	if err != nil {
		return nil, fmt.Errorf("query phone alert state: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PhoneAlertState
	var bad []error
	for rows.Next() {
		var s PhoneAlertState
		var success, failure, failing *string
		var status *int64
		if err := rows.Scan(&s.Channel, &s.Revision, &success, &failure, &s.LastFailureReason, &status, &failing); err != nil {
			if s.Channel == "" {
				bad = append(bad, fmt.Errorf("scan phone alert state: %w", err))
				continue
			}
			bad = append(bad, fmt.Errorf("scan phone alert state of %s: %w", s.Channel, err))
			out = append(out, PhoneAlertState{Channel: s.Channel, Revision: s.Revision, Unreadable: true})
			continue
		}
		s.LastFailureStatus = nullableInt(status)
		var parseErr error
		for _, f := range []struct {
			text *string
			into **time.Time
		}{{success, &s.LastSuccessAt}, {failure, &s.LastFailureAt}, {failing, &s.FailingSince}} {
			if f.text == nil {
				continue
			}
			at, err := time.Parse(receivedAtLayout, *f.text)
			if err != nil {
				parseErr = fmt.Errorf("parse phone alert state of %s: %w", s.Channel, err)
				break
			}
			*f.into = &at
		}
		if parseErr != nil {
			bad = append(bad, parseErr)
			out = append(out, PhoneAlertState{Channel: s.Channel, Revision: s.Revision, Unreadable: true})
			continue
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		bad = append(bad, fmt.Errorf("read phone alert state: %w", err))
	}
	return out, errors.Join(bad...)
}

// SavePhoneAlertState writes s as its channel's row, replacing every field
// and raising the revision by one, but only if the stored revision is still
// s.Revision (no row counts as 0). Otherwise it writes nothing and returns
// ErrPhoneAlertStale. It is one statement, so the check and the write cannot
// be split by another process: optimistic concurrency with a row version.
func (p *PhoneAlerts) SavePhoneAlertState(ctx context.Context, s PhoneAlertState) error {
	res, err := p.database.ExecContext(ctx, `
		INSERT INTO phone_alert_state
			(channel, last_success_at, last_failure_at, last_failure_reason, last_failure_status, failing_since, revision)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (channel) DO UPDATE SET
			last_success_at = excluded.last_success_at,
			last_failure_at = excluded.last_failure_at,
			last_failure_reason = excluded.last_failure_reason,
			last_failure_status = excluded.last_failure_status,
			failing_since = excluded.failing_since,
			revision = excluded.revision
		WHERE phone_alert_state.revision = ?`,
		s.Channel, nullableTime(s.LastSuccessAt), nullableTime(s.LastFailureAt),
		nullableString(s.LastFailureReason), intToNullable(s.LastFailureStatus), nullableTime(s.FailingSince),
		s.Revision+1, s.Revision)
	if err != nil {
		return fmt.Errorf("save phone alert state of %s: %w", s.Channel, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("save phone alert state of %s: %w", s.Channel, err)
	}
	if n == 0 {
		return fmt.Errorf("save phone alert state of %s: %w", s.Channel, ErrPhoneAlertStale)
	}
	return nil
}
