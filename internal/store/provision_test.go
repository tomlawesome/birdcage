package store

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
)

// fakeIssue signs a real certificate for canaryID over a fresh key,
// with a test CA built here from crypto/x509 (testSigningCA, in
// clientcert_test.go): Provision now records the certificate's serial,
// fingerprint and validity, so a placeholder PEM no longer suffices.
// The key is thrown away -- these store-level tests never present it;
// internal/ingest's mTLS tests do.
func fakeIssue(canaryID string, kind agentkind.Kind) ([]byte, *x509.Certificate, error) {
	return testSigningCA().sign(canaryID, kind, time.Hour)
}

// contactedFixture mints and first-contacts a session, returning the raw
// enrolment secret Provision consumes and the session it belongs to.
func contactedFixture(t *testing.T, database *db.DB, mintedAt time.Time) (secret string, session EnrolmentSession) {
	t.Helper()
	ctx := context.Background()
	raw, _, err := MintEnrolmentSession(ctx, database, "provisioned-canary", "front-door", agentkind.Honeypot, "", "", nil, "", "", mintedAt)
	if err != nil {
		t.Fatalf("MintEnrolmentSession: %v", err)
	}
	secret, session, outcome, err := FirstContact(ctx, database, HashToken(raw), mintedAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("FirstContact: %v", err)
	}
	if outcome != Contacted {
		t.Fatalf("FirstContact outcome = %v, want Contacted", outcome)
	}
	return secret, session
}

// TestProvisionHappyPath is the success path: a contacted session,
// presented within its window, becomes a live canary -- a canaries row
// (name/lane carried from the session, ports the Mockingbird fixed set,
// the default heartbeat interval), an active canary_tokens row, and the
// enrolment_sessions row left in state "provisioned" with its secret
// shredded.
func TestProvisionHappyPath(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		secret, session := contactedFixture(t, database, mintedAt)

		provisionAt := mintedAt.Add(2 * time.Minute)
		result, outcome, err := Provision(context.Background(), database, HashToken(secret), provisionAt, fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if outcome != Provisioned {
			t.Fatalf("outcome = %v, want Provisioned", outcome)
		}
		if result.CanaryID == "" {
			t.Fatal("CanaryID is empty")
		}
		if result.CanaryToken == "" {
			t.Fatal("CanaryToken is empty")
		}
		if !strings.HasPrefix(result.ClientCertPEM, "-----BEGIN CERTIFICATE-----") {
			t.Errorf("ClientCertPEM = %q, want the certificate fakeIssue signed", result.ClientCertPEM)
		}
		if result.HeartbeatIntervalS != DefaultHeartbeatIntervalS {
			t.Errorf("HeartbeatIntervalS = %d, want %d", result.HeartbeatIntervalS, DefaultHeartbeatIntervalS)
		}

		// The canary row exists, built from the session's name/lane/kind
		// and its kind's provisioning profile -- the single source for
		// the port list now that there is no second mirror constant to
		// compare against (issue #105).
		var name, lane, kind, ports string
		row := database.QueryRow(`SELECT name, lane, kind, ports FROM agents WHERE id = ?`, result.CanaryID)
		if err := row.Scan(&name, &lane, &kind, &ports); err != nil {
			t.Fatalf("scan canaries row: %v", err)
		}
		if name != session.Name || lane != session.Lane {
			t.Errorf("canaries name/lane = %q/%q, want %q/%q", name, lane, session.Name, session.Lane)
		}
		if kind != string(agentkind.Honeypot) {
			t.Errorf("canaries kind = %q, want %q", kind, agentkind.Honeypot)
		}
		// #141: the registered ports are the persona's list (nas by
		// default), not the kind profile's fixed one.
		if want := personaPortsString(t, "nas"); ports != want {
			t.Errorf("canaries ports = %q, want the nas persona's list %q", ports, want)
		}

		// The token is active and resolves to the new canary.
		tok, err := LookupCanaryTokenByHash(context.Background(), database, HashToken(result.CanaryToken))
		if err != nil {
			t.Fatalf("LookupCanaryTokenByHash: %v", err)
		}
		if tok.CanaryID != result.CanaryID {
			t.Errorf("token CanaryID = %q, want %q", tok.CanaryID, result.CanaryID)
		}

		// Issue #130 B2/B3: the certificate is recorded, live and unused,
		// and the token is bound to exactly its fingerprint.
		block, _ := pem.Decode([]byte(result.ClientCertPEM))
		if block == nil {
			t.Fatal("ClientCertPEM does not decode")
		}
		certs, err := ListClientCertsForCanary(context.Background(), database, result.CanaryID)
		if err != nil {
			t.Fatalf("ListClientCertsForCanary: %v", err)
		}
		if len(certs) != 1 {
			t.Fatalf("client_certs rows = %d, want 1", len(certs))
		}
		if certs[0].Fingerprint != CertFingerprint(block.Bytes) {
			t.Errorf("recorded fingerprint = %s, want the issued certificate's", certs[0].Fingerprint)
		}
		if !certs[0].Live() || certs[0].FirstUsedAt != nil {
			t.Errorf("recorded certificate = %+v, want live and unused", certs[0])
		}
		if tok.CertFingerprint != certs[0].Fingerprint {
			t.Errorf("token bound to %q, want %q", tok.CertFingerprint, certs[0].Fingerprint)
		}

		// The session is provisioned and its secret is shredded.
		var state string
		var canaryID, secretHash *string
		row = database.QueryRow(`SELECT state, agent_id, enrolment_secret_hash FROM enrolment_sessions WHERE id = ?`, session.ID)
		if err := row.Scan(&state, &canaryID, &secretHash); err != nil {
			t.Fatalf("scan enrolment_sessions row: %v", err)
		}
		if state != string(EnrolmentStateProvisioned) {
			t.Errorf("state = %q, want %q", state, EnrolmentStateProvisioned)
		}
		if canaryID == nil || *canaryID != result.CanaryID {
			t.Errorf("canary_id = %v, want %q", canaryID, result.CanaryID)
		}
		if secretHash != nil {
			t.Errorf("enrolment_secret_hash = %v, want NULL after provisioning", *secretHash)
		}
	})
}

