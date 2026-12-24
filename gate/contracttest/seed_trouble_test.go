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
