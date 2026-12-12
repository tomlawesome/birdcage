package auth_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/auth"
)

// Issue #247: Config.PasswordListUpdates false (the zero value) means no refresher is made:
// nothing is fetched, the passwords/ folder under DataDir is neither made
// nor read, and the list built into gauntlet refuses common passwords.
// No test here builds the layer with DataDir set and PasswordListUpdates true: that would
// fetch from the internet.

const commonPasswordForTest = "password1234"

func TestPasswordListUpdatesDefaultMakesNoPasswordsFolder(t *testing.T) {
	database := openDatabase(t)
	dataDir := t.TempDir()
	logger, _ := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{
		Key:                 testKey(7),
		DataDir:             dataDir,
		PasswordListUpdates: false,
	}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	svc.ReleaseCodes()
	assertNoPasswordsEntry(t, dataDir, "after Open")
	svc.Close()
	assertNoPasswordsEntry(t, dataDir, "after Close")
}

func assertNoPasswordsEntry(t *testing.T, dir, when string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, "passwords")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s: stat passwords/ = %v, want it not to exist", when, err)
	}
}

func TestPasswordListUpdatesDefaultStillRefusesACommonPassword(t *testing.T) {
	database := openDatabase(t)
	dataDir := t.TempDir()
	logger, capture := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{
		Key:                 testKey(7),
		DataDir:             dataDir,
		PasswordListUpdates: false,
	}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()

	mux := http.NewServeMux()
	mux.Handle("/api/", api.NewHandler(database, nil, "test"))
	server := httptest.NewServer(svc.Wrap(mux))
	t.Cleanup(server.Close)

	codes := capture.setupCodes()
	if len(codes) != 1 {
		t.Fatalf("setup codes in the log = %v, want exactly one", codes)
	}
	status, body := post(t, newClient(t), server.URL+"/api/auth/register", map[string]string{
		"username": testAdminName, "password": commonPasswordForTest, "setupCode": codes[0],
	})
	if status < 400 || status >= 500 {
		t.Errorf("register with common password %q: status %d, want a 4xx refusal; body=%s", commonPasswordForTest, status, body)
	}
	// The reply must give the list as the reason, so a refusal for any
	// other cause (a bad code, a short password) cannot pass this test.
	if !strings.Contains(string(body), "common or breached") {
		t.Errorf("refusal does not name the common-password list; body=%s", body)
	}
	assertNoPasswordsEntry(t, dataDir, "after a password was refused")
}

// A Config built without thinking about updates (field never named) must not
// fetch: the zero value means no updates.
func TestPasswordListUpdatesZeroValueConfigMakesNoPasswordsFolder(t *testing.T) {
	database := openDatabase(t)
	dataDir := t.TempDir()
	logger, _ := newLogCapture()
	svc, err := auth.Open(context.Background(), database, auth.Config{
		Key:     testKey(7),
		DataDir: dataDir,
	}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	svc.ReleaseCodes()
	assertNoPasswordsEntry(t, dataDir, "after Open")
	svc.Close()
	assertNoPasswordsEntry(t, dataDir, "after Close")
	var cfg auth.Config
	if cfg.PasswordListUpdates {
		t.Error("zero-value Config.PasswordListUpdates = true, want false")
	}
}
