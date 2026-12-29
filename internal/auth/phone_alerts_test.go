package auth_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/auth"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/stream"
)

// Issue #60: who may read the phone alerts' state and send a test alert.

const phoneAlertsGet = "/api/settings/phone-alerts"

var phoneAlertsTest = adminRoute{http.MethodPost, "/api/admin/phone-alerts/test", http.StatusOK}

// startPhoneAlertSystem serves the real handlers behind the sign-in gate with
// ntfy set up at a loopback server that counts what it is sent.
func startPhoneAlertSystem(t *testing.T, database dbHandle, withPublicURL bool) (*system, *atomic.Int32) {
	t.Helper()
	sent := &atomic.Int32{}
	ntfy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent.Add(1) }))
	t.Cleanup(ntfy.Close)
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("tk_MARKERTOKEN\n"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	env := map[string]string{
		phonealert.EnvNtfyURL:       ntfy.URL,
		phonealert.EnvNtfyTopic:     "birdcage-alerts",
		phonealert.EnvNtfyTokenFile: tokenFile,
		phonealert.EnvAllowHTTP:     "true",
	}
	loaded, err := phonealert.Load(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("phonealert.Load: %v", err)
	}
	service := phonealert.New(loaded.Config, phonealert.Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	service.Start()
	t.Cleanup(func() { service.Stop(context.Background()) })

	server := httptest.NewUnstartedServer(nil)
	publicURL := ""
	if withPublicURL {
		publicURL = "http://" + server.Listener.Addr().String()
	}
	logger, capture := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{Key: testKey('a'), PublicURL: publicURL}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()
	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandlerWithPhoneAlerts(database, nil, stream.NewHub(), false, "test", api.UpgradeConfig{}, api.StorageConfig{}, service))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<!doctype html>") })
	admin := api.NewAdminHandlerWithPhoneAlerts(database, nil, &recordingRunner{}, svc.StepUp, api.StorageConfig{}, service)
	server.Config.Handler = svc.WrapWithAdmin(mux, admin)
	server.Start()
	t.Cleanup(server.Close)
	return &system{svc: svc, log: capture, server: server, database: database}, sent
}

func TestPhoneAlertTestRouteNeedsAnAdmin(t *testing.T) {
	database := openDatabase(t)
	sys, sent := startPhoneAlertSystem(t, database, true)
	admin := sys.signInFirstAdmin(t)
	token := sys.mintReadToken(t, admin)
	plain := sys.signInPlainUser(t, admin)

	withToken := originOf(sys)
	withToken["Authorization"] = "Bearer " + token
	for _, r := range []struct {
		name   string
		client *http.Client
		header map[string]string
		want   int
		kind   string
	}{
		{"read token", newClient(t), withToken, http.StatusNotFound, ""},
		{"no session", newClient(t), originOf(sys), http.StatusUnauthorized, ""},
		{"non-admin", plain, originOf(sys), http.StatusForbidden, "forbidden"},
		{"no X-Requested-With", admin, map[string]string{"Origin": sys.server.URL}, http.StatusForbidden, ""},
		{"wrong Origin", admin, map[string]string{csrfHeader: csrfValue, "Origin": "https://evil.example.net"}, http.StatusForbidden, "wrong-address"},
	} {
		status, body := adminCall(t, r.client, sys.server.URL, phoneAlertsTest, r.header)
		if status != r.want {
			t.Errorf("%s: status %d, want %d; body=%s", r.name, status, r.want, body)
			continue
		}
		if r.kind != "" {
			if p, _ := decodeRefusal(t, body); p.kind() != r.kind {
				t.Errorf("%s: kind %q, want %q", r.name, p.kind(), r.kind)
			}
		}
	}
	if n := sent.Load(); n != 0 {
		t.Fatalf("%d alerts sent by refused requests, want none", n)
	}

	// The same request from an admin goes through, so nothing but the guard
	// stopped the ones above. No route was missing, no channel was off.
	status, body := adminCall(t, admin, sys.server.URL, phoneAlertsTest, originOf(sys))
	if status != phoneAlertsTest.okStatus || !strings.Contains(body, `"accepted"`) {
		t.Fatalf("admin: status %d, want 200 and accepted; body=%s", status, body)
	}
	if n := sent.Load(); n != 1 {
		t.Errorf("%d alerts sent for the admin's press, want 1", n)
	}
	var by string
	if err := database.QueryRow(`SELECT triggered_by FROM audit_log WHERE action = 'phone_alerts.test'`).Scan(&by); err != nil {
		t.Fatalf("read the audit row: %v", err)
	}
	if by != testAdminName {
		t.Errorf("audit row by %q, want the signed-in admin %q", by, testAdminName)
	}

	t.Run("no public address", func(t *testing.T) {
		sys, sent := startPhoneAlertSystem(t, openDatabase(t), false)
		status, body := adminCall(t, sys.signInFirstAdmin(t), sys.server.URL, phoneAlertsTest, originOf(sys))
		if status != http.StatusForbidden {
			t.Fatalf("status %d, want 403; body=%s", status, body)
		}
		if p, _ := decodeRefusal(t, body); p.kind() != "admin-writes-off" {
			t.Errorf("kind %q, want admin-writes-off", p.kind())
		}
		if n := sent.Load(); n != 0 {
			t.Errorf("%d alerts sent, want none", n)
		}
	})
}

func TestPhoneAlertStatusIsAdminOnly(t *testing.T) {
	sys, _ := startPhoneAlertSystem(t, openDatabase(t), true)
	admin := sys.signInFirstAdmin(t)
	token := sys.mintReadToken(t, admin)
	plain := sys.signInPlainUser(t, admin)

	for _, r := range []struct {
		name   string
		client *http.Client
		header map[string]string
		want   int
	}{
		{"admin", admin, nil, http.StatusOK},
		{"non-admin", plain, nil, http.StatusForbidden},
		{"read token", newClient(t), map[string]string{"Authorization": "Bearer " + token}, http.StatusNotFound},
		{"no session", newClient(t), nil, http.StatusUnauthorized},
	} {
		status, raw := call(t, r.client, http.MethodGet, sys.server.URL+phoneAlertsGet, nil, r.header)
		body := string(raw)
		if status != r.want {
			t.Errorf("%s: status %d, want %d; body=%s", r.name, status, r.want, body)
		}
		// The topic is what a reader below admin must not learn.
		if shown := strings.Contains(body, "birdcage-alerts"); shown != (r.want == http.StatusOK) {
			t.Errorf("%s: topic in the answer = %v; body=%s", r.name, shown, body)
		}
	}
}
