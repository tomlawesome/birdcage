package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/tomlawesome/gauntlet/persist"

	"github.com/tomlawesome/birdcage/internal/db"
)

// The two functions behind `birdcage auth reseal` (#313), the only way
// sign-in data in the old sealed format is accepted. They alone open a
// store without the floor (sealFloor). Old data left by an upgrade and an
// old copy put back by someone who can write to the database are the same
// bytes, so nothing here can tell them apart: the operator's confirmation
// in the command is what does.

// SealReport lists the sign-in stores by how their stored document is
// sealed, each list in the order accounts, tokens, signins. A store never
// written is in neither list.
type SealReport struct{ Old, Current []string }

// CheckSeals reads every sign-in store and writes nothing. A store is Old
// when its document is below the floor and opens under key without the
// floor. Any store that does not open under key is an error, in the same
// wording Open gives.
func CheckSeals(ctx context.Context, database *db.DB, key []byte) (SealReport, error) {
	if err := checkKeyLength(key); err != nil {
		return SealReport{}, err
	}
	floored, err := flooredKeyring(key)
	if err != nil {
		return SealReport{}, err
	}
	unfloored, err := persist.NewKeyring(key)
	if err != nil {
		return SealReport{}, fmt.Errorf("auth: sign-in key: %w", err)
	}

	var report SealReport
	for _, name := range storeNames {
		snap, err := loadStore(ctx, database, floored, name)
		old := errors.Is(err, persist.ErrSealTooOld)
		if old {
			// The floor is judged before the key is tried, so the key is
			// tried here.
			_, err = loadStore(ctx, database, unfloored, name)
		}
		switch {
		case err != nil:
			return SealReport{}, fmt.Errorf("auth: open the %s store: %w", name, explainSealError(name, err))
		case old:
			report.Old = append(report.Old, name)
		case snap.Exists:
			report.Current = append(report.Current, name)
		}
	}
	return report, nil
}

// ResealOld rewrites every Old store in the current format and returns
// the names rewritten, in order. It runs CheckSeals first and writes
// nothing if that fails. Running it again rewrites nothing. If a write
// fails part-way, the names already rewritten come back with the error,
// and running it again finishes the rest.
//
// Only the `auth reseal` command may call it, once the operator has
// confirmed: it makes whatever old data is stored the current data.
func ResealOld(ctx context.Context, database *db.DB, key []byte) ([]string, error) {
	report, err := CheckSeals(ctx, database, key)
	if err != nil {
		return nil, err
	}
	keys, err := persist.NewKeyring(key)
	if err != nil {
		return nil, fmt.Errorf("auth: sign-in key: %w", err)
	}
	var rewritten []string
	for _, name := range report.Old {
		b, err := sealedStore(database, keys, name)
		if err != nil {
			return rewritten, err
		}
		resealed, err := b.Reseal(ctx)
		if err != nil {
			return rewritten, fmt.Errorf("auth: re-seal the %s store: %w", name, explainSealError(name, err))
		}
		if resealed {
			rewritten = append(rewritten, name)
		}
	}
	return rewritten, nil
}

// loadStore reads and opens the named store's document under keys.
func loadStore(ctx context.Context, database *db.DB, keys *persist.Keyring, name string) (persist.Snapshot, error) {
	b, err := sealedStore(database, keys, name)
	if err != nil {
		return persist.Snapshot{}, err
	}
	return b.Load(ctx)
}
