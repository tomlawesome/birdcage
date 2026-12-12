package runcmd

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// The image getters read this process' own environment, falling back to the
// fixed default. An empty override counts as unset, so a shell that exports
// the variable with nothing in it does not blank out the image reference.
func TestImageGettersTakeTheEnvironmentOverrideOrTheDefault(t *testing.T) {
	getters := []struct {
		name string
		env  string
		def  string
		get  func() string
	}{
		{"holder", EnvHolderImage, DefaultHolderImage, HolderImage},
		{"opencanary", EnvOpenCanaryImage, DefaultOpenCanaryImage, OpenCanaryImage},
		{"smb-lure", EnvSMBLureImage, DefaultSMBLureImage, SMBLureImage},
	}
	for _, g := range getters {
		t.Run(g.name, func(t *testing.T) {
			t.Setenv(g.env, "")
			if got := g.get(); got != g.def {
				t.Errorf("empty %s: got %q, want the default %q", g.env, got, g.def)
			}
			t.Setenv(g.env, "registry.example.com/"+g.name+":9")
			if got, want := g.get(), "registry.example.com/"+g.name+":9"; got != want {
				t.Errorf("%s override: got %q, want %q", g.env, got, want)
			}
		})
	}
}

// A conf is written with a heredoc and then chmod'd; a failed write of
// either must come back as an error, never as a script that runs docker
// against a conf that was not written.
func TestWriteOpenCanaryRunStopsAtAFailedConfWrite(t *testing.T) {
	cfg := OpenCanaryConfig{Image: "opencanary:latest", Conf: []byte("{}\n")}
	for n, wantInOutput := range []string{"", "cat > opencanary.conf <<'EOF'"} {
		w := &failAfterWriter{n: n}
		err := WriteOpenCanaryRun(w, cfg)
		if !errors.Is(err, errWriteFailed) {
			t.Fatalf("n=%d: err = %v, want the write error", n, err)
		}
		if got := w.out.String(); !strings.Contains(got, wantInOutput) || strings.Contains(got, "docker run") {
			t.Errorf("n=%d: output before the failure = %q, want it to hold %q and no docker run", n, got, wantInOutput)
		}
	}
}

// The SMB lure serves exactly SMBShareCount shares; any other count is a
// caller bug, refused before a single line is written.
func TestWriteSMBLureRunRefusesTheWrongShareCount(t *testing.T) {
	for _, shares := range [][]string{nil, {"a", "b"}, {"a", "b", "c", "d"}} {
		var out bytes.Buffer
		err := WriteSMBLureRun(&out, SMBLureConfig{Image: "smb-lure:latest", Workgroup: "WORKGROUP", Shares: shares})
		if err == nil || !strings.Contains(err.Error(), "want 3") {
			t.Errorf("%d shares: err = %v, want a share-count error", len(shares), err)
		}
		if out.Len() != 0 {
			t.Errorf("%d shares: wrote %q before refusing", len(shares), out.String())
		}
	}
}

// A deploy token is printed as an -e line when set (enrolment) and omitted
// when empty (upgrade): the set case, the one Upgrade never exercises.
func TestAgentRunLinesCarryTheDeployTokenWhenSet(t *testing.T) {
	var mb, nj bytes.Buffer
	if err := WriteMockingbirdRun(&mb, MockingbirdConfig{AdvertiseHost: "canary.example.com", EnrolPort: "8444", Pin: "sha256/abc", Token: "tok-123", Image: "mockingbird:latest"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteNightjarRun(&nj, NightjarConfig{AdvertiseHost: "canary.example.com", EnrolPort: "8444", Pin: "sha256/abc", Token: "tok-123", Image: "nightjar:latest"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mb.String(), "  -e MOCKINGBIRD_DEPLOY_TOKEN=tok-123 \\\n") {
		t.Errorf("mockingbird line lacks the token:\n%s", mb.String())
	}
	if !strings.Contains(nj.String(), "  -e NIGHTJAR_DEPLOY_TOKEN=tok-123 \\\n") {
		t.Errorf("nightjar line lacks the token:\n%s", nj.String())
	}
	// And an empty token leaves the variable out entirely.
	mb.Reset()
	nj.Reset()
	_ = WriteMockingbirdRun(&mb, MockingbirdConfig{AdvertiseHost: "h", EnrolPort: "1", Pin: "p", Image: "i"})
	_ = WriteNightjarRun(&nj, NightjarConfig{AdvertiseHost: "h", EnrolPort: "1", Pin: "p", Image: "i"})
	if strings.Contains(mb.String(), "DEPLOY_TOKEN") || strings.Contains(nj.String(), "DEPLOY_TOKEN") {
		t.Errorf("empty token still printed a DEPLOY_TOKEN line:\n%s\n%s", mb.String(), nj.String())
	}
}

// Upgrade has a script for the honeypot and scanner kinds only; any other
// kind is an error naming it, with nothing written.
func TestUpgradeRefusesAKindWithNoScript(t *testing.T) {
	var out bytes.Buffer
	err := Upgrade(&out, UpgradeInput{Kind: "wombat", UpgradeToken: testUpgradeToken})
	if err == nil || !strings.Contains(err.Error(), `"wombat"`) {
		t.Fatalf("err = %v, want an error naming kind wombat", err)
	}
	if out.Len() != 0 {
		t.Errorf("wrote %q for an unknown kind", out.String())
	}
}
