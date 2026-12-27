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
// regard to case; unset means off; anything else refuses to start.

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
		wantOn  bool
		wantErr bool
	}{
		{"unset", "", false, false, false},
		{"on", "on", true, true, false},
		{"On", "On", true, true, false},
		{"ON", "ON", true, true, false},
		{"off", "off", true, false, false},
		{"OFF", "OFF", true, false, false},
		{"Off", "Off", true, false, false},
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
			if cfg.PasswordListUpdates != tc.wantOn {
				t.Errorf("PasswordListUpdates = %v, want %v", cfg.PasswordListUpdates, tc.wantOn)
			}
		})
	}
}

func TestPasswordListUpdatesOffLogsOneLine(t *testing.T) {
	cases := []struct {
		name  string
		value string
		set   bool
		want  int
	}{
		{"off", "off", true, 1},
		{"unset", "", false, 1},
		{"on", "on", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			if _, err := loadAuthConfig(passwordListEnv(t, tc.value, tc.set), t.TempDir(), false, "", false, log); err != nil {
				t.Fatalf("loadAuthConfig: %v", err)
			}
			n := 0
			for _, line := range strings.Split(buf.String(), "\n") {
				if strings.Contains(line, testEnvPasswordListUpdates) {
					n++
					if tc.want == 1 && !strings.Contains(line, "built-in") {
						t.Errorf("log line %q does not say the built-in list is used", line)
					}
				}
			}
			if n != tc.want {
				t.Errorf("log lines naming %s = %d, want %d; log:\n%s", testEnvPasswordListUpdates, n, tc.want, buf.String())
			}
		})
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
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "| `"+testEnvPasswordListUpdates+"`") {
			if !strings.Contains(line, "`off` (the default)") {
				t.Errorf("table row does not give `off` as the default: %s", line)
			}
			if strings.Contains(line, "`on` (the default)") {
				t.Errorf("table row still gives `on` as the default: %s", line)
			}
		}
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
	if !strings.Contains(section, testEnvPasswordListUpdates+"=on") {
		t.Errorf("the outbound-fetch section does not say how to turn the fetch on (%s=on)", testEnvPasswordListUpdates)
	}
}
