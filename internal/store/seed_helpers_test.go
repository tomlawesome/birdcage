package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #287: the bulk seed helpers are being rewritten to batch their
// INSERTs. These tests pin the exact rows each helper writes, in order.

var seedSizes = []int{0, 1, 1237}

// seedRows reads every row of query (ordered by id) as text columns.
func seedRows(t *testing.T, database *db.DB, query string, cols int) [][]string {
	t.Helper()
	rows, err := database.QueryContext(context.Background(), query)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out [][]string
	for rows.Next() {
		vals := make([]string, cols)
		ptrs := make([]any, cols)
		for i := range vals {
			ptrs[i] = new(*string)
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan: %v", err)
		}
		for i, p := range ptrs {
			if s := *(p.(**string)); s != nil {
				vals[i] = *s
			} else {
				vals[i] = "<NULL>"
			}
		}
		out = append(out, vals)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

func seedCompare(t *testing.T, label string, got [][]string, want [][]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d rows, want %d", label, len(got), len(want))
		return
	}
	bad := 0
	for i := range want {
		for c := range want[i] {
			if got[i][c] != want[i][c] {
				t.Errorf("%s: row %d col %d = %q, want %q", label, i, c, got[i][c], want[i][c])
				bad++
			}
		}
		if bad > 5 {
			t.Fatalf("%s: too many mismatches", label)
		}
	}
}

func TestSeedInsertFindingRowsWritesExactRows(t *testing.T) {
	seen := mustParse(t, "2026-03-04T05:06:07.123456789Z")
	const q = `SELECT agent_id, target, vulnerability_id, severity, installed_version, fixing_version, first_seen, last_seen, state, accepted_by, accepted_at FROM findings ORDER BY id`
	want := func(prefix string, st FindingState, n int) [][]string {
		stamp := ts(seen)
		var out [][]string
		for i := 0; i < n; i++ {
			by, at := "<NULL>", "<NULL>"
			if st == FindingAccepted {
				by, at = "tester", stamp
			}
			out = append(out, []string{"scanner-a", "deb:pkg", fmt.Sprintf("%s-%06d", prefix, i), "high", "1", "", stamp, stamp, string(st), by, at})
		}
		return out
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		retentionAgent(t, database, "scanner-a")
		for _, st := range []FindingState{FindingFixed, FindingAccepted} {
			for _, n := range seedSizes {
				label := fmt.Sprintf("%s n=%d", st, n)
				if _, err := database.ExecContext(context.Background(), `DELETE FROM findings`); err != nil {
					t.Fatalf("clear: %v", err)
				}
				insertFindingRows(t, database, "scanner-a", "V", st, n, seen)
				seedCompare(t, label, seedRows(t, database, q, 11), want("V", st, n))
			}
			// A second call appends after the first.
			if _, err := database.ExecContext(context.Background(), `DELETE FROM findings`); err != nil {
				t.Fatalf("clear: %v", err)
			}
			insertFindingRows(t, database, "scanner-a", "A", st, 3, seen)
			insertFindingRows(t, database, "scanner-a", "B", st, 3, seen)
			got := seedRows(t, database, q, 11)
			seedCompare(t, string(st)+" two calls", got, append(want("A", st, 3), want("B", st, 3)...))
		}
	})
}

func TestSeedManyAlertsWritesExactRows(t *testing.T) {
	at := mustParse(t, "2026-02-03T04:05:06.5Z")
	const q = `SELECT instance_id, source_ip, dest_port, service, raw, received_at, synthetic FROM alerts ORDER BY id`
	want := func(prefix string, n int) [][]string {
		var out [][]string
		for i := 0; i < n; i++ {
			out = append(out, []string{prefix, "203.0.113.9", "22", "ssh", rawCreds, ts(at.Add(time.Duration(i) * time.Millisecond)), "0"})
		}
		return out
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		for _, n := range seedSizes {
			if _, err := database.ExecContext(context.Background(), `DELETE FROM alerts`); err != nil {
				t.Fatalf("clear: %v", err)
			}
			seedManyAlerts(t, database, n, "inst-x", at)
			seedCompare(t, fmt.Sprintf("n=%d", n), seedRows(t, database, q, 7), want("inst-x", n))
		}
		if _, err := database.ExecContext(context.Background(), `DELETE FROM alerts`); err != nil {
			t.Fatalf("clear: %v", err)
		}
		seedManyAlerts(t, database, 3, "first", at)
		seedManyAlerts(t, database, 3, "second", at)
		seedCompare(t, "two calls", seedRows(t, database, q, 7), append(want("first", 3), want("second", 3)...))
	})
}

func TestSeedProtectedOldWritesExactRows(t *testing.T) {
	base := keepAgo(t, 1000, 0)
	const q = `SELECT instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected FROM alerts ORDER BY id`
	want := func(n int) [][]string {
		var out [][]string
		for i := 0; i < n; i++ {
			out = append(out, []string{"protected-old", addrLAN, "22", "ssh", rawCreds, ts(base.Add(time.Duration(i) * time.Millisecond)), "0", "1"})
		}
		return out
	}
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		for _, n := range seedSizes {
			if _, err := database.ExecContext(context.Background(), `DELETE FROM alerts`); err != nil {
				t.Fatalf("clear: %v", err)
			}
			seedProtectedOld(t, database, n)
			seedCompare(t, fmt.Sprintf("n=%d", n), seedRows(t, database, q, 8), want(n))
		}
		if _, err := database.ExecContext(context.Background(), `DELETE FROM alerts`); err != nil {
			t.Fatalf("clear: %v", err)
		}
		seedProtectedOld(t, database, 3)
		seedProtectedOld(t, database, 3)
		// Each call restarts at the base time, so two calls repeat it.
		seedCompare(t, "two calls", seedRows(t, database, q, 8), append(want(3), want(3)...))
	})
}
