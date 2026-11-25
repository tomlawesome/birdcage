package main

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/build/opencanary/personas"
	"github.com/tomlawesome/birdcage/internal/persona"
	"github.com/tomlawesome/birdcage/internal/store"
)

// A canary enrolled before #141 has no recorded lure hostname or address
// (migration 0034 leaves both NULL). Upgrading it must not quietly print a
// command that leaves the image's baked conf (hostname "canary-host",
// address 192.0.2.1) in place: it refuses and names the two flags that
// supply them, and with them records them and delivers the rendered conf.

func preLureCanary(t *testing.T) string {
	t.Helper()
	personaEnrolEnv(t)
	old := version
	version = "1.2.0+new"
	t.Cleanup(func() { version = old })
	id := enrolAndProvision(t, "nas", "tmp-host", "192.0.2.77")
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	if _, err := database.Exec(`UPDATE agents SET lure_hostname = NULL, lure_address = NULL WHERE id = ?`, id); err != nil {
		t.Fatalf("clear the lure identity: %v", err)
	}
	return id
}

func upgradeEnv() func(string) string {
	env := map[string]string{
		envIngestAddr:    ":8443",
		envAdvertiseHost: "192.0.2.5",
		envCADir:         os.Getenv(envCADir),
	}
	return func(k string) string { return env[k] }
}

func TestAgentUpgradeCommandRefusesACanaryWithNoLureIdentity(t *testing.T) {
	id := preLureCanary(t)
	var stdout, stderr strings.Builder
	err := runAgentUpgradeCommand([]string{id}, upgradeEnv(), &stdout, &stderr)
	if err == nil {
		t.Fatalf("upgrade-command printed a command for a canary with no lure hostname or address:\n%s", stdout.String())
	}
	for _, flag := range []string{"--hostname", "--address"} {
		if !strings.Contains(err.Error(), flag) {
			t.Errorf("the refusal %q does not name %s", err, flag)
		}
	}
	if strings.Contains(stdout.String(), "docker run") {
		t.Errorf("a refused upgrade printed a command:\n%s", stdout.String())
	}
}

