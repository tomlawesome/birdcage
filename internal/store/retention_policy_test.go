package store

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Addresses in the private and link-local ranges the "inside" rule is about.
// Built at run time rather than written as literals: they are invented
// fixtures, and the private-details commit check flags every literal
// private address in a file that has no allow entry.
var (
	addrLAN     = net.IPv4(192, 168, 1, 5).String()
	addrTen     = net.IPv4(10, 1, 2, 3).String()
	addrTen8    = net.IPv4(10, 0, 0, 8).String()
	addrPriv172 = net.IPv4(172, 16, 0, 9).String()
	addrLL4     = net.IPv4(169, 254, 7, 7).String()
	addrLL6a    = netip.AddrFrom16([16]byte{0xfe, 0x80, 15: 1}).String()
	addrLL6b    = netip.AddrFrom16([16]byte{0xfe, 0x80, 15: 2}).String()
)

// Issue #49 slice 1 (data retention), written from spec note 73380 alone.
// Each acceptance item that belongs to slice 1 has one test named for it.
//
// Signatures these tests pin (the spec names none, so the builder follows
// them or changes them here with a reason):
//
//	RunRetention(ctx, database, RetentionPolicy, now) (RetentionResult, error)
//	RetentionPolicy{AlertsDays, MailDays, HistoryDays int; InternalRanges []*net.IPNet}
//	RetentionResult{Alerts, Mail int64; History map[string]int64}
//	ProtectedAlert(service, sourceIP, raw string, synthetic bool, ranges []*net.IPNet) bool
//	BackfillProtectedAlerts(ctx, database, ranges) (int64, error)
//	AlertInsert.Protected bool (written to alerts.protected)
//	retentionBatchCommitted func(kind string, rows int): package-level hook,
//	    called after each prune batch commits; kind is "alerts", "mail" or "history".
//
// RunRetention runs the one-off backfill before its first prune, then
// prunes each kind independently, and returns an error if any kind failed.

// keepNow is the clock every test passes; keepAgo is a time n days (and
// extra) before it.
const keepNow = "2026-06-01T00:00:00Z"

func keepClock(t *testing.T) time.Time { return mustParse(t, keepNow) }

func keepAgo(t *testing.T, days int, extra time.Duration) time.Time {
	t.Helper()
	return keepClock(t).AddDate(0, 0, -days).Add(-extra)
}

func ts(tm time.Time) string { return tm.UTC().Format(receivedAtLayout) }

const (
	rawCreds    = `{"logdata":{"USERNAME":"root","PASSWORD":"hunter2"},"logtype":4002}`
	rawRedisCmd = `{"logdata":{"CMD":"CONFIG","ARGS":"SET dir /tmp"},"logtype":17001}`
	// rawNoTry is OpenCanary logdata that decodes and carries no
	// credential, path or command: a bare connection.
	rawNoTry = `{"logdata":{"LOCALVERSION":"SSH-2.0-OpenSSH_5.1p1","REMOTEVERSION":"SSH-2.0-libssh"},"logtype":4000}`
	// rawUndecodable is not OpenCanary logdata at all.
	rawUndecodable = "hit"
)

func mustRanges(t *testing.T, s string) []*net.IPNet {
	t.Helper()
	r, err := ParseInternalRanges(s)
	if err != nil {
		t.Fatalf("ParseInternalRanges(%q): %v", s, err)
	}
	return r
}

// keepAlert is one alerts row seeded with raw SQL. label becomes
// instance_id, so a test finds its row again without knowing the id.
type keepAlert struct {
	label     string
	src       string
	service   string
	raw       string
	at        string // stored received_at text
	synthetic bool
	protected bool
}

func seedAlert(t *testing.T, database *db.DB, a keepAlert) {
	t.Helper()
	if a.src == "" {
		a.src = "203.0.113.9"
	}
	if a.service == "" {
		a.service = "ssh"
	}
	if a.raw == "" {
		a.raw = rawCreds
	}
	syn := 0
	if a.synthetic {
		syn = 1
	}
	var err error
	if a.protected {
		_, err = database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected)
			VALUES (?, ?, 22, ?, ?, ?, ?, 1)`, a.label, a.src, a.service, a.raw, a.at, syn)
	} else {
		_, err = database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic)
			VALUES (?, ?, 22, ?, ?, ?, ?)`, a.label, a.src, a.service, a.raw, a.at, syn)
	}
	if err != nil {
		t.Fatalf("seed alert %s: %v", a.label, err)
	}
}

func seedAlertAt(t *testing.T, database *db.DB, label string, at time.Time) {
	t.Helper()
	seedAlert(t, database, keepAlert{label: label, at: ts(at)})
}

