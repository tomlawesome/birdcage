package main

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"testing"
)

// #334: `birdcage agent enrol --network <name>` prints the holder's
// `docker run` with `--network <name> --ip <address>` (`--ip6` for an IPv6
// address); the name is stored beside lure_address (column lure_network, on
// enrolment_sessions and agents) and `agent upgrade-command` prints it again;
// `agent upgrade-command --network <name>` records or replaces it.
//
// Names chosen for the builder: flag --network on both commands; column
// lure_network; store.CanaryUpgradeFacts.LureNetwork (see
// internal/store/lure_network_test.go); runcmd.HolderConfig.Network/Address
// and runcmd.UpgradeInput.HolderNetwork/HolderAddress.

const (
	holderFirstLine = `docker run -d --name holder --restart unless-stopped \`
	netLineV4       = `  --network canary-lan --ip 192.0.2.30 \`
	netLineV6       = `  --network canary-lan --ip6 2001:db8::30 \`
)

// holderBlock is the holder's printed commands, written out in full so a
// change to the default output cannot hide behind the printer under test.
func holderBlock(smb bool, netLine string) string {
	var b strings.Builder
	if smb {
		b.WriteString("docker volume create --driver local \\\n" +
			"  --opt type=tmpfs --opt device=tmpfs --opt o=size=16m,mode=0755 \\\n" +
			"  smb-audit\n\n")
	}
	b.WriteString(holderFirstLine + "\n")
	if netLine != "" {
		b.WriteString(netLine + "\n")
	}
	b.WriteString("  --read-only \\\n" +
		"  --cap-drop ALL \\\n" +
		"  --security-opt no-new-privileges \\\n" +
		"  --pids-limit 16 \\\n" +
		"  --memory 32m \\\n")
	if smb {
		b.WriteString("  -v smb-audit:/audit:ro \\\n")
	}
	b.WriteString("  " + holderImage() + "\n")
	return b.String()
}

func netEnrolArgs(address string, extra ...string) []string {
	return append([]string{"--name", "box-1", "--lane", "front-door", "--address", address}, extra...)
}

func enrolOutput(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return captureStdout(t, func() error { return runCanaryEnrol(args) })
}

func enrolCounts(t *testing.T) (sessions, mintAudits int) {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	if err := database.QueryRow(`SELECT COUNT(*) FROM enrolment_sessions`).Scan(&sessions); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if err := database.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'enrolment.session_minted'`).Scan(&mintAudits); err != nil {
		t.Fatalf("count mint audits: %v", err)
	}
	return sessions, mintAudits
}

