package contracttest

// The data the server is asked about. Fixed ids and RFC 5737 addresses; times
// are relative to the moment the test starts, because the handlers read the
// clock themselves.

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/selftest"
	"github.com/tomlawesome/birdcage/internal/store"
)

const (
	canaryOK       = "honeypot-ok"      // healthy honeypot, passed self-test, settings, poisoner names
	canarySilent   = "honeypot-silent"  // silent, behind the server, in maintenance, failed self-test
	canaryScanner  = "scanner-a"        // scanner: runs, snapshots, findings, failing DB refresh
	canaryPending  = "honeypot-pending" // enrolled, never heard from
	canaryConflict = "honeypot-conflict"
)

func upgradeConfig() api.UpgradeConfig {
	return api.UpgradeConfig{AdvertiseHost: "birdcage.example.org", EnrolPort: "8443", Pin: "sha256:" + hex64("ab")}
}

func hex64(pair string) string {
	out := ""
	for i := 0; i < 32; i++ {
		out += pair
	}
	return out
}

func storageConfig() api.StorageConfig {
	return api.StorageConfig{
		MaxBytes:          64 << 20,
		ProtectedMaxBytes: 8 << 20,
		Retention:         store.RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365},
	}
}

func must(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("seed %s: %v", what, err)
	}
}

func ptr[T any](v T) *T { return &v }