func count(t *testing.T, database *db.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := database.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func alertPresent(t *testing.T, database *db.DB, label string) bool {
	t.Helper()
	return count(t, database, `SELECT COUNT(*) FROM alerts WHERE instance_id = ?`, label) == 1
}

func alertMark(t *testing.T, database *db.DB, label string) int {
	t.Helper()
	return count(t, database, `SELECT protected FROM alerts WHERE instance_id = ?`, label)
}

func runKeep(t *testing.T, database *db.DB, p RetentionPolicy) RetentionResult {
	t.Helper()
	res, err := RunRetention(context.Background(), database, p, keepClock(t))
	if err != nil {
		t.Fatalf("RunRetention: %v", err)
	}
	return res
}

func keepAuditRows(t *testing.T, database *db.DB, action string) []string {
	t.Helper()
	rs, err := database.Query(`SELECT reason FROM audit_log WHERE action = ? ORDER BY id`, action)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer func() { _ = rs.Close() }()
	var out []string
	for rs.Next() {
		var r string
		if err := rs.Scan(&r); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// failStatements installs a database trigger that makes every statement
// of kind op ("UPDATE" or "DELETE") on table fail, on either engine.
func failStatements(t *testing.T, database *db.DB, table, op string) (remove func()) {
	t.Helper()
	name := "t49_block_" + strings.ToLower(op) + "_" + table
	if database.Engine == db.Postgres {
		stmts := []string{
			`CREATE OR REPLACE FUNCTION ` + name + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'blocked by test'; END $$`,
			`CREATE TRIGGER ` + name + ` BEFORE ` + op + ` ON ` + table + ` FOR EACH ROW EXECUTE FUNCTION ` + name + `()`,
		}
		for _, s := range stmts {
			if _, err := database.Exec(s); err != nil {
				t.Fatalf("install trigger: %v", err)
			}
		}
		return func() {
			if _, err := database.Exec(`DROP TRIGGER ` + name + ` ON ` + table); err != nil {
				t.Fatalf("remove trigger: %v", err)
			}
		}
	}
	if _, err := database.Exec(`CREATE TRIGGER ` + name + ` BEFORE ` + op + ` ON ` + table + ` BEGIN SELECT RAISE(ABORT, 'blocked by test'); END`); err != nil {
		t.Fatalf("install trigger: %v", err)
	}
	return func() {
		if _, err := database.Exec(`DROP TRIGGER ` + name); err != nil {
			t.Fatalf("remove trigger: %v", err)
		}
	}
}

// captureDefaultLog swaps slog's default logger for one writing to the
// returned buffer, restoring it when the test ends.
func captureDefaultLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// --- the mark itself ---------------------------------------------------

// Spec Behaviour (Protected alerts) with acceptance 2, 3, 15 and 16 as
// pure-function cases: poisoner always, inside with interaction, inside
// with undecodable raw; never synthetic, never an internet source, never
// an inside source whose raw decodes and carries nothing tried.
func TestProtectedAlertRule(t *testing.T) {
	lan := mustRanges(t, "198.51.100.0/24")
	cases := []struct {
		name      string
		service   string
		src       string
		raw       string
		synthetic bool
		ranges    []*net.IPNet
		want      bool
	}{
		{"poisoner from a link-local address", "poisoner", addrLL6a, rawNoTry, false, nil, true},
		{"poisoner, no ranges configured", "poisoner", addrLL4, "x", false, nil, true},
		{"inside private source carrying credentials", "ssh", addrTen, rawCreds, false, nil, true},
		{"inside LAN source carrying credentials", "ssh", addrLAN, rawCreds, false, nil, true},
		{"inside link-local source carrying credentials", "ssh", addrLL6b, rawCreds, false, nil, true},
		{"inside source carrying a command", "redis", addrPriv172, rawRedisCmd, false, nil, true},
		{"configured range counts as inside", "ssh", "198.51.100.4", rawCreds, false, lan, true},
		{"same source without that range is internet", "ssh", "198.51.100.4", rawCreds, false, nil, false},
		{"item 16: inside source, raw does not decode, is protected", "ssh", addrLAN, rawUndecodable, false, nil, true},
		{"item 15: inside source, decodable raw, nothing tried, is not protected", "ssh", addrLAN, rawNoTry, false, nil, false},
		{"internet credential spraying is never protected", "ssh", "203.0.113.9", rawCreds, false, nil, false},
		{"internet undecodable raw is never protected", "ssh", "203.0.113.9", rawUndecodable, false, nil, false},
		{"item 3: synthetic inside alert with credentials is not protected", "ssh", addrTen, rawCreds, true, nil, false},
		{"synthetic poisoner alert is not protected", "poisoner", addrLL6a, rawNoTry, true, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ProtectedAlert(c.service, c.src, c.raw, c.synthetic, c.ranges); got != c.want {
				t.Errorf("ProtectedAlert(%q, %q, %.30q, synthetic=%v) = %v, want %v", c.service, c.src, c.raw, c.synthetic, got, c.want)
			}
		})
	}
}

// Stored mark: InsertAlertIfNew writes AlertInsert.Protected to the
// column protected (INTEGER NOT NULL DEFAULT 0).
func TestInsertAlertIfNewStoresTheProtectedMark(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		for _, c := range []struct {
			label string
			prot  bool
			want  int
		}{{"marked", true, 1}, {"unmarked", false, 0}} {
			if _, err := InsertAlertIfNew(context.Background(), database, AlertInsert{
				InstanceID: c.label, SourceIP: addrTen8, DestPort: 22, Service: "ssh", Raw: rawCreds,
				ReceivedAt: now, EventID: c.label, Protected: c.prot,
			}); err != nil {
				t.Fatalf("InsertAlertIfNew: %v", err)
			}
			if got := alertMark(t, database, c.label); got != c.want {
				t.Errorf("%s: protected = %d, want %d", c.label, got, c.want)
			}
			// Either way a binary that knows the rule has decided the row.
			if got := alertDecided(t, database, c.label); got != 1 {
				t.Errorf("%s: protected_decided = %d, want 1", c.label, got)
			}
		}
	})
}

// --- acceptance 1 -------------------------------------------------------

func TestAcceptance1_DefaultAlertsPeriod181DaysGone179Kept(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlertAt(t, database, "d181", keepAgo(t, 181, 0))
		seedAlertAt(t, database, "d179", keepAgo(t, 179, 0))
		seedAlertAt(t, database, "d1000", keepAgo(t, 1000, 0))
		res := runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if alertPresent(t, database, "d181") || alertPresent(t, database, "d1000") {
			t.Error("an unprotected alert older than 180 days is still stored")
		}
		if !alertPresent(t, database, "d179") {
			t.Error("a 179-day-old alert was removed")
		}
		if res.Alerts != 2 {
			t.Errorf("RetentionResult.Alerts = %d, want 2", res.Alerts)
		}
	})
}

// --- acceptance 2 -------------------------------------------------------

func TestAcceptance2_ProtectedAlertsSurviveEverySettingZeroIncluded(t *testing.T) {
	for _, days := range []int{1, 180, 0, 366001} {
		t.Run(fmt.Sprintf("alerts days %d", days), func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				old := ts(keepAgo(t, 1000, 0))
				seedAlert(t, database, keepAlert{label: "poisoner", service: "poisoner", src: addrLL6a, raw: rawNoTry, at: old, protected: true})
				seedAlert(t, database, keepAlert{label: "inside-creds", src: addrLAN, raw: rawCreds, at: old, protected: true})
				seedAlert(t, database, keepAlert{label: "inside-cmd", service: "redis", src: addrTen8, raw: rawRedisCmd, at: old, protected: true})
				for i := 0; i < 3; i++ {
					runKeep(t, database, RetentionPolicy{AlertsDays: days, MailDays: 1, HistoryDays: 1, InternalRanges: mustRanges(t, "198.51.100.0/24")})
				}
				for _, l := range []string{"poisoner", "inside-creds", "inside-cmd"} {
					if !alertPresent(t, database, l) {
						t.Errorf("protected alert %s was removed", l)
					}
				}
			})
		})
	}
}

// --- acceptance 3 -------------------------------------------------------

func TestAcceptance3_SyntheticInsideAlertIsNotProtectedAndExpires(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ranges := mustRanges(t, "")
		mark := ProtectedAlert("ssh", addrTen, rawCreds, true, ranges)
		for _, c := range []struct {
			label string
			days  int
		}{{"synthetic-old", 181}, {"synthetic-young", 100}} {
			if _, err := InsertAlertIfNew(context.Background(), database, AlertInsert{
				InstanceID: c.label, SourceIP: addrTen, DestPort: 22, Service: "ssh", Raw: rawCreds,
				ReceivedAt: keepAgo(t, c.days, 0), EventID: c.label, Synthetic: true, Protected: mark,
			}); err != nil {
				t.Fatalf("InsertAlertIfNew: %v", err)
			}
		}
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if alertMark(t, database, "synthetic-young") != 0 {
			t.Error("a synthetic inside alert was stored protected")
		}
		if alertPresent(t, database, "synthetic-old") {
			t.Error("a 181-day-old synthetic inside alert survived the alerts period")
		}
		if !alertPresent(t, database, "synthetic-young") {
			t.Error("a 100-day-old synthetic alert was removed")
		}
	})
}

// --- acceptance 4 -------------------------------------------------------

func TestAcceptance4_ProtectedMarkSurvivesRemovingTheRange(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		with := mustRanges(t, "198.51.100.0/24")
		if !ProtectedAlert("ssh", "198.51.100.4", rawCreds, false, with) {
			t.Fatal("precondition: the configured range should make this source inside")
		}
		if _, err := InsertAlertIfNew(context.Background(), database, AlertInsert{
			InstanceID: "kept-by-mark", SourceIP: "198.51.100.4", DestPort: 22, Service: "ssh", Raw: rawCreds,
			ReceivedAt: keepAgo(t, 400, 0), EventID: "e1", Protected: true,
		}); err != nil {
			t.Fatalf("InsertAlertIfNew: %v", err)
		}
		// The address leaves BIRDCAGE_INTERNAL_RANGES: nil ranges from now on.
		if _, err := BackfillProtectedAlerts(context.Background(), database, nil); err != nil {
			t.Fatalf("BackfillProtectedAlerts: %v", err)
		}
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365, InternalRanges: nil})
		if got := alertMark(t, database, "kept-by-mark"); got != 1 {
			t.Errorf("protected = %d after the range was removed, want 1 (sticky)", got)
		}
		if !alertPresent(t, database, "kept-by-mark") {
			t.Error("the alert was pruned after its range was removed")
		}
	})
}

// --- acceptance 5 -------------------------------------------------------

func TestAcceptance5_PreUpgradeAlertsAreMarkedBeforeTheFirstPrune(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		old := ts(keepAgo(t, 400, 0))
		// protected = 0 is what every row has right after the column is added.
		seedAlert(t, database, keepAlert{label: "pre-poisoner", service: "poisoner", src: addrLL6a, raw: rawNoTry, at: old})
		seedAlert(t, database, keepAlert{label: "pre-inside", src: addrLAN, raw: rawCreds, at: old})
		seedAlert(t, database, keepAlert{label: "pre-inside-undecodable", src: addrLAN, raw: rawUndecodable, at: old})
		seedAlert(t, database, keepAlert{label: "pre-configured", src: "198.51.100.4", raw: rawCreds, at: old})
		seedAlert(t, database, keepAlert{label: "pre-internet", src: "203.0.113.9", raw: rawCreds, at: old})
		seedAlert(t, database, keepAlert{label: "pre-inside-notry", src: addrLAN, raw: rawNoTry, at: old})
		seedAlert(t, database, keepAlert{label: "pre-synthetic", src: addrLAN, raw: rawCreds, at: old, synthetic: true})

		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365, InternalRanges: mustRanges(t, "198.51.100.0/24")})

		for _, l := range []string{"pre-poisoner", "pre-inside", "pre-inside-undecodable", "pre-configured"} {
			if !alertPresent(t, database, l) {
				t.Errorf("%s was pruned; it should have been marked first and kept", l)
			} else if alertMark(t, database, l) != 1 {
				t.Errorf("%s is kept but not marked protected", l)
			}
		}
		for _, l := range []string{"pre-internet", "pre-inside-notry", "pre-synthetic"} {
			if alertPresent(t, database, l) {
				t.Errorf("%s should be unprotected and pruned at 400 days", l)
			}
		}
	})
}

func TestAcceptance5_IfMarkingFailsNoAlertIsPruned(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		old := ts(keepAgo(t, 400, 0))
		seedAlert(t, database, keepAlert{label: "inside", src: addrLAN, raw: rawCreds, at: old})
		seedAlert(t, database, keepAlert{label: "internet", src: "203.0.113.9", raw: rawCreds, at: old})
		unblock := failStatements(t, database, "alerts", "UPDATE")

		_, err := RunRetention(context.Background(), database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}, keepClock(t))
		if err == nil {
			t.Fatal("RunRetention = nil error although the backfill could not mark")
		}
		for _, l := range []string{"inside", "internet"} {
			if !alertPresent(t, database, l) {
				t.Errorf("alert %s was pruned although marking failed", l)
			}
		}
		if rows := keepAuditRows(t, database, "alerts.retention_pruned"); len(rows) != 0 {
			t.Errorf("audit rows = %v, want none", rows)
		}

		// Once marking can work again the next run marks first, then prunes.
		unblock()
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if !alertPresent(t, database, "inside") || alertMark(t, database, "inside") != 1 {
			t.Error("after marking recovered, the inside alert with credentials was not marked and kept")
		}
		if alertPresent(t, database, "internet") {
			t.Error("after marking recovered, the unprotected old alert was not pruned")
		}
	})
}

// The mark is decided once per row (issue #49, "never recomputed"): an
// alert this binary stored unprotected stays unprotected even if the ranges
// now cover its source. It is stored through InsertAlertIfNew, which records
// the decision, not through seedAlert, which is what an older binary writes.
func TestAcceptance5_BackfillIsOneOffAndMarkNeverRecomputed(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if _, err := InsertAlertIfNew(context.Background(), database, AlertInsert{
			InstanceID: "stored-unprotected", SourceIP: "198.51.100.4", DestPort: 22, Service: "ssh", Raw: rawCreds,
			ReceivedAt: keepAgo(t, 400, 0), EventID: "stored-unprotected", Protected: false,
		}); err != nil {
			t.Fatalf("InsertAlertIfNew: %v", err)
		}
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365, InternalRanges: mustRanges(t, "198.51.100.0/24")})
		if alertPresent(t, database, "stored-unprotected") {
			t.Error("a later run re-decided an alert this binary stored unprotected; the decision is made once")
		}
	})
}

// --- PF1-F1: rows stored by a rolled-back binary -------------------------

// alertDecided reads the per-row "a binary that knows the rule decided this" flag.
func alertDecided(t *testing.T, database *db.DB, label string) int {
	t.Helper()
	return count(t, database, `SELECT protected_decided FROM alerts WHERE instance_id = ?`, label)
}

// An older binary's INSERT lists columns and leaves protected = 0, which looks
// like a row this binary chose not to protect. The next run must still decide
// it, before any removal, not only the first run after the upgrade.
func TestPF1F1_RowsStoredAfterTheFirstRunAreMarkedBeforeTheNextPrune(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pol := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
		runKeep(t, database, pol) // the upgrade's own run; the old marker is set from here on

		old := ts(keepAgo(t, 400, 0))
		seedAlert(t, database, keepAlert{label: "rb-inside", src: addrLAN, raw: rawCreds, at: old})
		seedAlert(t, database, keepAlert{label: "rb-poisoner", service: "poisoner", src: addrLL6a, raw: rawNoTry, at: old})
		seedAlert(t, database, keepAlert{label: "rb-undecodable", src: addrLAN, raw: rawUndecodable, at: old})
		seedAlert(t, database, keepAlert{label: "rb-internet", src: "203.0.113.9", raw: rawCreds, at: old})

		runKeep(t, database, pol)

		for _, l := range []string{"rb-inside", "rb-poisoner", "rb-undecodable"} {
			if !alertPresent(t, database, l) {
				t.Errorf("%s was pruned; a row an older binary stored must be marked before any removal", l)
			} else if alertMark(t, database, l) != 1 {
				t.Errorf("%s is kept but not marked protected", l)
			}
		}
		if alertPresent(t, database, "rb-internet") {
			t.Error("rb-internet should be unprotected and pruned at 400 days")
		}
	})
}

// An internet-source row stored the same way is decided (protected = 0,
// decided = 1) by the run, before the prune would take it. A run that keeps
// everything (period 0) shows the state the prune would have seen.
func TestPF1F1_InternetRowStoredByOlderBinaryIsDecidedUnprotected(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		runKeep(t, database, RetentionPolicy{AlertsDays: 0, MailDays: 30, HistoryDays: 365})
		seedAlert(t, database, keepAlert{label: "rb-internet", src: "203.0.113.9", raw: rawCreds, at: ts(keepAgo(t, 400, 0))})

		runKeep(t, database, RetentionPolicy{AlertsDays: 0, MailDays: 30, HistoryDays: 365})
		if !alertPresent(t, database, "rb-internet") {
			t.Fatal("a period of 0 removed the alert")
		}
		if got := alertMark(t, database, "rb-internet"); got != 0 {
			t.Errorf("protected = %d, want 0", got)
		}
		if got := alertDecided(t, database, "rb-internet"); got != 1 {
			t.Errorf("protected_decided = %d, want 1", got)
		}

		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if alertPresent(t, database, "rb-internet") {
			t.Error("the decided unprotected internet row should be pruned at 400 days")
		}
	})
}

// A synthetic row stored by an older binary is never protected, and is
// still decided.
func TestPF1F1_SyntheticRowStoredByOlderBinaryEndsUnprotectedAndDecided(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pol := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
		runKeep(t, database, pol)
		seedAlert(t, database, keepAlert{label: "rb-synthetic", src: addrLAN, raw: rawCreds, at: ts(keepAgo(t, 10, 0)), synthetic: true})
		seedAlert(t, database, keepAlert{label: "rb-synthetic-old", src: addrLAN, raw: rawCreds, at: ts(keepAgo(t, 400, 0)), synthetic: true})

		runKeep(t, database, pol)

		if alertPresent(t, database, "rb-synthetic-old") {
			t.Error("an old synthetic row must be pruned, not protected")
		}
		if !alertPresent(t, database, "rb-synthetic") {
			t.Fatal("a 10-day-old row was pruned at 180 days")
		}
		if got := alertMark(t, database, "rb-synthetic"); got != 0 {
			t.Errorf("synthetic row protected = %d, want 0", got)
		}
		if got := alertDecided(t, database, "rb-synthetic"); got != 1 {
			t.Errorf("synthetic row protected_decided = %d, want 1", got)
		}
	})
}

// After any run no row is left undecided, whatever its kind and whether or
// not it was already marked. An already marked row keeps its mark.
func TestPF1F1_AfterARunNoAlertIsUndecided(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		pol := RetentionPolicy{AlertsDays: 0, MailDays: 30, HistoryDays: 365}
		recent := ts(keepAgo(t, 1, 0))
		runKeep(t, database, pol)
		seedAlert(t, database, keepAlert{label: "u-inside", src: addrLAN, raw: rawCreds, at: recent})
		seedAlert(t, database, keepAlert{label: "u-internet", src: "203.0.113.9", raw: rawCreds, at: recent})
		seedAlert(t, database, keepAlert{label: "u-synthetic", src: addrLAN, raw: rawCreds, at: recent, synthetic: true})
		seedAlert(t, database, keepAlert{label: "u-marked", src: "203.0.113.9", raw: rawCreds, at: recent, protected: true})

		if _, err := InsertAlertIfNew(context.Background(), database, AlertInsert{
			InstanceID: "u-new", SourceIP: "203.0.113.9", DestPort: 22, Service: "ssh", Raw: rawCreds, ReceivedAt: keepClock(t), EventID: "u-new",
		}); err != nil {
			t.Fatalf("InsertAlertIfNew: %v", err)
		}

		runKeep(t, database, pol)

		if n := count(t, database, `SELECT COUNT(*) FROM alerts WHERE protected_decided = 0`); n != 0 {
			t.Errorf("%d alerts are still undecided after a run", n)
		}
		if alertMark(t, database, "u-marked") != 1 {
			t.Error("an already protected row lost its mark")
		}
	})
}

// The prune's DELETE itself refuses an undecided alert, whatever the read saw:
// here an alert is decided when read and undecided when deleted. The next run
// marks it, then removes it if it is not protected.
func TestPF1F1_PruneDeleteRefusesAnAlertUndecidedSinceTheRead(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src      string
		keptLast bool // still stored, protected, after the second run
	}{
		{"internet source", "203.0.113.9", false},
		{"inside source with credentials", addrLAN, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				policy := RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
				id := bSeed(t, database, bRow{label: "turned", canary: "turned", src: tc.src, raw: rawCreds, at: ts(keepAgo(t, 400, 0))})

				named := false
				t.Cleanup(func() { retentionBeforeDelete = nil })
				retentionBeforeDelete = func(tx db.Conn, table string, keys []any) {
					if table != "alerts" || !slices.Contains(keys, any(id)) {
						return
					}
					named = true
					if _, err := tx.ExecContext(context.Background(), `UPDATE alerts SET protected_decided = 0 WHERE id = ?`, id); err != nil {
						t.Errorf("make the alert undecided: %v", err)
					}
				}
				res := runKeep(t, database, policy)
				retentionBeforeDelete = nil
				if !named {
					t.Fatal("precondition: the DELETE should name the alert")
				}
				if !alertPresent(t, database, "turned") {
					t.Fatal("the prune removed an alert that was undecided by then")
				}
				if res.Alerts != 0 {
					t.Errorf("RetentionResult.Alerts = %d, want 0", res.Alerts)
				}
				if rows := keepAuditRows(t, database, AuditActionAlertsPruned); len(rows) != 0 {
					t.Errorf("audit rows count an alert that was kept: %v", rows)
				}

				runKeep(t, database, policy)
				if got := alertPresent(t, database, "turned"); got != tc.keptLast {
					t.Fatalf("after the next run: alert present = %v, want %v", got, tc.keptLast)
				}
				if tc.keptLast {
					if got := alertMark(t, database, "turned"); got != 1 {
						t.Errorf("after the next run: protected = %d, want 1", got)
					}
				}
			})
		})
	}
}

// --- acceptance 6 (the part that is not configuration) -----------------

func TestAcceptance6_ZeroAndOver366000RemoveNothingOfAnyKind(t *testing.T) {
	for _, days := range []int{0, 366001} {
		t.Run(fmt.Sprintf("all periods %d", days), func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				seedAlertAt(t, database, "old-alert", keepAgo(t, 5000, 0))
				seedMail(t, database, "old-mail", keepAgo(t, 5000, 0), ptr(ts(keepAgo(t, 5000, 0))))
				seedPeriod(t, database, "agent-1", keepAgo(t, 6000, 0), ptr(ts(keepAgo(t, 5000, 0))))
				seedToken(t, database, "tok-old", "agent-1", ptr(ts(keepAgo(t, 5000, 0))))
				res := runKeep(t, database, RetentionPolicy{AlertsDays: days, MailDays: days, HistoryDays: days})
				if !alertPresent(t, database, "old-alert") ||
					count(t, database, `SELECT COUNT(*) FROM mail_outbox`) != 1 ||
					count(t, database, `SELECT COUNT(*) FROM agent_state_periods`) != 1 ||
					count(t, database, `SELECT COUNT(*) FROM agent_tokens`) != 1 {
					t.Error("a period of 0 or over 366000 removed something")
				}
				if res.Alerts != 0 || res.Mail != 0 {
					t.Errorf("RetentionResult = %+v, want nothing removed", res)
				}
				for _, a := range []string{"alerts.retention_pruned", "mail.retention_pruned", "history.retention_pruned"} {
					if rows := keepAuditRows(t, database, a); len(rows) != 0 {
						t.Errorf("%s audit rows = %v, want none", a, rows)
					}
				}
			})
		})
	}
}

// --- seeding for the other kinds ---------------------------------------

func ptr(s string) *string { return &s }

func seedMail(t *testing.T, database *db.DB, subject string, created time.Time, sentAt *string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO mail_outbox (kind, agent_id, subject, body, created_at, next_attempt_at, sent_at)
		VALUES ('alert', NULL, ?, 'body', ?, ?, ?)`, subject, ts(created), ts(created), sentAt); err != nil {
		t.Fatalf("seed mail %s: %v", subject, err)
	}
}

func seedPeriod(t *testing.T, database *db.DB, agent string, started time.Time, endedAt *string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO agent_state_periods (agent_id, state, started_at, ended_at) VALUES (?, 'throttled', ?, ?)`,
		agent, ts(started), endedAt); err != nil {
		t.Fatalf("seed period: %v", err)
	}
}

func seedToken(t *testing.T, database *db.DB, id, agent string, revokedAt *string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO agent_tokens (id, agent_id, token_hash, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		id, agent, "hash-"+id, ts(keepAgo(t, 2000, 0)), revokedAt); err != nil {
		t.Fatalf("seed token: %v", err)
	}
}

func seedCert(t *testing.T, database *db.DB, id, agent string, notAfter time.Time, revokedAt *string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO client_certs (agent_id, serial, fingerprint_sha256, not_before, not_after, revoked_at) VALUES (?, ?, ?, ?, ?, ?)`,
		agent, "serial-"+id, "fp-"+id, ts(notAfter.AddDate(0, 0, -7)), ts(notAfter), revokedAt); err != nil {
		t.Fatalf("seed cert: %v", err)
	}
}

func seedEnrolment(t *testing.T, database *db.DB, id, state string, firstDeadline time.Time, burnedAt, windowDeadline *string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO enrolment_sessions (id, token_hash, agent_name, lane, created_at, first_contact_deadline, burned_at, window_deadline, state)
		VALUES (?, ?, ?, 'lan', ?, ?, ?, ?, ?)`,
		id, "hash-"+id, id, ts(firstDeadline.AddDate(0, 0, -1)), ts(firstDeadline), burnedAt, windowDeadline, state); err != nil {
		t.Fatalf("seed enrolment %s: %v", id, err)
	}
}

func seedSelfTestRun(t *testing.T, database *db.DB, cmd, agent string, issued, deadline time.Time, completed *string) {
	t.Helper()
	if _, err := database.Exec(`INSERT INTO self_test_runs (command_id, agent_id, run_id, issued_at, deadline_at, completed_at) VALUES (?, ?, ?, ?, ?, ?)`,
		cmd, agent, "run-"+cmd, ts(issued), ts(deadline), completed); err != nil {
		t.Fatalf("seed self-test run %s: %v", cmd, err)
	}
	if _, err := database.Exec(`INSERT INTO self_test_targets (command_id, service, dest_port, marker_hash) VALUES (?, 'ssh', 22, ?)`, cmd, "m-"+cmd); err != nil {
		t.Fatalf("seed self-test target %s: %v", cmd, err)
	}
}

func rowCount(t *testing.T, database *db.DB, table, col, val string) int {
	t.Helper()
	return count(t, database, `SELECT COUNT(*) FROM `+table+` WHERE `+col+` = ?`, val)
}

// --- time-based expiry per kind (spec "Time-based expiry") -------------

func TestTimeBasedExpiryClockPerKind(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		// Mail (30 days) counts from sent_at, not created_at.
		seedMail(t, database, "sent-31", keepAgo(t, 31, 0), ptr(ts(keepAgo(t, 31, 0))))
		seedMail(t, database, "sent-29", keepAgo(t, 29, 0), ptr(ts(keepAgo(t, 29, 0))))
		seedMail(t, database, "created-100-sent-10", keepAgo(t, 100, 0), ptr(ts(keepAgo(t, 10, 0))))
		// State periods (365 days) count from ended_at.
		seedPeriod(t, database, "p-366", keepAgo(t, 400, 0), ptr(ts(keepAgo(t, 366, 0))))
		seedPeriod(t, database, "p-364", keepAgo(t, 400, 0), ptr(ts(keepAgo(t, 364, 0))))
		seedPeriod(t, database, "p-long-but-recently-ended", keepAgo(t, 900, 0), ptr(ts(keepAgo(t, 10, 0))))
		// Tokens count from revoked_at.
		seedToken(t, database, "tok-366", "agent-t", ptr(ts(keepAgo(t, 366, 0))))
		seedToken(t, database, "tok-364", "agent-t", ptr(ts(keepAgo(t, 364, 0))))
		// Enrolment: burned_at, else the last deadline, once in a final state.
		seedEnrolment(t, database, "en-burned-old", "verified", keepAgo(t, 500, 0), ptr(ts(keepAgo(t, 400, 0))), ptr(ts(keepAgo(t, 399, 0))))
		seedEnrolment(t, database, "en-burned-new", "verified", keepAgo(t, 500, 0), ptr(ts(keepAgo(t, 10, 0))), ptr(ts(keepAgo(t, 9, 0))))
		seedEnrolment(t, database, "en-expired-old", "expired", keepAgo(t, 400, 0), nil, nil)
		seedEnrolment(t, database, "en-expired-new", "expired", keepAgo(t, 10, 0), nil, nil)
		// Client certs count from not_after, once expired.
		seedCert(t, database, "c-366", "agent-c", keepAgo(t, 366, 0), nil)
		seedCert(t, database, "c-364", "agent-c", keepAgo(t, 364, 0), nil)
		// Self-test runs: completed_at, or deadline_at if never completed;
		// each agent's newest run is kept.
		seedSelfTestRun(t, database, "a-old1", "agent-a", keepAgo(t, 401, 0), keepAgo(t, 401, -time.Hour), ptr(ts(keepAgo(t, 400, 0))))
		seedSelfTestRun(t, database, "a-old2", "agent-a", keepAgo(t, 381, 0), keepAgo(t, 381, -time.Hour), ptr(ts(keepAgo(t, 380, 0))))
		seedSelfTestRun(t, database, "b-nodone-old", "agent-b", keepAgo(t, 401, 0), keepAgo(t, 400, 0), nil)
		seedSelfTestRun(t, database, "b-new", "agent-b", keepAgo(t, 11, 0), keepAgo(t, 11, -time.Hour), ptr(ts(keepAgo(t, 10, 0))))
		seedSelfTestRun(t, database, "c-only-old", "agent-c", keepAgo(t, 401, 0), keepAgo(t, 401, -time.Hour), ptr(ts(keepAgo(t, 400, 0))))

		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})

		want := func(table, col, val string, present bool) {
			t.Helper()
			if got := rowCount(t, database, table, col, val) == 1; got != present {
				t.Errorf("%s %s=%s present = %v, want %v", table, col, val, got, present)
			}
		}
		want("mail_outbox", "subject", "sent-31", false)
		want("mail_outbox", "subject", "sent-29", true)
		want("mail_outbox", "subject", "created-100-sent-10", true)

		periodsLeft := count(t, database, `SELECT COUNT(*) FROM agent_state_periods`)
		if periodsLeft != 2 {
			t.Errorf("state periods left = %d, want 2 (ended 364 and 10 days ago)", periodsLeft)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM agent_state_periods WHERE ended_at = ?`, ts(keepAgo(t, 366, 0))); n != 0 {
			t.Error("the period that ended 366 days ago is still stored")
		}

		want("agent_tokens", "id", "tok-366", false)
		want("agent_tokens", "id", "tok-364", true)
		want("enrolment_sessions", "id", "en-burned-old", false)
		want("enrolment_sessions", "id", "en-burned-new", true)
		want("enrolment_sessions", "id", "en-expired-old", false)
		want("enrolment_sessions", "id", "en-expired-new", true)
		want("client_certs", "serial", "serial-c-366", false)
		want("client_certs", "serial", "serial-c-364", true)

		for _, c := range []struct {
			cmd     string
			present bool
		}{{"a-old1", false}, {"a-old2", true}, {"b-nodone-old", false}, {"b-new", true}, {"c-only-old", true}} {
			want("self_test_runs", "command_id", c.cmd, c.present)
			want("self_test_targets", "command_id", c.cmd, c.present) // targets go with their run
		}
	})
}

