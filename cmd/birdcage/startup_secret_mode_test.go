package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SEC-1 hardening (#235): a secret file that group or others can read
// gets one warning naming its path and mode, never its content; the
// secret is still read.

const secretModeMarker = "FAKE-SECRET-CONTENT-do-not-log"

func secretFileWithMode(t *testing.T, name, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	return path
}

// warnLines keeps only the warning-level lines of a text-handler log.
func warnLines(log string) string {
	var out []string
	for _, l := range strings.Split(log, "\n") {
		if strings.Contains(l, "level=WARN") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func secretLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

func TestKeyFileModeWarning(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
		oct  string
		warn bool
	}{
		{"group_other_read", 0o644, "0644", true},
		{"read_only_all", 0o444, "0444", true},
		{"group_read", 0o640, "0640", true},
		{"owner_rw", 0o600, "0600", false},
		{"owner_ro", 0o400, "0400", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := strings.Repeat("k", 31) + secretModeMarker
			path := secretFileWithMode(t, "auth.key", content, tc.mode)
			lg, buf := secretLog()
			cfg, err := loadAuthConfig(envMap(map[string]string{testEnvAuthKeyFile: path}), t.TempDir(), false, "", false, lg)
			if err != nil {
				t.Fatalf("loadAuthConfig: %v", err)
			}
			if len(cfg.Key) == 0 {
				t.Error("the key was not read")
			}
			out := warnLines(buf.String())
			hasWarn := strings.Contains(out, path) && strings.Contains(out, tc.oct)
			if tc.warn && !hasWarn {
				t.Errorf("no warning naming %s and %s; log:\n%s", path, tc.oct, out)
			}
			if tc.warn && strings.Count(out, tc.oct) != 1 {
				t.Errorf("mode %s appears %d times in the log, want one warning; log:\n%s", tc.oct, strings.Count(out, tc.oct), out)
			}
			if !tc.warn && out != "" {
				t.Errorf("unexpected log naming the file at mode %s:\n%s", tc.oct, out)
			}
			if strings.Contains(buf.String(), secretModeMarker) {
				t.Errorf("log contains the file's content:\n%s", buf.String())
			}
		})
	}
}

func TestOIDCSecretFileModeWarning(t *testing.T) {
	path := secretFileWithMode(t, "oidc.secret", secretModeMarker+"\n", 0o644)
	lg, buf := secretLog()
	env := envMap(map[string]string{
		testEnvAuthKeyFile:      writeKeyFile(t, 32),
		envOIDCIssuer:           "https://idp.example.test",
		envOIDCClientID:         "client-id",
		envOIDCClientSecretFile: path,
		"BIRDCAGE_PUBLIC_URL":   "https://birdcage.example.test",
	})
	cfg, err := loadAuthConfig(env, t.TempDir(), false, "", false, lg)
	if err != nil {
		t.Fatalf("loadAuthConfig: %v", err)
	}
	if cfg.OIDCClientSecret != secretModeMarker {
		t.Errorf("client secret was not read")
	}
	out := warnLines(buf.String())
	if !strings.Contains(out, path) || !strings.Contains(out, "0644") {
		t.Errorf("no warning naming %s and 0644; log:\n%s", path, out)
	}
	if strings.Contains(buf.String(), secretModeMarker) {
		t.Errorf("log contains the file's content:\n%s", buf.String())
	}
}
