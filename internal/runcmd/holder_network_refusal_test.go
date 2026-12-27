package runcmd

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
)

// #334: CheckHolderNetwork's refusals, and what the two printers do with
// them and with a failing writer.

func TestCheckHolderNetworkRefusesDockersBuiltInNetworks(t *testing.T) {
	for _, name := range []string{"bridge", "host", "none", "default"} {
		t.Run(name, func(t *testing.T) {
			err := CheckHolderNetwork(name, "192.0.2.30")
			if err == nil {
				t.Fatal("accepted a built-in network")
			}
			if !strings.Contains(err.Error(), "network you created") {
				t.Errorf("error does not say a created network is needed: %v", err)
			}
		})
	}
}

func TestCheckHolderNetworkNameBoundaries(t *testing.T) {
	accepted := []string{
		"a", "7", "canary-lan", "canary_lan", "canary.lan", "A1",
		strings.Repeat("a", 63),
		"a" + strings.Repeat("-", 62),
	}
	for _, name := range accepted {
		if err := CheckHolderNetwork(name, "192.0.2.30"); err != nil {
			t.Errorf("refused %d-char name %q: %v", len(name), name, err)
		}
	}
	refused := map[string]string{
		"empty":         "",
		"64 characters": strings.Repeat("a", 64),
		"leading dash":  "-lan",
		"leading dot":   ".lan",
		"leading under": "_lan",
		"space":         "canary lan",
		"single quote":  "canary'lan",
		"double quote":  `canary"lan`,
		"dollar":        "canary$lan",
		"backtick":      "canary`lan",
		"semicolon":     "canary;lan",
		"newline":       "canary\nlan",
		"trailing nl":   "canary-lan\n",
		"slash":         "canary/lan",
	}
	for label, name := range refused {
		t.Run(label, func(t *testing.T) {
			err := CheckHolderNetwork(name, "192.0.2.30")
			if err == nil {
				t.Fatalf("accepted %q", name)
			}
			if name != "" && strings.Contains(err.Error(), name) {
				t.Errorf("error repeats the name: %v", err)
			}
		})
	}
}

func TestCheckHolderNetworkAddresses(t *testing.T) {
	for _, addr := range []string{"192.0.2.30", "198.51.100.7", "2001:db8::30", "2001:db8:0:0:0:0:0:1"} {
		if err := CheckHolderNetwork("canary-lan", addr); err != nil {
			t.Errorf("refused %q: %v", addr, err)
		}
	}
	for label, addr := range map[string]string{
		"empty":                        "",
		"not an address":               "canary.example.com",
		"cidr":                         "192.0.2.30/24",
		"with a port":                  "192.0.2.30:80",
		"with a zone":                  "2001:db8::1%eth0",
		"documentation v6 with a zone": "2001:db8::30%eth0",
		"ipv4 as ipv6":                 "::ffff:192.0.2.30",
		"command":                      "192.0.2.30; reboot",
	} {
		t.Run(label, func(t *testing.T) {
			err := CheckHolderNetwork("canary-lan", addr)
			if err == nil {
				t.Fatalf("accepted %q", addr)
			}
			if addr != "" && strings.Contains(err.Error(), addr) {
				t.Errorf("error repeats the address: %v", err)
			}
		})
	}
}

func TestCheckHolderNetworkChecksTheNameBeforeTheAddress(t *testing.T) {
	// A bad name with a bad address reports the name, so the operator fixes
	// the one that comes first in the flags.
	errName := CheckHolderNetwork("-x", "192.0.2.30")
	errBoth := CheckHolderNetwork("-x", "nonsense")
	if errName == nil || errBoth == nil || errName.Error() != errBoth.Error() {
		t.Errorf("name refusal %v differs from both-bad refusal %v", errName, errBoth)
	}
}

var refusedHolderNetworks = []struct{ name, network, address string }{
	{"built-in bridge", "bridge", "192.0.2.30"},
	{"bad name", "-lan", "192.0.2.30"},
	{"name of 64 characters", strings.Repeat("a", 64), "192.0.2.30"},
	{"no address", "canary-lan", ""},
	{"address with a zone", "canary-lan", "2001:db8::1%eth0"},
	{"ipv4 written as ipv6", "canary-lan", "::ffff:192.0.2.30"},
}

func TestWriteHolderRunRefusesAnUnacceptableNetworkAndWritesNothing(t *testing.T) {
	for _, tc := range refusedHolderNetworks {
		t.Run(tc.name, func(t *testing.T) {
			want := CheckHolderNetwork(tc.network, tc.address)
			if want == nil {
				t.Fatal("test case is not refused by CheckHolderNetwork")
			}
			var out strings.Builder
			err := WriteHolderRun(&out, HolderConfig{Image: "holder:latest", SMBLure: true, Network: tc.network, Address: tc.address})
			if err == nil || err.Error() != want.Error() {
				t.Fatalf("err = %v, want %v", err, want)
			}
			if out.Len() != 0 {
				t.Errorf("wrote %q before refusing", out.String())
			}
		})
	}
}

