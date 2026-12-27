package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tomlawesome/birdcage/internal/phonealert"
)

// TestAdminPhoneAlertTestAuditFails: a test alert whose audit row cannot be
// written answers 500, as every admin write does whose audit fails, although
// the alert itself went out.
func TestAdminPhoneAlertTestAuditFails(t *testing.T) {
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
	t.Cleanup(server.Close)
	database := openTempDB(t)
	if _, err := database.Exec(`CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'no audit today'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	service := phoneAlertService(t, phonealert.Options{},
		map[string]string{phonealert.EnvNtfyURL: server.URL, phonealert.EnvAllowHTTP: "true"})

	rec := pressTest(t, NewAdminHandlerWithPhoneAlerts(database, nil, nil, nil, StorageConfig{}, service))
	assertProblem(t, rec, http.StatusInternalServerError)
	if strings.Contains(rec.Body.String(), "no audit today") {
		t.Errorf("the answer holds the database's error: %s", rec.Body.String())
	}
	if got := sent.Load(); got != 1 {
		t.Errorf("%d alerts sent, want 1: only the audit row failed", got)
	}
}
