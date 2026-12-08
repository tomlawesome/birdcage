package store

// Issue #49, the keep-for screen (K1-K5). Standard pattern: layered
// configuration, the host's environment over a stored value over the
// built-in default (the Grafana and GitLab order), with the stored value
// read on every use so a save needs no restart. ResolveKeep is the one place
// the period in force is worked out; RunRetention and the API both call it.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// KeepSource says where a keep period in force came from.
type KeepSource string

const (
	KeepSourceHost    KeepSource = "host"
	KeepSourceSaved   KeepSource = "saved"
	KeepSourceDefault KeepSource = "default"
)

// KeepPeriod is one period in force: whole days, 0 = kept for good.
type KeepPeriod struct {
	Days   int
	Source KeepSource
}

// KeepInForce is the three periods in force at one moment.
type KeepInForce struct {
	Alerts, Mail, History KeepPeriod

	// bad lists the saved rows that did not parse; their period counts as
	// kept for good (fail closed). RunRetention logs them, once per run.
	bad []SettingKey
}

// KeepKind is one of the three periods: its name in the API and audit rows
// (RetentionKind*), its settings row, and the host variable that overrides it.
type KeepKind struct {
	Kind     string
	Key      SettingKey
	Variable string
}

var keepKinds = []KeepKind{
	{RetentionKindAlerts, SettingAlertsKeepDays, settingAlertsKeepDays},
	{RetentionKindMail, SettingMailKeepDays, settingMailKeepDays},
	{RetentionKindHistory, SettingHistoryKeepDays, settingHistoryKeepDays},
}

// KeepKinds returns the three periods in display order (alerts, mail,
// history). The slice is a copy.
func KeepKinds() []KeepKind { return append([]KeepKind(nil), keepKinds...) }

// KeepKindByName finds a period by its name ("alerts", "mail", "history").
func KeepKindByName(kind string) (KeepKind, bool) {
	for _, k := range keepKinds {
		if k.Kind == kind {
			return k, true
		}
	}
	return KeepKind{}, false
}

// Period returns the period in force for kind (one of KeepKinds' names).
func (k KeepInForce) Period(kind string) KeepPeriod {
	switch kind {
	case RetentionKindAlerts:
		return k.Alerts
	case RetentionKindMail:
		return k.Mail
	default:
		return k.History
	}
}

func (k *KeepInForce) slot(kind string) *KeepPeriod {
	switch kind {
	case RetentionKindAlerts:
		return &k.Alerts
	case RetentionKindMail:
		return &k.Mail
	default:
		return &k.History
	}
}

// fromPolicy is the policy's value for kind and whether the host set it.
func (p RetentionPolicy) fromPolicy(kind string) (days int, host bool) {
	switch kind {
	case RetentionKindAlerts:
		return p.AlertsDays, p.AlertsFromHost
	case RetentionKindMail:
		return p.MailDays, p.MailFromHost
	default:
		return p.HistoryDays, p.HistoryFromHost
	}
}

// ResolveKeep works out each period in force (K1): the host's value when
// p says the host set it, else a saved settings row, else p's value (the
// built-in default). A saved row that does not parse counts as kept for
// good, source saved: when the value that authorises deletion cannot be
// read, nothing is deleted by age (fail closed). An error is a failed read or a negative value in p; nothing then
// counts as in force.
func ResolveKeep(ctx context.Context, conn db.Conn, p RetentionPolicy) (KeepInForce, error) {
	var out KeepInForce
	for _, k := range keepKinds {
		raw, host := p.fromPolicy(k.Kind)
		days, err := effectiveKeepDays(raw)
		if err != nil {
			return KeepInForce{}, fmt.Errorf("%s: %w", k.Kind, err)
		}
		period := KeepPeriod{Days: days, Source: KeepSourceDefault}
		if host {
			period.Source = KeepSourceHost
		} else {
			var v string
			err := conn.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, string(k.Key)).Scan(&v)
			switch {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return KeepInForce{}, fmt.Errorf("read setting %s: %w", k.Key, err)
			default:
				var bad bool
				period, bad = savedKeepPeriod(v)
				if bad {
					out.bad = append(out.bad, k.Key)
				}
			}
		}
		*out.slot(k.Kind) = period
	}
	return out, nil
}