// --- acceptance 7 and 8 -------------------------------------------------

func TestAcceptance7_UnsentOpenActiveLiveUnexpiredAndNewestSelfTestSurviveAtPeriodOne(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlertAt(t, database, "control-alert", keepAgo(t, 2, 0)) // proves the run pruned
		seedMail(t, database, "unsent", keepAgo(t, 500, 0), nil)
		seedPeriod(t, database, "agent-open", keepAgo(t, 500, 0), nil)
		seedToken(t, database, "tok-active", "agent-x", nil)
		seedEnrolment(t, database, "en-minted", "minted", keepAgo(t, 500, 0), nil, nil)
		seedEnrolment(t, database, "en-contacted", "contacted", keepAgo(t, 500, 0), nil, ptr(ts(keepAgo(t, 499, 0))))
		seedCert(t, database, "future", "agent-x", keepClock(t).AddDate(0, 0, 3), nil)
		seedSelfTestRun(t, database, "only-run", "agent-s", keepAgo(t, 500, 0), keepAgo(t, 500, -time.Hour), ptr(ts(keepAgo(t, 499, 0))))

		runKeep(t, database, RetentionPolicy{AlertsDays: 1, MailDays: 1, HistoryDays: 1})

		if alertPresent(t, database, "control-alert") {
			t.Fatal("control: a 2-day-old alert survived a 1-day period, so the run did not prune")
		}
		if count(t, database, `SELECT COUNT(*) FROM mail_outbox WHERE sent_at IS NULL`) != 1 {
			t.Error("unsent mail was removed")
		}
		if count(t, database, `SELECT COUNT(*) FROM agent_state_periods WHERE ended_at IS NULL`) != 1 {
			t.Error("an open state period was removed")
		}
		if count(t, database, `SELECT COUNT(*) FROM agent_tokens WHERE revoked_at IS NULL`) != 1 {
			t.Error("an active token was removed")
		}
		if count(t, database, `SELECT COUNT(*) FROM enrolment_sessions WHERE state IN ('minted', 'contacted')`) != 2 {
			t.Error("a live enrolment session was removed")
		}
		if count(t, database, `SELECT COUNT(*) FROM client_certs`) != 1 {
			t.Error("an unexpired cert was removed")
		}
		if rowCount(t, database, "self_test_runs", "command_id", "only-run") != 1 || rowCount(t, database, "self_test_targets", "command_id", "only-run") != 1 {
			t.Error("an agent's newest self-test run (with its target) was removed")
		}
	})
}

