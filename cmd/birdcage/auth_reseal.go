package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/db"
)

const (
	authResealUsage   = "usage: birdcage auth reseal"
	authResealNothing = "nothing to re-seal: the sign-in data is already in the current format"
)

// errAuthResealDeclined is the operator answering anything but `reseal`:
// a non-zero exit after the plain line already printed under the prompt.
var errAuthResealDeclined = errors.New("auth reseal not confirmed")

// runAuthResealCommand implements `birdcage auth reseal` (#313): the one
// way sign-in data in the old sealed format, which the server and `auth
// reset` refuse, is accepted. birdcage cannot tell data an upgrade left
// behind from an old copy somebody put back, so the operator says which it
// is, by typing `reseal` after reading what is old. Every store is checked
// under the key before the prompt and again before the first write. It
// touches nothing but the sign-in stores and one audit row: not the reset
// acknowledgement, not the accounts-initialised marker, and no code.
func runAuthResealCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		return errors.New(authResealUsage)
	}
	key, err := readAuthCommandKey("auth reseal needs the sign-in key to read the sign-in data", stderr)
	if err != nil {
		return err
	}

	database, err := openCanaryDB()
	if err != nil {
		return err
	}
	defer closeCanaryDB(database)

	ctx := context.Background()
	seals, err := auth.CheckSeals(ctx, database, key)
	if err != nil {
		return err
	}
	if len(seals.Old)+len(seals.Current) == 0 {
		// Most likely the wrong database: saying "nothing to re-seal"
		// would leave the operator with a server that still refuses.
		return fmt.Errorf("no sign-in data in this database: check that this command uses the same %s or %s as the server", envDBPath, envDatabaseURL)
	}
	if len(seals.Old) == 0 {
		_, _ = fmt.Fprintln(stdout, authResealNothing)
		return nil
	}

	_, _ = fmt.Fprintf(stdout, "Sign-in data in the old sealed format: %s.\n", strings.Join(seals.Old, ", "))
	if len(seals.Current) > 0 {
		_, _ = fmt.Fprintf(stdout, "Already in the current format: %s. Release 0.2.1 or later has rewritten this database before, "+
			"so either a rewrite was interrupted or an old copy has been put back since.\n", strings.Join(seals.Current, ", "))
	}
	_, _ = fmt.Fprint(stdout, "Continue only if you have just upgraded from a release before 0.2.1, or you put back a backup made by one yourself.\n"+
		"If you did neither, stop: someone has put an old copy back, and continuing makes its accounts, passwords and API tokens the current ones.\n"+
		"Type reseal to continue: ")
	if !readConfirmation(stdin, "reseal") {
		_, _ = fmt.Fprintln(stderr, "\nnot confirmed; nothing changed")
		return errAuthResealDeclined
	}

	rewritten, err := auth.ResealOld(ctx, database, key)
	for _, name := range rewritten {
		_, _ = fmt.Fprintf(stdout, "re-sealed the %s store in the current format\n", name)
	}
	if err != nil {
		// Stores rewritten before the failure are accepted data now, so
		// they are on record even though the command failed.
		if len(rewritten) > 0 {
			if auditErr := recordAuthReseal(ctx, database, rewritten); auditErr != nil {
				return fmt.Errorf("%w; the audit entry could not be written: %w", err, auditErr)
			}
		}
		return err
	}
	if len(rewritten) == 0 {
		// Another run finished it while this one waited: no rewrite, so
		// no audit row claiming one.
		_, _ = fmt.Fprintln(stdout, authResealNothing)
		return nil
	}

	// After the rewrite, so the row never claims one that did not happen.
	if err := recordAuthReseal(ctx, database, rewritten); err != nil {
		return fmt.Errorf("the sign-in data was re-sealed, but the audit entry could not be written: %w", err)
	}
	_, _ = fmt.Fprintln(stdout, "done; start birdcage again")
	return nil
}

// recordAuthReseal writes the one audit row for the stores rewritten, in a
// transaction of its own.
func recordAuthReseal(ctx context.Context, database *db.DB, stores []string) error {
	tx, err := database.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	committed := false
	defer rollbackCanaryTx(tx, &committed)

	if _, err := audit.Append(ctx, tx, audit.Entry{
		Action:      "auth.reseal",
		Target:      "sign-in data",
		Reason:      fmt.Sprintf("sign-in data in the old sealed format (%s) rewritten in the current format; operator confirmed", strings.Join(stores, ", ")),
		TriggeredBy: "cli",
		CreatedAt:   time.Now().UTC(),
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	committed = true
	return nil
}
