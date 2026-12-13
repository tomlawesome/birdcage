package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tomlawesome/birdcage/internal/persona"
)

// TestOpenCanaryProbeExpectsOnlyWhatThePersonaServes (#141 slice 4): the
// agent's readiness probe, built from a rendered persona conf, requires
// the persona's TCP modules and none of the six switched-off lures
// (23, 1433, 3306, 3389; sip and tftp are UDP and never required).
func TestOpenCanaryProbeExpectsOnlyWhatThePersonaServes(t *testing.T) {
	want := map[string]map[string]int{
		"nas":    {"ftp": 21, "ssh": 22, "http": 80},
		"server": {"ftp": 21, "ssh": 22, "http": 80, "redis": 6379},
	}
	for name, modules := range want {
		raw, err := persona.Render(os.DirFS("../../build/opencanary/personas"), name, "office-nas", "192.0.2.10")
		if err != nil {
			t.Fatalf("Render(%s): %v", name, err)
		}
		conf := filepath.Join(t.TempDir(), "opencanary.conf")
		if err := os.WriteFile(conf, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		log, _ := captureLogger()
		probe := newOpenCanaryProbe(fastReadinessConfig(conf), log)
		if !reflect.DeepEqual(probe.ports, modules) {
			t.Errorf("%s: probe requires %v, want %v", name, probe.ports, modules)
		}
	}
}

// TestShippedConfProbeExpectsNoSwitchedOffLure: the baked conf, which is
// the nas persona, makes the probe require ftp, ssh and http only.
func TestShippedConfProbeExpectsNoSwitchedOffLure(t *testing.T) {
	log, _ := captureLogger()
	probe := newOpenCanaryProbe(fastReadinessConfig("../../build/opencanary/opencanary.conf"), log)
	want := map[string]int{"ftp": 21, "ssh": 22, "http": 80}
	if !reflect.DeepEqual(probe.ports, want) {
		t.Errorf("probe requires %v, want %v", probe.ports, want)
	}
}
