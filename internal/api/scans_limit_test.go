package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #219: GET /api/scans defaults to 1000 rows, takes ?limit= clamped
// to 5000, and says "truncated" when it cut -- the same names and values
// as GET /api/findings (#213). The body is decoded into a local type so
// this file compiles before scansResponse gains its Truncated field.
type scansLimitBody struct {
	Scans     []store.ScanSnapshot `json:"scans"`
	Truncated bool                 `json:"truncated"`
}

func getScansAt(t *testing.T, h http.Handler, query string) (int, scansLimitBody) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/scans"+query, nil))
	var resp scansLimitBody
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v; body=%.200s", err, rec.Body.String())
		}
	}
	return rec.Code, resp
}

func recordScans(t *testing.T, database *db.DB, n int) {
	t.Helper()
	insertCanary(t, database, store.Canary{
		ID: "scanner-a", Name: "scanner-a", Lane: "lan",
		EnrolledAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < n; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		if err := store.RecordScanSnapshot(context.Background(), database, store.ScanSnapshot{
			CanaryID: "scanner-a", TakenAt: at, ReceivedAt: at, Status: store.ScanStatusFailed, Reason: "x",
		}); err != nil {
			t.Fatalf("RecordScanSnapshot %d: %v", i, err)
		}
	}
}

// The done-when case: default limit + 1 snapshots -> limit back, truncated.
func TestHandleScansDefaultLimitTruncates(t *testing.T) {
	database := openTempDB(t)
	recordScans(t, database, 1001)
	h := newHandler(database, time.Now, nil)

	code, resp := getScansAt(t, h, "")
	if code != http.StatusOK || len(resp.Scans) != 1000 || !resp.Truncated {
		t.Fatalf("status %d, %d scans, truncated=%v; want 200, 1000, true", code, len(resp.Scans), resp.Truncated)
	}
	for i := 1; i < len(resp.Scans); i++ {
		if resp.Scans[i-1].ID <= resp.Scans[i].ID {
			t.Fatalf("scans not newest first at %d: id %d then %d", i, resp.Scans[i-1].ID, resp.Scans[i].ID)
		}
	}
	if resp.Scans[0].ID != 1001 {
		t.Errorf("first scan id = %d, want 1001 (the newest kept)", resp.Scans[0].ID)
	}
}

func TestHandleScansExplicitLimitAndFit(t *testing.T) {
	database := openTempDB(t)
	recordScans(t, database, 11)
	h := newHandler(database, time.Now, nil)

	cases := []struct {
		query     string
		wantLen   int
		truncated bool
	}{
		{"?limit=10", 10, true},   // limit+1 rows
		{"?limit=11", 11, false},  // exactly fits
		{"?limit=100", 11, false}, // fewer than limit
		{"", 11, false},           // default, fewer than limit
	}
	for _, c := range cases {
		code, resp := getScansAt(t, h, c.query)
		if code != http.StatusOK || len(resp.Scans) != c.wantLen || resp.Truncated != c.truncated {
			t.Errorf("GET %q: status %d, %d scans, truncated=%v; want 200, %d, %v",
				c.query, code, len(resp.Scans), resp.Truncated, c.wantLen, c.truncated)
		}
	}
}

func TestHandleScansLimitClampsAtMaximum(t *testing.T) {
	database := openTempDB(t)
	recordScans(t, database, 5001)
	h := newHandler(database, time.Now, nil)

	for _, q := range []string{"?limit=5000", "?limit=99999"} {
		code, resp := getScansAt(t, h, q)
		if code != http.StatusOK || len(resp.Scans) != 5000 || !resp.Truncated {
			t.Errorf("GET %q: status %d, %d scans, truncated=%v; want 200, 5000, true (clamped, not refused)", q, code, len(resp.Scans), resp.Truncated)
		}
	}
}

func TestHandleScansRejectsBadLimit(t *testing.T) {
	h := newHandler(openTempDB(t), time.Now, nil)
	for _, q := range []string{"?limit=0", "?limit=-1", "?limit=abc"} {
		if code, _ := getScansAt(t, h, q); code != http.StatusBadRequest {
			t.Errorf("GET %q: status %d, want 400", q, code)
		}
	}
}
