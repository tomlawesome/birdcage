package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/build/opencanary/personas"
	"github.com/tomlawesome/birdcage/internal/ca"
	"github.com/tomlawesome/birdcage/internal/persona"
	"github.com/tomlawesome/birdcage/internal/store"
)

// #141 slice 1 (ADR-0019): `birdcage agent enrol --persona`. Names chosen
// for the builder: the flag is --persona; the value is stored in
// enrolment_sessions.persona (and later agents.persona), see
// internal/store/persona_test.go.

// personaEnrolEnv sets up everything runCanaryEnrol needs to mint, the way
// TestCanaryEnrolScannerKindPrintsScannerCommand does.
func personaEnrolEnv(t *testing.T) {
	t.Helper()
	t.Setenv(envDBPath, testDBPath(t))
	t.Setenv(envAdvertiseHost, "192.0.2.5")
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	now := time.Now().UTC()
	ctx := context.Background()
	if err := store.SetSetting(ctx, database, store.SettingAdminApprovalAddress, "admin@example.net", now); err != nil {
		t.Fatalf("set admin_approval_address: %v", err)
	}
	if err := store.SetSetting(ctx, database, store.SettingReleaseAddress, "release@example.net", now); err != nil {
		t.Fatalf("set release_address: %v", err)
	}
	closeCanaryDB(database)
	caDir := filepath.Join(t.TempDir(), "ca")
	if err := os.Mkdir(caDir, 0o700); err != nil {
		t.Fatalf("mkdir CA dir: %v", err)
	}
	t.Setenv(envCADir, caDir)
	if _, _, err := ca.Load(caDir, nil); err != nil {
		t.Fatalf("ca.Load: %v", err)
	}
}

func enrolledPersonas(t *testing.T) []string {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	rows, err := database.QueryContext(context.Background(), `SELECT persona FROM enrolment_sessions ORDER BY created_at`)
	if err != nil {
		t.Fatalf("select persona: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, p)
	}
	return out
}

func TestCanaryEnrolStoresThePersona(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no flag means nas", nil, "nas"},
		{"nas", []string{"--persona", "nas"}, "nas"},
		{"server", []string{"--persona", "server"}, "server"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			personaEnrolEnv(t)
			args := append([]string{"--name", "box-1", "--lane", "front-door", "--address", "192.0.2.20"}, tc.args...)
			if _, err := captureStdout(t, func() error { return runCanaryEnrol(args) }); err != nil {
				t.Fatalf("runCanaryEnrol %v: %v", args, err)
			}
			got := enrolledPersonas(t)
			if len(got) != 1 || got[0] != tc.want {
				t.Errorf("stored personas = %v, want [%s]", got, tc.want)
			}
		})
	}
}

// TestCanaryEnrolRefusesAnUnknownPersonaBeforeWritingAnything: a typo must
// not burn a live token, and the error names the allowed set.
func TestCanaryEnrolRefusesAnUnknownPersonaBeforeWritingAnything(t *testing.T) {
	personaEnrolEnv(t)
	out, err := captureStdout(t, func() error {
		return runCanaryEnrol([]string{"--name", "box-1", "--lane", "front-door", "--address", "192.0.2.20", "--persona", "nasx"})
	})
	if err == nil {
		t.Fatal("runCanaryEnrol --persona nasx returned no error")
	}
	if !strings.Contains(err.Error(), "nas, server") {
		t.Errorf("error = %q, want it to list the allowed set %q", err.Error(), "nas, server")
	}
	if strings.Contains(out, "docker run") {
		t.Errorf("a run command was printed for an unknown persona:\n%s", out)
	}
	if got := enrolledPersonas(t); len(got) != 0 {
		t.Errorf("%d enrolment sessions written for an unknown persona, want none", len(got))
	}
}

