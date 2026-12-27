package runcmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
)

// #334, "Pre-check decision" (design-334.md): with a recorded network the
// honeypot upgrade script checks the network, and that Docker accepts the
// address on it, before it removes anything. These tests are written from
// that text. Acceptance checks 1 to 3, 5 and 6 are here; 7 is below.

const precheckMarker = "step='remove the old containers'\n"

// precheckBlock is the 13 lines of the decision, written out in full, for a
// recorded network, address and (escaped) holder image.
func precheckBlock(name, address, image string) string {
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
		"  " + image + " >/dev/null; then",
		`  echo "birdcage upgrade: Docker will not put a container at ` + address + ` on the network ` + name + ` (its reason is on the line above), so nothing has been removed. If the canary has moved to a different subnet, revoke it and enrol it again with its new address: see 'Enrolling again on the same host' in docs/enrolment.md." >&2`,
		"  exit 1",
		"fi",
		"docker rm holder-precheck >/dev/null",
	}, "\n") + "\n"
}

// withPrecheck is a script printed with no network, with the block and its one
// blank line inserted just before the removal step.
func withPrecheck(t *testing.T, script, block string) string {
	t.Helper()
	if n := strings.Count(script, precheckMarker); n != 1 {
		t.Fatalf("the script has %d removal steps, want 1", n)
	}
	return strings.Replace(script, precheckMarker, block+"\n"+precheckMarker, 1)
}

type precheckVariant struct {
	name    string
	lure    *bool
	address string
	line    string
}

func precheckVariants() []precheckVariant {
	const v4 = `  --network canary-lan --ip 192.0.2.30 \`
	const v6 = `  --network canary-lan --ip6 2001:db8::30 \`
	var out []precheckVariant
	for _, l := range []struct {
		n string
		p *bool
	}{{"lure on", boolPtr(true)}, {"lure off", boolPtr(false)}, {"lure unknown", nil}} {
		out = append(out,
			precheckVariant{"ipv4 " + l.n, l.p, "192.0.2.30", v4},
			precheckVariant{"ipv6 " + l.n, l.p, "2001:db8::30", v6})
	}
	return out
}

func precheckInput(lure *bool) UpgradeInput {
	in := honeypotInput(true)
	in.SMBLure = lure
	if lure == nil || !*lure {
		in.SMBWorkgroup, in.SMBShares = "", nil
	}
	return in
}

func upgradeScriptFor(t *testing.T, in UpgradeInput) string {
	t.Helper()
	var out strings.Builder
	if err := Upgrade(&out, in); err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	return out.String()
}

// uncommented is script without its comment lines.
func uncommented(script string) string {
	var kept []string
	for _, line := range strings.Split(script, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "#") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// Checks 2 and 3: the block appears exactly, once, with the values filled in,
// directly before the removal step with one blank line after it, and so after
// every pull and the lure check, before every removal and the token step.
func TestUpgradePrecheckBlockIsPrintedWhereTheDecisionSays(t *testing.T) {
	for _, tc := range precheckVariants() {
		t.Run(tc.name, func(t *testing.T) {
			in := precheckInput(tc.lure)
			base := upgradeScriptFor(t, in)
			in.HolderNetwork, in.HolderAddress = "canary-lan", tc.address
			got := upgradeScriptFor(t, in)

			plainHolder := strings.Replace(base, holderFirst+"\n", holderFirst+"\n"+tc.line+"\n", 1)
			want := withPrecheck(t, plainHolder, precheckBlock("canary-lan", tc.address, "holder:latest"))
			if got != want {
				t.Errorf("upgrade script with a network\nwant:\n%s\ngot:\n%s", want, got)
			}
			if n := strings.Count(got, "step='check the holder network'"); n != 1 {
				t.Errorf("%d check steps, want 1", n)
			}
			// Line 8 is the holder's own network line: once there, once here.
			if n := strings.Count(got, tc.line+"\n"); n != 2 {
				t.Errorf("the network line appears %d times, want 2 (holder and check):\n%s", n, got)
			}

			// Commented lines, such as the legacy lure's at the end, never run.
			got = uncommented(got)
			lastPull := strings.LastIndex(got, "docker pull ")
			lureFi := strings.Index(got, "\nfi\n") // only the legacy lure check has one before the block
			check := strings.Index(got, "step='check the holder network'")
			if check < lastPull {
				t.Errorf("the check comes before the last docker pull")
			}
			if tc.lure == nil && check < lureFi {
				t.Errorf("the check comes before the lure check's fi")
			}
			assertOrder(t, got, "docker pull", "step='check the holder network'", "docker rm -f opencanary",
				"docker rm -f mockingbird", "docker rm -f holder || true", "upgrade-token || true")
			if tc.lure != nil && *tc.lure {
				assertOrder(t, got, "step='check the holder network'", "docker rm -f smb-lure", "docker rm -f opencanary")
			}
			if i := strings.Index(got, "docker rm -f "); i < check {
				// the pre-check's own `docker rm -f holder-precheck` is after step=...
				t.Errorf("a docker rm -f precedes the check")
			}
		})
	}
}

// Check 1: no network recorded, no check lines, for every honeypot variant
// and for a scanner; a scanner never gets them, recorded network or not. (The
// existing golden tests pin the same bytes.)
func TestUpgradeWithNoNetworkHasNoPrecheck(t *testing.T) {
	scripts := map[string]string{}
	for _, tc := range []struct {
		name string
		lure *bool
	}{{"lure on", boolPtr(true)}, {"lure off", boolPtr(false)}, {"lure unknown", nil}} {
		scripts["honeypot "+tc.name] = upgradeScriptFor(t, precheckInput(tc.lure))
	}
	scanner := UpgradeInput{Kind: agentkind.Scanner, UpgradeToken: testUpgradeToken, AgentImage: "nightjar:latest"}
	scripts["scanner"] = upgradeScriptFor(t, scanner)
	scanner.HolderNetwork, scanner.HolderAddress = "canary-lan", "192.0.2.30"
	scripts["scanner with a network given"] = upgradeScriptFor(t, scanner)
	for name, s := range scripts {
		for _, banned := range []string{"holder-precheck", "network inspect", "check the holder network"} {
			if strings.Contains(s, banned) {
				t.Errorf("%s: script contains %q:\n%s", name, banned, s)
			}
		}
	}
}

// Check 6: every variant still parses.
func TestUpgradePrecheckScriptsParse(t *testing.T) {
	var shells []string
	for _, sh := range []string{"sh", "dash"} {
		if p, err := exec.LookPath(sh); err == nil {
			shells = append(shells, p)
		}
	}
	if len(shells) == 0 {
		t.Skip("no POSIX shell on PATH")
	}
	for _, tc := range precheckVariants() {
		in := precheckInput(tc.lure)
		in.HolderNetwork, in.HolderAddress = "canary-lan", tc.address
		script := upgradeScriptFor(t, in)
		if !strings.Contains(script, "holder-precheck") {
			t.Errorf("%s: the script has no pre-check to parse", tc.name)
		}
		for _, shell := range shells {
			cmd := exec.Command(shell, "-n")
			cmd.Stdin = strings.NewReader(script)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s: %s -n: %v\n%s", tc.name, filepath.Base(shell), err, out)
			}
		}
	}
}

// fakeDockerPrecheck logs every call to $LOG and answers from the
// environment: INSPECT_FAIL fails `network inspect`, CREATE_FAIL fails
// `create` (printing a reason on stderr), RM_PRECHECK_FAIL fails
// `rm -f holder-precheck`. It never waits and never touches a daemon.
const fakeDockerPrecheck = `#!/bin/sh
printf 'args:%s\n' "$*" >> "$LOG"
case "$*" in
  *"--rm -i"*) printf 'stdin:%s\n' "$(cat)" >> "$LOG" ;;
  "network inspect "*)
    if [ -n "$INSPECT_FAIL" ]; then echo "Error: network not found" >&2; exit 1; fi ;;
  "create "*)
    if [ -n "$CREATE_FAIL" ]; then echo "Error: invalid address" >&2; exit 1; fi
    echo fake-container-id ;;
  "rm -f holder-precheck")
    if [ -n "$RM_PRECHECK_FAIL" ]; then exit 1; fi ;;
