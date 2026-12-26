package main

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"
)

// #334: the stored network is carried from the enrolment session to the
// agent and printed again by `agent upgrade-command`; `agent upgrade-command
// <id> --network <name>` records or replaces it, in the same transaction as
// the token and audited. See enrol_network_test.go for the names chosen.

var upgradeTokenRe = regexp.MustCompile(`\b[0-9a-f]{64}\b`)

// networkCanary enrols and provisions a honeypot at address, as a canary
// that reports an older agent build than this server's.
func networkCanary(t *testing.T, address string, extra ...string) string {
	t.Helper()
	personaEnrolEnv(t)
	old := version
	version = "1.2.0+new"
	t.Cleanup(func() { version = old })
	return enrolAndProvision(t, "nas", "office-nas", address, extra...)
}

func upgradeScript(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr strings.Builder
	err := runAgentUpgradeCommand(args, upgradeEnv(), &stdout, &stderr)
	return stdout.String(), err
}

// holderUpgradeBlock is the holder's `docker run` as it opens in an upgrade
// script, up to and including its second line.
func holderUpgradeStart(netLine string) string {
	s := holderFirstLine + "\n"
	if netLine != "" {
		s += netLine + "\n"
	}
	return s + "  --read-only \\\n"
}

func agentNetwork(t *testing.T, id string) sql.NullString {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	var n sql.NullString
	if err := database.QueryRow(`SELECT lure_network FROM agents WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatalf("read agents.lure_network: %v", err)
	}
	return n
}

func upgradeTokenCount(t *testing.T) int {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM upgrade_tokens`).Scan(&n); err != nil {
		t.Fatalf("count upgrade tokens: %v", err)
	}
	return n
}

func setAgentColumn(t *testing.T, id, column, value string) {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	if _, err := database.Exec(`UPDATE agents SET `+column+` = ? WHERE id = ?`, value, id); err != nil {
		t.Fatalf("set agents.%s: %v", column, err)
	}
}

const removalStep = "step='remove the old containers'\n"

// precheckBlockFor is the #334 pre-check decision's 13 lines for the default
// holder image, written out in full.
func precheckBlockFor(name, address string) string {
	ipFlag := "--ip"
	if strings.Contains(address, ":") {
		ipFlag = "--ip6"
	}
	return strings.Join([]string{
		"step='check the holder network'",
		"if ! docker network inspect " + name + " >/dev/null; then",
		`  echo "birdcage upgrade: this host has no Docker network named ` + name + `, so nothing has been removed. Create it here, or give the right name with 'agent upgrade-command <agent-id> --network <name>' on the birdcage host and paste the new block." >&2`,
		"  exit 1",
		"fi",
		"docker rm -f holder-precheck >/dev/null 2>&1 || true",
		"if ! docker create --name holder-precheck \\",
		"  --network " + name + " " + ipFlag + " " + address + " \\",
		"  " + holderImage() + " >/dev/null; then",
		`  echo "birdcage upgrade: Docker will not put a container at ` + address + ` on the network ` + name + ` (its reason is on the line above), so nothing has been removed. If the canary has moved to a different subnet, revoke it and enrol it again with its new address: see 'Enrolling again on the same host' in docs/enrolment.md." >&2`,
		"  exit 1",
		"fi",
		"docker rm holder-precheck >/dev/null",
	}, "\n") + "\n"
}

// A canary with a recorded network gets the block exactly once; one without
// gets none (check 1).
func TestUpgradeCommandPrintsThePrecheckOnlyWithANetwork(t *testing.T) {
	for _, address := range []string{"192.0.2.30", "2001:db8::30"} {
		t.Run(address, func(t *testing.T) {
			id := networkCanary(t, address)
			plain, err := upgradeScript(t, id)
			if err != nil {
				t.Fatalf("upgrade-command: %v", err)
			}
			if strings.Contains(plain, "holder-precheck") || strings.Contains(plain, "network inspect") {
				t.Errorf("no network recorded, yet the script has the check:\n%s", plain)
			}
			with, err := upgradeScript(t, id, "--network", "canary-lan")
			if err != nil {
				t.Fatalf("upgrade-command --network: %v", err)
			}
			if n := strings.Count(with, precheckBlockFor("canary-lan", address)+"\n"+removalStep); n != 1 {
				t.Errorf("the check block precedes the removal step %d times, want 1:\n%s", n, with)
			}
			if n := strings.Count(with, "holder-precheck"); n != 3 {
				t.Errorf("holder-precheck appears %d times, want the block's 3", n)
			}
		})
	}
}

