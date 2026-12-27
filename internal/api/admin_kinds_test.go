package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/selftestsched"
	"github.com/tomlawesome/birdcage/internal/store"
)

func kindOf(t *testing.T, body []byte) string {
	t.Helper()
	var p struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("not JSON: %v; body=%s", err, body)
	}
	if i := strings.Index(p.Type, "#"); i >= 0 {
		return p.Type[i+1:]
	}
	return ""
}

// #235 W-F1: the two self-test 409s carry their own kinds; status and detail
// are unchanged.
func TestAdminSelfTestConflictKinds(t *testing.T) {
	database := openTempDB(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	insertCanary(t, database, store.Canary{ID: "no-ports", Name: "no-ports", Lane: "lan", Ports: "", HeartbeatIntervalS: 60, EnrolledAt: now.Add(-time.Hour)})
	insertCanary(t, database, store.Canary{ID: "unheard", Name: "unheard", Lane: "lan", Ports: "22", HeartbeatIntervalS: 60, EnrolledAt: now.Add(-time.Hour)})
	if err := store.SetCanaryLastSeenAddr(t.Context(), database, "no-ports", "192.0.2.10"); err != nil {
		t.Fatalf("SetCanaryLastSeenAddr: %v", err)
	}
	sched := selftestsched.New(database, store.NewSelfTestIndex(), fixedNow(now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	f := &adminFixture{database: database, now: now, admin: NewAdminHandler(database, fixedNow(now), sched)}

	for id, want := range map[string]string{"no-ports": "selftest-no-ports", "unheard": "selftest-not-ready"} {
		rec := f.do(t, http.MethodPost, "/api/admin/canaries/"+id+"/self-test", "")
		assertProblem(t, rec, http.StatusConflict)
		if got := kindOf(t, rec.Body.Bytes()); got != want {
			t.Errorf("%s: kind %q, want %q; body=%s", id, got, want, rec.Body.String())
		}
	}
}

// #235 A-R1: the self-test was queued but its audit row cannot be written: the
// admin still gets the plain 500, and the log names the command and the canary.
func TestAdminSelfTestAuditFailureLogsCommandAndCanary(t *testing.T) {
	f := newAdminFixture(t)
	if _, err := f.database.Exec(`DROP TABLE audit_log`); err != nil {
		t.Fatalf("drop audit_log: %v", err)
	}
	logs := captureLog(t)
	rec := f.do(t, http.MethodPost, "/api/admin/canaries/canary-a/self-test", "")
	assertProblem(t, rec, http.StatusInternalServerError)
	if !strings.Contains(rec.Body.String(), "something went wrong on the server; the server log has the details") {
		t.Errorf("500 body is not the plain default: %s", rec.Body.String())
	}
	if len(f.runner.calls) != 1 {
		t.Fatalf("run-now calls = %v, want one (the test queued before the audit failed)", f.runner.calls)
	}
	for _, want := range []string{"cmd-canary-a", "canary-a"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log %q does not contain %q", logs.String(), want)
		}
	}
}