func sessionNetworks(t *testing.T) []sql.NullString {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	rows, err := database.QueryContext(context.Background(), `SELECT lure_network FROM enrolment_sessions ORDER BY created_at`)
	if err != nil {
		t.Fatalf("select lure_network: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []sql.NullString
	for rows.Next() {
		var n sql.NullString
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, n)
	}
	return out
}

func auditReasons(t *testing.T, action string) []string {
	t.Helper()
	database, err := openCanaryDB()
	if err != nil {
		t.Fatalf("openCanaryDB: %v", err)
	}
	defer closeCanaryDB(database)
	rows, err := database.QueryContext(context.Background(), `SELECT reason FROM audit_log WHERE action = ? ORDER BY id`, action)
	if err != nil {
		t.Fatalf("select audit: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// wantNetworkRefusal: the command was refused by the --network check itself,
// not by a flag the command does not know.
func wantNetworkRefusal(t *testing.T, err error, out string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error; output:\n%s", out)
	}
	if strings.Contains(err.Error(), "not defined") || !strings.Contains(err.Error(), "--network") {
		t.Errorf("error = %q, want a refusal that names --network", err)
	}
	if strings.Contains(out, "docker run") {
		t.Errorf("a refused command printed a docker run:\n%s", out)
	}
}

var enrolVolatile = regexp.MustCompile(`MOCKINGBIRD_(DEPLOY_TOKEN|CA_PIN)=\S+|token valid for 5 minutes \(until [^)]*\)`)

func normaliseEnrol(s string) string { return enrolVolatile.ReplaceAllString(s, "<x>") }

// Without --network every printed block is exactly what it was.
func TestEnrolWithoutNetworkPrintsTheHolderAsBefore(t *testing.T) {
	for _, tc := range []struct {
		name    string
		address string
		flags   []string
		smb     bool
	}{
		{"ipv4 with the lure", "192.0.2.30", nil, true},
		{"ipv4 without the lure", "192.0.2.30", []string{"--lure", "smb=off"}, false},
		{"ipv6 with the lure", "2001:db8::30", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			personaEnrolEnv(t)
			out, err := enrolOutput(t, netEnrolArgs(tc.address, tc.flags...)...)
			if err != nil {
				t.Fatalf("runCanaryEnrol: %v", err)
			}
			if want := holderBlock(tc.smb, ""); !strings.HasPrefix(out, want+"\n") {
				t.Errorf("the holder block changed\nwant prefix:\n%s\ngot:\n%s", want, out)
			}
			if strings.Contains(out, "--ip") {
				t.Errorf("output carries --ip without --network:\n%s", out)
			}
			if got := sessionNetworks(t); len(got) != 1 || got[0].Valid {
				t.Errorf("stored lure_network = %v, want one NULL", got)
			}
			// Only the --network flag may reach the audit text.
			if r := auditReasons(t, "enrolment.session_minted"); len(r) != 1 || r[0] != "minted via CLI" {
				t.Errorf("enrol audit reasons = %q, want [minted via CLI] unchanged", r)
			}
		})
	}
}

// With --network the holder gains exactly one line after its first, for IPv4
// and IPv6, with and without the lure; no other line anywhere changes.
func TestEnrolNetworkAddsOneHolderLine(t *testing.T) {
	for _, tc := range []struct {
		name    string
		address string
		flags   []string
		smb     bool
		line    string
	}{
		{"ipv4 with the lure", "192.0.2.30", nil, true, netLineV4},
		{"ipv4 without the lure", "192.0.2.30", []string{"--lure", "smb=off"}, false, netLineV4},
		{"ipv6 with the lure", "2001:db8::30", nil, true, netLineV6},
		{"ipv6 without the lure", "2001:db8::30", []string{"--lure", "smb=off"}, false, netLineV6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			personaEnrolEnv(t)
			plain, err := enrolOutput(t, netEnrolArgs(tc.address, tc.flags...)...)
			if err != nil {
				t.Fatalf("runCanaryEnrol without --network: %v", err)
			}
			personaEnrolEnv(t)
			withNet, err := enrolOutput(t, netEnrolArgs(tc.address, append([]string{"--network", "canary-lan"}, tc.flags...)...)...)
			if err != nil {
				t.Fatalf("runCanaryEnrol --network: %v", err)
			}
			if want := holderBlock(tc.smb, tc.line); !strings.HasPrefix(withNet, want+"\n") {
				t.Errorf("holder block\nwant prefix:\n%s\ngot:\n%s", want, withNet)
			}
			want := strings.Replace(normaliseEnrol(plain), holderFirstLine+"\n", holderFirstLine+"\n"+tc.line+"\n", 1)
			if got := normaliseEnrol(withNet); got != want {
				t.Errorf("--network changed more than the holder's one line\nwant:\n%s\ngot:\n%s", want, got)
			}
			// The other containers keep joining the holder.
			if n := strings.Count(withNet, "--network container:holder"); n != 3-boolToInt(!tc.smb) {
				t.Errorf("%d containers join the holder, want %d", n, 3-boolToInt(!tc.smb))
			}
			if got := sessionNetworks(t); len(got) != 1 || got[0].String != "canary-lan" {
				t.Errorf("stored lure_network = %v, want canary-lan", got)
			}
			if r := auditReasons(t, "enrolment.session_minted"); len(r) != 1 || !strings.Contains(r[0], "canary-lan") {
				t.Errorf("enrol audit reasons = %q, want the entry to name canary-lan", r)
			}
		})
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A name that can reach a shell, or that Docker does not honour --ip on, is
// refused before anything is minted or stored.
func TestEnrolRefusesABadNetworkName(t *testing.T) {
	cases := map[string]string{
		"empty":            "",
		"space":            "a b",
		"leading space":    " lan",
		"double quote":     `a"b`,
		"single quote":     "a'b",
		"dollar":           "a$b",
		"backtick":         "a`b",
		"semicolon":        "a;b",
		"colon":            "a:b",
		"slash":            "a/b",
		"newline":          "a\nb",
		"tab":              "a\tb",
		"leading dash":     "-lan",
		"leading dot":      ".lan",
		"leading under":    "_lan",
		"64 characters":    "a" + strings.Repeat("b", 63),
		"reserved bridge":  "bridge",
		"reserved host":    "host",
		"reserved none":    "none",
		"reserved default": "default",
	}
	for name, value := range cases {
		t.Run(name, func(t *testing.T) {
			personaEnrolEnv(t)
			out, err := enrolOutput(t, netEnrolArgs("192.0.2.30", "--network", value)...)
			wantNetworkRefusal(t, err, out)
			if s, a := enrolCounts(t); s != 0 || a != 0 {
				t.Errorf("%d sessions and %d audit rows written for a refused name, want none", s, a)
			}
		})
	}
	t.Run("reserved names ask for a network you created", func(t *testing.T) {
		personaEnrolEnv(t)
		_, err := enrolOutput(t, netEnrolArgs("192.0.2.30", "--network", "bridge")...)
		if err == nil || !strings.Contains(err.Error(), "created") {
			t.Errorf("error = %v, want it to ask for a network the operator created", err)
		}
	})
}

func TestEnrolAcceptsGoodNetworkNames(t *testing.T) {
	for name, value := range map[string]string{
		"plain":             "canary-lan",
		"mixed":             "Net_1.x-y",
		"leading digit":     "0lan",
		"63 characters":     "a" + strings.Repeat("b", 62),
		"single character":  "n",
		"contains reserved": "bridge2",
	} {
		t.Run(name, func(t *testing.T) {
			personaEnrolEnv(t)
			out, err := enrolOutput(t, netEnrolArgs("192.0.2.30", "--network", value)...)
			if err != nil {
				t.Fatalf("runCanaryEnrol --network %q: %v", value, err)
			}
			if want := "  --network " + value + " --ip 192.0.2.30 \\\n"; !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		})
	}
}

// An address with a zone or an IPv4-mapped one is accepted as before without
// --network, and refused with it: the printed --ip would not be usable.
func TestEnrolNetworkRefusesAZonedOrMappedAddress(t *testing.T) {
	for _, address := range []string{"2001:db8::1%eth0", "::ffff:192.0.2.30"} {
		t.Run(address, func(t *testing.T) {
			personaEnrolEnv(t)
			out, err := enrolOutput(t, netEnrolArgs(address)...)
			if err != nil {
				t.Fatalf("without --network the address was refused (it must stay accepted): %v", err)
			}
			if strings.Contains(out, "--ip") {
				t.Errorf("--ip printed without --network:\n%s", out)
			}

			personaEnrolEnv(t)
			out, err = enrolOutput(t, netEnrolArgs(address, "--network", "canary-lan")...)
			wantNetworkRefusal(t, err, out)
			if s, a := enrolCounts(t); s != 0 || a != 0 {
				t.Errorf("%d sessions and %d audit rows written for a refused address, want none", s, a)
			}
		})
	}
}

func TestEnrolNetworkIsForHoneypotsOnly(t *testing.T) {
	personaEnrolEnv(t)
	out, err := enrolOutput(t, "--name", "scan-1", "--lane", "front-door", "--kind", "scanner", "--network", "canary-lan")
	wantNetworkRefusal(t, err, out)
	if !strings.Contains(err.Error(), "honeypot") {
		t.Errorf("error = %q, want it to say --network is for honeypots", err)
	}
	if s, a := enrolCounts(t); s != 0 || a != 0 {
		t.Errorf("%d sessions and %d audit rows written for a scanner with --network, want none", s, a)
	}
	// And a scanner without it still enrols.
	if _, err := enrolOutput(t, "--name", "scan-1", "--lane", "front-door", "--kind", "scanner"); err != nil {
		t.Errorf("scanner enrol without --network: %v", err)
	}
}
