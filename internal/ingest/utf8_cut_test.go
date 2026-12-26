package ingest

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tomlawesome/birdcage/internal/db"
)

func TestUTF8Cut(t *testing.T) {
	limit := dbRefreshErrorMaxLen
	chars := []string{"é", "€", "😀"}
	type tc struct {
		name string
		in   string
	}
	var cases []tc
	cases = append(cases,
		tc{"ascii_over", strings.Repeat("a", limit+50)},
		tc{"at_limit", strings.Repeat("a", limit)},
		tc{"under_limit", "short é €"},
		tc{"multibyte_exactly_at_limit", strings.Repeat("a", limit-2) + "é"},
	)
	for _, c := range chars {
		w := len(c)
		// off bytes before the limit the character starts; off < w straddles.
		for off := 1; off <= 3; off++ {
			in := strings.Repeat("a", limit-off) + strings.Repeat(c, 5)
			cases = append(cases, tc{c + "_start_" + strconv.Itoa(off) + "_before_limit_w" + strconv.Itoa(w), in})
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !utf8.ValidString(c.in) {
				t.Fatal("test input is not valid UTF-8")
			}
			got := truncate(c.in, limit)
			if len(c.in) <= limit {
				if got != c.in {
					t.Fatalf("input at or under limit changed: %q", got)
				}
				return
			}
			if !utf8.ValidString(got) {
				t.Errorf("result is not valid UTF-8 (len %d)", len(got))
			}
			if len(got) > limit {
				t.Errorf("result is %d bytes, over limit %d", len(got), limit)
			}
			if !strings.HasPrefix(c.in, got) {
				t.Errorf("result is not a prefix of the input")
			}
			if len(got) < limit-3 {
				t.Errorf("result is %d bytes, more than 3 below limit %d", len(got), limit)
			}
			if strings.Trim(c.in, "a") == "" && len(got) != limit {
				t.Errorf("ASCII input cut to %d, want exactly %d", len(got), limit)
			}
		})
	}
}

// TestUTF8ScanDBRefreshErrorStraddle: a refresh error with a multi-byte
// character across byte 1024 is accepted and stored as valid UTF-8.
func TestUTF8ScanDBRefreshErrorStraddle(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		f := newProofFixture(t, database)
		raw := pendingScanner(t, database, "scan-a")
		f.now = proofT0.Add(5 * time.Minute)
		long := strings.Repeat("a", dbRefreshErrorMaxLen-1) + strings.Repeat("€", 10)
		withError := func(m map[string]any) {
			m["engine"].(map[string]any)["db_refresh_error"] = long
		}
		if code, resp := f.post(t, "/ingest/scans", raw, proofScanBody("", proofT0, withError)); code != http.StatusOK {
			t.Fatalf("scan = %d %s, want 200", code, resp)
		}
		snaps := listScans(t, database)
		if len(snaps) == 0 {
			t.Fatal("no scan stored")
		}
		got := snaps[0].DBRefreshError
		if !utf8.ValidString(got) {
			t.Errorf("stored db_refresh_error is not valid UTF-8")
		}
		if len(got) > dbRefreshErrorMaxLen {
			t.Errorf("stored db_refresh_error is %d bytes, over %d", len(got), dbRefreshErrorMaxLen)
		}
	})
}
