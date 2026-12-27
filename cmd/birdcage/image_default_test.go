package main

import (
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
)

// Issue #333: with none of the image variables set, the upgrade config
// (what `agent upgrade-command` and the canary page print, and what
// `agent enrol` must agree with) names the published GHCR images at the
// server's own release version; a development stamp keeps the short names;
// each variable still overrides. No new signature: startupUpgradeConfig
// reads the package's stamped `version`.
func TestUpgradeConfigImagesFollowServerVersion(t *testing.T) {
	birdcageCA := testCA(t)
	full := startupConfig{ingestAddr: ":8443", enrolAddr: ":8444", advertiseHost: "birdcage.example.test"}
	noEnv := func(string) string { return "" }
	old := version
	t.Cleanup(func() { version = old })

	version = "0.2.1"
	got := startupUpgradeConfig(full, birdcageCA, noEnv)
	pre := "ghcr.io/tomlawesome/"
	if got.AgentImages[agentkind.Honeypot] != pre+"mockingbird:v0.2.1" ||
		got.AgentImages[agentkind.Scanner] != pre+"nightjar:v0.2.1" ||
		got.HolderImage != pre+"holder:v0.2.1" ||
		got.OpenCanaryImage != pre+"opencanary:v0.2.1" ||
		got.SMBLureImage != pre+"smb-lure:v0.2.1" {
		t.Errorf("release stamp 0.2.1: images = %+v, want the GHCR images at v0.2.1", got)
	}

	env := map[string]string{
		"MOCKINGBIRD_IMAGE": "r/mockingbird:1", "NIGHTJAR_IMAGE": "r/nightjar:1",
		"HOLDER_IMAGE": "r/holder:1", "OPENCANARY_IMAGE": "r/opencanary:1", "SMB_LURE_IMAGE": "r/smb-lure:1",
	}
	got = startupUpgradeConfig(full, birdcageCA, func(k string) string { return env[k] })
	if got.AgentImages[agentkind.Honeypot] != "r/mockingbird:1" || got.AgentImages[agentkind.Scanner] != "r/nightjar:1" ||
		got.HolderImage != "r/holder:1" || got.OpenCanaryImage != "r/opencanary:1" || got.SMBLureImage != "r/smb-lure:1" {
		t.Errorf("overrides ignored on a release server: %+v", got)
	}

	// Guard (passes today): a development stamp keeps the short names.
	version = "dev"
	got = startupUpgradeConfig(full, birdcageCA, noEnv)
	if got.AgentImages[agentkind.Honeypot] != "mockingbird:latest" || got.HolderImage != "holder:latest" ||
		got.OpenCanaryImage != "opencanary:latest" || got.SMBLureImage != "smb-lure:latest" ||
		got.AgentImages[agentkind.Scanner] != "nightjar:latest" {
		t.Errorf("dev stamp: images = %+v, want the short :latest names", got)
	}
}

// Issue #338: the stamp the release build puts in `version` is
// `0.2.1+<8 hex>` (scripts/release-version.sh --stamp, passed as the image
// build's VERSION and linked in with -X main.version). The upgrade config
// must name the same published images as for the bare version.
func TestUpgradeConfigImagesFollowStampedServerVersion(t *testing.T) {
	birdcageCA := testCA(t)
	full := startupConfig{ingestAddr: ":8443", enrolAddr: ":8444", advertiseHost: "birdcage.example.test"}
	noEnv := func(string) string { return "" }
	old := version
	t.Cleanup(func() { version = old })

	version = "0.2.1+1a2b3c4d"
	got := startupUpgradeConfig(full, birdcageCA, noEnv)
	pre := "ghcr.io/tomlawesome/"
	if got.AgentImages[agentkind.Honeypot] != pre+"mockingbird:v0.2.1" ||
		got.AgentImages[agentkind.Scanner] != pre+"nightjar:v0.2.1" ||
		got.HolderImage != pre+"holder:v0.2.1" ||
		got.OpenCanaryImage != pre+"opencanary:v0.2.1" ||
		got.SMBLureImage != pre+"smb-lure:v0.2.1" {
		t.Errorf("stamp %q: images = %+v, want the GHCR images at v0.2.1", version, got)
	}
}