func TestUpgradeRefusesAnUnacceptableNetworkAndWritesNothing(t *testing.T) {
	for _, tc := range refusedHolderNetworks {
		t.Run(tc.name, func(t *testing.T) {
			want := CheckHolderNetwork(tc.network, tc.address)
			in := honeypotInput(true)
			in.HolderNetwork, in.HolderAddress = tc.network, tc.address
			var out strings.Builder
			err := Upgrade(&out, in)
			if err == nil || !errors.Is(err, want) && !strings.Contains(err.Error(), want.Error()) {
				t.Fatalf("err = %v, want one carrying %v", err, want)
			}
			if out.Len() != 0 {
				t.Errorf("wrote %q before refusing", out.String())
			}
			if tc.network != "bridge" && strings.Contains(err.Error(), tc.network) { // "bridge" is named by the fixed text
				t.Errorf("error repeats the network: %v", err)
			}
		})
	}
}

// Every write of WriteHolderRun, with and without a network and the lure,
// comes back as the writer's error.
func TestWriteHolderRunReturnsTheWriteError(t *testing.T) {
	for _, smb := range []bool{false, true} {
		for _, network := range []string{"", "canary-lan"} {
			cfg := HolderConfig{Image: "holder:latest", SMBLure: smb, Network: network}
			if network != "" {
				cfg.Address = "192.0.2.30"
			}
			t.Run("smb="+strconv.FormatBool(smb)+" network="+network, func(t *testing.T) {
				var whole strings.Builder
				if err := WriteHolderRun(&whole, cfg); err != nil {
					t.Fatal(err)
				}
				lines := strings.Count(whole.String(), "\n")
				for n := 0; n < lines; n++ {
					if err := WriteHolderRun(&failAfterWriter{n: n}, cfg); !errors.Is(err, errWriteFailed) {
						t.Errorf("n=%d: err = %v, want the write error", n, err)
					}
				}
			})
		}
	}
}

// The upgrade script with a holder network has its own steps (the network
// check); a failing writer at any write returns the write error.
func TestUpgradeWithANetworkStopsAtTheFirstFailedWrite(t *testing.T) {
	for name, lure := range map[string]*bool{"lure on": boolPtr(true), "lure off": boolPtr(false), "lure unknown": nil} {
		for _, address := range []string{"192.0.2.30", "2001:db8::30"} {
			t.Run(name+" "+address, func(t *testing.T) {
				in := honeypotInput(true)
				in.Kind = agentkind.Honeypot
				in.SMBLure = lure
				if lure == nil || !*lure {
					in.SMBWorkgroup, in.SMBShares = "", nil
				}
				in.HolderNetwork, in.HolderAddress = "canary-lan", address
				var whole strings.Builder
				if err := Upgrade(&whole, in); err != nil {
					t.Fatalf("Upgrade: %v", err)
				}
				if !strings.Contains(whole.String(), "docker network inspect canary-lan") {
					t.Fatal("script has no network check")
				}
				for n := 0; ; n++ {
					w := &failAfterWriter{n: n}
					err := Upgrade(w, in)
					if err == nil {
						if w.out.String() != whole.String() {
							t.Fatalf("n=%d: no error, but the script differs", n)
						}
						return
					}
					if !errors.Is(err, errWriteFailed) {
						t.Fatalf("n=%d: err = %v, want the write error", n, err)
					}
					if n > 10000 {
						t.Fatal("never finished")
					}
				}
			})
		}
	}
}

// writeHolderNetworkCheck on its own: every write fails in turn.
func TestWriteHolderNetworkCheckReturnsTheWriteError(t *testing.T) {
	in := honeypotInput(false)
	in.HolderNetwork, in.HolderAddress = "canary-lan", "192.0.2.30"
	var whole strings.Builder
	if err := writeHolderNetworkCheck(&whole, in); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < strings.Count(whole.String(), "\n"); n++ {
		if err := writeHolderNetworkCheck(&failAfterWriter{n: n}, in); !errors.Is(err, errWriteFailed) {
			t.Errorf("n=%d: err = %v, want the write error", n, err)
		}
	}
}

// The commented-out lure block of an unknown-lure script is built from
// WriteSMBLureRun; if that refuses, the refusal comes back and no
// half-block follows.
func TestUnknownSMBLureBlockReturnsTheLureRefusal(t *testing.T) {
	saved := unknownSMBSharePlaceholders
	t.Cleanup(func() { unknownSMBSharePlaceholders = saved })
	unknownSMBSharePlaceholders = saved[:len(saved)-1]

	in := honeypotInput(false)
	in.SMBLure = nil
	var out strings.Builder
	err := writeUnknownSMBLureBlock(&out, in)
	if err == nil || !strings.Contains(err.Error(), "WriteSMBLureRun") {
		t.Fatalf("err = %v, want the WriteSMBLureRun refusal", err)
	}
	if strings.Contains(out.String(), "docker pull") {
		t.Errorf("wrote the commented block after the refusal:\n%s", out.String())
	}
}
