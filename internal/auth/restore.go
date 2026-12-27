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
	users, err := openAccountsQuietly(database, key)
	if err != nil {
		return 0, err
	}
	return users.Count(), nil
}

// openAccountsQuietly opens the sealed accounts store for a command that
// runs beside the server: no code is announced and nothing is logged.
// Old-format accounts are refused here, not rewritten (#313); only
// `birdcage auth reseal` rewrites them. Opening writes nothing.
func openAccountsQuietly(database db.Conn, key []byte) (*gauntlet.Store, error) {
	keys, err := flooredKeyring(key)
	if err != nil {
		return nil, err
	}
	backend, err := sealedStore(database, keys, storeAccounts)
	if err != nil {
		return nil, err
	}
	users, err := gauntlet.OpenStore(backend, gauntlet.Options{
		Log:          slog.New(slog.DiscardHandler),
		ProductName:  productName,
		OnSetupCode:  gauntlet.SetupCodeFunc(func(string) {}),
		OnUnlockCode: gauntlet.UnlockCodeFunc(func(string, string) {}),
	})
	if err != nil {
		return nil, fmt.Errorf("auth: open accounts: %w", explainSealError(storeAccounts, err))
	}
	return users, nil
}

// ForgetBrowsers makes the named account forget the browsers and countries
// it has signed in from, with any held sign-in and any allowance of the
// next one, so its next sign-in is not held (#189). It returns the
// account's name as stored. Given a transaction, the change is part of it.
func ForgetBrowsers(database db.Conn, key []byte, username string) (string, error) {
	if err := checkKeyLength(key); err != nil {
		return "", err
	}
	users, err := openAccountsQuietly(database, key)
	if err != nil {
		return "", err
	}
	user, ok := users.ByUsername(username)
	if !ok {
		return "", fmt.Errorf("no account named %q", username)
	}
	if err := users.ClearKnownBrowsers(user.ID); err != nil {
		return "", fmt.Errorf("auth: forget remembered browsers: %w", err)
	}
	return user.Username, nil
}