// TestProvisionScannerAcceptsEmptyPorts is #108's own instruction (the
// "Scanner agent, slice 1" plan, section 6): "confirm store.Provision
// accepts an empty port list; if it does not, make it do so rather than
// inventing a fake port." Nightjar listens on nothing (ADR-0010 decision
// 3), so agentkind.Scanner's Profile.Ports is "" -- this proves that
// value reaches the canaries row unchanged rather than tripping a schema
// constraint or a code path that assumes a non-empty port list.
func TestProvisionScannerAcceptsEmptyPorts(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		ctx := context.Background()
		raw, _, err := MintEnrolmentSession(ctx, database, "provisioned-scanner", "front-door", agentkind.Scanner, "", "", nil, "", "", mintedAt)
		if err != nil {
			t.Fatalf("MintEnrolmentSession: %v", err)
		}
		secret, _, contactOutcome, err := FirstContact(ctx, database, HashToken(raw), mintedAt.Add(time.Minute))
		if err != nil {
			t.Fatalf("FirstContact: %v", err)
		}
		if contactOutcome != Contacted {
			t.Fatalf("FirstContact outcome = %v, want Contacted", contactOutcome)
		}

		provisionAt := mintedAt.Add(2 * time.Minute)
		result, provisionOutcome, err := Provision(ctx, database, HashToken(secret), provisionAt, fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if provisionOutcome != Provisioned {
			t.Fatalf("outcome = %v, want Provisioned", provisionOutcome)
		}

		var (
			kind, ports  string
			registeredAt *string
		)
		row := database.QueryRow(`SELECT kind, ports, registered_at FROM agents WHERE id = ?`, result.CanaryID)
		if err := row.Scan(&kind, &ports, &registeredAt); err != nil {
			t.Fatalf("scan canaries row: %v", err)
		}
		if kind != string(agentkind.Scanner) {
			t.Errorf("canaries kind = %q, want %q", kind, agentkind.Scanner)
		}
		if ports != "" {
			t.Errorf("canaries ports = %q, want empty", ports)
		}
		// Issue #116 (ADR-0012 decision 5): a scanner is pending until
		// its first ordered scan passes, like a honeypot's self-test.
		if registeredAt != nil {
			t.Errorf("registered_at = %q for a provisioned scanner; want NULL (pending until its proof passes)", *registeredAt)
		}
	})
}

