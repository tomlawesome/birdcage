package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/stream"
)

// Issue #60: the phone alert test action and the state read.

const (
	phoneAlertStatusPath = "/api/settings/phone-alerts"
	phoneAlertTestPath   = "/api/admin/phone-alerts/test"

	alertsBothOff = `{"ntfy":{"result":"not-set-up","reason":"not-set-up","status":null},` +
		`"apprise":{"result":"not-set-up","reason":"not-set-up","status":null}}`
)

// phoneAlertService builds a service from settings, with the marker secrets
// in the files the settings name.
func phoneAlertService(t *testing.T, o phonealert.Options, settings map[string]string) *phonealert.Service {
	t.Helper()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("tk_MARKERTOKEN\n"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}
	env := map[string]string{
		phonealert.EnvNtfyTopic:     "birdcage-alerts",
		phonealert.EnvNtfyTokenFile: tokenFile,
	}
	maps.Copy(env, settings)
	loaded, err := phonealert.Load(func(name string) string { return env[name] })
	if err != nil {
		t.Fatalf("phonealert.Load: %v", err)
	}
	o.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	service := phonealert.New(loaded.Config, o)
	service.Start()
	t.Cleanup(func() { service.Stop(context.Background()) })
	return service
}

func assertNoAlertSecret(t *testing.T, body string) {
	t.Helper()
	for _, marker := range []string{"tk_MARKERTOKEN", "MARKERPASSWORD", "MARKERKEY", "MARKERBODY"} {
		if strings.Contains(body, marker) {
			t.Errorf("the answer holds the secret %s: %s", marker, body)
		}
	}
}

func assertSameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := errors.Join(json.Unmarshal([]byte(got), &g), json.Unmarshal([]byte(want), &w)); err != nil {
		t.Fatalf("not JSON: %v; body=%s", err, got)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("body = %s\nwant   %s", got, want)
	}
}

// unreadBody fails the test if the handler reads the request's body.
type unreadBody struct{ t *testing.T }

func (b unreadBody) Read([]byte) (int, error) {
	b.t.Error("the request body was read; the route takes none")
	return 0, io.EOF
}

func pressTest(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, phoneAlertTestPath, unreadBody{t})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(WithActor(req.Context(), adminActor)))
	return rec
}

type alertAuditRow struct{ target, reason, by string }

