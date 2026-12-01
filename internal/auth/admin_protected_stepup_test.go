package auth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 2b follow-up, D16 and D17 and the real step-up: the route
// is driven through the real sign-in Service, with the real admin account
// (a password and an authenticator app, made by registerFirstAdmin), and
// the hook main.go wires: Service.StepUp, passed to
// api.NewAdminHandlerWithStepUp. No stand-in decides anything here.

// startStepUpSystem is startAdminSystem with the step-up wired the way
// cmd/birdcage/main.go wires it.
func startStepUpSystem(t *testing.T, database dbHandle) *system {
	t.Helper()
	server := httptest.NewUnstartedServer(nil)
	publicURL := "http://" + server.Listener.Addr().String()
	logger, capture := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{Key: testKey('a'), PublicURL: publicURL}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()
	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandler(database, nil, "test"))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "<!doctype html><title>birdcage frontend stand-in</title>")
	})
	admin := api.NewAdminHandlerWithStepUp(database, nil, &recordingRunner{}, svc.StepUp)
	server.Config.Handler = svc.WrapWithAdmin(mux, admin)
	server.Start()
	t.Cleanup(server.Close)
	return &system{svc: svc, log: capture, server: server, database: database}
}

type dbHandle = *db.DB

func seedOldProtected(t *testing.T, database dbHandle, label string) int64 {
	t.Helper()
	// Received in 2019: far more than 24 hours ago.
	if _, err := database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected)
		VALUES (?, '203.0.113.9', 22, 'ssh', 'raw', '2019-01-01T00:00:00Z', 0, 1)`, label); err != nil {
		t.Fatalf("seed protected alert: %v", err)
	}
	var id int64
	if err := database.QueryRow(`SELECT id FROM alerts WHERE instance_id = ?`, label).Scan(&id); err != nil {
		t.Fatalf("id of %s: %v", label, err)
	}
	return id
}

func closingRows(t *testing.T, database dbHandle) []string {
	t.Helper()
	rs, err := database.Query(`SELECT reason FROM audit_log WHERE action = 'alerts.protected_deleted' ORDER BY id`)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer func() { _ = rs.Close() }()
	var out []string
	for rs.Next() {
		var r string
		if err := rs.Scan(&r); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// The admin who registered is signed in with a full session and has just
// spent the authenticator code of the current 30-second step confirming the
// app (a code is single-use), so the code for the NEXT step is the right one
// for the step-up, and any other six digits are the wrong one.
func TestProtectedDeleteRealStepUp(t *testing.T) {
	database := openDatabase(t)
	seedCanary(t, database)
	sys := startStepUpSystem(t, database)
	admin := newClient(t)
	secret := sys.registerFirstAdmin(t, admin)
	id := seedOldProtected(t, database, "p-old")
	url := sys.server.URL + protectedDeletePath

	send := func(body map[string]any) (int, []byte) {
		t.Helper()
		return call(t, admin, http.MethodDelete, url, body, originOf(sys))
	}

	t.Run("password alone is refused and nothing is deleted", func(t *testing.T) {
		status, body := send(map[string]any{"ids": []int64{id}, "password": testAdminPassword})
		if status != http.StatusBadRequest {
			t.Errorf("status %d, want 400 (a proof needs a second step); body=%s", status, body)
		}
		if got := protectedAlerts(t, sys); got != 1 {
			t.Errorf("protected alerts = %d, want 1", got)
		}
		if rows := closingRows(t, database); len(rows) != 0 {
			t.Errorf("audit rows = %d after a refused step-up, want 0", len(rows))
		}
	})

	t.Run("a wrong code is 401, nothing is deleted, no audit row", func(t *testing.T) {
		status, body := send(map[string]any{"ids": []int64{id}, "password": testAdminPassword, "code": "000000"})
		if status != http.StatusUnauthorized {
			t.Errorf("status %d, want 401; body=%s", status, body)
		}
		if got := protectedAlerts(t, sys); got != 1 {
			t.Errorf("protected alerts = %d, want 1", got)
		}
		if rows := closingRows(t, database); len(rows) != 0 {
			t.Errorf("audit rows = %d after a wrong code, want 0", len(rows))
		}
	})

	t.Run("a wrong password with a right code is 401 and nothing is deleted", func(t *testing.T) {
		status, body := send(map[string]any{"ids": []int64{id}, "password": "not the password", "code": totpCode(t, secret, counterNow()+1)})
		if status != http.StatusUnauthorized {
			t.Errorf("status %d, want 401; body=%s", status, body)
		}
		if got := protectedAlerts(t, sys); got != 1 {
			t.Errorf("protected alerts = %d, want 1", got)
		}
	})

	t.Run("the right password and code delete the alert and write the closing row", func(t *testing.T) {
		status, body := send(map[string]any{"ids": []int64{id}, "password": testAdminPassword, "code": totpCode(t, secret, counterNow()+1)})
		if status != http.StatusOK {
			t.Fatalf("status %d, want 200; body=%s", status, body)
		}
		var got struct {
			Deleted int `json:"deleted"`
		}
		if err := json.Unmarshal(body, &got); err != nil || got.Deleted != 1 {
			t.Errorf("body = %s (%v), want {\"deleted\":1}", body, err)
		}
		if n := protectedAlerts(t, sys); n != 0 {
			t.Errorf("protected alerts = %d, want 0", n)
		}
		rows := closingRows(t, database)
		if len(rows) != 1 {
			t.Fatalf("closing audit rows = %d, want 1", len(rows))
		}
		var by string
		if err := database.QueryRow(`SELECT triggered_by FROM audit_log WHERE action = 'alerts.protected_deleted'`).Scan(&by); err != nil || by != testAdminName {
			t.Errorf("triggered_by = %q (%v), want %q", by, err, testAdminName)
		}
	})
}

// D17: with BIRDCAGE_PUBLIC_URL unset the admin routes are refused and the
// start-up warning says which actions; deleting protected alerts is one.
func TestPublicURLWarningNamesDeletingProtectedAlerts(t *testing.T) {
	database := openDatabase(t)
	sys, _ := startAdminSystemWith(t, database, testKey('a'), false)
	var line string
	for _, l := range sys.log.all() {
		if strings.Contains(l, "BIRDCAGE_PUBLIC_URL is not set") {
			line = l
		}
	}
	if line == "" {
		t.Fatalf("no BIRDCAGE_PUBLIC_URL warning in the log: %v", sys.log.all())
	}
	if !strings.Contains(line, "delet") || !strings.Contains(line, "protected alerts") {
		t.Errorf("warning does not name deleting protected alerts: %q", line)
	}
}