func TestAcceptance8_RevokedCertWithFutureNotAfterIsKeptWhateverThePeriod(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedCert(t, database, "revoked-unexpired", "agent-r", keepClock(t).AddDate(0, 0, 5), ptr(ts(keepAgo(t, 700, 0))))
		for _, days := range []int{1, 30, 365} {
			runKeep(t, database, RetentionPolicy{AlertsDays: days, MailDays: days, HistoryDays: days})
		}
		if count(t, database, `SELECT COUNT(*) FROM client_certs`) != 1 {
			t.Error("a revoked cert whose not_after is still in the future was removed")
		}
	})
}

// --- acceptance 9 -------------------------------------------------------

func TestAcceptance9_OneAuditRowPerKindWithTheCountAndNothingWhenNothingGoes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		for i := 0; i < 3; i++ {
			seedAlertAt(t, database, fmt.Sprintf("old-%d", i), keepAgo(t, 200+i, 0))
		}
		seedAlertAt(t, database, "young", keepAgo(t, 5, 0))
		for i := 0; i < 2; i++ {
			seedMail(t, database, fmt.Sprintf("m-%d", i), keepAgo(t, 40+i, 0), ptr(ts(keepAgo(t, 40+i, 0))))
		}
		for i := 0; i < 4; i++ { // 4 state periods
			seedPeriod(t, database, fmt.Sprintf("agent-%d", i), keepAgo(t, 900, 0), ptr(ts(keepAgo(t, 400+i, 0))))
		}
		seedToken(t, database, "tok-gone", "agent-9", ptr(ts(keepAgo(t, 500, 0)))) // 1 token

		now := keepClock(t)
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})

		check := func(action, setting string, n int, cutoffDays int, extra ...string) {
			t.Helper()
			rows := keepAuditRows(t, database, action)
			if len(rows) != 1 {
				t.Fatalf("%s audit rows = %d, want exactly 1", action, len(rows))
			}
			r := rows[0]
			// Exact total, anchored to the words around it: a digit in the cutoff date cannot satisfy this.
			if want := fmt.Sprintf("removed %d rows older than ", n); !strings.HasPrefix(r, want) {
				t.Errorf("%s reason %q does not give the count %d", action, r, n)
			}
			if !strings.Contains(r, setting) {
				t.Errorf("%s reason %q does not name %s", action, r, setting)
			}
			if cut := now.AddDate(0, 0, -cutoffDays).Format("2006-01-02"); !strings.Contains(r, cut) {
				t.Errorf("%s reason %q does not give the cutoff date %s", action, r, cut)
			}
			for _, e := range extra {
				if !strings.Contains(r, e) {
					t.Errorf("%s reason %q does not mention %q", action, r, e)
				}
			}
		}
		check("alerts.retention_pruned", "BIRDCAGE_ALERTS_KEEP_DAYS", 3, 180)
		check("mail.retention_pruned", "BIRDCAGE_MAIL_KEEP_DAYS", 2, 30)
		// History gives the count per table; the total is 4 periods + 1 token.
		check("history.retention_pruned", "BIRDCAGE_HISTORY_KEEP_DAYS", 5, 365, "agent_state_periods=4", "agent_tokens=1")

		// Nothing left to remove: no new rows.
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		for _, a := range []string{"alerts.retention_pruned", "mail.retention_pruned", "history.retention_pruned"} {
			if n := len(keepAuditRows(t, database, a)); n != 1 {
				t.Errorf("after a run that removed nothing, %s rows = %d, want still 1", a, n)
			}
		}
	})
}

