package agentkind

import "testing"

// Issue #333: a release-stamped server (X.Y.Z) names the published GHCR
// image at tag vX.Y.Z; any other stamp keeps today's short names.
//
// Assumed signatures (the smallest that fit):
//
//	func DefaultImageAt(name, version string) string
//	func (p Profile) ImageAt(version string) string // env override, else DefaultImageAt for this profile
func TestDefaultImageAtReleaseVersionNamesGHCR(t *testing.T) {
	for _, name := range []string{"mockingbird", "nightjar", "holder", "opencanary", "smb-lure"} {
		want := "ghcr.io/tomlawesome/" + name + ":v0.2.1"
		if got := DefaultImageAt(name, "0.2.1"); got != want {
			t.Errorf("DefaultImageAt(%q, 0.2.1) = %q, want %q", name, got, want)
		}
	}
}

func TestDefaultImageAtNonReleaseKeepsShortNames(t *testing.T) {
	for _, v := range []string{"dev", "", "1.2.0+new", "0.2.1-rc1", "0.2.1-3-gabcdef0", "v0.2.1x"} {
		for _, name := range []string{"mockingbird", "holder", "opencanary", "smb-lure", "nightjar"} {
			want := name + ":latest"
			if got := DefaultImageAt(name, v); got != want {
				t.Errorf("DefaultImageAt(%q, %q) = %q, want %q", name, v, got, want)
			}
		}
	}
}

func TestProfileImageAt(t *testing.T) {
	cases := []struct {
		kind Kind
		env  string
		name string
	}{
		{Honeypot, "MOCKINGBIRD_IMAGE", "mockingbird"},
		{Scanner, "NIGHTJAR_IMAGE", "nightjar"},
	}
	for _, c := range cases {
		p, _ := Lookup(c.kind)
		t.Setenv(c.env, "")
		if got, want := p.ImageAt("0.2.1"), "ghcr.io/tomlawesome/"+c.name+":v0.2.1"; got != want {
			t.Errorf("%s release: got %q, want %q", c.name, got, want)
		}
		if got, want := p.ImageAt("dev"), c.name+":latest"; got != want {
			t.Errorf("%s dev: got %q, want %q", c.name, got, want)
		}
		t.Setenv(c.env, "registry.example.com/x:9")
		if got := p.ImageAt("0.2.1"); got != "registry.example.com/x:9" {
			t.Errorf("%s override on a release server: got %q", c.name, got)
		}
	}
}

// Issue #338: the stamp a release build really carries is
// `<version>+<first 8 hex of the commit>` (scripts/release-version.sh
// --stamp, passed as the image build's VERSION; docs/configuration.md says a
// release stamp is X.Y.Z with or without the `+` and eight hex characters).
// It names the same published image as the bare version.
const stampedRelease = "0.2.1+1a2b3c4d"

func TestDefaultImageAtStampedReleaseNamesGHCR(t *testing.T) {
	for _, name := range []string{"mockingbird", "nightjar", "holder", "opencanary", "smb-lure"} {
		want := "ghcr.io/tomlawesome/" + name + ":v0.2.1"
		if got := DefaultImageAt(name, stampedRelease); got != want {
			t.Errorf("DefaultImageAt(%q, %q) = %q, want %q", name, stampedRelease, got, want)
		}
	}
}

func TestProfileImageAtStampedRelease(t *testing.T) {
	for _, c := range []struct {
		kind     Kind
		env, img string
	}{
		{Honeypot, "MOCKINGBIRD_IMAGE", "mockingbird"},
		{Scanner, "NIGHTJAR_IMAGE", "nightjar"},
	} {
		p, _ := Lookup(c.kind)
		t.Setenv(c.env, "")
		if got, want := p.ImageAt(stampedRelease), "ghcr.io/tomlawesome/"+c.img+":v0.2.1"; got != want {
			t.Errorf("%s stamped release: got %q, want %q", c.img, got, want)
		}
	}
}