func alertAuditRows(t *testing.T, database *db.DB) []alertAuditRow {
	t.Helper()
	rows, err := database.Query(`SELECT target, reason, triggered_by FROM audit_log WHERE action = 'phone_alerts.test' ORDER BY id`)
	if err != nil {
		t.Fatalf("read audit_log: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []alertAuditRow
	for rows.Next() {
		var r alertAuditRow
		if err := rows.Scan(&r.target, &r.reason, &r.by); err != nil {
			t.Fatalf("scan audit row: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read audit_log: %v", err)
	}
	return out
}

func TestAdminPhoneAlertTest(t *testing.T) {
	for _, r := range []struct {
		name   string
		status int // what both fake servers answer
		both   bool
		want   string
		audit  string
	}{
		{"accepted, Apprise off", 200, false,
			`{"ntfy":{"result":"accepted","reason":null,"status":200},"apprise":{"result":"not-set-up","reason":"not-set-up","status":null}}`,
			"ntfy: accepted; apprise: not-set-up"},
		{"both refuse", 403, true,
			`{"ntfy":{"result":"failed","reason":"token-refused","status":403},"apprise":{"result":"failed","reason":"token-refused","status":403}}`,
			"ntfy: token-refused; apprise: token-refused"},
	} {
		t.Run(r.name, func(t *testing.T) {
			var sent atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				sent.Add(1)
				w.WriteHeader(r.status)
				_, _ = io.WriteString(w, "MARKERBODY")
			}))
			t.Cleanup(server.Close)
			settings := map[string]string{phonealert.EnvNtfyURL: server.URL, phonealert.EnvAllowHTTP: "true"}
			wantSent := int32(1)
			if r.both {
				settings[phonealert.EnvAppriseURL], settings[phonealert.EnvAppriseKey] = server.URL, "MARKERKEY"
				wantSent = 2
			}
			database := openTempDB(t)
			// One fixed clock, so the second press is inside the 10 seconds
			// however slow the host is.
			clock := fixedNow(time.Date(2026, 12, 27, 14, 2, 11, 0, time.UTC))
			service := phoneAlertService(t, phonealert.Options{Now: clock}, settings)
			admin := NewAdminHandlerWithPhoneAlerts(database, clock, nil, nil, StorageConfig{}, service)

			rec := pressTest(t, admin)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			assertSameJSON(t, rec.Body.String(), r.want)
			assertNoAlertSecret(t, rec.Body.String())
			if got := sent.Load(); got != wantSent {
				t.Errorf("%d requests to the alert servers, want %d", got, wantSent)
			}
			want := alertAuditRow{"phone-alerts", r.audit, adminActor}
			if got := alertAuditRows(t, database); len(got) != 1 || got[0] != want {
				t.Errorf("audit rows = %+v, want only %+v", got, want)
			}

			again := pressTest(t, admin)
			assertProblem(t, again, http.StatusTooManyRequests)
			if got := kindOf(t, again.Body.Bytes()); got != "test-alert-too-soon" {
				t.Errorf("kind = %q, want test-alert-too-soon", got)
			}
			var p struct {
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(again.Body.Bytes(), &p); err != nil || p.Detail != "wait a few seconds" {
				t.Errorf("detail = %q (%v), want %q", p.Detail, err, "wait a few seconds")
			}
			if after, err := strconv.Atoi(again.Header().Get("Retry-After")); err != nil || after < 1 || after > 10 {
				t.Errorf("Retry-After = %q, want whole seconds from 1 to 10", again.Header().Get("Retry-After"))
			}
			if got := sent.Load(); got != wantSent {
				t.Errorf("%d requests after the refused press, want still %d", got, wantSent)
			}
			if got := alertAuditRows(t, database); len(got) != 1 {
				t.Errorf("%d audit rows after the refused press, want still 1", len(got))
			}
		})
	}

	t.Run("no channel set up", func(t *testing.T) {
		rec := pressTest(t, NewAdminHandlerWithPhoneAlerts(openTempDB(t), nil, nil, nil, StorageConfig{}, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		assertSameJSON(t, rec.Body.String(), alertsBothOff)
	})
}

func TestPhoneAlertStatusBody(t *testing.T) {
	const off = `{"configured":false,"host":null,"topic":null,"last_success_at":null,"last_failure_at":null,` +
		`"failing_since":null,"reason":null,"status":null,"dropped_24h":0}`
	get := func(t *testing.T, database *db.DB, service *phonealert.Service) string {
		t.Helper()
		h := NewHandlerWithPhoneAlerts(database, nil, stream.NewHub(), false, "", UpgradeConfig{}, StorageConfig{}, service)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, phoneAlertStatusPath, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", got)
		}
		assertNoAlertSecret(t, rec.Body.String())
		return rec.Body.String()
	}

	t.Run("failing", func(t *testing.T) {
		database := openTempDB(t)
		alerts := store.NewPhoneAlerts(database)
		at := time.Date(2026, 12, 27, 14, 2, 11, 0, time.UTC)
		reason, status := "token-refused", 403
		if err := alerts.SavePhoneAlertState(t.Context(), store.PhoneAlertState{
			Channel: "ntfy", LastFailureAt: &at, LastFailureReason: &reason, LastFailureStatus: &status, FailingSince: &at,
		}); err != nil {
			t.Fatalf("SavePhoneAlertState: %v", err)
		}
		// Nothing is offered, so nothing is sent to these addresses.
		service := phoneAlertService(t, phonealert.Options{Store: alerts}, map[string]string{
			phonealert.EnvNtfyURL:    "https://ntfy.example.com",
			phonealert.EnvAppriseURL: "https://apprise.example.com",
			phonealert.EnvAppriseKey: "MARKERKEY",
		})
		assertSameJSON(t, get(t, database, service),
			`{"ntfy":{"configured":true,"host":"ntfy.example.com","topic":"birdcage-alerts","last_success_at":null,`+
				`"last_failure_at":"2026-12-27T14:02:11Z","failing_since":"2026-12-27T14:02:11Z","reason":"token-refused","status":403,"dropped_24h":0},`+
				`"apprise":{"configured":true,"host":"apprise.example.com","topic":null,"last_success_at":null,"last_failure_at":null,`+
				`"failing_since":null,"reason":null,"status":null,"dropped_24h":0}}`)
	})
	t.Run("no channel set up", func(t *testing.T) {
		assertSameJSON(t, get(t, openTempDB(t), nil), `{"ntfy":`+off+`,"apprise":`+off+`}`)
	})
}