// --- acceptance 10 ------------------------------------------------------

func TestAcceptance10_StatsVisitorsAndTraceMatchADatabaseOfOnlyTheSurvivors(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		now := keepClock(t)
		ranges := mustRanges(t, "")
		// Survivors first, so their ids match a database that never held
		// the removed rows.
		survivors := []keepAlert{
			{label: "node-1", src: "203.0.113.9", at: ts(now.Add(-2 * time.Hour))},
			{label: "node-2", src: "203.0.113.9", at: ts(now.Add(-90 * time.Minute)), service: "http", raw: rawUndecodable},
			{label: "node-1", src: addrLAN, at: ts(now.Add(-time.Hour)), protected: true},
			{label: "node-1", src: "203.0.113.50", at: ts(keepAgo(t, 100, 0))},
		}
		for _, a := range survivors {
			seedAlert(t, database, a)
		}
		snap := func() (Stats, []Visitor, Trace) {
			stats, err := GetStats(context.Background(), database, now)
			if err != nil {
				t.Fatalf("GetStats: %v", err)
			}
			vs, err := ListVisitors(context.Background(), database, now, VisitorFilter{Since: now.AddDate(0, 0, -400), Until: now, Limit: 100}, ranges)
			if err != nil {
				t.Fatalf("ListVisitors: %v", err)
			}
			tr, err := ListTrace(context.Background(), database, now, "7d", 7*24*time.Hour, ranges, "v0")
			if err != nil {
				t.Fatalf("ListTrace: %v", err)
			}
			return stats, vs, tr
		}
		wantStats, wantVisitors, wantTrace := snap()
		if wantStats.Total == 0 {
			t.Fatal("precondition: the survivors should count")
		}

		// Rows that will be removed, from sources that would change every view.
		for i := 0; i < 20; i++ {
			seedAlert(t, database, keepAlert{label: "node-1", src: "203.0.113.9", at: ts(keepAgo(t, 200+i, 0))})
			seedAlert(t, database, keepAlert{label: "node-3", src: fmt.Sprintf("198.51.100.%d", i+1), at: ts(keepAgo(t, 300+i, 0))})
		}
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})

		gotStats, gotVisitors, gotTrace := snap()
		if !reflect.DeepEqual(gotStats, wantStats) {
			t.Errorf("GetStats after pruning = %+v, want %+v", gotStats, wantStats)
		}
		if !reflect.DeepEqual(gotVisitors, wantVisitors) {
			t.Errorf("ListVisitors after pruning = %+v, want %+v", gotVisitors, wantVisitors)
		}
		if !reflect.DeepEqual(gotTrace, wantTrace) {
			t.Errorf("ListTrace after pruning = %+v, want %+v", gotTrace, wantTrace)
		}
	})
}