// TestProvisionReplayIsUnknownSecret is design note decision 2's point:
// once provisioned, a session's enrolment_secret_hash is shredded, so a
// second Provision call with the same secret looks exactly like an
// unknown secret -- not a distinct "already provisioned" outcome.
func TestProvisionReplayIsUnknownSecret(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		secret, _ := contactedFixture(t, database, mintedAt)

		provisionAt := mintedAt.Add(2 * time.Minute)
		_, firstOutcome, err := Provision(context.Background(), database, HashToken(secret), provisionAt, fakeIssue)
		if err != nil {
			t.Fatalf("first Provision: %v", err)
		}
		if firstOutcome != Provisioned {
			t.Fatalf("first outcome = %v, want Provisioned", firstOutcome)
		}

		result, secondOutcome, err := Provision(context.Background(), database, HashToken(secret), provisionAt.Add(time.Minute), fakeIssue)
		if err != nil {
			t.Fatalf("second Provision: %v", err)
		}
		if secondOutcome != UnknownSecret {
			t.Fatalf("second outcome = %v, want UnknownSecret", secondOutcome)
		}
		if result != (ProvisionResult{}) {
			t.Errorf("second result = %+v, want zero value on UnknownSecret", result)
		}
	})
}

// TestProvisionConcurrentGuardBlocksSecondWinner reproduces the race two
// callers presenting the same enrolment secret at once would hit under
// Postgres's read-committed isolation: both read the session while it
// is still "contacted" before either writes, then both reach Provision's
// own completing step. SQLite's single connection (SetMaxOpenConns(1))
// serializes every transaction, so it cannot hold two such reads open at
// once to reproduce the interleaving itself; instead this calls
// Provision's own completeContactedSession helper directly, twice, in
// the shape the race would produce -- a first call that wins (the state
// really was "contacted") and a second against the same session id
// carrying the state the racer would have read, after the first has
// already moved it on. Before the guard existed, both calls would have
// claimed the session; the fix requires the second to report won=false
// and leave the row alone.
func TestProvisionConcurrentGuardBlocksSecondWinner(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		_, session := contactedFixture(t, database, mintedAt)

		won, err := completeContactedSession(ctx, database, session.ID, "winner-canary-id")
		if err != nil {
			t.Fatalf("first completeContactedSession: %v", err)
		}
		if !won {
			t.Fatal("first completeContactedSession: won = false, want true (session was still contacted)")
		}

		// The racer: reached completion with the same session id and
		// the same "contacted" expectation it read before the winner
		// committed.
		won, err = completeContactedSession(ctx, database, session.ID, "racer-canary-id")
		if err != nil {
			t.Fatalf("second completeContactedSession: %v", err)
		}
		if won {
			t.Fatal("second completeContactedSession: won = true, want false (the winner already took this session)")
		}

		var canaryID *string
		row := database.QueryRow(`SELECT agent_id FROM enrolment_sessions WHERE id = ?`, session.ID)
		if err := row.Scan(&canaryID); err != nil {
			t.Fatalf("scan agent_id: %v", err)
		}
		if canaryID == nil || *canaryID != "winner-canary-id" {
			t.Errorf("agent_id = %v, want %q (the racer must not have overwritten it)", canaryID, "winner-canary-id")
		}
	})
}

// TestProvisionUnknownSecret covers a secret that was never minted at
// all -- the other leg of UnknownSecret, alongside the replay case
// above.
func TestProvisionUnknownSecret(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		result, outcome, err := Provision(context.Background(), database, HashToken("never-minted"), mustParse(t, "2026-01-01T00:00:00Z"), fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if outcome != UnknownSecret {
			t.Fatalf("outcome = %v, want UnknownSecret", outcome)
		}
		if result != (ProvisionResult{}) {
			t.Errorf("result = %+v, want zero value on UnknownSecret", result)
		}
	})
}