esac
exit 0
`

func runPrechecked(t *testing.T, shell, script string, env ...string) (output string, calls []string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDockerPrecheck), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "log")
	cmd := exec.Command(shell)
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = append([]string{"PATH=" + dir + ":/usr/bin:/bin", "LOG=" + logPath}, env...)
	out, _ := cmd.CombinedOutput()
	b, _ := os.ReadFile(logPath)
	return string(out), strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func hasCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func indexOfCall(calls []string, want string) int {
	for i, c := range calls {
		if c == want {
			return i
		}
	}
	return -1
}

func assertNothingRemoved(t *testing.T, output string, calls []string) {
	t.Helper()
	for _, c := range []string{"args:rm -f holder", "args:rm -f mockingbird", "args:rm -f opencanary", "args:rm -f smb-lure"} {
		if hasCall(calls, c) {
			t.Errorf("%q was called although the check failed:\n%s", c, strings.Join(calls, "\n"))
		}
	}
	for _, c := range calls {
		if strings.Contains(c, "upgrade-token") || strings.HasPrefix(c, "args:run") {
			t.Errorf("a later step ran: %q", c)
		}
	}
	if strings.Contains(output, "birdcage upgrade: done") {
		t.Errorf("the script ran to completion:\n%s", output)
	}
	if !strings.Contains(output, "birdcage upgrade stopped at: check the holder network") {
		t.Errorf("the trap did not name the check:\n%s", output)
	}
}

func precheckShells(t *testing.T) []string {
	t.Helper()
	var shells []string
	for _, sh := range []string{"sh", "dash"} {
		if p, err := exec.LookPath(sh); err == nil {
			shells = append(shells, p)
		}
	}
	if len(shells) == 0 {
		t.Skip("no POSIX shell on PATH")
	}
	return shells
}

// Check 5, run under sh with a fake docker on PATH.
func TestUpgradePrecheckRunsUnderASh(t *testing.T) {
	for _, tc := range precheckVariants() {
		in := precheckInput(tc.lure)
		in.HolderNetwork, in.HolderAddress = "canary-lan", tc.address
		script := upgradeScriptFor(t, in)
		createCall := "args:create --name holder-precheck --network canary-lan --ip " + tc.address + " holder:latest"
		if strings.Contains(tc.address, ":") {
			createCall = strings.Replace(createCall, "--ip ", "--ip6 ", 1)
		}
		for _, shell := range precheckShells(t) {
			t.Run(tc.name+"/"+filepath.Base(shell), func(t *testing.T) {
				// (a) the network is missing.
				output, calls := runPrechecked(t, shell, script, "INSPECT_FAIL=1")
				assertNothingRemoved(t, output, calls)
				if want := "birdcage upgrade: this host has no Docker network named canary-lan, so nothing has been removed."; !strings.Contains(output, want) {
					t.Errorf("(a) first message missing:\n%s", output)
				}
				if !strings.Contains(output, "'agent upgrade-command <agent-id> --network <name>'") {
					t.Errorf("(a) the message lost its literal placeholders:\n%s", output)
				}
				if hasCall(calls, "args:network inspect canary-lan") == false {
					t.Errorf("(a) the network was never inspected:\n%s", strings.Join(calls, "\n"))
				}
				for _, c := range calls {
					if strings.HasPrefix(c, "args:create") {
						t.Errorf("(a) docker create ran after a failed inspect: %q", c)
					}
				}

				// (b) the network exists, Docker refuses the address.
				output, calls = runPrechecked(t, shell, script, "CREATE_FAIL=1")
				assertNothingRemoved(t, output, calls)
				if want := "birdcage upgrade: Docker will not put a container at " + tc.address + " on the network canary-lan"; !strings.Contains(output, want) {
					t.Errorf("(b) second message missing %q:\n%s", want, output)
				}
				if !strings.Contains(output, "Error: invalid address") {
					t.Errorf("(b) Docker's own error was hidden:\n%s", output)
				}
				if !hasCall(calls, createCall) {
					t.Errorf("(b) create was not called as %q:\n%s", createCall, strings.Join(calls, "\n"))
				}
				if hasCall(calls, "args:rm holder-precheck") {
					t.Errorf("(b) a container that was never created was removed")
				}

				// (c) both pass.
				output, calls = runPrechecked(t, shell, script)
				if !strings.Contains(output, "birdcage upgrade: done") {
					t.Fatalf("(c) the script did not finish:\n%s\n%s", output, strings.Join(calls, "\n"))
				}
				if strings.Contains(output, "fake-container-id") {
					t.Errorf("(c) create's stdout reached the operator:\n%s", output)
				}
				i := indexOfCall(calls, "args:network inspect canary-lan")
				j := indexOfCall(calls, createCall)
				k := indexOfCall(calls, "args:rm holder-precheck")
				l := indexOfCall(calls, "args:rm -f smb-lure")
				if tc.lure == nil || !*tc.lure {
					l = indexOfCall(calls, "args:rm -f opencanary")
				}
				if i < 0 || j < i || k < j || l < k {
					t.Errorf("(c) calls out of order (inspect %d, create %d, rm %d, first removal %d):\n%s", i, j, k, l, strings.Join(calls, "\n"))
				}
				if !hasCall(calls, "args:rm -f holder") {
					t.Errorf("(c) the holder was never removed:\n%s", strings.Join(calls, "\n"))
				}

				// (d) a failing `rm -f holder-precheck` does not stop it.
				output, calls = runPrechecked(t, shell, script, "RM_PRECHECK_FAIL=1")
				if !strings.Contains(output, "birdcage upgrade: done") || !hasCall(calls, "args:rm -f holder-precheck") || !hasCall(calls, createCall) {
					t.Errorf("(d) a failing rm -f holder-precheck stopped the upgrade:\n%s\n%s", output, strings.Join(calls, "\n"))
				}
			})
		}
	}
}

// Check 7, the part of it that is the runcmd package's: docs/enrolment.md.
func TestEnrolmentDocsDescribeThePrecheck(t *testing.T) {
	body, err := readDoc("enrolment.md")
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(body), " ")
	if strings.Contains(flat, "or moved to another network since") {
		t.Errorf("docs/enrolment.md still offers `--network` to a canary moved to another network")
	}
	for _, phrase := range []string{
		"revoke it and enrol it again",
		"an upgrade never changes a canary's address",
		"checks that the network exists on this host",
		"nothing removed",
		"older than 25",
	} {
		if !strings.Contains(strings.ToLower(flat), strings.ToLower(phrase)) {
			t.Errorf("docs/enrolment.md lacks the phrase %q", phrase)
		}
	}
}