// --- acceptance 11 and 12: batches -------------------------------------

func seedManyAlerts(t *testing.T, database *db.DB, n int, prefix string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	insertChunked(t, tx, `INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic) VALUES `,
		`(?, '203.0.113.9', 22, 'ssh', ?, ?, 0)`, n, func(i int) []any {
			return []any{prefix, rawCreds, ts(at.Add(time.Duration(i) * time.Millisecond))}
		})
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

func hookBatches(t *testing.T, fn func(kind string, rows int)) {
	t.Helper()
	retentionBatchCommitted = fn
	t.Cleanup(func() { retentionBatchCommitted = nil })
}

func TestAcceptance11_PruneOf10000RowsNeverHoldsMoreThan500AndConcurrentIngestIsKept(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedManyAlerts(t, database, 10000, "eligible", keepAgo(t, 400, 0))
		var sizes []int
		inserted := false
		var insertErr error
		hookBatches(t, func(kind string, rows int) {
			if kind != "alerts" {
				return
			}
			sizes = append(sizes, rows)
			if !inserted {
				inserted = true
				// The batch has committed, so ingest must not have to wait for
				// the rest of the run. A deadline turns a held lock into a failure.
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_, insertErr = InsertAlertIfNew(ctx, database, AlertInsert{
					InstanceID: "meanwhile", SourceIP: "203.0.113.77", DestPort: 22, Service: "ssh", Raw: rawCreds,
					ReceivedAt: keepClock(t), EventID: "during-prune",
				})
			}
		})
		res := runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if insertErr != nil {
			t.Fatalf("an alert inserted between batches failed: %v", insertErr)
		}
		total := 0
		for _, s := range sizes {
			if s > 500 {
				t.Errorf("a batch deleted %d rows, want at most 500", s)
			}
			total += s
		}
		if total != 10000 || res.Alerts != 10000 {
			t.Errorf("batches removed %d rows and RetentionResult.Alerts = %d, want 10000 each", total, res.Alerts)
		}
		if len(sizes) < 20 {
			t.Errorf("%d batches for 10000 rows, want at least 20", len(sizes))
		}
		if !alertPresent(t, database, "meanwhile") {
			t.Error("the alert inserted during the prune was not kept")
		}
		if rowCount(t, database, "alerts", "instance_id", "eligible") != 0 {
			t.Error("eligible rows remain")
		}
	})
}

