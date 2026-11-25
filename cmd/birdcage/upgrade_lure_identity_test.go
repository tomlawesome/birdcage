package main

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/build/opencanary/personas"
	"github.com/tomlawesome/birdcage/internal/persona"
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
