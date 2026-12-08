package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
)

// postgresTarget returns the Postgres test database, skipping when
// BIRDCAGE_TEST_DATABASE_URL is unset (as the other db tests do).
func postgresTarget(t *testing.T) *db.DB {
	t.Helper()
	for _, tgt := range dbtest.Targets(t) {
		if tgt.Name == "postgres" {
			return tgt.DB
		}
	}
	t.Skip("BIRDCAGE_TEST_DATABASE_URL not set, skipping Postgres")
	return nil
}

func TestLockKeySQLiteNoop(t *testing.T) {
	tgts := dbtest.Targets(t)
	database := tgts[0].DB
	ctx := context.Background()
	tx, err := database.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	for i := 0; i < 2; i++ {
		if err := tx.LockKey(ctx, 42); err != nil {
			t.Fatalf("LockKey on sqlite = %v, want nil", err)
		}
	}
}

func TestLockKeyPostgresWaitsUntilTxEnds(t *testing.T) {
	database := postgresTarget(t)
	ctx := context.Background()

	for _, endTx := range []string{"commit", "rollback"} {
		t.Run(endTx, func(t *testing.T) {
			first, err := database.Begin(ctx)
			if err != nil {
				t.Fatalf("Begin first: %v", err)
			}
			defer func() { _ = first.Rollback() }()
			if err := first.LockKey(ctx, 7001); err != nil {
				t.Fatalf("first LockKey: %v", err)
			}
			// Re-taking a lock already held by the same transaction does not block.
			if err := first.LockKey(ctx, 7001); err != nil {
				t.Fatalf("first LockKey again: %v", err)
			}

			second, err := database.Begin(ctx)
			if err != nil {
				t.Fatalf("Begin second: %v", err)
			}
			defer func() { _ = second.Rollback() }()

			done := make(chan error, 1)
			go func() { done <- second.LockKey(ctx, 7001) }()

			select {
			case err := <-done:
				t.Fatalf("second LockKey returned (%v) while first still held the lock", err)
			case <-time.After(300 * time.Millisecond):
			}

			if endTx == "commit" {
				err = first.Commit()
			} else {
				err = first.Rollback()
			}
			if err != nil {
				t.Fatalf("end first tx: %v", err)
			}

			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("second LockKey after first ended: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("second LockKey still waiting after first tx ended")
			}
		})
	}
}

func TestLockKeyPostgresContextEndsWait(t *testing.T) {
	database := postgresTarget(t)
	bg := context.Background()

	holder, err := database.Begin(bg)
	if err != nil {
		t.Fatalf("Begin holder: %v", err)
	}
	defer func() { _ = holder.Rollback() }()
	if err := holder.LockKey(bg, 7002); err != nil {
		t.Fatalf("holder LockKey: %v", err)
	}

	waiter, err := database.Begin(bg)
	if err != nil {
		t.Fatalf("Begin waiter: %v", err)
	}
	defer func() { _ = waiter.Rollback() }()

	ctx, cancel := context.WithTimeout(bg, 300*time.Millisecond)
	defer cancel()
	if err := waiter.LockKey(ctx, 7002); err == nil {
		t.Fatal("LockKey with expired context succeeded, want an error")
	}
}

func TestLockKeyPostgresDifferentKeyDoesNotWait(t *testing.T) {
	database := postgresTarget(t)
	bg := context.Background()

	a, err := database.Begin(bg)
	if err != nil {
		t.Fatalf("Begin a: %v", err)
	}
	defer func() { _ = a.Rollback() }()
	if err := a.LockKey(bg, 7003); err != nil {
		t.Fatalf("a LockKey: %v", err)
	}

	b, err := database.Begin(bg)
	if err != nil {
		t.Fatalf("Begin b: %v", err)
	}
	defer func() { _ = b.Rollback() }()

	ctx, cancel := context.WithTimeout(bg, 5*time.Second)
	defer cancel()
	if err := b.LockKey(ctx, 7004); err != nil {
		t.Fatalf("LockKey on a different key: %v", err)
	}
}
