package persona_test

import (
	"regexp"
	"strings"
	"testing"
)

// The OMV page is GPL-3 code we ship modified. The NOTICE next to it must
// say where the corresponding source is and what was changed (round 3 of
// the #141 review).
func TestNoticeSaysWhereTheSourceIsAndWhatWeChanged(t *testing.T) {
	notice := read(t, "build/opencanary/skins/nginxDefault/NOTICE")
	low := strings.ToLower(notice)

	// Upstream has no git tags, so tree/8.7.1 is a 404: the link must be the
	// commit that released 8.7.1-1.
	if regexp.MustCompile(`github\.com/openmediavault/openmediavault/tree/8\.7\.1`).MatchString(notice) {
		t.Errorf("NOTICE links tree/8.7.1, which does not exist upstream (no tags)")
	}
	if !regexp.MustCompile(`https://github\.com/openmediavault/openmediavault/(tree|commit)/[0-9a-f]{40}\b`).MatchString(notice) {
		t.Errorf("NOTICE does not link the upstream commit that released 8.7.1-1 (github.com/openmediavault/openmediavault/tree/<40-hex sha> or /commit/<sha>)")
	}
	if !strings.Contains(notice, "packages.openmediavault.org/public/pool/main/o/openmediavault/") || !strings.Contains(notice, "8.7.1-1") {
		t.Errorf("NOTICE does not point at the 8.7.1-1 package directory on packages.openmediavault.org")
	}
	if !strings.Contains(low, "source package") || !regexp.MustCompile(`openmediavault_8\.7\.1[-._]\S*(\.dsc|orig\.tar)`).MatchString(notice) {
		t.Errorf("NOTICE does not name the Debian source package (a \"source package\" line naming openmediavault_8.7.1...dsc or ...orig.tar)")
	}

	// A changes section, dated, naming every file we alter.
	i := strings.Index(low, "changes")
	if i < 0 {
		t.Fatalf("NOTICE has no list of the changes made to the shipped files")
	}
	changes := notice[i:]
	if !regexp.MustCompile(`20\d\d-\d\d-\d\d`).MatchString(changes) {
		t.Errorf("NOTICE's changes list carries no date (YYYY-MM-DD)")
	}
	touched := []string{"route-config.json", "en_GB.json"}
	dockerfile := read(t, "build/opencanary/Dockerfile")
	if regexp.MustCompile(`sed -i [^\n]*index\.html`).MatchString(dockerfile) {
		touched = append(touched, "index.html")
	}
	for _, f := range touched {
		if !strings.Contains(changes, f) {
			t.Errorf("NOTICE's changes list does not name %s, which the image build alters or replaces", f)
		}
	}
}

// Every honeypot enrol example in the enrolment guide shows --address (the
// FTP banner prints it, so enrol requires it), and the main one shows the
// --persona choice.
func TestEnrolmentDocExamplesCarryTheLureFlags(t *testing.T) {
	doc := read(t, "docs/enrolment.md")
	var blocks []string
	for _, b := range strings.Split(doc, "```")[1:] {
		blocks = append(blocks, b)
	}
	seen := 0
	for n := 1; n < len(blocks); n += 2 { // odd chunks are inside a fence
		block := strings.ReplaceAll(blocks[n-1], "\\\n", " ")
		for _, line := range strings.Split(block, "\n") {
			if !strings.Contains(line, "birdcage agent enrol") || strings.Contains(line, "--status") || strings.Contains(line, "scanner") {
				continue
			}
			seen++
			if !strings.Contains(line, "--address") {
				t.Errorf("honeypot enrol example without --address: %s", strings.TrimSpace(line))
			}
			if seen == 1 && !strings.Contains(line, "--persona") {
				t.Errorf("the main enrol example does not show the --persona choice: %s", strings.TrimSpace(line))
			}
		}
	}
	if seen == 0 {
		t.Fatal("no honeypot `birdcage agent enrol` example found in docs/enrolment.md")
	}
}