// savedKeepPeriod is the period a settings row gives. A row that does not
// parse counts as kept for good (fail closed): bad is true.
func savedKeepPeriod(v string) (p KeepPeriod, bad bool) {
	if n, ok := parseSavedKeepDays(v); ok {
		return KeepPeriod{Days: n, Source: KeepSourceSaved}, false
	}
	return KeepPeriod{Days: 0, Source: KeepSourceSaved}, true
}

// parseSavedKeepDays reads a saved keep period: "0", or digits with no
// leading zero, at most MaxKeepDays.
func parseSavedKeepDays(v string) (int, bool) {
	if v == "" || len(v) > 6 || (len(v) > 1 && v[0] == '0') {
		return 0, false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(v)
	if err != nil || n > MaxKeepDays {
		return 0, false
	}
	return n, true
}

// ErrKeepChanged is SaveKeepDays' refusal when the period in force is no
// longer the one the save was made from (#49 K14).
var ErrKeepChanged = errors.New("store: the keep period in force has changed")

// ErrKeepSetOnHost is SaveKeepDays' refusal for a period the host sets (K9).
var ErrKeepSetOnHost = errors.New("store: the keep period is set on the host")

// SaveKeepDays saves days for kind if, and only if, the period in force is
// still from (K14: optimistic concurrency, compare-and-set). The read and the
// write are one conditional statement on the row as read -- UPDATE ... WHERE
// value = <as read>, or INSERT ... ON CONFLICT DO NOTHING when there was no
// row -- so a save that lands between them affects no row and is refused
// with ErrKeepChanged on either engine. Run it in the transaction that also
// writes the audit row. It returns the period that was in force (= from).
func SaveKeepDays(ctx context.Context, conn db.Conn, p RetentionPolicy, kind KeepKind, from, days int, now time.Time) (KeepPeriod, error) {
	if err := validateSettingKeepDays(strconv.Itoa(days)); err != nil {
		return KeepPeriod{}, fmt.Errorf("%w: %s: %s", ErrSettingInvalidValue, kind.Key, err)
	}
	raw, host := p.fromPolicy(kind.Kind)
	if host {
		return KeepPeriod{}, ErrKeepSetOnHost
	}
	def, err := effectiveKeepDays(raw)
	if err != nil {
		return KeepPeriod{}, fmt.Errorf("%s: %w", kind.Kind, err)
	}
	var stored string
	exists := true
	err = conn.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, string(kind.Key)).Scan(&stored)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		exists = false
	case err != nil:
		return KeepPeriod{}, fmt.Errorf("read setting %s: %w", kind.Key, err)
	}
	old := KeepPeriod{Days: def, Source: KeepSourceDefault}
	if exists {
		// Same reading as ResolveKeep, so a damaged row (in force: kept for
		// good) can be repaired by a save made from 0.
		old, _ = savedKeepPeriod(stored)
	}
	if old.Days != from {
		return old, ErrKeepChanged
	}
	at := now.UTC().Format(receivedAtLayout)
	var res sql.Result
	if exists {
		res, err = conn.ExecContext(ctx, `UPDATE settings SET value = ?, updated_at = ? WHERE key = ? AND value = ?`,
			strconv.Itoa(days), at, string(kind.Key), stored)
	} else {
		res, err = conn.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?) ON CONFLICT (key) DO NOTHING`,
			string(kind.Key), strconv.Itoa(days), at)
	}
	if err != nil {
		return old, fmt.Errorf("save setting %s: %w", kind.Key, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return old, fmt.Errorf("count saved setting %s: %w", kind.Key, err)
	}
	if n != 1 {
		return old, ErrKeepChanged
	}
	return old, nil
}