// seed fills database so that every list has rows and the members a response
// may leave out are present on at least one of them.
func seed(t *testing.T, database *db.DB) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Millisecond)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	for _, c := range []store.Canary{
		{ID: canaryOK, Name: "Front door", Lane: "lan", Kind: agentkind.Honeypot, Ports: "22,80,445,161", EnrolledAt: ago(72 * time.Hour), HeartbeatIntervalS: 60},
		{ID: canarySilent, Name: "Back door", Lane: "iot", Kind: agentkind.Honeypot, Ports: "22,23", EnrolledAt: ago(96 * time.Hour), HeartbeatIntervalS: 60},
		{ID: canaryScanner, Name: "Scanner", Lane: "lan", Kind: agentkind.Scanner, EnrolledAt: ago(120 * time.Hour), HeartbeatIntervalS: 60},
		{ID: canaryPending, Name: "Waiting", Lane: "lan", Kind: agentkind.Honeypot, Ports: "22", EnrolledAt: ago(time.Hour), Pending: true},
		{ID: canaryConflict, Name: "Two copies", Lane: "lan", Kind: agentkind.Honeypot, Ports: "22", EnrolledAt: ago(48 * time.Hour), HeartbeatIntervalS: 60},
	} {
		must(t, "canary "+c.ID, store.InsertCanary(ctx, database, c))
	}

	// Heartbeats. The first canary reports everything an agent can report.
	must(t, "agent heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canaryOK, ago(10*time.Second), store.AgentHeartbeat{
		LogReadOK: true, AgentVersion: serverVersion, EventIDCollisions: ptr(int64(2)),
		PoisonerNames: "fileserver,printer", SNMPUp: ptr(true), SMBLureUp: ptr(true), SNMPPort: ptr(1161),
	}))
	for _, at := range []time.Duration{14 * time.Minute, 9 * time.Minute, 4 * time.Minute, 30 * time.Second} {
		must(t, "heartbeat", store.RecordHeartbeat(ctx, database, canaryOK, ago(at)))
	}
	must(t, "last seen address", store.SetCanaryLastSeenAddr(ctx, database, canaryOK, "192.0.2.10"))
	_, _, err := store.MintCanaryToken(ctx, database, canaryOK, ago(2*time.Hour))
	must(t, "token", err)
	must(t, "settings", store.SetCanarySettings(ctx, database, canaryOK, agentkind.Honeypot,
		map[store.CanarySettingKey]string{store.CanarySettingSegmentProfile: "off"}, ago(time.Hour), "contract"))

	must(t, "silent heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canarySilent, ago(3*time.Hour), store.AgentHeartbeat{LogReadOK: true, AgentVersion: "0.4.1"}))
	must(t, "maintenance", store.SetCanaryMaintenance(ctx, database, canarySilent, now.Add(2*time.Hour), now, "contract"))
	must(t, "scanner heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canaryScanner, ago(20*time.Second), store.AgentHeartbeat{LogReadOK: true, AgentVersion: serverVersion}))
	must(t, "conflict heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canaryConflict, ago(20*time.Second), store.AgentHeartbeat{LogReadOK: true, AgentVersion: serverVersion}))
	must(t, "conflict addresses", store.RecordCredentialDualUse(ctx, database, canaryConflict, store.DualUseAddresses, "192.0.2.41", "192.0.2.42", ago(time.Minute)))
	must(t, "conflict versions", store.RecordCredentialDualUse(ctx, database, canaryConflict, store.DualUseVersions, "0.4.1", "0.5.0", ago(time.Minute)))

	// Self-tests: one passed, one failed (swept past its deadline unmatched).
	idx := store.NewSelfTestIndex()
	cmd, err := store.MintSelfTestCommand(ctx, database, idx, canaryOK, "192.0.2.10",
		[]store.SelfTestTarget{{Service: "ssh", DestPort: 22}}, ago(3*time.Hour), ago(3*time.Hour).Add(10*time.Minute))
	must(t, "self-test command", err)
	params, err := selftest.DecodeParams([]byte(cmd.Params))
	must(t, "self-test params", err)
	matched, err := store.MatchSelfTest(ctx, database, idx, store.AlertInsert{InstanceID: canaryOK, Service: "ssh", DestPort: 22, Raw: `{"probe":"` + params.Targets[0].Marker + `"}`}, ago(3*time.Hour))
	must(t, "self-test match", err)
	if !matched {
		t.Fatal("seed self-test: the probe did not match its run")
	}
	_, err = store.MintSelfTestCommand(ctx, database, idx, canarySilent, "192.0.2.11",
		[]store.SelfTestTarget{{Service: "telnet", DestPort: 23}}, ago(5*time.Hour), ago(5*time.Hour).Add(10*time.Minute))
	must(t, "failing self-test command", err)
	_, err = store.SweepExpiredSelfTestRuns(ctx, database, ago(4*time.Hour))
	must(t, "sweep", err)
	// A run still open.
	_, err = store.MintSelfTestCommand(ctx, database, idx, canaryOK, "192.0.2.10",
		[]store.SelfTestTarget{{Service: "http", DestPort: 80}}, ago(time.Minute), now.Add(time.Hour))
	must(t, "open self-test", err)

	seedAlerts(t, database, now)
	seedScanner(t, database, now)
	seedHistoryAndMail(t, database, now)
	seedTrouble(t, database, now)
}

func seedAlerts(t *testing.T, database *db.DB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	ssh := func(user, pass, client string) string {
		return `{"logdata":{"USERNAME":"` + user + `","PASSWORD":"` + pass + `","REMOTEVERSION":"` + client + `"}}`
	}
	add := func(a store.AlertInsert) {
		t.Helper()
		_, err := store.InsertAlertIfNew(ctx, database, a)
		must(t, "alert", err)
	}
	// A visitor that tried several things on two canaries and is still arriving.
	for i, d := range []time.Duration{50 * time.Hour, 40 * time.Hour, 3 * time.Hour, 2 * time.Minute} {
		add(store.AlertInsert{InstanceID: canaryOK, SourceIP: "203.0.113.5", DestPort: 22, Service: "ssh",
			Raw: ssh("root", []string{"toor", "admin", "123456", "hunter2"}[i], "SSH-2.0-libssh"), ReceivedAt: ago(d), EventID: "a" + string(rune('0'+i))})
	}
	add(store.AlertInsert{InstanceID: canarySilent, SourceIP: "203.0.113.5", DestPort: 80, Service: "http",
		Raw: `{"logdata":{"PATH":"/admin","USERAGENT":"curl/8"}}`, ReceivedAt: ago(90 * time.Minute), EventID: "b0"})
	// A poisoner answer.
	add(store.AlertInsert{InstanceID: canaryOK, SourceIP: "192.0.2.77", DestPort: 5355, Service: "poisoner",
		Raw: `{"logdata":{"NAME":"fileserver","PROTOCOL":"llmnr","MAC":"00:00:5e:00:53:01"}}`, ReceivedAt: ago(30 * time.Minute), EventID: "p0"})
	// A burst folded into one row.
	add(store.AlertInsert{InstanceID: canaryOK, SourceIP: "198.51.100.23", DestPort: 22, Service: "ssh",
		Raw: ssh("admin", "admin", ""), ReceivedAt: ago(20 * time.Minute), EventID: "burst"})
	for i := 1; i <= 8; i++ {
		folded, err := store.FoldAlert(ctx, database, canaryOK, "burst", ago(20*time.Minute).Add(time.Duration(i)*time.Second))
		must(t, "fold", err)
		if !folded {
			t.Fatal("seed fold: no row to fold into")
		}
	}
	// A self-test probe.
	add(store.AlertInsert{InstanceID: canaryOK, SourceIP: "192.0.2.10", DestPort: 22, Service: "ssh",
		Raw: `{"probe":"x"}`, ReceivedAt: ago(3 * time.Hour), EventID: "probe", Synthetic: true})
}

func seedScanner(t *testing.T, database *db.DB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	// Run 1 settles failed, run 2 settles ok, run 3 stays open.
	settle := func(runAt time.Time, snap store.ScanSnapshot) {
		t.Helper()
		cmd, err := store.MintScanCommand(ctx, database, canaryScanner, store.TriggerProof, runAt, runAt.Add(30*time.Minute))
		must(t, "scan command", err)
		runID := runIDOf(t, cmd)
		snap.CanaryID, snap.TakenAt, snap.ReceivedAt = canaryScanner, runAt.Add(time.Minute), runAt.Add(time.Minute)
		tx, err := database.Begin(ctx)
		must(t, "begin", err)
		match, err := store.MatchScanRun(ctx, tx, canaryScanner, runID, snap, runAt.Add(time.Minute))
		if err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed MatchScanRun: %v", err)
		}
		snap.SelfTestRunID = match.CommandID
		if err := store.RecordScanSnapshot(ctx, tx, snap); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed RecordScanSnapshot: %v", err)
		}
		must(t, "commit", tx.Commit())
	}
	settle(ago(6*time.Hour), store.ScanSnapshot{Status: store.ScanStatusFailed, Reason: "mask check failed", EngineName: "grype", EngineVersion: "0.9.0",
		DBRefreshedAt: ptr(ago(6 * time.Hour)), DBRefreshError: "refresh timed out"})

	// Findings, then a snapshot of the same agent in which one is gone (fixed).
	observed := []store.ObservedFinding{
		{Target: store.BuildFindingTarget("deb", "openssl"), VulnerabilityID: "CVE-2026-0001", Severity: "high", InstalledVersion: "3.0.1", FixingVersion: "3.0.2"},
		{Target: store.BuildFindingTarget("deb", "zlib"), VulnerabilityID: "CVE-2026-0002", Severity: "medium", InstalledVersion: "1.2.1"},
		{Target: store.BuildFindingTarget("deb", "curl"), VulnerabilityID: "CVE-2026-0003", Severity: "low", InstalledVersion: "8.0.0", FixingVersion: "8.0.1"},
	}
	must(t, "findings", store.ApplyFindingSnapshot(ctx, database, canaryScanner, observed, ago(5*time.Hour)))
	must(t, "accept", store.AcceptFinding(ctx, database, canaryScanner, observed[1].Target, observed[1].VulnerabilityID, "contract-admin", ago(4*time.Hour)))
	must(t, "findings fixed", store.ApplyFindingSnapshot(ctx, database, canaryScanner, observed[:2], ago(3*time.Hour)))

	settle(ago(2*time.Hour), store.ScanSnapshot{Status: store.ScanStatusOK, EngineName: "grype", EngineVersion: "0.9.0",
		DBBuiltAt: ptr(ago(24 * time.Hour)), DBRefreshedAt: ptr(ago(2 * time.Hour)), FindingCount: 2, MaskedPaths: []string{"/var/lib/data"}})

	// Open run, at a later stage, and a failing vulnerability database refresh.
	cmd, err := store.MintScanCommand(ctx, database, canaryScanner, store.TriggerManual, ago(5*time.Minute), now.Add(25*time.Minute))
	must(t, "open scan command", err)
	_, err = store.AdvanceRunStage(ctx, database, canaryScanner, runIDOf(t, cmd), store.StageScanning, ago(4*time.Minute))
	must(t, "advance", err)
	must(t, "db refresh", store.SetCanaryDBRefresh(ctx, database, canaryScanner, true, "mirror unreachable", ago(90*time.Minute)))
}

