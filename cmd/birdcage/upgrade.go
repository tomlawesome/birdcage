package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/ca"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/runcmd"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/term"
)

// startupUpgradeConfig is issue #54's server-side counterpart to what
// runCanaryEnrol (canary.go) reads at CLI time: the same advertise host,
// enrolment port, CA pin and image references, resolved once from the
// running server's own configuration so the canary page's upgrade command
// names exactly what a fresh `birdcage agent enrol` from this server
// would print. `agent upgrade-command` resolves the same through
// cliUpgradeConfig below.
//
// The images are read through getenv with the same variables and
// defaults enrolment uses (agentkind.Profile.ImageEnv/DefaultImage,
// runcmd's EnvHolderImage and friends) -- `agent enrol` run with `docker
// exec` inherits this container's environment, so the two agree unless
// an operator overrides one on the exec line alone.
//
// Returns the zero value -- no command printed -- when there is nothing a
// canary could be told to reach: ingest (and so enrolment) off, no
// BIRDCAGE_ADVERTISE_HOST, no CA, or an enrolment address with no port.
// The same conditions runCanaryEnrol refuses on.
func startupUpgradeConfig(cfg startupConfig, birdcageCA *ca.CA, getenv func(string) string) api.UpgradeConfig {
	if cfg.ingestAddr == "" || cfg.advertiseHost == "" || birdcageCA == nil {
		return api.UpgradeConfig{}
	}
	_, enrolPort, err := net.SplitHostPort(cfg.enrolAddr)
	if err != nil || enrolPort == "" {
		return api.UpgradeConfig{}
	}

	orDefault := func(name, def string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return def
	}
	images := make(map[agentkind.Kind]string)
	for _, kind := range agentkind.Kinds() {
		if profile, ok := agentkind.Lookup(kind); ok {
			images[kind] = orDefault(profile.ImageEnv, agentkind.DefaultImageAt(profile.ImageName, version))
		}
	}
	return api.UpgradeConfig{
		AdvertiseHost:   cfg.advertiseHost,
		EnrolPort:       enrolPort,
		Pin:             birdcageCA.Pin(),
		AgentImages:     images,
		HolderImage:     orDefault(runcmd.EnvHolderImage, agentkind.DefaultImageAt("holder", version)),
		OpenCanaryImage: orDefault(runcmd.EnvOpenCanaryImage, agentkind.DefaultImageAt("opencanary", version)),
		SMBLureImage:    orDefault(runcmd.EnvSMBLureImage, agentkind.DefaultImageAt("smb-lure", version)),
	}
}

// cliUpgradeConfig is startupUpgradeConfig for `birdcage agent
// upgrade-command`, run with `docker exec` beside the server and so
// reading the same environment the server started from: the same
// ingest, enrolment and advertise settings, the same CA directory, the
// same image overrides. Unlike the server, which answers "no command"
// quietly, it says what is missing. database is checked, as at start-up,
// before the CA loads, so a lost CA is refused rather than replaced
// (#214).
func cliUpgradeConfig(ctx context.Context, getenv func(string) string, database *db.DB) (api.UpgradeConfig, error) {
	caDir := getenv(envCADir)
	if caDir == "" {
		caDir = defaultCADir
	}
	if err := checkCAContinuity(ctx, caDir, database); err != nil {
		return api.UpgradeConfig{}, err
	}
	birdcageCA, _, err := ca.Load(caDir, nil)
	if err != nil {
		return api.UpgradeConfig{}, fmt.Errorf("load CA (%s=%q): %w", envCADir, caDir, err)
	}
	enrolAddr := getenv(envEnrolAddr)
	if enrolAddr == "" {
		enrolAddr = defaultEnrolAddr
	}
	cfg := startupUpgradeConfig(startupConfig{
		ingestAddr:    getenv(envIngestAddr),
		enrolAddr:     enrolAddr,
		advertiseHost: getenv(envAdvertiseHost),
	}, birdcageCA, getenv)
	if !cfg.Usable() {
		return api.UpgradeConfig{}, fmt.Errorf("cannot print an upgrade command: %s and %s must be set and %s=%q must name a port, as for `birdcage agent enrol`",
			envIngestAddr, envAdvertiseHost, envEnrolAddr, enrolAddr)
	}
	return cfg, nil
}

