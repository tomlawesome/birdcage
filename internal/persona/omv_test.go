package persona_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #141, owner decision 92b: the nas persona serves OpenMediaVault 8.7.1's
// own prebuilt login page, fetched at image build from the
// `openmediavault` .deb pinned by sha256 (the .deb's sha256 was taken from
// packages.openmediavault.org's synchrony Packages index on 2026-11-25:
// openmediavault_8.7.1-1_all.deb). Nothing from the package is committed.
//
// Names for the builder (the test writer's choices):
//   - build/opencanary/fetch-omv-ui.sh --deb FILE --sha256 HEX --out DIR:
//     checks the hash first, unpacks DIR/ui/ (the web root) and
//     DIR/licences/ (copyright, 3rdpartylicenses.txt); behaviour is
//     tested by scripts/fetch-omv-ui.test.sh. Without --deb it downloads
//     the pinned package.
//   - build/opencanary/omv-login-shim.js: the small script added to the
//     page (served at /omv-login-shim.js, referenced from index.html). It
//     intercepts OMV's JSON login to /rpc.php (Session.login), POSTs the
//     attempt as a form (username, password) to /index.html, which is what
//     OpenCanary logs, then lets OMV's own failed-login response (HTTP
//     400, "Incorrect username or password.") reach the page.
//   - image paths: /usr/share/doc/omv-login-ui/{copyright,
//     3rdpartylicenses.txt,GPL-3.txt,OFL-1.1.txt,NOTICE}.
const omvDebSHA256 = "50b4c8dd88eedf1cd9048251d0ef9cf9868733a6e6104480d8b0e50de318d57d"

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func TestImageBuildPinsTheOMVPackageByHash(t *testing.T) {
	df := read(t, "build/opencanary/Dockerfile")
	if !strings.Contains(df, omvDebSHA256) {
		t.Errorf("Dockerfile does not pin the openmediavault_8.7.1-1_all.deb sha256 %s", omvDebSHA256)
	}
	for _, want := range []string{"fetch-omv-ui.sh", "/usr/share/doc/omv-login-ui"} {
		if !strings.Contains(df, want) {
			t.Errorf("Dockerfile does not mention %s", want)
		}
	}
	script := filepath.Join(repoRoot, "build/opencanary/fetch-omv-ui.sh")
	if fi, err := os.Stat(script); err != nil || fi.Mode()&0o111 == 0 {
		t.Errorf("build/opencanary/fetch-omv-ui.sh must exist and be executable (err=%v)", err)
	}
}

// Round 3: there is no browser shim any more; /rpc.php logs the login
// server-side and answers OMV's own failure body (persona.sh covers the
// behaviour). Here: the shim is gone and the skin carries OMV's body.
func TestNoLoginShimAndRpcCarriesOMVsFailure(t *testing.T) {
	if _, err := os.Stat(filepath.Join(repoRoot, "build/opencanary/omv-login-shim.js")); err == nil {
		t.Error("build/opencanary/omv-login-shim.js still exists: the page must load no script OMV does not ship")
	}
	if df := read(t, "build/opencanary/Dockerfile"); strings.Contains(df, "omv-login-shim") {
		t.Error("Dockerfile still installs the login shim")
	}
	if body := read(t, "build/opencanary/skins/nginxDefault/rpc-login-error.json"); !strings.Contains(body, "Incorrect username or password.") {
		t.Error("rpc-login-error.json lacks OMV's failed-login text")
	}
}

// TestNothingFromTheOMVPackageIsCommitted: the skin directory holds only
// our own small files (404 page, NOTICE); the page's scripts, fonts and
// photo arrive at image build.
func TestNothingFromTheOMVPackageIsCommitted(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(repoRoot, "build/opencanary/skins/nginxDefault"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		switch strings.ToLower(filepath.Ext(e.Name())) {
		case ".js", ".css", ".woff", ".woff2", ".ttf", ".eot", ".jpg", ".gif", ".png", ".svg", ".ico":
			t.Errorf("skins/nginxDefault/%s looks like a file from the OMV package; it must be fetched at build, not committed", e.Name())
		}
		if e.Name() == "index.html" {
			t.Error("skins/nginxDefault/index.html is committed; it is OMV's page, fetched at build")
		}
	}
}