// Check 4: enrol --network prints no check lines.
func TestEnrolNetworkPrintsNoPrecheck(t *testing.T) {
	for _, address := range []string{"192.0.2.30", "2001:db8::30"} {
		personaEnrolEnv(t)
		out, err := enrolOutput(t, netEnrolArgs(address, "--network", "canary-lan")...)
		if err != nil {
			t.Fatalf("runCanaryEnrol --network: %v", err)
		}
		for _, banned := range []string{"holder-precheck", "network inspect", "check the holder network"} {
			if strings.Contains(out, banned) {
				t.Errorf("enrol output for %s contains %q", address, banned)
			}
		}
	}
}

// Enrol with --network, provision, then upgrade-command: the same network
// and address on the holder line and on the check before the removals, and
// nowhere else.
func TestUpgradeCommandPrintsTheNetworkEnrolmentStored(t *testing.T) {
	for _, tc := range []struct {
		name    string
		address string
		flags   []string
		line    string
	}{
		{"ipv4 with the lure", "192.0.2.30", nil, netLineV4},
		{"ipv4 without the lure", "192.0.2.30", []string{"--lure", "smb=off"}, netLineV4},
		{"ipv6 with the lure", "2001:db8::30", nil, netLineV6},
		{"ipv6 without the lure", "2001:db8::30", []string{"--lure", "smb=off"}, netLineV6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := networkCanary(t, tc.address, append([]string{"--network", "canary-lan"}, tc.flags...)...)
			if got := agentNetwork(t, id); got.String != "canary-lan" {
				t.Fatalf("agents.lure_network = %v after provisioning, want canary-lan carried from the session", got)
			}
			with, err := upgradeScript(t, id)
			if err != nil {
				t.Fatalf("upgrade-command: %v", err)
			}
			if want := holderUpgradeStart(tc.line); !strings.Contains(with, want) {
				t.Errorf("the upgrade's holder lacks the network line\nwant it to contain:\n%s\ngot:\n%s", want, with)
			}
			if n := strings.Count(with, "--ip"); n != 2 {
				t.Errorf("%d --ip flags in the script, want exactly the check's and the holder's:\n%s", n, with)
			}
			if n := strings.Count(with, "--network canary-lan"); n != 2 {
				t.Errorf("%d --network canary-lan in the script, want exactly the check's and the holder's", n)
			}

			// Nothing else differs from the script the same canary gets with
			// no network recorded.
			database, err := openCanaryDB()
			if err != nil {
				t.Fatalf("openCanaryDB: %v", err)
			}
			if _, err := database.Exec(`UPDATE agents SET lure_network = NULL WHERE id = ?`, id); err != nil {
				t.Fatalf("clear lure_network: %v", err)
			}
			if _, err := database.Exec(`DELETE FROM upgrade_tokens`); err != nil {
				t.Fatalf("clear upgrade tokens: %v", err)
			}
			closeCanaryDB(database)
			without, err := upgradeScript(t, id)
			if err != nil {
				t.Fatalf("upgrade-command with no network: %v", err)
			}
			hideToken := func(s string) string { return upgradeTokenRe.ReplaceAllString(s, "<t>") }
			// #334 pre-check decision: besides the holder's line, the network
			// brings the check block, just before the removal step.
			wantScript := strings.Replace(without, holderFirstLine+"\n", holderFirstLine+"\n"+tc.line+"\n", 1)
			wantScript = strings.Replace(wantScript, removalStep, precheckBlockFor("canary-lan", tc.address)+"\n"+removalStep, 1)
			if got, want := hideToken(with), hideToken(wantScript); got != want {
				t.Errorf("the stored network changed more than the holder's one line\nwant:\n%s\ngot:\n%s", want, got)
			}
		})
	}
}