// runAgentUpgradeCommand implements `birdcage agent upgrade-command
// <agent_id>` (issue #54, ADR-0012's B4 amendment): mints a single-use
// upgrade token for the agent, valid for store.UpgradeTokenTTL, and
// prints the agent's whole upgrade command with the token in it -- one
// block to copy from here and paste on the agent's host.
//
// A CLI on the birdcage host rather than a button on the canary page:
// minting is a state change, and the dashboard API stays read-only
// (owner, 2026-09-26, #8: a read API token is answered by the same
// handler) -- the same reason `agent settings set` is a CLI. It also keeps minting away from anything an
// agent credential can reach, so a copied credential can never open a
// window for itself.
//
// A honeypot with no recorded lure hostname and address (one enrolled
// before they were kept) is refused unless --hostname and --address are
// given; they are validated, and written in the same transaction as the
// token, only if still none is recorded, so a failed run records nothing.
//
// --network records the Docker network the holder joins (#334), or replaces
// the recorded one, in that same transaction. A recorded network that cannot
// be used is refused before the mint, until --network replaces it.
//
// Only an agent birdcage already shows as agent_out_of_date gets one
// (store.ErrAgentNotBehind). Everything read-only happens first, so a
// failure before the mint burns nothing; the mint and its audit row
// commit together; the command is printed only after that commit. The
// command goes to stdout alone, so it can be copied or redirected whole;
// the note saying how long it is good for goes to stderr, before it.
func runAgentUpgradeCommand(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	const usage = "usage: birdcage agent upgrade-command <agent_id> [--hostname <hostname> --address <address>] [--network <name>]"
	fs := flag.NewFlagSet("agent upgrade-command", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	hostnameFlag := fs.String("hostname", "", "hostname the lure's banners show (a canary enrolled before #141 only)")
	addressFlag := fs.String("address", "", "address the lure's banners show (a canary enrolled before #141 only)")
	networkFlag := fs.String("network", "", "Docker network on the canary's host the address holder joins; recorded for later upgrades")
	// The agent id comes first; flags follow it.
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		return errors.New(usage)
	}
	agentID := args[0]
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		return errors.New(usage)
	}
	if (*hostnameFlag == "") != (*addressFlag == "") {
		return errors.New("--hostname and --address go together: give both or neither")
	}
	// Whether it was given, not whether it is empty: `--network ""` is
	// refused by the name check, like any other unusable name.
	networkSet := false
	fs.Visit(func(f *flag.Flag) { networkSet = networkSet || f.Name == "network" })

	database, err := openCanaryDB()
	if err != nil {
		return err
	}
	defer closeCanaryDB(database)

	ctx := context.Background()
	cfg, err := cliUpgradeConfig(ctx, getenv, database)
	if err != nil {
		return err
	}

	// #141: a honeypot with no recorded lure identity would be handed the
	// image's baked conf (placeholder hostname and address). Refuse until
	// the operator supplies both, then record them so later upgrades and
	// the canary page render the same conf.
	var (
		newConf        []byte
		recordIdentity bool
	)
	facts, err := store.GetCanaryUpgradeFacts(ctx, database, agentID)
	if err != nil {
		if errors.Is(err, store.ErrCanaryNotFound) {
			return fmt.Errorf("unknown agent %s", term.Escape(agentID))
		}
		return err
	}
	if networkSet && facts.Kind != agentkind.Honeypot {
		return fmt.Errorf("--network applies to a %s only: agent %s is a %s",
			agentkind.Honeypot, term.Escape(agentID), term.Escape(string(facts.Kind)))
	}
	if facts.Kind == agentkind.Honeypot && (facts.LureHostname == "" || facts.LureAddress == "") {
		if *hostnameFlag == "" {
			return fmt.Errorf("agent %s has no recorded lure hostname or address (it was enrolled before they were kept): give --hostname and --address, the name and address its lure should show, so the upgrade delivers the right conf",
				term.Escape(agentID))
		}
		// Validated and rendered now; written with the token below, in
		// one transaction, so a failed run records nothing.
		var rerr error
		if newConf, rerr = renderPersonaConf(facts.Persona, *hostnameFlag, *addressFlag); rerr != nil {
			return rerr
		}
		recordIdentity = true
	} else if *hostnameFlag != "" {
		return fmt.Errorf("agent %s already has a recorded lure identity (%s, %s); --hostname and --address are only for one that has none",
			term.Escape(agentID), term.Escape(facts.LureHostname), term.Escape(facts.LureAddress))
	}

	in, err := api.UpgradeInputFor(ctx, database, cfg, agentID)
	if err != nil {
		if errors.Is(err, store.ErrCanaryNotFound) {
			return fmt.Errorf("unknown agent %s", term.Escape(agentID))
		}
		return err
	}
	if recordIdentity {
		in.OpenCanaryConf = newConf
	}
	if networkSet {
		in.HolderNetwork = *networkFlag
	}
	// Checked here, before the mint, whether the network came from the flag
	// or the database; the error never repeats a stored value.
	if networkSet || in.HolderNetwork != "" {
		in.HolderAddress = facts.LureAddress
		if recordIdentity {
			in.HolderAddress = *addressFlag
		}
		if err := runcmd.CheckHolderNetwork(in.HolderNetwork, in.HolderAddress); err != nil {
			if networkSet {
				return err
			}
			return fmt.Errorf("the network recorded for agent %s cannot be used, so no upgrade token was minted; run the command again with --network and the right name: %w",
				term.Escape(agentID), err)
		}
	}

	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	committed := false
	defer rollbackCanaryTx(tx, &committed)

	now := time.Now().UTC()
	raw, tok, err := store.MintUpgradeToken(ctx, tx, agentID, version, now)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrCanaryNotFound):
			return fmt.Errorf("unknown agent %s", term.Escape(agentID))
		case errors.Is(err, store.ErrAgentNotBehind):
			return fmt.Errorf("agent %s is not behind birdcage %s: there is nothing to upgrade, so no upgrade token was minted",
				term.Escape(agentID), term.Escape(version))
		}
		return fmt.Errorf("mint upgrade token: %w", err)
	}
	if recordIdentity {
		if err := store.SetCanaryLureIdentity(ctx, tx, agentID, *hostnameFlag, *addressFlag); err != nil {
			if errors.Is(err, store.ErrLureIdentityRecorded) {
				return fmt.Errorf("agent %s already has a recorded lure identity (another run got there first); nothing was written and no upgrade token was minted: run the command again without --hostname and --address",
					term.Escape(agentID))
			}
			return err
		}
	}
	if networkSet {
		if err := store.SetCanaryLureNetwork(ctx, tx, agentID, *networkFlag); err != nil {
			return err
		}
	}
	reason := fmt.Sprintf("minted via CLI; single use, valid until %s; its window would cover agent builds %q and %q",
		tok.ExpiresAt.Format(time.RFC3339), tok.FromVersion, tok.ToVersion)
	if recordIdentity {
		reason += fmt.Sprintf("; recorded lure identity hostname %q, address %q (--hostname, --address)", *hostnameFlag, *addressFlag)
	}
	if networkSet {
		reason += fmt.Sprintf("; recorded holder network %q (--network)", *networkFlag)
	}
	if _, err := audit.Append(ctx, tx, audit.Entry{
		Action:      "canary.upgrade_token_minted",
		Target:      agentID,
		Reason:      reason,
		TriggeredBy: "cli",
		CreatedAt:   now,
	}); err != nil {
		return fmt.Errorf("record mint audit entry: %w", err)
	}

	in.UpgradeToken = raw
	var script strings.Builder
	if err := runcmd.Upgrade(&script, in); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	committed = true

	_, _ = fmt.Fprintf(stderr, "Upgrade command for agent %s, from %s to %s. It carries a single-use upgrade token, valid until %s (%d minutes). Paste the whole block on the agent's host, as one paste:\n",
		term.Escape(agentID), term.Escape(tok.FromVersion), term.Escape(tok.ToVersion),
		tok.ExpiresAt.Format(time.RFC3339), int(store.UpgradeTokenTTL/time.Minute))
	_, err = io.WriteString(stdout, script.String())
	return err
}