func TestAgentUpgradeCommandWithTheLureIdentityRecordsItAndDeliversTheConf(t *testing.T) {
	id := preLureCanary(t)
	var stdout, stderr strings.Builder
	args := []string{id, "--hostname", "office-nas", "--address", "192.0.2.30"}
	if err := runAgentUpgradeCommand(args, upgradeEnv(), &stdout, &stderr); err != nil {
		t.Fatalf("runAgentUpgradeCommand %v: %v", args, err)
	}
	script := stdout.String()

	raw, err := persona.Render(personas.FS, "nas", "office-nas", "192.0.2.30")
	if err != nil {
		t.Fatalf("persona.Render: %v", err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("decode rendered conf: %v", err)
	}
	got := firstConfObject(t, script)
	if got["ftp.banner"] != want["ftp.banner"] || want["ftp.banner"] == nil {
		t.Errorf("ftp.banner = %v, want %v", got["ftp.banner"], want["ftp.banner"])
	}
	if !strings.Contains(script, "/etc/opencanaryd/opencanary.conf") {
		t.Errorf("the OpenCanary command does not mount the conf:\n%s", script)
	}
	if strings.Contains(script, persona.PlaceholderHostname) || regexp.MustCompile(regexp.QuoteMeta(persona.PlaceholderAddress)+`\b`).MatchString(script) {
		t.Errorf("the upgrade command prints the baked placeholder hostname or address:\n%s", script)
	}

	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	var host, addr *string
	if err := database.QueryRowContext(context.Background(), `SELECT lure_hostname, lure_address FROM agents WHERE id = ?`, id).Scan(&host, &addr); err != nil {
		t.Fatalf("read the lure identity: %v", err)
	}
	if host == nil || *host != "office-nas" || addr == nil || *addr != "192.0.2.30" {
		t.Errorf("recorded lure identity = %v / %v, want office-nas / 192.0.2.30", host, addr)
	}

	// A later upgrade needs no flags: the identity was recorded.
	var again, errs strings.Builder
	if err := runAgentUpgradeCommand([]string{id}, upgradeEnv(), &again, &errs); err != nil && !strings.Contains(err.Error(), "not behind") {
		t.Errorf("a second upgrade-command without the flags failed: %v", err)
	}
}

func TestAgentUpgradeCommandRefusesHalfTheLureIdentity(t *testing.T) {
	id := preLureCanary(t)
	var stdout, stderr strings.Builder
	if err := runAgentUpgradeCommand([]string{id, "--hostname", "office-nas"}, upgradeEnv(), &stdout, &stderr); err == nil || !strings.Contains(err.Error(), "--address") {
		t.Errorf("--hostname alone: err = %v, want a refusal naming --address (output %q)", err, stdout.String())
	}
}

// Round 4: the identity given with the flags is written together with the
// upgrade token, only when none is recorded. A run that fails, or loses to
// another run, leaves the canary as it was, and a rerun with corrected
// flags works.

func recordedLureIdentity(t *testing.T, id string) (host, addr *string) {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	if err := database.QueryRowContext(context.Background(), `SELECT lure_hostname, lure_address FROM agents WHERE id = ?`, id).Scan(&host, &addr); err != nil {
		t.Fatalf("read the lure identity: %v", err)
	}
	return host, addr
}

func wantNoIdentity(t *testing.T, id, why string) {
	t.Helper()
	if h, a := recordedLureIdentity(t, id); h != nil || a != nil {
		t.Errorf("%s, but an identity was written: %v / %v", why, deref(h), deref(a))
	}
}

func deref(s *string) string {
	if s == nil {
		return "<null>"
	}
	return *s
}

func TestAgentUpgradeCommandThatFailsToMintRecordsNoIdentity(t *testing.T) {
	id := preLureCanary(t)
	var out, errs strings.Builder

	// The agent is already on this version: nothing to upgrade, no token.
	database, err := openCanaryDB()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordCanaryAgentHeartbeat(context.Background(), database, id, time.Now().UTC(), store.AgentHeartbeat{LogReadOK: true, AgentVersion: version}); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	closeCanaryDB(database)

	err = runAgentUpgradeCommand([]string{id, "--hostname", "typo-host", "--address", "192.0.2.31"}, upgradeEnv(), &out, &errs)
	if err == nil || !strings.Contains(err.Error(), "not behind") {
		t.Fatalf("err = %v, want a 'not behind' refusal", err)
	}
	wantNoIdentity(t, id, "the mint failed (agent not behind)")

	// Behind again: a rerun with corrected flags succeeds and records those.
	database, err = openCanaryDB()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordCanaryAgentHeartbeat(context.Background(), database, id, time.Now().UTC(), store.AgentHeartbeat{LogReadOK: true, AgentVersion: "1.0.0"}); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	closeCanaryDB(database)
	out.Reset()
	if err := runAgentUpgradeCommand([]string{id, "--hostname", "office-nas", "--address", "192.0.2.32"}, upgradeEnv(), &out, &errs); err != nil {
		t.Fatalf("rerun with corrected flags: %v", err)
	}
	h, a := recordedLureIdentity(t, id)
	if deref(h) != "office-nas" || deref(a) != "192.0.2.32" {
		t.Errorf("recorded %s / %s, want office-nas / 192.0.2.32 (the corrected flags)", deref(h), deref(a))
	}
}

func TestAgentUpgradeCommandThatFailsBeforeTheMintRecordsNoIdentity(t *testing.T) {
	id := preLureCanary(t)
	noHost := func(k string) string {
		if k == envAdvertiseHost {
			return ""
		}
		return upgradeEnv()(k)
	}
	var out, errs strings.Builder
	if err := runAgentUpgradeCommand([]string{id, "--hostname", "typo-host", "--address", "192.0.2.31"}, noHost, &out, &errs); err == nil {
		t.Fatal("expected a refusal with no advertise host")
	}
	wantNoIdentity(t, id, "the command failed for want of an advertise host")
}

func TestAgentUpgradeCommandNeverOverwritesARecordedIdentity(t *testing.T) {
	id := preLureCanary(t)
	// Another run got there first.
	database, err := openCanaryDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE agents SET lure_hostname = 'first-host', lure_address = '192.0.2.50' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	closeCanaryDB(database)

	var out, errs strings.Builder
	err = runAgentUpgradeCommand([]string{id, "--hostname", "second-host", "--address", "192.0.2.51"}, upgradeEnv(), &out, &errs)
	if err == nil {
		t.Errorf("a run with flags against a recorded identity printed a command:\n%s", out.String())
	}
	h, a := recordedLureIdentity(t, id)
	if deref(h) != "first-host" || deref(a) != "192.0.2.50" {
		t.Errorf("identity is now %s / %s, want first-host / 192.0.2.50 untouched", deref(h), deref(a))
	}
	var tokens int
	database, _ = openCanaryDB()
	_ = database.QueryRow(`SELECT COUNT(*) FROM upgrade_tokens`).Scan(&tokens)
	closeCanaryDB(database)
	if tokens != 0 {
		t.Errorf("%d upgrade tokens minted by the losing run, want 0", tokens)
	}
}

// Round 5: the audit row says which lure identity the run recorded, so who
// set it and when can be read later.
func TestAgentUpgradeCommandAuditRowNamesTheRecordedIdentity(t *testing.T) {
	id := preLureCanary(t)
	var out, errs strings.Builder
	if err := runAgentUpgradeCommand([]string{id, "--hostname", "office-nas", "--address", "192.0.2.30"}, upgradeEnv(), &out, &errs); err != nil {
		t.Fatalf("runAgentUpgradeCommand: %v", err)
	}
	database, err := openCanaryDB()
	if err != nil {
		t.Fatal(err)
	}
	defer closeCanaryDB(database)
	var reason string
	if err := database.QueryRow(`SELECT reason FROM audit_log WHERE action = 'canary.upgrade_token_minted' AND target = ?`, id).Scan(&reason); err != nil {
		t.Fatalf("read the audit row: %v", err)
	}
	for _, want := range []string{"office-nas", "192.0.2.30"} {
		if !strings.Contains(reason, want) {
			t.Errorf("audit reason %q does not name the recorded %s", reason, want)
		}
	}
}
