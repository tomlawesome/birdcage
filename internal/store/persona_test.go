package store

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/build/opencanary/personas"
	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/persona"
)

// This file is the store half of #141 slice 1 (ADR-0019): the persona a
// canary is enrolled with, its storage and the ports it registers.
//
// Names chosen here for the builder (the spec left them open):
//
//   - column `persona TEXT NOT NULL DEFAULT 'nas'` on both agents and
//     enrolment_sessions, one new migration per engine (0033_persona.sql);
//     the default is what backfills rows written before it, and what an
//     old binary's INSERT (no persona column) gets.
//   - store.Canary.Persona and store.EnrolmentSession.Persona, strings,
//     JSON field "persona" on the canary. Empty means "nas" on write.
//   - store.MintEnrolmentSessionWithPersona(ctx, db, name, lane, kind,
//     persona, baitNames, segmentProfile, smbLure, smbWorkgroup,
//     smbShares, now): MintEnrolmentSession's arguments with persona
//     after kind. MintEnrolmentSession itself stays as it is and mints
//     "nas". An unknown persona is an error and writes nothing.
//   - store.Provision copies the session's persona to the canary and
//     registers the persona's own port list (the "ports" of
//     build/opencanary/personas/<name>.json, comma-joined, ascending),
//     not agentkind's fixed Ports. That list includes 445 (the SMB lure),
//     which the honeypot profile's current "21,22,80" leaves out: the
//     profile's value for a honeypot is superseded, and the existing
//     happy-path test that compares against it needs the builder's edit.

func personaPortsString(t *testing.T, name string) string {
	t.Helper()
	p, err := persona.Load(personas.FS, name)
	if err != nil {
		t.Fatalf("persona.Load(%s): %v", name, err)
	}
	parts := make([]string, len(p.Ports))
	for i, n := range p.Ports {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

func provisionWithPersona(t *testing.T, database *db.DB, name string) string {
	t.Helper()
	ctx := context.Background()
	mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
	raw, session, err := MintEnrolmentSessionWithPersona(ctx, database, "persona-canary", "front-door", agentkind.Honeypot, name, "", "", nil, "", "", mintedAt)
	if err != nil {
		t.Fatalf("MintEnrolmentSessionWithPersona(%s): %v", name, err)
	}
	if session.Persona != name {
		t.Errorf("minted session Persona = %q, want %q", session.Persona, name)
	}
	secret, contacted, outcome, err := FirstContact(ctx, database, HashToken(raw), mintedAt.Add(time.Minute))
	if err != nil || outcome != Contacted {
		t.Fatalf("FirstContact = %v, %v, want Contacted", outcome, err)
	}
	if contacted.Persona != name {
		t.Errorf("contacted session Persona = %q, want %q (the enrolment session carries it to the agent's enrol)", contacted.Persona, name)
	}
	result, pOutcome, err := Provision(ctx, database, HashToken(secret), mintedAt.Add(2*time.Minute), fakeIssue)
	if err != nil || pOutcome != Provisioned {
		t.Fatalf("Provision = %v, %v, want Provisioned", pOutcome, err)
	}
	return result.CanaryID
}

// TestProvisionStoresThePersonaAndItsPorts: a server canary registers the
// server persona's list, a nas canary the nas list, and both read back
// their persona through ListCanaries and the scheduler's own port read.
func TestProvisionStoresThePersonaAndItsPorts(t *testing.T) {
	for _, name := range []string{"nas", "server"} {
		t.Run(name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				id := provisionWithPersona(t, database, name)

				var stored, ports string
				if err := database.QueryRow(`SELECT persona, ports FROM agents WHERE id = ?`, id).Scan(&stored, &ports); err != nil {
					t.Fatalf("scan agents row: %v", err)
				}
				if stored != name {
					t.Errorf("agents.persona = %q, want %q", stored, name)
				}
				if want := personaPortsString(t, name); ports != want {
					t.Errorf("agents.ports = %q, want the %s persona's list %q", ports, name, want)
				}

				canaries, err := ListCanaries(context.Background(), database, time.Now().UTC(), 24*time.Hour, "")
				if err != nil {
					t.Fatalf("ListCanaries: %v", err)
				}
				if got := findCanary(t, canaries, id).Persona; got != name {
					t.Errorf("ListCanaries Persona = %q, want %q", got, name)
				}

				// As readiness and the self-test read them. A server canary's list
				// includes 6379, so redis is self-tested.
				pending, err := ListPendingCanariesForSelfTest(context.Background(), database)
				if err != nil {
					t.Fatalf("ListPendingCanariesForSelfTest: %v", err)
				}
				var found bool
				for _, sc := range pending {
					if sc.ID != id {
						continue
					}
					found = true
					p, _ := persona.Load(personas.FS, name)
					want := p.Ports
					if len(sc.Ports) != len(want) {
						t.Fatalf("scheduler ports = %v, want %v", sc.Ports, want)
					}
					for i := range want {
						if sc.Ports[i] != want[i] {
							t.Errorf("scheduler ports = %v, want %v", sc.Ports, want)
							break
						}
					}
				}
				if !found {
					t.Fatalf("canary %s not among the pending canaries the scheduler reads", id)
				}
			})
		})
	}
}

