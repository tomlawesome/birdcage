package persona_test

import (
	"encoding/json"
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

// Round 5: no dead links, and our own copy of the source is named.
func TestNoticeHasNoDirectoryUrlsAndNamesOurSourceCopy(t *testing.T) {
	notice := read(t, "build/opencanary/skins/nginxDefault/NOTICE")
	for _, u := range regexp.MustCompile(`https?://[^\s)]+`).FindAllString(notice, -1) {
		u = strings.TrimRight(u, ".,;:")
		if strings.HasSuffix(u, "/") {
			t.Errorf("NOTICE carries a bare directory URL (not a file or commit): %s", u)
		}
	}
	if strings.Contains(strings.ToLower(notice), "package directory") {
		t.Errorf("NOTICE still describes the .deb link as a package directory; it is the package file")
	}
	const sha = "a627dac7ad3a6f0240403755f0f7ed9d3968af90"
	low := strings.ToLower(notice)
	if !strings.Contains(notice, "openmediavault-"+sha+".tar.gz") || !strings.Contains(notice, "/usr/share/doc/omv-login-ui/") || !strings.Contains(low, "source archive") {
		t.Errorf("NOTICE does not name our copy: the source archive openmediavault-%s.tar.gz in the image under /usr/share/doc/omv-login-ui/", sha)
	}
}

// Owner 94a: the source copy travels in the image, not as a release asset.
// The Dockerfile runs the fetch script and places the archive beside the
// NOTICE; release:gitlab is as it was before the release-asset route.
func TestImageBuildShipsTheOMVSourceArchive(t *testing.T) {
	df := read(t, "build/opencanary/Dockerfile")
	if !strings.Contains(df, "fetch-omv-source.sh") {
		t.Errorf("Dockerfile does not run scripts/fetch-omv-source.sh")
	}
	if !regexp.MustCompile(`/usr/share/doc/omv-login-ui/?[^\n]*openmediavault-a627dac7ad3a6f0240403755f0f7ed9d3968af90\.tar\.gz|openmediavault-a627dac7ad3a6f0240403755f0f7ed9d3968af90\.tar\.gz[^\n]*/usr/share/doc/omv-login-ui`).MatchString(strings.ReplaceAll(df, "\\\n", " ")) &&
		!(strings.Contains(df, "/usr/share/doc/omv-login-ui") && strings.Contains(df, "openmediavault-a627dac7ad3a6f0240403755f0f7ed9d3968af90")) {
		t.Errorf("Dockerfile does not put openmediavault-a627dac7ad3a6f0240403755f0f7ed9d3968af90.tar.gz under /usr/share/doc/omv-login-ui/")
	}
	ci := read(t, ".gitlab-ci.yml")
	i := strings.Index(ci, "\nrelease:gitlab:")
	if i < 0 {
		t.Fatal("no release:gitlab job in .gitlab-ci.yml")
	}
	job := ci[i+1:]
	if k := regexp.MustCompile(`\n\n[a-z#]`).FindStringIndex(job); k != nil {
		job = job[:k[0]]
	}
	for _, bad := range []string{"fetch-omv-source", "assets:", "apk add"} {
		if strings.Contains(job, bad) {
			t.Errorf("release:gitlab contains %q: it must be as it was before the release-asset route (no source asset, no extra packages)", bad)
		}
	}
}

// Round 7: the browser step runs the Playwright the repository pins, from a
// fresh npm ci, and never from another checkout's node_modules.
func TestPersonaE2EUsesThePinnedPlaywright(t *testing.T) {
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err := json.Unmarshal([]byte(read(t, "frontend/package-lock.json")), &lock); err != nil {
		t.Fatalf("decode package-lock.json: %v", err)
	}
	want := lock.Packages["node_modules/playwright"].Version
	if want == "" {
		t.Fatal("no node_modules/playwright version in frontend/package-lock.json")
	}
	for _, f := range []string{"scripts/e2e/persona.sh", "scripts/e2e/live-check.sh"} {
		sh := read(t, f)
		m := regexp.MustCompile(`mcr\.microsoft\.com/playwright:v(\d+\.\d+\.\d+)-noble@sha256:[0-9a-f]{64}`).FindStringSubmatch(sh)
		if m == nil {
			t.Errorf("%s names no digest-pinned mcr.microsoft.com/playwright:vX.Y.Z image", f)
			continue
		}
		if m[1] != want {
			t.Errorf("%s's Playwright image is v%s but frontend/package-lock.json installs playwright %s", f, m[1], want)
		}
		if strings.Contains(sh, "projects/birdcage") {
			t.Errorf("%s falls back to another checkout (~/projects/birdcage)", f)
		}
	}
}
