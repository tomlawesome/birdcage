package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/runcmd"
)

// #334: the upgrade script the API builds (UpgradeInputFor, then
// runcmd.Upgrade) prints the network stored in agents.lure_network on the
// holder's line, with the address stored in lure_address. The column name is
// the contract; no Go name beyond the existing ones is used here.

const holderStart = `docker run -d --name holder --restart unless-stopped \`

func networkFixtureScript(t *testing.T, network, address string) (string, error) {
	t.Helper()
	database := openTempDB(t)
	id, _ := upgradeFixture(t, database, "1.0.0+aaaaaaaa", time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if _, err := database.ExecContext(ctx, `UPDATE agents SET lure_hostname = ?, lure_address = ? WHERE id = ?`, "office-nas", address, id); err != nil {
		t.Fatalf("set the lure identity: %v", err)
	}
	if network != "" {
		if _, err := database.ExecContext(ctx, `UPDATE agents SET lure_network = ? WHERE id = ?`, network, id); err != nil {
			t.Fatalf("set lure_network: %v", err)
		}
	}
	in, err := UpgradeInputFor(ctx, database, testUpgradeConfig(), id)
	if err != nil {
		return "", err
	}
	in.UpgradeToken = testToken
	var out strings.Builder
	err = runcmd.Upgrade(&out, in)
	return out.String(), err
}

func TestUpgradeInputForPrintsTheStoredNetwork(t *testing.T) {
	for name, tc := range map[string]struct{ address, line string }{
		"ipv4": {"192.0.2.30", "  --network canary-lan --ip 192.0.2.30 \\"},
		"ipv6": {"2001:db8::30", "  --network canary-lan --ip6 2001:db8::30 \\"},
	} {
		t.Run(name, func(t *testing.T) {
			script, err := networkFixtureScript(t, "canary-lan", tc.address)
			if err != nil {
				t.Fatalf("script: %v", err)
			}
			if want := holderStart + "\n" + tc.line + "\n  --read-only \\\n"; !strings.Contains(script, want) {
				t.Errorf("holder line lacks the stored network\nwant it to contain:\n%s\ngot:\n%s", want, script)
			}
		})
	}
}

func TestUpgradeInputForWithNoStoredNetworkPrintsAsBefore(t *testing.T) {
	script, err := networkFixtureScript(t, "", "192.0.2.30")
	if err != nil {
		t.Fatalf("script: %v", err)
	}
	if want := holderStart + "\n  --read-only \\\n"; !strings.Contains(script, want) {
		t.Errorf("holder line changed\nwant it to contain:\n%s\ngot:\n%s", want, script)
	}
	if strings.Contains(script, "--ip") {
		t.Errorf("script carries --ip with no network stored:\n%s", script)
	}
}

// A stored value that fails the name rule is never printed into the script.
func TestUpgradeInputForNeverPrintsAStoredNetworkThatFailsTheRule(t *testing.T) {
	for name, value := range map[string]string{
		"shell":           "lan; touch /tmp/x",
		"leading dash":    "-lan",
		"64 characters":   "a" + strings.Repeat("b", 63),
		"reserved bridge": "bridge",
		"reserved host":   "host",
	} {
		t.Run(name, func(t *testing.T) {
			script, err := networkFixtureScript(t, value, "192.0.2.30")
			if strings.Contains(script, value) {
				t.Errorf("the stored value was printed:\n%s", script)
			}
			if err == nil {
				t.Errorf("a script that drops the canary's address was built without an error:\n%s", script)
			}
		})
	}
}