// TestProvisionAfterWindowExpires is the required "secret after window"
// case: a contacted session presented at or after its window_deadline is
// refused as WindowExpired and moved to state "expired" -- no canary,
// token or certificate is ever created for it.
func TestProvisionAfterWindowExpires(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		secret, session := contactedFixture(t, database, mintedAt)

		result, outcome, err := Provision(context.Background(), database, HashToken(secret), *session.WindowDeadline, fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if outcome != WindowExpired {
			t.Fatalf("outcome = %v, want WindowExpired", outcome)
		}
		if result != (ProvisionResult{}) {
			t.Errorf("result = %+v, want zero value on WindowExpired", result)
		}

		var state string
		row := database.QueryRow(`SELECT state FROM enrolment_sessions WHERE id = ?`, session.ID)
		if err := row.Scan(&state); err != nil {
			t.Fatalf("scan state: %v", err)
		}
		if state != string(EnrolmentStateExpired) {
			t.Errorf("state = %q, want %q", state, EnrolmentStateExpired)
		}

		var count int
		if err := database.QueryRow(`SELECT COUNT(*) FROM agents`).Scan(&count); err != nil {
			t.Fatalf("count canaries: %v", err)
		}
		if count != 0 {
			t.Errorf("agents has %d rows, want 0: a window-expired provision attempt must create no canary", count)
		}
	})
}

