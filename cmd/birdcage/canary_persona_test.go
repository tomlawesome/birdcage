package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/build/opencanary/personas"
	"github.com/tomlawesome/birdcage/internal/agentkind"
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
	t.Setenv(envDBPath, readyDBPath(t))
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
	if err := store.SetSetting(ctx, database, store.SettingReleaseAddress, "https://github.com/tomlawesome/birdcage/releases", now); err != nil {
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

// enrolAndProvision runs `agent enrol` for persona/hostname/address and
// then does what the agent's own enrol does (first contact, a CSR,
// provisioning), returning the new canary's id. The canary reports an old
// agent version so `agent upgrade-command` has something to upgrade.
func enrolAndProvision(t *testing.T, name, hostname, address string, extra ...string) string {
	t.Helper()
	out, err := captureStdout(t, func() error {
		return runCanaryEnrol(append([]string{"--name", "box-" + name, "--lane", "front-door", "--persona", name, "--hostname", hostname, "--address", address}, extra...))
	})
	if err != nil {
		t.Fatalf("runCanaryEnrol: %v", err)
	}
	m := regexp.MustCompile(`MOCKINGBIRD_DEPLOY_TOKEN=([0-9a-f]+)`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no deploy token in the enrol output:\n%s", out)
	}
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	ctx := context.Background()
	now := time.Now().UTC()
	secret, _, outcome, err := store.FirstContact(ctx, database, store.HashToken(m[1]), now)
	if err != nil || outcome != store.Contacted {
		t.Fatalf("FirstContact = %v, %v", outcome, err)
	}
	birdcageCA, _, err := ca.Load(os.Getenv(envCADir), nil)
	if err != nil {
		t.Fatalf("ca.Load: %v", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	if err != nil {
		t.Fatalf("CreateCertificateRequest: %v", err)
	}
	csr, err := x509.ParseCertificateRequest(der)
	if err != nil {
		t.Fatalf("ParseCertificateRequest: %v", err)
	}
	result, pOutcome, err := store.Provision(ctx, database, store.HashToken(secret), now, func(id string, kind agentkind.Kind) ([]byte, *x509.Certificate, error) {
		return birdcageCA.SignClient(csr, id, kind, time.Hour)
	})
	if err != nil || pOutcome != store.Provisioned {
		t.Fatalf("Provision = %v, %v", pOutcome, err)
	}
	if err := store.RecordCanaryAgentHeartbeat(ctx, database, result.CanaryID, now, store.AgentHeartbeat{LogReadOK: true, AgentVersion: "1.1.0+old"}); err != nil {
		t.Fatalf("RecordCanaryAgentHeartbeat: %v", err)
	}
	return result.CanaryID
}

// TestAgentUpgradeCommandKeepsThePersona (#141 follow-up 1): the upgrade
// command re-delivers the conf rendered for the canary's own persona,
// hostname and address, which enrol stored (the builder's names for the
// stored hostname and address are the builder's own). Never the baked
// placeholders, and a server canary never falls back to nas.
func TestAgentUpgradeCommandKeepsThePersona(t *testing.T) {
	for _, tc := range []struct{ persona, hostname, address string }{
		{"nas", "office-nas", "192.0.2.20"},
		{"server", "web-01", "192.0.2.21"},
	} {
		t.Run(tc.persona, func(t *testing.T) {
			personaEnrolEnv(t)
			old := version
			version = "1.2.0+new"
			t.Cleanup(func() { version = old })
			id := enrolAndProvision(t, tc.persona, tc.hostname, tc.address)

			env := map[string]string{
				envIngestAddr:    ":8443",
				envAdvertiseHost: "192.0.2.5",
				envCADir:         os.Getenv(envCADir),
			}
			var stdout, stderr strings.Builder
			if err := runAgentUpgradeCommand([]string{id}, func(k string) string { return env[k] }, &stdout, &stderr); err != nil {
				t.Fatalf("runAgentUpgradeCommand: %v", err)
			}
			script := stdout.String()

			raw, err := persona.Render(personas.FS, tc.persona, tc.hostname, tc.address)
			if err != nil {
				t.Fatalf("persona.Render: %v", err)
			}
			var want map[string]any
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatalf("decode rendered conf: %v", err)
			}
			got := firstConfObject(t, script)
			for _, key := range []string{"ftp.banner", "ssh.version", "http.banner"} {
				if got[key] != want[key] || want[key] == nil {
					t.Errorf("%s = %v, want %v (persona.Render(%s, %s, %s))", key, got[key], want[key], tc.persona, tc.hostname, tc.address)
				}
			}
			if got["redis.enabled"] != want["redis.enabled"] {
				t.Errorf("redis.enabled = %v, want %v", got["redis.enabled"], want["redis.enabled"])
			}
			if !strings.Contains(script, "/etc/opencanaryd/opencanary.conf") {
				t.Errorf("the upgrade's OpenCanary command does not mount the conf:\n%s", script)
			}
			if strings.Contains(script, persona.PlaceholderHostname) || regexp.MustCompile(regexp.QuoteMeta(persona.PlaceholderAddress)+`\b`).MatchString(script) {
				t.Errorf("the upgrade command carries the baked placeholder hostname or address:\n%s", script)
			}
		})
	}
}
