package runcmd

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// scripts/e2e/printed-run.test.sh feeds these files to printed_run
// (scripts/e2e/delivered-conf.sh) as the commands the product prints. The job
// that runs that script has no Go toolchain, so the printer's real output is
// kept here and this test fails when the two drift apart. After an intended
// change to a printer, rewrite the files with
//
//	RUNCMD_UPDATE_PRINTED_RUN=1 go test ./internal/runcmd -run PrintedRunFixtures
//
// and check the diff, then update the allowed list in printed_run in the same
// change.
func TestPrintedRunFixturesMatchThePrinters(t *testing.T) {
	const (
		pin  = "sha256/AbCdEf0123+/="
		host = "birdcage.example.test"
	)
	conf := []byte("{\n  \"ftp.banner\": \"fixture\"\n}\n")
	cases := map[string]func(w *bytes.Buffer) error{
		"holder.txt": func(w *bytes.Buffer) error {
			return WriteHolderRun(w, HolderConfig{Image: "fixture-holder:1", SMBLure: true})
		},
		// The lure's audit mount and variable are printed here; the stacks
		// delete them, which is part of what the shell test applies.
		"mockingbird.txt": func(w *bytes.Buffer) error {
			return WriteMockingbirdRun(w, MockingbirdConfig{AdvertiseHost: host, EnrolPort: "8444", Pin: pin,
				Token: "fake-token_A.b-1", Image: "fixture-mockingbird:1", SMBLure: true})
		},
		"mockingbird-poisoner.txt": func(w *bytes.Buffer) error {
			return WriteMockingbirdRun(w, MockingbirdConfig{AdvertiseHost: host, EnrolPort: "8444", Pin: pin,
				Token: "fake-token_A.b-1", Image: "fixture-mockingbird:1", SMBLure: true,
				BaitNames: "e2e-oldfs-01,e2e-oldfs-02", SegmentProfile: "office-lan"})
		},
		"opencanary.txt": func(w *bytes.Buffer) error {
			return WriteOpenCanaryRun(w, OpenCanaryConfig{Image: "fixture-opencanary:1", Conf: conf})
		},
	}
	for name, write := range cases {
		var got bytes.Buffer
		if err := write(&got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		path := filepath.Join("testdata", "printed-run", name)
		if os.Getenv("RUNCMD_UPDATE_PRINTED_RUN") == "1" {
			if err := os.WriteFile(path, got.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v (RUNCMD_UPDATE_PRINTED_RUN=1 writes it)", name, err)
		}
		if !bytes.Equal(got.Bytes(), want) {
			t.Errorf("%s no longer matches what the printer writes; regenerate it and update printed_run's allowed list:\n--- printer\n%s--- fixture\n%s", name, got.String(), want)
		}
	}
}
