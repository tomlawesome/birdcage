package runcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
)

// #334: the holder's `docker run` gains one line after its first,
// `  --network <name> --ip <address> \` (`--ip6` for an IPv6 address), when
// HolderConfig.Network is set. Names chosen for the builder:
// HolderConfig.Network and .Address; UpgradeInput.HolderNetwork and
// .HolderAddress (the holder line of an upgrade script).

const holderFirst = `docker run -d --name holder --restart unless-stopped \`

func holderWith(t *testing.T, cfg HolderConfig) string {
	t.Helper()
	var out bytes.Buffer
	if err := WriteHolderRun(&out, cfg); err != nil {
		t.Fatalf("WriteHolderRun: %v", err)
	}
	return out.String()
}

func TestWriteHolderRunPrintsTheNetworkLine(t *testing.T) {
	for _, tc := range []struct {
		name    string
		smb     bool
		address string
		line    string
	}{
		{"ipv4 with the lure", true, "192.0.2.30", `  --network canary-lan --ip 192.0.2.30 \`},
		{"ipv4 without the lure", false, "192.0.2.30", `  --network canary-lan --ip 192.0.2.30 \`},
		{"ipv6 with the lure", true, "2001:db8::30", `  --network canary-lan --ip6 2001:db8::30 \`},
		{"ipv6 without the lure", false, "2001:db8::30", `  --network canary-lan --ip6 2001:db8::30 \`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := holderWith(t, HolderConfig{Image: "holder:latest", SMBLure: tc.smb})
			got := holderWith(t, HolderConfig{Image: "holder:latest", SMBLure: tc.smb, Network: "canary-lan", Address: tc.address})
			want := strings.Replace(base, holderFirst+"\n", holderFirst+"\n"+tc.line+"\n", 1)
			if got != want {
				t.Errorf("holder with a network\nwant:\n%s\ngot:\n%s", want, got)
			}
			if !strings.Contains(got, holderFirst+"\n"+tc.line+"\n  --read-only \\\n") {
				t.Errorf("the network line is not directly after the first line and before --read-only:\n%s", got)
			}
		})
	}
}

// No network: byte-for-byte the output the printed-run fixtures hold.
func TestWriteHolderRunWithNoNetworkIsUnchanged(t *testing.T) {
	want := "docker run -d --name holder --restart unless-stopped \\\n" +
		"  --read-only \\\n" +
		"  --cap-drop ALL \\\n" +
		"  --security-opt no-new-privileges \\\n" +
		"  --pids-limit 16 \\\n" +
		"  --memory 32m \\\n" +
		"  holder:latest\n"
	if got := holderWith(t, HolderConfig{Image: "holder:latest"}); got != want {
		t.Errorf("holder without the lure\nwant:\n%s\ngot:\n%s", want, got)
	}
	// An address alone, with no network, prints no --ip.
	if got := holderWith(t, HolderConfig{Image: "holder:latest", Address: "192.0.2.30"}); got != want {
		t.Errorf("an address with no network changed the holder\nwant:\n%s\ngot:\n%s", want, got)
	}
}

// The agent and OpenCanary lines keep joining the holder whatever the
// holder's own network is.
func TestAgentAndOpenCanaryLinesDoNotChangeWithTheHolderNetwork(t *testing.T) {
	for _, in := range []UpgradeInput{honeypotInput(true), honeypotInput(false)} {
		var plain, withNet strings.Builder
		if err := Upgrade(&plain, in); err != nil {
			t.Fatalf("Upgrade: %v", err)
		}
		in.HolderNetwork, in.HolderAddress = "canary-lan", "192.0.2.30"
		if err := Upgrade(&withNet, in); err != nil {
			t.Fatalf("Upgrade with a network: %v", err)
		}
		if n := strings.Count(withNet.String(), "--network container:holder"); n != strings.Count(plain.String(), "--network container:holder") {
			t.Errorf("containers joining the holder: %d, was %d", n, strings.Count(plain.String(), "--network container:holder"))
		}
	}
}

func honeypotInput(lure bool) UpgradeInput {
	in := UpgradeInput{
		Kind:            agentkind.Honeypot,
		UpgradeToken:    testUpgradeToken,
		AdvertiseHost:   "canary.example.com",
		EnrolPort:       "8444",
		Pin:             "sha256/abc123",
		AgentImage:      "mockingbird:latest",
		HolderImage:     "holder:latest",
		OpenCanaryImage: "opencanary:latest",
		SMBLureImage:    "smb-lure:latest",
		SMBLure:         boolPtr(lure),
	}
	if lure {
		in.SMBWorkgroup = "WORKGROUP"
		in.SMBShares = []string{"public", "backup", "scans"}
	}
	return in
}

// The upgrade script's holder line carries the network and nothing else in
// the script moves but the pre-check block (#334, pre-check decision).
func TestUpgradeHolderLineCarriesTheNetwork(t *testing.T) {
	for _, tc := range []struct {
		name    string
		lure    bool
		address string
		line    string
	}{
		{"ipv4 with the lure", true, "192.0.2.30", `  --network canary-lan --ip 192.0.2.30 \`},
		{"ipv4 without the lure", false, "192.0.2.30", `  --network canary-lan --ip 192.0.2.30 \`},
		{"ipv6 with the lure", true, "2001:db8::30", `  --network canary-lan --ip6 2001:db8::30 \`},
		{"ipv6 without the lure", false, "2001:db8::30", `  --network canary-lan --ip6 2001:db8::30 \`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := honeypotInput(tc.lure)
			var base, got strings.Builder
			if err := Upgrade(&base, in); err != nil {
				t.Fatalf("Upgrade: %v", err)
			}
			in.HolderNetwork, in.HolderAddress = "canary-lan", tc.address
			if err := Upgrade(&got, in); err != nil {
				t.Fatalf("Upgrade with a network: %v", err)
			}
			if n := strings.Count(base.String(), holderFirst+"\n"); n != 1 {
				t.Fatalf("the script has %d holder run lines, want 1", n)
			}
			want := strings.Replace(base.String(), holderFirst+"\n", holderFirst+"\n"+tc.line+"\n", 1)
			// #334 pre-check decision: the network also brings the check block.
			want = withPrecheck(t, want, precheckBlock("canary-lan", tc.address, "holder:latest"))
			if got.String() != want {
				t.Errorf("upgrade script with a network\nwant:\n%s\ngot:\n%s", want, got.String())
			}
		})
	}
}

// No network given: the script is the one the existing upgrade tests pin.
func TestUpgradeWithNoNetworkPrintsNoIPFlag(t *testing.T) {
	var out strings.Builder
	if err := Upgrade(&out, honeypotInput(true)); err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if strings.Contains(out.String(), "--ip") || strings.Contains(out.String(), "--network canary") {
		t.Errorf("script carries a network with none given:\n%s", out.String())
	}
}

// docs/enrolment.md's example of the holder with its own address is the
// printer's output for the same inputs, line for line.
func TestHolderNetworkExampleMatchesTheDocs(t *testing.T) {
	out := holderWith(t, HolderConfig{Image: "holder:latest", Network: "canary-lan", Address: "192.0.2.30"})
	body, err := readDoc("enrolment.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if !strings.Contains(body, line) {
			t.Errorf("docs/enrolment.md does not contain this line of the printed holder:\n\t%s", line)
		}
	}
	if !strings.Contains(body, holderFirst+"\n  --network canary-lan --ip 192.0.2.30 \\\n  --read-only \\\n") {
		t.Errorf("docs/enrolment.md has no holder block with the network line directly after the first line")
	}
}

func readDoc(name string) (string, error) {
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", name))
	return string(b), err
}
