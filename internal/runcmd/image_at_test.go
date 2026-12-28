package runcmd

import "testing"

// Issue #333. Assumed signatures: HolderImageAt, OpenCanaryImageAt and
// SMBLureImageAt, each func(version string) string: the env override if
// set and non-empty, else agentkind.DefaultImageAt for the release stamp.
func TestImageGettersAtVersion(t *testing.T) {
	getters := []struct {
		name string
		env  string
		get  func(string) string
	}{
		{"holder", EnvHolderImage, HolderImageAt},
		{"opencanary", EnvOpenCanaryImage, OpenCanaryImageAt},
		{"smb-lure", EnvSMBLureImage, SMBLureImageAt},
	}
	for _, g := range getters {
		t.Run(g.name, func(t *testing.T) {
			t.Setenv(g.env, "")
			if got, want := g.get("0.2.1"), "ghcr.io/tomlawesome/"+g.name+":v0.2.1"; got != want {
				t.Errorf("release: got %q, want %q", got, want)
			}
			if got, want := g.get("dev"), g.name+":latest"; got != want {
				t.Errorf("dev stamp: got %q, want %q", got, want)
			}
			t.Setenv(g.env, "registry.example.com/"+g.name+":9")
			if got, want := g.get("0.2.1"), "registry.example.com/"+g.name+":9"; got != want {
				t.Errorf("override: got %q, want %q", got, want)
			}
		})
	}
}

// Issue #338: a release build's real stamp is `0.2.1+<8 hex>`
// (scripts/release-version.sh --stamp); it names the published image at v0.2.1.
func TestImageGettersAtStampedVersion(t *testing.T) {
	const stamped = "0.2.1+1a2b3c4d"
	getters := []struct {
		name string
		env  string
		get  func(string) string
	}{
		{"holder", EnvHolderImage, HolderImageAt},
		{"opencanary", EnvOpenCanaryImage, OpenCanaryImageAt},
		{"smb-lure", EnvSMBLureImage, SMBLureImageAt},
	}
	for _, g := range getters {
		t.Run(g.name, func(t *testing.T) {
			t.Setenv(g.env, "")
			if got, want := g.get(stamped), "ghcr.io/tomlawesome/"+g.name+":v0.2.1"; got != want {
				t.Errorf("stamped release %q: got %q, want %q", stamped, got, want)
			}
		})
	}
}
