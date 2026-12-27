package ingest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #235, finding SEC-1: POST /ingest/scans also bounds reason
// (4096 bytes), engine.name (64) and engine.version (64), the same shape
// as the #213 bounds: 400 naming field and limit, one coalesced audit
// row, nothing stored, never a truncation, whatever the scan's status.

// sec1Body builds a scan body; status "failed" carries reason and no
// findings, "ok" carries one finding.
func sec1Body(t *testing.T, status, reason, engName, engVersion string) string {
	t.Helper()
	m := map[string]any{
		"taken_at":     "2026-01-02T00:00:00Z",
		"engine":       map[string]string{"name": engName, "version": engVersion, "db_built_at": "2026-01-01T12:00:00Z"},
		"status":       status,
		"findings":     []map[string]any{},
		"masked_paths": []string{},
	}
	if status == "ok" {
		m["findings"] = []map[string]any{boundsFinding(1)}
	} else {
		m["reason"] = reason
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal scan body: %v", err)
	}
	return string(b)
}

var sec1Fields = []struct {
	name  string
	limit int
	body  func(t *testing.T, n int) string // body with the field n bytes long
	got   func(s store.ScanSnapshot) string
}{
	{"engine.name", 64, func(t *testing.T, n int) string {
		return sec1Body(t, "ok", "", strings.Repeat("a", n), "v0.119.0")
	}, func(s store.ScanSnapshot) string { return s.EngineName }},
	{"engine.version", 64, func(t *testing.T, n int) string {
		return sec1Body(t, "ok", "", "grype", strings.Repeat("a", n))
	}, func(s store.ScanSnapshot) string { return s.EngineVersion }},
	{"reason", 4096, func(t *testing.T, n int) string {
		return sec1Body(t, "failed", strings.Repeat("a", n), "grype", "v0.119.0")
	}, func(s store.ScanSnapshot) string { return s.Reason }},
}

func TestHandleScanRefusesReasonAndEngineFieldsOneByteOver(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		h, raw := boundsSeed(t, database, time.Now)
		for _, f := range sec1Fields {
			rec := boundsPost(h, raw, f.body(t, f.limit+1))
			boundsAssertRefused(t, database, rec, f.name, fmt.Sprint(f.limit))
		}
	})
}

func TestHandleScanAcceptsReasonAndEngineFieldsExactly(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		enrollCanaryKind(t, database, "canary-a", agentkind.Scanner)
		raw := mintToken(t, database, "canary-a")
		h := newHandler(database, nil, time.Now, defaultLimiterLimits, store.NewSelfTestIndex(), nil)
		for _, f := range sec1Fields {
			before := len(listScans(t, database))
			rec := boundsPost(h, raw, f.body(t, f.limit))
			if rec.Code != http.StatusOK {
				t.Fatalf("%s at its limit: status = %d, want 200 (body %.200q)", f.name, rec.Code, rec.Body.String())
			}
			s := listScans(t, database)
			if len(s) != before+1 {
				t.Fatalf("%s at its limit: %d snapshots, want %d", f.name, len(s), before+1)
			}
			var stored string
			for _, x := range s {
				if v := f.got(x); len(v) == f.limit {
					stored = v
				}
			}
			if stored != strings.Repeat("a", f.limit) {
				t.Errorf("%s at its limit not stored whole (no stored value of %d bytes)", f.name, f.limit)
			}
		}
	})
}

// TestHandleScanReasonOverLimitRefusedOnFailedScan: the reason bound is
// checked on a failed scan, the only status that carries one, and it is
// a refusal rather than a cut.
func TestHandleScanReasonOverLimitRefusedOnFailedScan(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		h, raw := boundsSeed(t, database, time.Now)
		rec := boundsPost(h, raw, sec1Body(t, "failed", strings.Repeat("a", 4097), "grype", "v0.119.0"))
		boundsAssertRefused(t, database, rec, "reason", "4096")
	})
}

// TestHandleScanEngineOverLimitRefusedOnFailedScan: the engine bounds
// apply to a failed scan too.
func TestHandleScanEngineOverLimitRefusedOnFailedScan(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		h, raw := boundsSeed(t, database, time.Now)
		rec := boundsPost(h, raw, sec1Body(t, "failed", "boom", strings.Repeat("a", 65), "v0.119.0"))
		boundsAssertRefused(t, database, rec, "engine.name", "64")
	})
}

// TestHandleScanReasonAndEngineRefusalsWriteOneCoalescedAuditRow: three
// refusals in one burst, one per new bound, write one audit row.
func TestHandleScanReasonAndEngineRefusalsWriteOneCoalescedAuditRow(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		fixed := mustParseTime(t, "2026-01-05T00:00:00Z")
		h, raw := boundsSeed(t, database, func() time.Time { return fixed })
		for i, f := range sec1Fields {
			if rec := boundsPost(h, raw, f.body(t, f.limit+1)); rec.Code != http.StatusBadRequest {
				t.Fatalf("refusal %d (%s): status = %d, want 400", i, f.name, rec.Code)
			}
		}
		if n := countAuditRows(t, database, "scan.refused_oversize", "canary-a"); n != 1 {
			t.Errorf("scan.refused_oversize rows after 3 refusals in one burst = %d, want 1", n)
		}
	})
}