// TestMintEnrolmentSessionRejectsAnUnknownPersonaAndWritesNothing: the
// store refuses what the CLI also refuses, so no path mints a session for
// a persona with no file.
func TestMintEnrolmentSessionRejectsAnUnknownPersonaAndWritesNothing(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		_, _, err := MintEnrolmentSessionWithPersona(context.Background(), database, "x", "y", agentkind.Honeypot, "nasx", "", "", nil, "", "", time.Now())
		if err == nil {
			t.Fatal("MintEnrolmentSessionWithPersona with persona nasx returned no error")
		}
		sessions, err := ListEnrolmentSessions(context.Background(), database)
		if err != nil {
			t.Fatalf("ListEnrolmentSessions: %v", err)
		}
		if len(sessions) != 0 {
			t.Errorf("%d enrolment sessions written, want none", len(sessions))
		}
	})
}

// TestMintEnrolmentSessionWithoutAPersonaMintsNas: the existing signature
// keeps working and means the default persona.
func TestMintEnrolmentSessionWithoutAPersonaMintsNas(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		_, session, err := MintEnrolmentSession(context.Background(), database, "x", "y", agentkind.Honeypot, "", "", nil, "", "", time.Now())
		if err != nil {
			t.Fatalf("MintEnrolmentSession: %v", err)
		}
		if session.Persona != "nas" {
			t.Errorf("Persona = %q, want nas", session.Persona)
		}
		sessions, err := ListEnrolmentSessions(context.Background(), database)
		if err != nil || len(sessions) != 1 {
			t.Fatalf("ListEnrolmentSessions = %v, %v", sessions, err)
		}
		if sessions[0].Persona != "nas" {
			t.Errorf("listed Persona = %q, want nas", sessions[0].Persona)
		}
	})
}

// TestExistingCanaryRowReadsBackNas is the migration proof, in the shape
// of TestOldBinaryInsertBackfillsHoneypotCanary: a row written without a
// persona column (every canary enrolled before this change, and an old
// binary's INSERT after it) reads back "nas", in the table and through
// ListCanaries.
func TestExistingCanaryRowReadsBackNas(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		enrolledAt := time.Now().UTC().Format(receivedAtLayout)
		if _, err := database.ExecContext(ctx, `
			INSERT INTO agents (id, name, lane, ports, heartbeat_interval_s, enrolled_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
			"pre-persona-canary", "old", "lan", "21,22,80", 60, enrolledAt); err != nil {
			t.Fatalf("insert canary without persona column: %v", err)
		}
		var got string
		if err := database.QueryRow(`SELECT persona FROM agents WHERE id = ?`, "pre-persona-canary").Scan(&got); err != nil {
			t.Fatalf("scan persona: %v", err)
		}
		if got != "nas" {
			t.Errorf("persona = %q, want the migration's default nas", got)
		}
		canaries, err := ListCanaries(ctx, database, time.Now().UTC(), 24*time.Hour, "")
		if err != nil {
			t.Fatalf("ListCanaries: %v", err)
		}
		if got := findCanary(t, canaries, "pre-persona-canary").Persona; got != "nas" {
			t.Errorf("ListCanaries Persona = %q, want nas", got)
		}
	})
}

// TestExistingEnrolmentSessionReadsBackNas is the same for a session that
// was minted before the column existed.
func TestExistingEnrolmentSessionReadsBackNas(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		createdAt := time.Now().UTC()
		if _, err := database.ExecContext(ctx, `
			INSERT INTO enrolment_sessions (id, token_hash, agent_name, lane, created_at, first_contact_deadline, state)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			"pre-persona-session", "deadbeef", "old", "lan",
			createdAt.Format(receivedAtLayout), createdAt.Add(5*time.Minute).Format(receivedAtLayout), string(EnrolmentStateMinted)); err != nil {
			t.Fatalf("insert session without persona column: %v", err)
		}
		var got string
		if err := database.QueryRow(`SELECT persona FROM enrolment_sessions WHERE id = ?`, "pre-persona-session").Scan(&got); err != nil {
			t.Fatalf("scan persona: %v", err)
		}
		if got != "nas" {
			t.Errorf("persona = %q, want nas", got)
		}
	})
}

// TestInsertCanaryWithoutAPersonaStoresNas: `birdcage agent add` and every
// fixture build a Canary with no persona; that is a nas.
func TestInsertCanaryWithoutAPersonaStoresNas(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		insertCanary(t, database, Canary{ID: "c1", Name: "c1", Lane: "l", Ports: "22", EnrolledAt: time.Now()})
		insertCanary(t, database, Canary{ID: "c2", Name: "c2", Lane: "l", Ports: "22", Persona: "server", EnrolledAt: time.Now()})
		canaries, err := ListCanaries(context.Background(), database, time.Now().UTC(), 24*time.Hour, "")
		if err != nil {
			t.Fatalf("ListCanaries: %v", err)
		}
		if got := findCanary(t, canaries, "c1").Persona; got != "nas" {
			t.Errorf("c1 Persona = %q, want nas", got)
		}
		if got := findCanary(t, canaries, "c2").Persona; got != "server" {
			t.Errorf("c2 Persona = %q, want server", got)
		}
	})
}
