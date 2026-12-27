// Package store: this file is the read and write path for phone_alert_state
// (issue #60, migration 0043): each phone alert channel's last results, kept
// over a restart. internal/phonealert decides what goes in it.
package store

import (
	"context"
	"fmt"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// PhoneAlertState is one row of phone_alert_state. A nil field is not known,
// or, for FailingSince, not failing.
type PhoneAlertState struct {
	Channel           string // "ntfy" or "apprise"
	LastSuccessAt     *time.Time
	LastFailureAt     *time.Time
	LastFailureReason *string // one of internal/phonealert's fixed codes
	LastFailureStatus *int    // nil when the server gave no answer
	FailingSince      *time.Time
}

// PhoneAlerts reads and writes phone_alert_state.
type PhoneAlerts struct{ database *db.DB }

// NewPhoneAlerts returns a PhoneAlerts on database.
func NewPhoneAlerts(database *db.DB) *PhoneAlerts { return &PhoneAlerts{database} }

// LoadPhoneAlertStates returns the row of every channel that has one.
func (p *PhoneAlerts) LoadPhoneAlertStates(ctx context.Context) ([]PhoneAlertState, error) {
	rows, err := p.database.QueryContext(ctx, `
		SELECT channel, last_success_at, last_failure_at, last_failure_reason, last_failure_status, failing_since
		FROM phone_alert_state`)
	if err != nil {
		return nil, fmt.Errorf("query phone alert state: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PhoneAlertState
	for rows.Next() {
		var s PhoneAlertState
		var success, failure, failing *string
		var status *int64
		if err := rows.Scan(&s.Channel, &success, &failure, &s.LastFailureReason, &status, &failing); err != nil {
			return nil, fmt.Errorf("scan phone alert state: %w", err)
		}
		s.LastFailureStatus = nullableInt(status)
		for _, f := range []struct {
			text *string
			into **time.Time
		}{{success, &s.LastSuccessAt}, {failure, &s.LastFailureAt}, {failing, &s.FailingSince}} {
			if f.text == nil {
				continue
			}
			at, err := time.Parse(receivedAtLayout, *f.text)
			if err != nil {
				return nil, fmt.Errorf("parse phone alert state of %s: %w", s.Channel, err)
			}
			*f.into = &at
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read phone alert state: %w", err)
	}
	return out, nil
}

// SavePhoneAlertState writes s as its channel's row, replacing every field.
func (p *PhoneAlerts) SavePhoneAlertState(ctx context.Context, s PhoneAlertState) error {
	_, err := p.database.ExecContext(ctx, `
		INSERT INTO phone_alert_state
			(channel, last_success_at, last_failure_at, last_failure_reason, last_failure_status, failing_since)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (channel) DO UPDATE SET
			last_success_at = excluded.last_success_at,
			last_failure_at = excluded.last_failure_at,
			last_failure_reason = excluded.last_failure_reason,
			last_failure_status = excluded.last_failure_status,
			failing_since = excluded.failing_since`,
		s.Channel, nullableTime(s.LastSuccessAt), nullableTime(s.LastFailureAt),
		nullableString(s.LastFailureReason), intToNullable(s.LastFailureStatus), nullableTime(s.FailingSince))
	if err != nil {
		return fmt.Errorf("save phone alert state of %s: %w", s.Channel, err)
	}
	return nil
}
