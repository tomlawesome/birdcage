package ingest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// SEC-2 (#235): a node_id that differs from the token's canary is cut to
// a bounded length before it is logged.

// mismatchLogged posts a batch whose node_id is nodeID under canary-a's
// token and returns the response status and the payload_node_id value of
// the mismatch warning (found reports whether there was one).
func mismatchLogged(t *testing.T, nodeID string) (status int, logged string, found bool) {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	forEachEngine(t, func(t *testing.T, database *db.DB) {
		raw := mintToken(t, database, "canary-a")
		h := newHandler(database, nil, time.Now, defaultLimiterLimits, store.NewSelfTestIndex(), nil)
		body := fmt.Sprintf(`{"node_id":%q,"events":[%s]}`, nodeID, validEventJSON(validEventID1))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, batchRequest(raw, body))
		status = rec.Code
	})
	for _, line := range strings.Split(buf.String(), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if v, ok := rec["payload_node_id"].(string); ok {
			logged, found = v, true
		}
	}
	return status, logged, found
}

func TestBatchNodeIDMismatchLogIsBounded(t *testing.T) {
	t.Run("huge id is cut", func(t *testing.T) {
		id := strings.Repeat("x", 300000)
		status, logged, found := mismatchLogged(t, id)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200", status)
		}
		if !found {
			t.Fatal("no mismatch warning with payload_node_id was logged")
		}
		if len(logged) > 80 {
			t.Errorf("logged value is %d bytes, want at most 80", len(logged))
		}
		if !strings.HasPrefix(logged, id[:64]) {
			t.Errorf("logged value %q does not start with the first 64 bytes of the id", logged)
		}
		if len(logged) <= 64 {
			t.Errorf("logged value is %d bytes, want a marker after the 64 kept bytes", len(logged))
		}
	})
	t.Run("multibyte id is cut on a character boundary", func(t *testing.T) {
		id := strings.Repeat("é", 100)
		status, logged, found := mismatchLogged(t, id)
		if status != http.StatusOK {
			t.Fatalf("status = %d, want 200", status)
		}
		if !found {
			t.Fatal("no mismatch warning with payload_node_id was logged")
		}
		if !utf8.ValidString(logged) {
			t.Errorf("logged value is not valid UTF-8: %q", logged)
		}
		if len(logged) > 80 {
			t.Errorf("logged value is %d bytes, want at most 80", len(logged))
		}
		if len(logged) >= len(id) {
			t.Errorf("logged value (%d bytes) was not cut", len(logged))
		}
	})
	t.Run("short id is logged whole", func(t *testing.T) {
		for _, id := range []string{"canary-b", strings.Repeat("y", 64)} {
			status, logged, found := mismatchLogged(t, id)
			if status != http.StatusOK {
				t.Fatalf("status = %d, want 200", status)
			}
			if !found || logged != id {
				t.Errorf("logged = %q (found %v), want %q whole", logged, found, id)
			}
		}
	})
	t.Run("status matches a matching id", func(t *testing.T) {
		long, _, _ := mismatchLogged(t, strings.Repeat("x", 300000))
		_ = long
		status, _, _ := mismatchLogged(t, "canary-a")
		if status != http.StatusOK {
			t.Errorf("matching id status = %d, want 200", status)
		}
	})
}