func seedHistoryAndMail(t *testing.T, database *db.DB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }

	open := func(id, name, state string, started time.Time) {
		t.Helper()
		must(t, "state period", store.OpenStatePeriod(ctx, database, store.StatePeriod{CanaryID: id, CanaryName: name, State: state, StartedAt: started}))
	}
	open(canarySilent, "Back door", "silent", ago(3*time.Hour))
	open(canaryOK, "Front door", "throttled", ago(30*time.Hour))
	open(canaryOK, "Front door", "not_delivering", ago(20*time.Hour))
	open(canaryOK, "Front door", "pending", ago(10*time.Hour))
	periods, err := store.OpenStatePeriods(ctx, database)
	must(t, "open periods", err)
	reasons := map[string]string{"throttled": "cleared", "not_delivering": "quiet_period", "pending": "unobserved"}
	for _, p := range periods {
		if r, ok := reasons[p.State]; ok {
			must(t, "close period", store.CloseStatePeriod(ctx, database, p.ID, p.StartedAt.Add(time.Hour), r))
		}
	}

	// Mail: one message that has failed, one sent, some suppressed.
	failed := store.MailMessage{Kind: string(store.MailKindAgentsBehind), Subject: "agents behind", Body: "x", CreatedAt: ago(2 * time.Hour), NextAttemptAt: ago(time.Hour)}
	must(t, "mail", store.EnqueueMail(ctx, database, failed))
	sent := store.MailMessage{Kind: string(store.MailKindTokenConflict), CanaryID: ptr(canaryConflict), Subject: "conflict", Body: "y", CreatedAt: ago(3 * time.Hour), NextAttemptAt: ago(3 * time.Hour)}
	must(t, "mail", store.EnqueueMail(ctx, database, sent))
	due, err := store.DueMail(ctx, database, now)
	must(t, "due mail", err)
	for _, m := range due {
		if m.Subject == "conflict" {
			must(t, "mark sent", store.MarkMailSent(ctx, database, m.ID, ago(150*time.Minute)))
		} else {
			must(t, "mail failure", store.RecordMailFailure(ctx, database, m.ID, "relay refused the message", now.Add(time.Hour)))
			must(t, "suppressed", store.BumpMailSuppressed(ctx, database, m.ID))
		}
	}
}