// TestProvisionUnregisteredKindFailsLoudly is the #105 delivery plan's
// named "provision fails loudly on a session row carrying an
// unregistered kind" test: a session in state "contacted" whose kind
// column names nothing agentkind.Lookup knows -- written directly with
// SQL, since MintEnrolmentSession itself refuses to mint one -- must
// make Provision fail with an error, not silently fall back to
// Honeypot's profile or any other kind's.
func TestProvisionUnregisteredKindFailsLoudly(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		contactedAt := mintedAt.Add(time.Minute)
		windowDeadline := contactedAt.Add(30 * time.Minute)
		secretRaw := "unregistered-kind-secret"

		if _, err := database.ExecContext(ctx, `
			INSERT INTO enrolment_sessions (id, token_hash, agent_name, lane, kind, created_at, first_contact_deadline, burned_at, enrolment_secret_hash, window_deadline, state)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"unregistered-kind-session", "irrelevant-token-hash", "canary-a", "lane-a", "seagull",
			mintedAt.Format(receivedAtLayout), contactedAt.Format(receivedAtLayout), contactedAt.Format(receivedAtLayout),
			HashToken(secretRaw), windowDeadline.Format(receivedAtLayout), string(EnrolmentStateContacted)); err != nil {
			t.Fatalf("insert enrolment session with unregistered kind: %v", err)
		}

		result, _, err := Provision(ctx, database, HashToken(secretRaw), contactedAt.Add(time.Minute), fakeIssue)
		if err == nil {
			t.Fatal("Provision with an unregistered kind returned no error")
		}
		if result != (ProvisionResult{}) {
			t.Errorf("result = %+v, want zero value on failure", result)
		}

		var count int
		if err := database.QueryRow(`SELECT COUNT(*) FROM agents`).Scan(&count); err != nil {
			t.Fatalf("count canaries: %v", err)
		}
		if count != 0 {
			t.Errorf("agents has %d rows, want 0: an unregistered kind must create no canary, not fall back to any registered one's profile", count)
		}
	})
}

// TestProvisionIssueFailureRollsBackEverything proves the transaction
// boundary the design calls for: a CA failure must leave no canary row,
// no token, and the session still contacted (and its secret intact) --
// not a half-provisioned canary with no certificate to match.
func TestProvisionIssueFailureRollsBackEverything(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		secret, session := contactedFixture(t, database, mintedAt)

		failingIssue := func(string, agentkind.Kind) ([]byte, *x509.Certificate, error) {
			return nil, nil, errors.New("ca: boom")
		}

		_, _, err := Provision(context.Background(), database, HashToken(secret), mintedAt.Add(2*time.Minute), failingIssue)
		if err == nil {
			t.Fatal("Provision with a failing issue func returned no error")
		}

		var count int
		if err := database.QueryRow(`SELECT COUNT(*) FROM agents`).Scan(&count); err != nil {
			t.Fatalf("count canaries: %v", err)
		}
		if count != 0 {
			t.Errorf("canaries has %d rows, want 0: issue failure must roll back the whole transaction", count)
		}

		var state string
		var secretHash *string
		row := database.QueryRow(`SELECT state, enrolment_secret_hash FROM enrolment_sessions WHERE id = ?`, session.ID)
		if err := row.Scan(&state, &secretHash); err != nil {
			t.Fatalf("scan enrolment_sessions row: %v", err)
		}
		if state != string(EnrolmentStateContacted) {
			t.Errorf("state = %q, want %q (unchanged)", state, EnrolmentStateContacted)
		}
		if secretHash == nil {
			t.Error("enrolment_secret_hash is NULL; issue failure must not shred it")
		}
	})
}

// TestProvisionSeedsCanarySettingsFromEnrolmentFlags is issue #124's own
// "enrolment flags still work and seed the table": `birdcage agent enrol
// --bait-names/--segment-profile`'s values, carried on the session by
// MintEnrolmentSession, land as canary_settings rows the moment
// Provision creates the canary -- in the same transaction, so a canary
// is never live without its enrolled settings.
func TestProvisionSeedsCanarySettingsFromEnrolmentFlags(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		raw, _, err := MintEnrolmentSession(ctx, database, "seeded-canary", "front-door", agentkind.Honeypot, "old-fs-01,old-fs-02", "linux", nil, "", "", mintedAt)
		if err != nil {
			t.Fatalf("MintEnrolmentSession: %v", err)
		}
		secret, _, outcome, err := FirstContact(ctx, database, HashToken(raw), mintedAt.Add(time.Minute))
		if err != nil {
			t.Fatalf("FirstContact: %v", err)
		}
		if outcome != Contacted {
			t.Fatalf("FirstContact outcome = %v, want Contacted", outcome)
		}

		result, outcome2, err := Provision(ctx, database, HashToken(secret), mintedAt.Add(2*time.Minute), fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if outcome2 != Provisioned {
			t.Fatalf("Provision outcome = %v, want Provisioned", outcome2)
		}

		settings, err := ListCanarySettings(ctx, database, result.CanaryID)
		if err != nil {
			t.Fatalf("ListCanarySettings: %v", err)
		}
		got := map[CanarySettingKey]string{}
		for _, s := range settings {
			got[s.Key] = s.Value
			if s.Version != 1 {
				t.Errorf("seeded setting %q has version %d, want 1", s.Key, s.Version)
			}
		}
		want := map[CanarySettingKey]string{
			CanarySettingBaitNames:      "old-fs-01,old-fs-02",
			CanarySettingSegmentProfile: "linux",
		}
		if len(got) != len(want) || got[CanarySettingBaitNames] != want[CanarySettingBaitNames] || got[CanarySettingSegmentProfile] != want[CanarySettingSegmentProfile] {
			t.Fatalf("seeded canary_settings = %v, want %v", got, want)
		}
	})
}

// TestProvisionSeedsNothingWithoutEnrolmentFlags proves the fallback
// path: no flags at enrolment means no canary_settings rows, so the
// agent keeps reading its environment variables exactly as it did
// before issue #124.
func TestProvisionSeedsNothingWithoutEnrolmentFlags(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		secret, _ := contactedFixture(t, database, mintedAt)

		result, _, err := Provision(context.Background(), database, HashToken(secret), mintedAt.Add(2*time.Minute), fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		settings, err := ListCanarySettings(context.Background(), database, result.CanaryID)
		if err != nil {
			t.Fatalf("ListCanarySettings: %v", err)
		}
		if len(settings) != 0 {
			t.Fatalf("ListCanarySettings after an enrolment with no flags = %v, want empty", settings)
		}
	})
}