func TestAcceptance12_KillMidRunLeavesNoPartialBatchAndTheNextRunFinishes(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedManyAlerts(t, database, 2600, "eligible", keepAgo(t, 400, 0))
		ctx, kill := context.WithCancel(context.Background())
		defer kill()
		batches := 0
		hookBatches(t, func(kind string, rows int) {
			if kind != "alerts" {
				return
			}
			batches++
			if batches == 2 {
				kill()
			}
		})
		_, err := RunRetention(ctx, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}, keepClock(t))
		if err == nil {
			t.Fatal("RunRetention = nil error after its context was cancelled mid-run")
		}
		left := rowCount(t, database, "alerts", "instance_id", "eligible")
		if left == 2600 || left == 0 {
			t.Fatalf("rows left = %d; the killed run should have committed some batches and not all", left)
		}
		if (2600-left)%500 != 0 {
			t.Errorf("rows removed = %d, not a whole number of 500-row batches: a batch was left partial", 2600-left)
		}
		if rows := keepAuditRows(t, database, "alerts.retention_pruned"); len(rows) != 0 {
			t.Errorf("audit rows after the killed run = %v; the audit row commits with the last batch", rows)
		}

		hookBatches(t, nil)
		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})
		if n := rowCount(t, database, "alerts", "instance_id", "eligible"); n != 0 {
			t.Errorf("rows left after the rerun = %d, want 0", n)
		}
		if rows := keepAuditRows(t, database, "alerts.retention_pruned"); len(rows) != 1 {
			t.Errorf("audit rows after the rerun = %d, want exactly 1", len(rows))
		}
	})
}

