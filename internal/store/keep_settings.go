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

	// bad lists the saved rows that did not parse (K4); their period is the
	// default. RunRetention logs them, once per run.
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
// built-in default). A saved row that does not parse gives the default
// (K4). An error is a failed read or a negative value in p; nothing then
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
				if n, ok := parseSavedKeepDays(v); ok {
					period = KeepPeriod{Days: n, Source: KeepSourceSaved}
				} else {
					out.bad = append(out.bad, k.Key)
				}
			}
		}
		*out.slot(k.Kind) = period
	}
	return out, nil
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