// TestProvisionCopiesSMBLureOntoCanary is issue #54's own "the SMB
// lure's enrolment-time identity survives past enrolment": unlike
// BaitNames/SegmentProfile above (seeded into canary_settings, a
// pushed-to-the-agent value), SMBLure/SMBWorkgroup/SMBShares are copied
// straight onto the new agents row -- GetCanaryUpgradeFacts is the read
// path a canary's upgrade command (internal/runcmd.Upgrade) uses.
func TestProvisionCopiesSMBLureOntoCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		raw, _, err := MintEnrolmentSession(ctx, database, "lured-canary", "front-door", agentkind.Honeypot, "", "", boolPtr(true), "OFFICE", "public,backup,scans", mintedAt)
		if err != nil {
			t.Fatalf("MintEnrolmentSession: %v", err)
		}
		secret, _, outcome, err := FirstContact(ctx, database, HashToken(raw), mintedAt.Add(time.Minute))
		if err != nil {
			t.Fatalf("FirstContact: %v", err)
		}
		if outcome != Contacted {
			t.Fatalf("FirstContact outcome = %v, want Contacted", outcome)
		}

		result, outcome2, err := Provision(ctx, database, HashToken(secret), mintedAt.Add(2*time.Minute), fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		if outcome2 != Provisioned {
			t.Fatalf("Provision outcome = %v, want Provisioned", outcome2)
		}

		facts, err := GetCanaryUpgradeFacts(ctx, database, result.CanaryID)
		if err != nil {
			t.Fatalf("GetCanaryUpgradeFacts: %v", err)
		}
		if facts.Kind != agentkind.Honeypot {
			t.Errorf("Kind = %q, want %q", facts.Kind, agentkind.Honeypot)
		}
		if facts.SMBLure == nil || !*facts.SMBLure {
			t.Fatalf("SMBLure = %v, want true", facts.SMBLure)
		}
		if facts.SMBWorkgroup != "OFFICE" {
			t.Errorf("SMBWorkgroup = %q, want %q", facts.SMBWorkgroup, "OFFICE")
		}
		if facts.SMBShares != "public,backup,scans" {
			t.Errorf("SMBShares = %q, want %q", facts.SMBShares, "public,backup,scans")
		}
	})
}

// TestProvisionLeavesSMBLureUnknownWithoutASessionValue confirms the
// nil-means-unknown convention actually round-trips through Provision:
// an enrolment that never carried an SMB lure decision (a scanner, or
// any session minted before issue #54 existed) leaves the new canary's
// SMBLure nil, never a guessed false.
func TestProvisionLeavesSMBLureUnknownWithoutASessionValue(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
		secret, _ := contactedFixture(t, database, mintedAt)

		result, _, err := Provision(context.Background(), database, HashToken(secret), mintedAt.Add(2*time.Minute), fakeIssue)
		if err != nil {
			t.Fatalf("Provision: %v", err)
		}
		facts, err := GetCanaryUpgradeFacts(context.Background(), database, result.CanaryID)
		if err != nil {
			t.Fatalf("GetCanaryUpgradeFacts: %v", err)
		}
		if facts.SMBLure != nil {
			t.Fatalf("SMBLure = %v, want nil (unknown)", *facts.SMBLure)
		}
		if facts.SMBWorkgroup != "" || facts.SMBShares != "" {
			t.Errorf("SMBWorkgroup/SMBShares = %q/%q, want both empty", facts.SMBWorkgroup, facts.SMBShares)
		}
	})
}

// TestGetCanaryUpgradeFactsUnknownCanary confirms the same
// ErrCanaryNotFound stance GetCanaryKind and GetCanarySettingsHash take.
func TestGetCanaryUpgradeFactsUnknownCanary(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		_, err := GetCanaryUpgradeFacts(context.Background(), database, "no-such-canary")
		if !errors.Is(err, ErrCanaryNotFound) {
			t.Fatalf("GetCanaryUpgradeFacts on an unknown id: err = %v, want ErrCanaryNotFound", err)
		}
	})
}
