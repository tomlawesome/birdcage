package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/store"
)

const (
	authUsage               = "usage: birdcage auth reset | reseal | forget-browsers <account>"
	authResetUsage          = "usage: birdcage auth reset"
	authForgetBrowsersUsage = "usage: birdcage auth forget-browsers <account>"
)

// errAuthResetDeclined is the operator answering anything but `reset`:
// a non-zero exit after the plain line already printed under the prompt.
var errAuthResetDeclined = errors.New("auth reset not confirmed")

// runAuth dispatches `birdcage auth <reset|reseal|forget-browsers>` (#164,
// #313, #189).
func runAuth(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		return errors.New(authUsage)
	}
	switch args[0] {
	case "reset":
		return runAuthResetCommand(args[1:], stdin, stdout, stderr)
	case "reseal":
		return runAuthResealCommand(args[1:], stdin, stdout, stderr)
	case "forget-browsers":
		return runAuthForgetBrowsersCommand(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown auth subcommand %q (want reset, reseal or forget-browsers)", args[0])
	}
}

// readAuthCommandKey reads and checks the sign-in key an `auth` subcommand
// opens the stores with. need ends the error for an unset key file: which
// command needs the key, and what for.
func readAuthCommandKey(need string, stderr io.Writer) ([]byte, error) {
	keyFile := os.Getenv(envAuthKeyFile)
	if keyFile == "" {
		return nil, fmt.Errorf("%s is not set: %s", envAuthKeyFile, need)
	}
	key, err := readSecretFile(slog.New(slog.NewTextHandler(stderr, nil)), envAuthKeyFile, keyFile, false)
	if err != nil {
		return nil, err
	}
	if len(key) < persist.MinKeyBytes {
		return nil, fmt.Errorf("%s=%q holds %d bytes; it must hold at least %d", envAuthKeyFile, keyFile, len(key), persist.MinKeyBytes)
	}
	return key, nil
}

// runAuthResetCommand implements `birdcage auth reset` (#164, design call
// note 63632), the same shape as `ca reset`: the deliberate way past
// checkStartupAuthContinuity when the accounts are lost for good on a
// database that is in use. It refuses when an account exists or the
// database is new (nothing to reset); asks the operator to type `reset`;
// then, in one transaction, records the acknowledgement the guard looks
// for (a settings row) and one audit row. It deletes nothing: agents, findings and history
// are kept. It prints no setup code; the next server start logs one. The
// acknowledgement is spent once an account exists, so it is not a standing
// off switch.
func runAuthResetCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		return errors.New(authResetUsage)
	}
	key, err := readAuthCommandKey("auth reset needs the sign-in key to read the accounts", stderr)
	if err != nil {
		return err
	}

	database, err := openCanaryDB()
	if err != nil {
		return err
	}
	defer closeCanaryDB(database)

	ctx := context.Background()
	accounts, err := auth.AccountCount(ctx, database, key)
	if err != nil {
		return err
	}
	if accounts > 0 {
		return fmt.Errorf("nothing to reset: %d sign-in account(s) exist; auth reset is only for accounts lost with no backup", accounts)
	}
	history, err := store.ReadAccountHistory(ctx, database)
	if err != nil {
		return err
	}
	if !history.InUse() {
		return errors.New("nothing to reset: no account has existed on this database, so start-up issues a setup code by itself")
	}

	_, _ = fmt.Fprintf(stdout, "No sign-in account exists, but this database has had one before (%s).\n"+
		"If this follows a restore, stop: put the right database back (docs/configuration.md, Backup and restore).\n"+
		"Continuing lets the next start issue a setup code, and whoever uses it becomes a new admin. Agents, findings and history are kept.\n"+
		"Type reset to continue: ", describeAccountHistory(history))
	if !readConfirmation(stdin, "reset") {
		_, _ = fmt.Fprintln(stderr, "\nnot confirmed; nothing changed")
		return errAuthResetDeclined
	}

	now := time.Now().UTC()
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	committed := false
	defer rollbackCanaryTx(tx, &committed)

	if err := store.RecordAccountsReset(ctx, tx, now); err != nil {
		return err
	}
	if _, err := audit.Append(ctx, tx, audit.Entry{
		Action:      "auth.reset",
		Target:      "accounts",
		Reason:      fmt.Sprintf("accounts lost after one had existed (%s); operator confirmed a new first admin", describeAccountHistory(history)),
		TriggeredBy: "cli",
		CreatedAt:   now,
	}); err != nil {
		return fmt.Errorf("record auth reset audit entry: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	committed = true

	_, _ = fmt.Fprintln(stdout, "reset recorded; the next start writes a setup code to its log for the new first admin")
	return nil
}

// runAuthForgetBrowsersCommand implements `birdcage auth forget-browsers
// <account>` (#189): the way back for an admin whose sign-in is held as
// unusual when no other admin can allow it. It forgets the browsers and
// countries the account has signed in from, with any held sign-in and
// allowance, and changes no password, second step or session. The change
// and its audit row are one transaction. A running server picks it up
// without a restart.
func runAuthForgetBrowsersCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) != 1 {
		return errors.New(authForgetBrowsersUsage)
	}
	key, err := readAuthCommandKey("auth forget-browsers needs the sign-in key to read the accounts", stderr)
	if err != nil {
		return err
	}

	database, err := openCanaryDB()
	if err != nil {
		return err
	}
	defer closeCanaryDB(database)

	ctx := context.Background()
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	committed := false
	defer rollbackCanaryTx(tx, &committed)

	username, err := auth.ForgetBrowsers(tx, key, args[0])
	if err != nil {
		return err
	}
	if _, err := audit.Append(ctx, tx, audit.Entry{
		Action:      "auth.browsers_forgotten",
		Target:      username,
		Reason:      "remembered browsers and countries, any held sign-in and any allowance forgotten",
		TriggeredBy: "cli",
		CreatedAt:   time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("record auth forget-browsers audit entry: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	committed = true

	_, _ = fmt.Fprintf(stdout, "Remembered browsers for %q forgotten: the next sign-in from any browser is not held.\n", username)
	return nil
}
