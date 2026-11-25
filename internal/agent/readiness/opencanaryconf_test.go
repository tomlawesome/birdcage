package readiness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tomlawesome/birdcage/internal/persona"
)

// shippedConf is the configuration the OpenCanary image actually
// carries -- the same fixture internal/agent/portscan's own conf test
// reads, for the same reason: a future change that enables a module, or
// renames a key, should show up here rather than as a readiness check
// that silently stops covering it.
const shippedConf = "../../../build/opencanary/opencanary.conf"

func TestModulePortsReadsTheShippedOpenCanaryConf(t *testing.T) {
	t.Parallel()

	ports, err := ModulePorts(shippedConf)
	if err != nil {
		t.Fatalf("ModulePorts: %v", err)
	}

	// The baked conf is the nas persona (#141, ADR-0019): ftp, ssh and
	// http only. Telnet, mysql, mssql, rdp, sip and tftp are switched off,
	// so the readiness dial must no longer expect 23, 1433, 3306, 3389
	// (nor sip's 5060 or tftp's 69); redis is the server persona's.
	want := map[string]int{"ftp": 21, "ssh": 22, "http": 80}
	if len(ports) != len(want) {
		t.Errorf("ModulePorts read %v, want exactly %v", ports, want)
	}
	for module, port := range want {
		got, ok := ports[module]
		if !ok {
			t.Errorf("module %q is enabled in the shipped config but was not read", module)
			continue
		}
		if got != port {
			t.Errorf("module %q port = %d, want %d", module, got, port)
		}
	}

	// Disabled modules must not appear at all.
	for _, module := range []string{"telnet", "mysql", "mssql", "rdp", "sip", "tftp", "redis", "https", "snmp", "ntp", "smb", "httpproxy", "git", "llmnr", "vnc", "tcpbanner", "tcpbanner_1"} {
		if _, ok := ports[module]; ok {
			t.Errorf("module %q is disabled in the shipped config but was read as enabled", module)
		}
	}
}

func TestModulePortsHandlesHostileValues(t *testing.T) {
	t.Parallel()

	// Same threat model as internal/agent/portscan's own conf parsing:
	// this file is operator-supplied and bind-mountable, so nothing in it
	// is trusted.
	dir := t.TempDir()
	path := filepath.Join(dir, "opencanary.conf")
	body := `{
	  "good.enabled": true, "good.port": 4242,
	  "negative.enabled": true, "negative.port": -1,
	  "toobig.enabled": true, "toobig.port": 70000,
	  "zero.enabled": true, "zero.port": 0,
	  "stringport.enabled": true, "stringport.port": "22",
	  "stringenabled.enabled": "yes", "stringenabled.port": 9999,
	  "noflag.port": 8888,
	  "disabled.enabled": false, "disabled.port": 1111,
	  "float.enabled": true, "float.port": 12.5
	}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	ports, err := ModulePorts(path)
	if err != nil {
		t.Fatalf("ModulePorts: %v", err)
	}
	if got, ok := ports["good"]; !ok || got != 4242 {
		t.Errorf("ports[good] = %d, %v; want 4242, true", got, ok)
	}
	if len(ports) != 1 {
		t.Errorf("read %d modules (%v), want only the one valid, enabled one", len(ports), ports)
	}
}

func TestModulePortsSurvivesAMissingFile(t *testing.T) {
	t.Parallel()

	_, err := ModulePorts(filepath.Join(t.TempDir(), "absent.conf"))
	if err == nil {
		t.Fatal("expected an error for a missing config file")
	}
}

// TestShippedConfLogsHEADOptionsAndRedirects pins issue #141's two OpenCanary
// http flags: without them a HEAD or OPTIONS probe (logtype 3002) and a
// redirected request (logtype 3003) leave no log line at all.
func TestShippedConfLogsHEADOptionsAndRedirects(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(shippedConf)
	if err != nil {
		t.Fatalf("read %s: %v", shippedConf, err)
	}
	var conf map[string]any
	if err := json.Unmarshal(data, &conf); err != nil {
		t.Fatalf("parse %s: %v", shippedConf, err)
	}
	for _, key := range []string{"http.log_unimplemented_method_requests", "http.log_redirect_request"} {
		if got, ok := conf[key].(bool); !ok || !got {
			t.Errorf("%s = %v, want true", key, conf[key])
		}
	}
}

func TestModulePortsRejectsMalformedJSON(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "bad.conf")
	if err := os.WriteFile(path, []byte(`{"ssh.enabled": true, "ssh.port": 22`), 0o600); err != nil {
		t.Fatal(err)
	}
	ports, err := ModulePorts(path)
	if err == nil || ports != nil {
		t.Fatalf("ModulePorts = %v, %v, want nil and a parse error", ports, err)
	}
}

// TestModulePortsReadsEveryRenderedPersona: what the readiness dial
// expects of a canary is what its persona serves, and nothing of the six
// switched-off lures (#141 slice 4). The server persona adds redis.
func TestModulePortsReadsEveryRenderedPersona(t *testing.T) {
	t.Parallel()

	want := map[string]map[string]int{
		"nas":    {"ftp": 21, "ssh": 22, "http": 80},
		"server": {"ftp": 21, "ssh": 22, "http": 80, "redis": 6379},
	}
	for name, modules := range want {
		raw, err := persona.Render(os.DirFS("../../../build/opencanary/personas"), name, "office-nas", "192.0.2.10")
		if err != nil {
			t.Fatalf("Render(%s): %v", name, err)
		}
		path := filepath.Join(t.TempDir(), "opencanary.conf")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		ports, err := ModulePorts(path)
		if err != nil {
			t.Fatalf("ModulePorts(%s): %v", name, err)
		}
		if !reflect.DeepEqual(ports, modules) {
			t.Errorf("%s: ModulePorts = %v, want %v", name, ports, modules)
		}
	}
}