// TestCanaryEnrolChecksThePersonaAheadOfEveryOtherPrecondition, like the
// unknown-kind test: no environment at all, and the persona error still
// comes first.
func TestCanaryEnrolChecksThePersonaAheadOfEveryOtherPrecondition(t *testing.T) {
	err := runCanaryEnrol([]string{"--name", "x", "--lane", "y", "--persona", "nasx"})
	if err == nil || !strings.Contains(err.Error(), "nas, server") {
		t.Fatalf("error = %v, want one listing %q", err, "nas, server")
	}
}

// The deployed lure runs the conf rendered for its own canary (#141 slice 1,
// coordinator addition). Names chosen for the builder: `--hostname <h>`
// (defaults to --name) and `--address <a>` (required for a honeypot, since
// the ftp banner needs the canary's own address) on agent enrol; the
// rendered conf is printed in the enrol output as a heredoc whose body is
// the JSON object starting on a line of its own ("{"), written to a file
// the OpenCanary run command mounts over /etc/opencanaryd/opencanary.conf.

// firstConfObject decodes the first JSON object that starts on a line of
// its own in out.
func firstConfObject(t *testing.T, out string) map[string]any {
	t.Helper()
	i := strings.Index(out, "\n{\n")
	if i < 0 {
		t.Fatalf("enrol output carries no conf object (a line holding only {):\n%s", out)
	}
	var conf map[string]any
	if err := json.NewDecoder(strings.NewReader(out[i+1:])).Decode(&conf); err != nil {
		t.Fatalf("decode the conf in the enrol output: %v\n%s", err, out)
	}
	return conf
}

func TestCanaryEnrolDeliversTheConfRenderedForThisCanary(t *testing.T) {
	const hostname, address = "office-nas", "192.0.2.20"
	for _, name := range []string{"nas", "server"} {
		t.Run(name, func(t *testing.T) {
			personaEnrolEnv(t)
			out, err := captureStdout(t, func() error {
				return runCanaryEnrol([]string{"--name", "box-1", "--lane", "front-door", "--persona", name, "--hostname", hostname, "--address", address})
			})
			if err != nil {
				t.Fatalf("runCanaryEnrol: %v", err)
			}
			raw, err := persona.Render(personas.FS, name, hostname, address)
			if err != nil {
				t.Fatalf("persona.Render: %v", err)
			}
			var want map[string]any
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatalf("decode rendered conf: %v", err)
			}
			got := firstConfObject(t, out)
			for _, key := range []string{"ftp.banner", "ssh.version", "http.banner"} {
				if got[key] != want[key] || want[key] == nil {
					t.Errorf("%s = %v, want %v (persona.Render(%s, %s, %s))", key, got[key], want[key], name, hostname, address)
				}
			}
			if !strings.Contains(out, "/etc/opencanaryd/opencanary.conf") {
				t.Errorf("the OpenCanary run command does not mount a conf over /etc/opencanaryd/opencanary.conf:\n%s", out)
			}
		})
	}
}

// TestCanaryEnrolNeverLeavesThePlaceholderConfInEffect: nothing handed to
// the operator carries the baked conf's placeholder hostname or address.
func TestCanaryEnrolNeverLeavesThePlaceholderConfInEffect(t *testing.T) {
	placeholderAddr := regexp.MustCompile(regexp.QuoteMeta(persona.PlaceholderAddress) + `\b`)
	for _, name := range []string{"nas", "server"} {
		t.Run(name, func(t *testing.T) {
			personaEnrolEnv(t)
			out, err := captureStdout(t, func() error {
				return runCanaryEnrol([]string{"--name", "box-1", "--lane", "front-door", "--persona", name, "--address", "192.0.2.20"})
			})
			if err != nil {
				t.Fatalf("runCanaryEnrol: %v", err)
			}
			if strings.Contains(out, persona.PlaceholderHostname) {
				t.Errorf("enrol output carries the placeholder hostname %q:\n%s", persona.PlaceholderHostname, out)
			}
			if placeholderAddr.MatchString(out) {
				t.Errorf("enrol output carries the placeholder address %s:\n%s", persona.PlaceholderAddress, out)
			}
		})
	}
}