// A canary with nothing stored gets the script it always got.
func TestUpgradeCommandWithNoStoredNetworkPrintsAsBefore(t *testing.T) {
	id := networkCanary(t, "192.0.2.30")
	out, err := upgradeScript(t, id)
	if err != nil {
		t.Fatalf("upgrade-command: %v", err)
	}
	if want := holderUpgradeStart(""); !strings.Contains(out, want) {
		t.Errorf("the holder changed\nwant it to contain:\n%s\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "--ip") || strings.Contains(out, "--network canary") {
		t.Errorf("script carries a network with none stored:\n%s", out)
	}
}

// upgrade-command --network on a canary with none records it, audits it, and
// the next run prints it without the flag.
func TestUpgradeCommandNetworkRecordsItAndAuditsIt(t *testing.T) {
	id := networkCanary(t, "192.0.2.30")
	out, err := upgradeScript(t, id, "--network", "canary-lan")
	if err != nil {
		t.Fatalf("upgrade-command --network: %v", err)
	}
	if want := holderUpgradeStart(netLineV4); !strings.Contains(out, want) {
		t.Errorf("holder lacks the recorded network\nwant it to contain:\n%s\ngot:\n%s", want, out)
	}
	if got := agentNetwork(t, id); got.String != "canary-lan" {
		t.Errorf("agents.lure_network = %v, want canary-lan", got)
	}
	reasons := auditReasons(t, "canary.upgrade_token_minted")
	if len(reasons) != 1 || !strings.Contains(reasons[0], "canary-lan") {
		t.Errorf("mint audit reasons = %q, want one naming canary-lan", reasons)
	}

	again, err := upgradeScript(t, id)
	if err != nil {
		t.Fatalf("second upgrade-command, no flag: %v", err)
	}
	if want := holderUpgradeStart(netLineV4); !strings.Contains(again, want) {
		t.Errorf("the next run does not print the recorded network\nwant it to contain:\n%s\ngot:\n%s", want, again)
	}
}

func TestUpgradeCommandNetworkReplacesAStoredOne(t *testing.T) {
	id := networkCanary(t, "192.0.2.30", "--network", "old-lan")
	out, err := upgradeScript(t, id, "--network", "canary-lan")
	if err != nil {
		t.Fatalf("upgrade-command --network: %v", err)
	}
	if want := holderUpgradeStart(netLineV4); !strings.Contains(out, want) {
		t.Errorf("holder lacks the replacement network\nwant it to contain:\n%s\ngot:\n%s", want, out)
	}
	if strings.Contains(out, "old-lan") {
		t.Errorf("the replaced network is still printed:\n%s", out)
	}
	if got := agentNetwork(t, id); got.String != "canary-lan" {
		t.Errorf("agents.lure_network = %v, want canary-lan", got)
	}
	reasons := auditReasons(t, "canary.upgrade_token_minted")
	if len(reasons) != 1 || !strings.Contains(reasons[0], "canary-lan") {
		t.Errorf("mint audit reasons = %q, want one naming canary-lan", reasons)
	}
}

// A canary with no lure identity can be given it and the network together;
// the --ip comes from the address given with them.
func TestUpgradeCommandNetworkWithTheLureIdentityFlags(t *testing.T) {
	id := preLureCanary(t)
	out, err := upgradeScript(t, id, "--hostname", "office-nas", "--address", "192.0.2.30", "--network", "canary-lan")
	if err != nil {
		t.Fatalf("upgrade-command: %v", err)
	}
	if want := holderUpgradeStart(netLineV4); !strings.Contains(out, want) {
		t.Errorf("holder lacks the network line\nwant it to contain:\n%s\ngot:\n%s", want, out)
	}
	if got := agentNetwork(t, id); got.String != "canary-lan" {
		t.Errorf("agents.lure_network = %v, want canary-lan", got)
	}
}

// Everything the enrol check refuses, upgrade-command refuses too, before a
// token is minted or anything is recorded.
func TestUpgradeCommandRefusesABadNetworkName(t *testing.T) {
	for name, value := range map[string]string{
		"empty":            "",
		"space":            "a b",
		"quote":            `a"b`,
		"dollar":           "a$b",
		"backtick":         "a`b",
		"semicolon":        "a;b",
		"colon":            "a:b",
		"slash":            "a/b",
		"leading dash":     "-lan",
		"64 characters":    "a" + strings.Repeat("b", 63),
		"reserved bridge":  "bridge",
		"reserved host":    "host",
		"reserved none":    "none",
		"reserved default": "default",
	} {
		t.Run(name, func(t *testing.T) {
			id := networkCanary(t, "192.0.2.30", "--network", "keep-lan")
			out, err := upgradeScript(t, id, "--network", value)
			wantNetworkRefusal(t, err, out)
			if got := agentNetwork(t, id); got.String != "keep-lan" {
				t.Errorf("agents.lure_network = %v after a refusal, want keep-lan untouched", got)
			}
			if n := upgradeTokenCount(t); n != 0 {
				t.Errorf("%d upgrade tokens minted for a refused name, want 0", n)
			}
			if r := auditReasons(t, "canary.upgrade_token_minted"); len(r) != 0 {
				t.Errorf("mint audit rows after a refusal: %q", r)
			}
		})
	}
}

func TestUpgradeCommandAcceptsA63CharacterNetworkName(t *testing.T) {
	id := networkCanary(t, "192.0.2.30")
	name := "a" + strings.Repeat("b", 62)
	if _, err := upgradeScript(t, id, "--network", name); err != nil {
		t.Fatalf("upgrade-command --network <63 chars>: %v", err)
	}
	if got := agentNetwork(t, id); got.String != name {
		t.Errorf("agents.lure_network = %v, want the 63-character name", got)
	}
}

// The stored address was accepted at enrolment because no network was given;
// a network cannot now be recorded beside it.
func TestUpgradeCommandNetworkRefusesAStoredZonedOrMappedAddress(t *testing.T) {
	for _, address := range []string{"2001:db8::1%eth0", "::ffff:192.0.2.30"} {
		t.Run(address, func(t *testing.T) {
			id := networkCanary(t, "192.0.2.30")
			setAgentColumn(t, id, "lure_address", address)
			out, err := upgradeScript(t, id, "--network", "canary-lan")
			wantNetworkRefusal(t, err, out)
			if got := agentNetwork(t, id); got.Valid {
				t.Errorf("agents.lure_network = %v after a refusal, want NULL", got)
			}
			if n := upgradeTokenCount(t); n != 0 {
				t.Errorf("%d upgrade tokens minted, want 0", n)
			}
		})
	}
}

func TestUpgradeCommandNetworkIsForHoneypotsOnly(t *testing.T) {
	id := networkCanary(t, "192.0.2.30")
	setAgentColumn(t, id, "kind", "scanner")
	out, err := upgradeScript(t, id, "--network", "canary-lan")
	wantNetworkRefusal(t, err, out)
	if got := agentNetwork(t, id); got.Valid {
		t.Errorf("agents.lure_network = %v after a refusal, want NULL", got)
	}
	if n := upgradeTokenCount(t); n != 0 {
		t.Errorf("%d upgrade tokens minted, want 0", n)
	}
}

// A value already in the database that fails the name rule (a row written by
// hand, or by a bug) is never printed into a command someone will paste.
func TestUpgradeCommandNeverPrintsAStoredNetworkThatFailsTheRule(t *testing.T) {
	for name, value := range map[string]string{
		"shell":            "lan; touch /tmp/x",
		"command subst":    "lan$(id)",
		"leading dash":     "-lan",
		"64 characters":    "a" + strings.Repeat("b", 63),
		"reserved bridge":  "bridge",
		"reserved default": "default",
	} {
		t.Run(name, func(t *testing.T) {
			id := networkCanary(t, "192.0.2.30")
			setAgentColumn(t, id, "lure_network", value)
			out, err := upgradeScript(t, id)
			if strings.Contains(out, value) {
				t.Errorf("the stored value was printed:\n%s", out)
			}
			if err == nil {
				t.Errorf("an upgrade for a canary whose stored network is unusable printed a script that would lose its address:\n%s", out)
			}
			if n := upgradeTokenCount(t); n != 0 {
				t.Errorf("%d upgrade tokens minted, want 0", n)
			}
		})
	}
}