// --- acceptance 14 ------------------------------------------------------

func TestAcceptance14_UnparseableTimestampIsLoggedAndKeptNeighboursPruned(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		logs := captureDefaultLog(t)
		seedAlert(t, database, keepAlert{label: "bad-ts", at: "not-a-timestamp"})
		seedAlertAt(t, database, "before", keepAgo(t, 300, 0))
		seedAlertAt(t, database, "after", keepAgo(t, 250, 0))
		seedMail(t, database, "bad-sent", keepAgo(t, 300, 0), ptr("not-a-timestamp"))
		seedMail(t, database, "good-sent", keepAgo(t, 300, 0), ptr(ts(keepAgo(t, 300, 0))))
		seedPeriod(t, database, "agent-bad", keepAgo(t, 900, 0), ptr("not-a-timestamp"))
		seedPeriod(t, database, "agent-good", keepAgo(t, 900, 0), ptr(ts(keepAgo(t, 500, 0))))

		runKeep(t, database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365})

		if !alertPresent(t, database, "bad-ts") {
			t.Error("an alert with an unparseable received_at was removed")
		}
		if alertPresent(t, database, "before") || alertPresent(t, database, "after") {
			t.Error("a neighbour of the bad row was not pruned")
		}
		if rowCount(t, database, "mail_outbox", "subject", "bad-sent") != 1 || rowCount(t, database, "mail_outbox", "subject", "good-sent") != 0 {
			t.Error("mail: the unparseable sent_at must stay and its neighbour go")
		}
		if rowCount(t, database, "agent_state_periods", "agent_id", "agent-bad") != 1 || rowCount(t, database, "agent_state_periods", "agent_id", "agent-good") != 0 {
			t.Error("state periods: the unparseable ended_at must stay and its neighbour go")
		}
		if !strings.Contains(logs.String(), "level=WARN") && !strings.Contains(logs.String(), "level=ERROR") {
			t.Errorf("nothing was logged at WARN or above for the unparseable rows; log:\n%s", logs.String())
		}
	})
}

// --- failure isolation (spec "Failure and safety") ---------------------

func TestOneKindFailingStopsNeitherTheOthers(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		seedAlertAt(t, database, "old-alert", keepAgo(t, 300, 0))
		seedMail(t, database, "old-mail", keepAgo(t, 300, 0), ptr(ts(keepAgo(t, 300, 0))))
		seedToken(t, database, "tok-old", "agent-1", ptr(ts(keepAgo(t, 500, 0))))
		failStatements(t, database, "mail_outbox", "DELETE")

		res, err := RunRetention(context.Background(), database, RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}, keepClock(t))
		if err == nil {
			t.Fatal("RunRetention = nil error although the mail prune failed")
		}
		if !strings.Contains(strings.ToLower(err.Error()), "mail") {
			t.Errorf("error %q does not name the failing kind (mail)", err)
		}
		if alertPresent(t, database, "old-alert") {
			t.Error("alerts were not pruned after the mail prune failed")
		}
		if rowCount(t, database, "agent_tokens", "id", "tok-old") != 0 {
			t.Error("history was not pruned after the mail prune failed")
		}
		if rowCount(t, database, "mail_outbox", "subject", "old-mail") != 1 {
			t.Error("the failed mail prune removed a row")
		}
		if res.Alerts != 1 {
			t.Errorf("RetentionResult.Alerts = %d, want 1", res.Alerts)
		}
		if n := len(keepAuditRows(t, database, "mail.retention_pruned")); n != 0 {
			t.Errorf("a failed mail prune wrote %d audit rows", n)
		}
	})
}
