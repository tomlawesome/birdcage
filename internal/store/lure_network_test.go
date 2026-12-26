package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
)

// #334: lure_network sits beside lure_address on enrolment_sessions and
// agents. Provision carries the session's value to the agent, and
// GetCanaryUpgradeFacts reads it as CanaryUpgradeFacts.LureNetwork (the
// builder's name, beside LureAddress). Written with raw SQL here so the
// test does not fix the name of a setter.

func provisionWithNetwork(t *testing.T, database *db.DB, network string) string {
	t.Helper()
	ctx := context.Background()
	mintedAt := mustParse(t, "2026-01-01T00:00:00Z")
	raw, session, err := MintEnrolmentSessionWithPersona(ctx, database, "net-canary", "front-door", agentkind.Honeypot, "nas", "", "", nil, "", "", mintedAt)
	if err != nil {
		t.Fatalf("MintEnrolmentSessionWithPersona: %v", err)
	}
	if err := SetEnrolmentSessionLureIdentity(ctx, database, session.ID, "office-nas", "192.0.2.30"); err != nil {
		t.Fatalf("SetEnrolmentSessionLureIdentity: %v", err)
	}
	if network != "" {
		if _, err := database.ExecContext(ctx, `UPDATE enrolment_sessions SET lure_network = ? WHERE id = ?`, network, session.ID); err != nil {
			t.Fatalf("set enrolment_sessions.lure_network: %v", err)
		}
	}
	secret, _, outcome, err := FirstContact(ctx, database, HashToken(raw), mintedAt.Add(60e9))
	if err != nil || outcome != Contacted {
		t.Fatalf("FirstContact = %v, %v", outcome, err)
	}
	result, pOutcome, err := Provision(ctx, database, HashToken(secret), mintedAt.Add(120e9), fakeIssue)
	if err != nil || pOutcome != Provisioned {
		t.Fatalf("Provision = %v, %v", pOutcome, err)
	}
	return result.CanaryID
}

func TestProvisionCarriesTheLureNetworkToTheAgent(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		id := provisionWithNetwork(t, database, "canary-lan")
		var stored sql.NullString
		if err := database.QueryRow(`SELECT lure_network FROM agents WHERE id = ?`, id).Scan(&stored); err != nil {
			t.Fatalf("read agents.lure_network: %v", err)
		}
		if stored.String != "canary-lan" {
			t.Errorf("agents.lure_network = %v, want canary-lan", stored)
		}
		facts, err := GetCanaryUpgradeFacts(context.Background(), database, id)
		if err != nil {
			t.Fatalf("GetCanaryUpgradeFacts: %v", err)
		}
		if facts.LureNetwork != "canary-lan" || facts.LureAddress != "192.0.2.30" {
			t.Errorf("facts network/address = %q / %q, want canary-lan / 192.0.2.30", facts.LureNetwork, facts.LureAddress)
		}
	})
}

func TestProvisionWithNoLureNetworkLeavesNull(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		id := provisionWithNetwork(t, database, "")
		var stored sql.NullString
		if err := database.QueryRow(`SELECT lure_network FROM agents WHERE id = ?`, id).Scan(&stored); err != nil {
			t.Fatalf("read agents.lure_network: %v", err)
		}
		if stored.Valid {
			t.Errorf("agents.lure_network = %q, want NULL", stored.String)
		}
		facts, err := GetCanaryUpgradeFacts(context.Background(), database, id)
		if err != nil {
			t.Fatalf("GetCanaryUpgradeFacts: %v", err)
		}
		if facts.LureNetwork != "" {
			t.Errorf("facts.LureNetwork = %q, want empty", facts.LureNetwork)
		}
	})
}
