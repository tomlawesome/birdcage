package contracttest

// Two canaries in trouble, so the optional health members (throttled,
// rotation and renewal stalled, expired certificate, token conflict, open
// upgrade window) are sent at least once.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

const (
	canaryTrouble = "honeypot-trouble" // not delivering, throttled, stalled rotation, expired certificate
	canaryRenewal = "honeypot-renewal" // stalled renewal, open upgrade window
	canaryClean   = "honeypot-clean"   // nothing wrong: leaves out what only a problem adds
	scannerOld    = "scanner-old"      // never finished an ok scan; its only run expired
	scannerBare   = "scanner-bare"     // an ok scan from an agent that reports little
)

func seedTrouble(t *testing.T, database *db.DB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, id := range []string{canaryTrouble, canaryRenewal} {
		must(t, "canary "+id, store.InsertCanary(ctx, database, store.Canary{
			ID: id, Name: id, Lane: "lan", Kind: agentkind.Honeypot, Ports: "22", EnrolledAt: ago(100 * time.Hour), HeartbeatIntervalS: 60,
		}))
	}

	// Trouble: the log read fails, an ingest was throttled and a token clashed,
	// the newest of two tokens has sat unused for over a day, and the
	// certificate ran out.
	must(t, "trouble heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canaryTrouble, ago(10*time.Second), store.AgentHeartbeat{LogReadOK: false, AgentVersion: serverVersion}))
	for _, d := range []time.Duration{27 * time.Hour, 26 * time.Hour} {
		_, _, err := store.MintCanaryToken(ctx, database, canaryTrouble, ago(d))
		must(t, "trouble token", err)
	}
	for _, action := range []string{"ingest.rate_limited", "ingest.token_conflict"} {
		_, err := audit.Append(ctx, database, audit.Entry{Action: action, Target: canaryTrouble, Reason: "contract seed", TriggeredBy: "contract", CreatedAt: ago(time.Minute)})
		must(t, action, err)
	}
	_, err := store.RecordClientCert(ctx, database, canaryTrouble, clientCert(t, canaryTrouble, ago(30*24*time.Hour), ago(24*time.Hour)))
	must(t, "expired certificate", err)

	// A conflict on versions alone.
	must(t, "version conflict", store.RecordCredentialDualUse(ctx, database, canaryTrouble, store.DualUseVersions, "0.4.1", "0.5.0", ago(time.Minute)))

	// And on addresses alone.
	must(t, "address conflict", store.RecordCredentialDualUse(ctx, database, canaryRenewal, store.DualUseAddresses, "192.0.2.51", "192.0.2.52", ago(time.Minute)))

	// Clean: a fresh heartbeat and nothing else.
	must(t, "clean canary", store.InsertCanary(ctx, database, store.Canary{ID: canaryClean, Name: "Side door", Lane: "lan", Kind: agentkind.Honeypot, Ports: "22", EnrolledAt: ago(100 * time.Hour), HeartbeatIntervalS: 60}))
	must(t, "clean heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canaryClean, ago(10*time.Second), store.AgentHeartbeat{LogReadOK: true, AgentVersion: serverVersion}))
	must(t, "clean beat", store.RecordHeartbeat(ctx, database, canaryClean, ago(10*time.Second)))

	seedOtherScanners(t, database, now)

	// Renewal: a certificate past half its life with no renewal, and an agent
	// behind the server that has just spent its upgrade token.
	must(t, "renewal heartbeat", store.RecordCanaryAgentHeartbeat(ctx, database, canaryRenewal, ago(10*time.Second), store.AgentHeartbeat{LogReadOK: true, AgentVersion: "0.4.1"}))
	_, err = store.RecordClientCert(ctx, database, canaryRenewal, clientCert(t, canaryRenewal, ago(20*24*time.Hour), now.Add(4*24*time.Hour)))
	must(t, "ageing certificate", err)
	raw, _, err := store.MintUpgradeToken(ctx, database, canaryRenewal, serverVersion, ago(time.Minute))
	must(t, "upgrade token", err)
	res, err := store.PresentUpgradeToken(ctx, database, canaryRenewal, raw, ago(30*time.Second))
	must(t, "present upgrade token", err)
	if res.Outcome != store.UpgradeTokenAccepted {
		t.Fatalf("seed upgrade token: outcome %v", res.Outcome)
	}
}

// clientCert makes a throwaway self-signed certificate whose name is canaryID.
func clientCert(t *testing.T, canaryID string, notBefore, notAfter time.Time) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, "certificate key", err)
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	must(t, "certificate serial", err)
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: canaryID}, NotBefore: notBefore, NotAfter: notAfter,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, &x509.Certificate{}, &key.PublicKey, key)
	must(t, "certificate", err)
	cert, err := x509.ParseCertificate(der)
	must(t, "certificate parse", err)
	return cert
}

// seedOtherScanners adds two scanners that leave out what scanner-a always
// reports.
func seedOtherScanners(t *testing.T, database *db.DB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	for _, id := range []string{scannerOld, scannerBare} {
		must(t, "scanner "+id, store.InsertCanary(ctx, database, store.Canary{ID: id, Name: id, Lane: "lan", Kind: agentkind.Scanner, EnrolledAt: ago(100 * time.Hour), HeartbeatIntervalS: 60}))
		must(t, "scanner heartbeat "+id, store.RecordCanaryAgentHeartbeat(ctx, database, id, ago(10*time.Second), store.AgentHeartbeat{LogReadOK: true, AgentVersion: serverVersion}))
	}
	settle := func(id string, runAt time.Time, snap store.ScanSnapshot) {
		t.Helper()
		cmd, err := store.MintScanCommand(ctx, database, id, store.TriggerProof, runAt, runAt.Add(30*time.Minute))
		must(t, "scan command", err)
		snap.CanaryID, snap.TakenAt, snap.ReceivedAt = id, runAt.Add(time.Minute), runAt.Add(time.Minute)
		tx, err := database.Begin(ctx)
		must(t, "begin", err)
		match, err := store.MatchScanRun(ctx, tx, id, runIDOf(t, cmd), snap, snap.ReceivedAt)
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
	// An ok scan with no reason and no engine refresh time.
	settle(scannerBare, ago(3*time.Hour), store.ScanSnapshot{Status: store.ScanStatusOK, EngineName: "grype", EngineVersion: "0.9.0"})
	// Only ever a failed scan, then a run that ran out of time.
	settle(scannerOld, ago(6*time.Hour), store.ScanSnapshot{Status: store.ScanStatusFailed, Reason: "mask check failed", EngineName: "grype", EngineVersion: "0.9.0"})

	// A run that ran out of time, with no snapshot.
	_, err := store.MintScanCommand(ctx, database, scannerOld, store.TriggerProof, ago(5*time.Hour), ago(4*time.Hour))
	must(t, "old scan command", err)
	_, err = store.SweepExpiredSelfTestRuns(ctx, database, ago(3*time.Hour))
	must(t, "sweep", err)
}
