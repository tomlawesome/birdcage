package runcmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/agentkind"
)

var errWriteFailed = errors.New("write failed")

// failAfterWriter accepts n writes, fails the next one, and accepts every
// write after it. It recovers so that a dropped error shows: were it to go on
// failing, the next write would report the same error in its place.
type failAfterWriter struct {
	n   int
	out strings.Builder
}

func (w *failAfterWriter) Write(p []byte) (int, error) {
	w.n--
	if w.n == -1 {
		return 0, errWriteFailed
	}
	return w.out.Write(p)
}

// TestUpgradeStopsAtTheFirstFailedWrite fails the writer at every write
// in turn, for every script shape. An operator pastes this script into a
// shell, so a failed write must come back as an error, never as a
// shorter script that looks whole -- a script cut off after the removal
// lines would leave a canary with its containers gone and nothing
// started.
func TestUpgradeStopsAtTheFirstFailedWrite(t *testing.T) {
	base := UpgradeInput{
		UpgradeToken:    testUpgradeToken,
		AdvertiseHost:   "canary.example.com",
		EnrolPort:       "8444",
		Pin:             "sha256/abc123",
		AgentImage:      "agent:latest",
		HolderImage:     "holder:latest",
		OpenCanaryImage: "opencanary:latest",
		SMBLureImage:    "smb-lure:latest",
		SMBWorkgroup:    "WORKGROUP",
		SMBShares:       []string{"public", "backup", "scans"},
	}
	shapes := map[string]UpgradeInput{}
	for name, lure := range map[string]*bool{"lure on": boolPtr(true), "lure off": boolPtr(false), "lure unknown": nil} {
		in := base
		in.Kind = agentkind.Honeypot
		in.SMBLure = lure
		shapes["honeypot, "+name] = in
	}
	withConf := base
	withConf.Kind = agentkind.Honeypot
	withConf.SMBLure = boolPtr(false)
	withConf.OpenCanaryConf = []byte("{}")
	shapes["honeypot, with a conf to write"] = withConf
	scanner := base
	scanner.Kind = agentkind.Scanner
	shapes["scanner"] = scanner

	for name, in := range shapes {
		t.Run(name, func(t *testing.T) {
			var whole strings.Builder
			if err := Upgrade(&whole, in); err != nil {
				t.Fatalf("Upgrade: %v", err)
			}
			for n := 0; ; n++ {
				w := &failAfterWriter{n: n}
				err := Upgrade(w, in)
				if err == nil {
					if w.out.String() != whole.String() {
						t.Fatalf("n=%d: no error, but the script differs from the whole one", n)
					}
					if n == 0 {
						t.Fatal("wrote nothing at all")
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

// The conf check is one write a line (its step line, its script lines, the
// blank line after): a failure at any of them comes back as the writer's error.
func TestWriteConfCheckReturnsTheWriteError(t *testing.T) {
	var whole strings.Builder
	if err := writeConfCheck(&whole); err != nil {
		t.Fatal(err)
	}
	lines := strings.Count(whole.String(), "\n")
	for n := 0; n < lines; n++ {
		if err := writeConfCheck(&failAfterWriter{n: n}); !errors.Is(err, errWriteFailed) {
			t.Errorf("n=%d: err = %v, want the write error", n, err)
		}
	}
}
