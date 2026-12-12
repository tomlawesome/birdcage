package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Issue #247: BIRDCAGE_PASSWORD_LIST_UPDATES is on or off, matched without
// regard to case; unset means on; anything else refuses to start.

const testEnvPasswordListUpdates = "BIRDCAGE_PASSWORD_LIST_UPDATES"

func passwordListEnv(t *testing.T, value string, set bool) func(string) string {
	t.Helper()
	e := map[string]string{testEnvAuthKeyFile: writeKeyFile(t, 32)}
	if set {
		e[testEnvPasswordListUpdates] = value
	}
	return envMap(e)
}

func TestPasswordListUpdatesSetting(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		set     bool
		wantOff bool
		wantErr bool
	}{
		{"unset", "", false, false, false},
		{"on", "on", true, false, false},
		{"On", "On", true, false, false},
		{"ON", "ON", true, false, false},
		{"off", "off", true, true, false},
		{"OFF", "OFF", true, true, false},
		{"Off", "Off", true, true, false},
		{"no", "no", true, false, true},
		{"zero", "0", true, false, true},
		{"false", "false", true, false, true},
		{"yes", "yes", true, false, true},
		{"one", "1", true, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := loadAuthConfig(passwordListEnv(t, tc.value, tc.set), t.TempDir(), false, "", false, discardLog())
			if tc.wantErr {
				if err == nil {
					t.Fatalf("%s=%q: nil error, want a refusal", testEnvPasswordListUpdates, tc.value)
				}
				for _, want := range []string{testEnvPasswordListUpdates, "on", "off"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want it to contain %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("%s=%q: error %v, want none", testEnvPasswordListUpdates, tc.value, err)
			}
			if cfg.PasswordListUpdatesOff != tc.wantOff {
				t.Errorf("PasswordListUpdatesOff = %v, want %v", cfg.PasswordListUpdatesOff, tc.wantOff)
			}
		})
	}
}

func TestPasswordListUpdatesOffLogsOneLine(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if _, err := loadAuthConfig(passwordListEnv(t, "off", true), t.TempDir(), false, "", false, log); err != nil {
		t.Fatalf("loadAuthConfig: %v", err)
	}
	n := 0
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, testEnvPasswordListUpdates) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("log lines naming %s = %d, want exactly 1; log:\n%s", testEnvPasswordListUpdates, n, buf.String())
	}
}

// docs/configuration.md lists the setting in the sign-in table and says in
// the outbound-fetch section how to turn the fetch off.
func TestPasswordListUpdatesDocumented(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "configuration.md"))
	if err != nil {
		t.Fatalf("read docs/configuration.md: %v", err)
	}
	doc := string(raw)
	if !strings.Contains(doc, "\n| `"+testEnvPasswordListUpdates+"`") {
		t.Errorf("docs/configuration.md has no table row starting with | `%s`", testEnvPasswordListUpdates)
	}
	const heading = "### The common-password list: an outbound fetch"
	_, rest, ok := strings.Cut(doc, heading)
	if !ok {
		t.Fatalf("docs/configuration.md has no section %q", heading)
	}
	section, _, _ := strings.Cut(rest, "\n### ")
	if !strings.Contains(section, testEnvPasswordListUpdates) {
		t.Errorf("the outbound-fetch section does not mention %s", testEnvPasswordListUpdates)
	}
}
