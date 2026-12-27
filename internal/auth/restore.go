package auth

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/tomlawesome/gauntlet"

	"github.com/tomlawesome/birdcage/internal/db"
)

// The restore guard (issue #164, notes 63632 and 63923) asks how many
// accounts exist; the markers it weighs that against live in
// internal/store (accountmarkers.go).

// AccountCount opens the sealed accounts store read-only with key and
// says how many accounts it holds. No code is announced and nothing is
// written. Accounts in the old sealed format are refused, as Open does.
func AccountCount(ctx context.Context, database *db.DB, key []byte) (int, error) {
	if err := checkKeyLength(key); err != nil {
		return 0, err
	}
	// Read only: old-format accounts are refused here, not rewritten
	// (#313); only `birdcage auth reseal` rewrites them.
	keys, err := flooredKeyring(key)
	if err != nil {
		return 0, err
	}
	backend, err := sealedStore(database, keys, storeAccounts)
	if err != nil {
		return 0, err
	}
	users, err := gauntlet.OpenStore(backend, gauntlet.Options{
		Log:          slog.New(slog.DiscardHandler),
		ProductName:  productName,
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		return 0, fmt.Errorf("auth: open accounts: %w", explainSealError(storeAccounts, err))
	}
	return users.Count(), nil
}
