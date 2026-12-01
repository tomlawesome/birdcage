package store

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 3a additions, S12 and S14 (S11 is in internal/db, S13 in
// internal/retentionsched).
//
// Name these tests pin:
//
//	RecountAlertStorage(ctx context.Context, database *db.DB) (before, after AlertStorageTotals, err error)
//
// It sets the four totals from a fresh count of alerts in one transaction
// (on Postgres under the same table lock the migration takes) and returns
// the totals as they were and as they are now.

func plant(t *testing.T, database *db.DB, w AlertStorageTotals) {
	t.Helper()
	execOK(t, database, `UPDATE alert_storage SET rows = ?, raw_bytes = ?, protected_rows = ?, protected_raw_bytes = ?`,
		w.Rows, w.RawBytes, w.ProtectedRows, w.ProtectedRawBytes)
}

// S12: wrong totals (too high, too low, zero) are corrected; before and after
// are returned; S8 holds afterwards. Right totals come back unchanged.
func TestRecountS12_CorrectsWrongTotalsAndReturnsBeforeAndAfter(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		storageSeed(t, database)
		right := assertAlertStorage(t, database, "seeded")

		for _, c := range []struct {
			name  string
			wrong AlertStorageTotals
		}{
			{"too high", AlertStorageTotals{Rows: right.Rows + 50, RawBytes: right.RawBytes + 9000, ProtectedRows: right.ProtectedRows + 7, ProtectedRawBytes: right.ProtectedRawBytes + 700}},
			{"too low", AlertStorageTotals{Rows: 1, RawBytes: 1, ProtectedRows: 0, ProtectedRawBytes: 0}},
			{"zero", AlertStorageTotals{}},
		} {
			plant(t, database, c.wrong)
			before, after, err := RecountAlertStorage(ctx, database)
			if err != nil {
				t.Fatalf("%s: RecountAlertStorage: %v", c.name, err)
			}
			if before != c.wrong {
				t.Errorf("%s: before = %+v, want the planted %+v", c.name, before, c.wrong)
			}
			if after != right {
				t.Errorf("%s: after = %+v, want %+v", c.name, after, right)
			}
			assertAlertStorage(t, database, c.name+": after recount")
		}

		before, after, err := RecountAlertStorage(ctx, database)
		if err != nil || before != right || after != right {
			t.Errorf("recount of right totals = (%+v, %+v, %v), want both %+v", before, after, err, right)
		}
		if n := count(t, database, `SELECT COUNT(*) FROM alert_storage`); n != 1 {
			t.Errorf("alert_storage rows = %d, want 1", n)
		}
	})
}

// S12 on an empty alerts table, with non-ASCII bytes counted as bytes.
func TestRecountS12_EmptyAndNonASCII(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		plant(t, database, AlertStorageTotals{Rows: 4, RawBytes: 4, ProtectedRows: 4, ProtectedRawBytes: 4})
		_, after, err := RecountAlertStorage(ctx, database)
		if err != nil || after != (AlertStorageTotals{}) {
			t.Fatalf("recount on empty alerts: after=%+v err=%v, want zero", after, err)
		}
		raw := "pässwörd ☃ 日本語"
		seedAlert(t, database, keepAlert{label: "n-1", raw: raw, at: ts(keepAgo(t, 1, 0))})
		seedAlert(t, database, keepAlert{label: "n-2", raw: raw, at: ts(keepAgo(t, 1, 0)), protected: true})
		plant(t, database, AlertStorageTotals{})
		_, after, err = RecountAlertStorage(ctx, database)
		if err != nil {
			t.Fatal(err)
		}
		if after.RawBytes != int64(len(raw)) || after.ProtectedRawBytes != int64(len(raw)) {
			t.Errorf("recount bytes = %+v, want %d each (UTF-8 length)", after, len(raw))
		}
		assertAlertStorage(t, database, "after recount")
	})
}

// S14: totals forced too low, a delete fails, a recount, the same delete
// succeeds, and the totals match afterwards (S6 stands: the failure is loud).
func TestRecountS14_LowTotalsBlockDeletesUntilRecounted(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		ctx := context.Background()
		storageSeed(t, database)
		plant(t, database, AlertStorageTotals{})
		if _, err := database.Exec(`DELETE FROM alerts WHERE instance_id = 's-a'`); err == nil {
			t.Fatal("delete with too-low totals succeeded, want S6 to fail it")
		}
		if _, err := database.Exec(`DELETE FROM alerts WHERE instance_id = 's-c'`); err == nil {
			t.Fatal("protected delete with too-low totals succeeded, want S6 to fail it")
		}
		if _, _, err := RecountAlertStorage(ctx, database); err != nil {
			t.Fatalf("RecountAlertStorage: %v", err)
		}
		execOK(t, database, `DELETE FROM alerts WHERE instance_id = 's-a'`)
		execOK(t, database, `DELETE FROM alerts WHERE instance_id = 's-c'`)
		assertAlertStorage(t, database, "after the same deletes succeeded")
	})
}

// S12, Postgres only: eight writers inserting while recounts run end with
// exact totals (the recount's table lock leaves no insert uncounted).
func TestRecountS12_EightWritersDuringRecountPostgres(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		if database.Engine != db.Postgres {
			t.Skip("Postgres only")
		}
		ctx := context.Background()
		const writers, each = 8, 40
		var wg sync.WaitGroup
		start := make(chan struct{})
		done := make(chan struct{})
		for w := 0; w < writers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				<-start
				for i := 0; i < each; i++ {
					if _, err := InsertAlertIfNew(ctx, database, AlertInsert{
						InstanceID: fmt.Sprintf("rw%d", w), SourceIP: "203.0.113.9", DestPort: 22, Service: "ssh",
						Raw: fmt.Sprintf("detail %d-%d é", w, i), ReceivedAt: keepAgo(t, 1, 0),
						EventID: fmt.Sprintf("r%d-%d", w, i), Protected: i%3 == 0,
					}); err != nil {
						t.Errorf("writer %d insert %d: %v", w, i, err)
					}
				}
			}(w)
		}
		var rc sync.WaitGroup
		rc.Add(1)
		go func() {
			defer rc.Done()
			<-start
			for {
				select {
				case <-done:
					return
				default:
				}
				if _, _, err := RecountAlertStorage(ctx, database); err != nil {
					t.Errorf("RecountAlertStorage during writes: %v", err)
					return
				}
			}
		}()
		close(start)
		wg.Wait()
		close(done)
		rc.Wait()
		got := assertAlertStorage(t, database, "eight writers during recounts")
		if got.Rows+got.ProtectedRows != writers*each {
			t.Errorf("rows %d + protected %d, want %d", got.Rows, got.ProtectedRows, writers*each)
		}
	})
}
