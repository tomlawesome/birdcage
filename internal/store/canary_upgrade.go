// Package store: this file is issue #54's read path for the canary
// page's "upgrade this canary" command -- the copy-and-paste script that
// pulls birdcage's current images and recreates a canary's containers
// when its agent is running an older build than birdcage itself. The
// script is built by internal/runcmd.Upgrade, which needs three things
// no existing read path hands back together: the canary's own kind, and
// its enrolment-time SMB lure identity (on/off, workgroup, share names)
// -- everything else Upgrade needs (bait names, segment profile) is
// already ListCanarySettings' job, and the rest (birdcage's own
// advertise host, CA pin, image refs) is runtime configuration the
// caller already holds, not a per-canary fact at all.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
)

// CanaryUpgradeFacts is GetCanaryUpgradeFacts' return value.
type CanaryUpgradeFacts struct {
	Kind agentkind.Kind

	// Persona, LureHostname and LureAddress (#141) are what the lure conf
	// was rendered with at enrol. The hostname and address are empty for a
	// canary enrolled before they were recorded.
	Persona      string
	LureHostname string
	LureAddress  string

	// LureNetwork (#334) is the Docker network the address holder joins,
	// empty when none was recorded. As stored: runcmd checks it before
	// anything prints it.
	LureNetwork string

	// SMBLure is nil when this canary's SMB lure identity is unknown --
	// either it predates issue #54 (enrolled_at earlier than the
	// migration that added smb_lure, so nothing was ever recorded) or its
	// kind has no lure at all (a scanner). A caller must treat nil as
	// "check, don't guess" (owner, 2026-09-27), never silently as false.
	SMBLure *bool

	// SMBWorkgroup and SMBShares (comma-joined) are set only when SMBLure
	// is non-nil and true; empty in every other case.
	SMBWorkgroup string
	SMBShares    string
}

// GetCanaryUpgradeFacts reads canaryID's own kind and SMB lure identity
// back from the agents row store.Provision wrote at enrolment (or, for a
// canary added before issue #54, the NULLs that migration left behind).
// Returns ErrCanaryNotFound for an unknown id, matching GetCanaryKind's
// and GetCanarySettingsHash's own stance.
func GetCanaryUpgradeFacts(ctx context.Context, database *db.DB, canaryID string) (CanaryUpgradeFacts, error) {
	var (
		kind         string
		smbLure      *int
		smbWorkgroup *string
		smbShares    *string
		persona      string
		lureHostname *string
		lureAddress  *string
		lureNetwork  *string
	)
	row := database.QueryRowContext(ctx, `SELECT kind, smb_lure, smb_workgroup, smb_shares, persona, lure_hostname, lure_address, lure_network FROM agents WHERE id = ?`, canaryID)
	if err := row.Scan(&kind, &smbLure, &smbWorkgroup, &smbShares, &persona, &lureHostname, &lureAddress, &lureNetwork); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CanaryUpgradeFacts{}, ErrCanaryNotFound
		}
		return CanaryUpgradeFacts{}, fmt.Errorf("scan canary upgrade facts: %w", err)
	}
	facts := CanaryUpgradeFacts{Kind: agentkind.Kind(kind), Persona: persona}
	if lureHostname != nil {
		facts.LureHostname = *lureHostname
	}
	if lureAddress != nil {
		facts.LureAddress = *lureAddress
	}
	if lureNetwork != nil {
		facts.LureNetwork = *lureNetwork
	}
	if smbLure != nil {
		enabled := *smbLure != 0
		facts.SMBLure = &enabled
	}
	if smbWorkgroup != nil {
		facts.SMBWorkgroup = *smbWorkgroup
	}
	if smbShares != nil {
		facts.SMBShares = *smbShares
	}
	return facts, nil
}

// ErrLureIdentityRecorded: the canary already has a lure identity (or the
// write matched no row), so nothing was written.
var ErrLureIdentityRecorded = errors.New("store: the canary already has a recorded lure identity")

// SetCanaryLureIdentity records the hostname and address a canary's lure
// conf is rendered with (#141), only when none is recorded yet, so an
// identity is never overwritten. Call it in the transaction that mints the
// upgrade token. Returns ErrLureIdentityRecorded when no row was changed.
func SetCanaryLureIdentity(ctx context.Context, database db.Conn, canaryID, hostname, address string) error {
	res, err := database.ExecContext(ctx, `UPDATE agents SET lure_hostname = ?, lure_address = ? WHERE id = ? AND lure_hostname IS NULL`, hostname, address, canaryID)
	if err != nil {
		return fmt.Errorf("record lure identity: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrLureIdentityRecorded
	}
	return nil
}

// SetCanaryLureNetwork records the Docker network a canary's address holder
// joins (#334), replacing any recorded before: unlike the lure identity, it
// is a fact about the canary's host that changes when the canary moves. Call
// it in the transaction that mints the upgrade token, with a name
// runcmd.CheckHolderNetwork accepted.
func SetCanaryLureNetwork(ctx context.Context, database db.Conn, canaryID, network string) error {
	res, err := database.ExecContext(ctx, `UPDATE agents SET lure_network = ? WHERE id = ?`, network, canaryID)
	if err != nil {
		return fmt.Errorf("record lure network: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrCanaryNotFound
	}
	return nil
}
