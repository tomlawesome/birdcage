package persona_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/persona"
)

// This file is the test half of #141 slices 2, 3 and 4 (ADR-0019): the
// persona files under build/opencanary/personas/, their rendering, and
// the lures switched off in every persona and in the baked conf.
//
// Names chosen here for the builder (the spec left them open):
//
//   - One JSON file per persona at build/opencanary/personas/<name>.json
//     plus a shared build/opencanary/personas/base.json (every key
//     OpenCanary reads, the logger section, every module off). base is
//     not a persona and is never listed by persona.Names.
//   - A persona file is {"name", "ports", "conf", "modelled_on"}:
//     "conf" is the fragment merged over base.json; "ports" is the
//     persona's registered port list (ascending ints, smb's 445
//     included); "modelled_on" is {"distro", "suite", "checked"
//     (YYYY-MM-DD), "banners": {<conf key>: {"package", "version",
//     "url"}}}, with "address_form" additionally required on nas's
//     ftp.banner record.
//   - In "conf", the strings {hostname} and {address} are the only
//     substitution points; persona.Render fills them.
//   - package internal/persona: Names(fs.FS), Load(fs.FS, name),
//     Render(fs.FS, name, hostname, address) ([]byte, error) returning
//     the conf as JSON, plus constants PlaceholderHostname and
//     PlaceholderAddress (what the baked conf carries).

const (
	personaDir = "../../build/opencanary/personas"
	bakedConf  = "../../build/opencanary/opencanary.conf"
	repoRoot   = "../.."
)

func personaFS() fs.FS { return os.DirFS(personaDir) }

// sixOff are the modules switched off in every persona until Shrike
// (#178) can make them tell the truth (ADR-0019).
var sixOff = []string{"telnet", "mysql", "mssql", "rdp", "sip", "tftp"}

func render(t *testing.T, name, hostname, address string) map[string]any {
	t.Helper()
	raw, err := persona.Render(personaFS(), name, hostname, address)
	if err != nil {
		t.Fatalf("Render(%s): %v", name, err)
	}
	var conf map[string]any
	if err := json.Unmarshal(raw, &conf); err != nil {
		t.Fatalf("rendered %s conf is not a JSON object: %v", name, err)
	}
	return conf
}

func names(t *testing.T) []string {
	t.Helper()
	got, err := persona.Names(personaFS())
	if err != nil {
		t.Fatalf("Names: %v", err)
	}
	return got
}

func TestNamesAreExactlyNasAndServer(t *testing.T) {
	got := names(t)
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"nas", "server"}) {
		t.Fatalf("persona names = %v, want [nas server] (base.json is not a persona)", got)
	}
}

func TestRenderNasBannersByteForByte(t *testing.T) {
	conf := render(t, "nas", "office-nas", "192.0.2.10")

	want := map[string]any{
		"ssh.version": "SSH-2.0-OpenSSH_10.0p1 Debian-7+deb13u4",
		"http.banner": "nginx",
		"ftp.banner":  "ProFTPD Server (office-nas) [::ffff:192.0.2.10]",
	}
	for key, w := range want {
		if conf[key] != w {
			t.Errorf("nas %s = %q, want %q", key, conf[key], w)
		}
	}
	// The http flags from the earlier #141 slice stay true.
	for _, key := range []string{"http.log_unimplemented_method_requests", "http.log_redirect_request"} {
		if conf[key] != true {
			t.Errorf("nas %s = %v, want true", key, conf[key])
		}
	}
	// Until #178 delivers the OMV page the skin is the nginx one (404 per skins_test.go): never the
	// Synology page nasLogin, which is decided out.
	if conf["http.skin"] == "nasLogin" || conf["http.skin"] == "basicLogin" || conf["http.skin"] == "" {
		t.Errorf("nas http.skin = %v, want a skin of its own (not the Synology nasLogin, not Apache-shaped basicLogin): its 404 is nginx's, see skins_test.go", conf["http.skin"])
	}
	for _, key := range []string{"ftp.enabled", "http.enabled", "ssh.enabled"} {
		if conf[key] != true {
			t.Errorf("nas %s = %v, want true", key, conf[key])
		}
	}
	// A NAS has no redis (ADR-0019, the nas table).
	if conf["redis.enabled"] != false {
		t.Errorf("nas redis.enabled = %v, want false", conf["redis.enabled"])
	}
}

func TestRenderServerBannersByteForByte(t *testing.T) {
	conf := render(t, "server", "fs-lon-04", "192.0.2.20")

	want := map[string]any{
		"ssh.version": "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13.20",
		"http.banner": "Apache/2.4.58 (Ubuntu)",
		"ftp.banner":  "(vsFTPd 3.0.5)",
	}
	for key, w := range want {
		if conf[key] != w {
			t.Errorf("server %s = %q, want %q", key, conf[key], w)
		}
	}
	for _, key := range []string{"ftp.enabled", "http.enabled", "ssh.enabled", "redis.enabled",
		"http.log_unimplemented_method_requests", "http.log_redirect_request"} {
		if conf[key] != true {
			t.Errorf("server %s = %v, want true", key, conf[key])
		}
	}
	// The Apache default-page skin is a one-file addition at image build
	// (or Shrike's); its name is the builder's to choose, but it must be
	// set and must not be a skin that says NAS.
	skin, _ := conf["http.skin"].(string)
	if skin == "" || skin == "nasLogin" || skin == "basicLogin" {
		t.Errorf("server http.skin = %q, want the Apache default-page skin", skin)
	}
}

func TestRenderRefusesAnUnknownPersona(t *testing.T) {
	if _, err := persona.Render(personaFS(), "nasx", "h", "192.0.2.1"); err == nil {
		t.Fatal("Render(nasx) = nil error, want an error")
	}
	if _, err := persona.Render(personaFS(), "base", "h", "192.0.2.1"); err == nil {
		t.Fatal("Render(base) = nil error: base.json is not a persona")
	}
}

// TestRenderLeavesNoPlaceholderBehind: every {hostname}/{address} token
// is replaced, and the logger section's ${VAR} expansions (OpenCanary's
// own, resolved from the environment at load) pass through untouched.
func TestRenderLeavesNoPlaceholderBehind(t *testing.T) {
	for _, name := range []string{"nas", "server"} {
		raw, err := persona.Render(personaFS(), name, "office-nas", "192.0.2.10")
		if err != nil {
			t.Fatalf("Render(%s): %v", name, err)
		}
		s := string(raw)
		if strings.Contains(s, "{hostname}") || strings.Contains(s, "{address}") {
			t.Errorf("%s: rendered conf still has a {hostname}/{address} token", name)
		}
		for _, v := range []string{"${MOCKINGBIRD_LOG_PATH}", "${MOCKINGBIRD_LISTEN}"} {
			if !strings.Contains(s, v) {
				t.Errorf("%s: rendered conf lost %s", name, v)
			}
		}
	}
}

// TestBakedConfIsTheNasPersonaWithPlaceholders is the drift test for
// the image's baked conf: it equals the rendered nas conf with the
// placeholder hostname and address, so an image run without a rendered
// file is still the default persona, and nothing else differs.
func TestBakedConfIsTheNasPersonaWithPlaceholders(t *testing.T) {
	baked, err := os.ReadFile(bakedConf)
	if err != nil {
		t.Fatalf("read baked conf: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(baked, &got); err != nil {
		t.Fatalf("baked conf is not JSON: %v", err)
	}
	want := render(t, "nas", persona.PlaceholderHostname, persona.PlaceholderAddress)
	if !reflect.DeepEqual(got, want) {
		var diff []string
		for k := range want {
			if !reflect.DeepEqual(got[k], want[k]) {
				diff = append(diff, k)
			}
		}
		for k := range got {
			if _, ok := want[k]; !ok {
				diff = append(diff, k)
			}
		}
		sort.Strings(diff)
		t.Fatalf("baked opencanary.conf differs from the rendered nas conf (placeholders) in keys %v", diff)
	}

	// Rendering for a real host differs from the baked file only where
	// the placeholders sit: swapping them back must give the baked conf.
	real, err := persona.Render(personaFS(), "nas", "office-nas", "192.0.2.10")
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	back := strings.ReplaceAll(string(real), "office-nas", persona.PlaceholderHostname)
	back = strings.ReplaceAll(back, "192.0.2.10", persona.PlaceholderAddress)
	var backConf map[string]any
	if err := json.Unmarshal([]byte(back), &backConf); err != nil {
		t.Fatalf("round-tripped conf is not JSON: %v", err)
	}
	if !reflect.DeepEqual(backConf, got) {
		t.Error("nas rendered for a real host differs from the baked conf by more than hostname and address")
	}
}

func TestPlaceholdersAreDocumentationAddresses(t *testing.T) {
	if !strings.HasPrefix(persona.PlaceholderAddress, "192.0.2.") {
		t.Errorf("PlaceholderAddress = %q, want an RFC 5737 192.0.2.0/24 address", persona.PlaceholderAddress)
	}
	if persona.PlaceholderHostname == "" {
		t.Error("PlaceholderHostname is empty")
	}
}

// --- slice 4: lures switched off -------------------------------------

func TestSixLuresAreOffInEveryPersonaAndTheBakedConf(t *testing.T) {
	confs := map[string]map[string]any{}
	for _, name := range names(t) {
		confs["rendered "+name] = render(t, name, "office-nas", "192.0.2.10")
	}
	baked, err := os.ReadFile(bakedConf)
	if err != nil {
		t.Fatalf("read baked conf: %v", err)
	}
	var b map[string]any
	if err := json.Unmarshal(baked, &b); err != nil {
		t.Fatalf("baked conf: %v", err)
	}
	confs["baked"] = b

	if len(confs) < 3 {
		t.Fatalf("checked %d confs, want baked plus every persona", len(confs))
	}
	for label, conf := range confs {
		for _, module := range sixOff {
			v, present := conf[module+".enabled"]
			if !present || v != false {
				t.Errorf("%s: %s.enabled = %v (present=%v), want an explicit false", label, module, v, present)
			}
		}
	}
}

// enabledPorts reads the ports of every enabled module the way
// OpenCanary does: a "<module>.enabled": true beside "<module>.port".
func enabledPorts(conf map[string]any) []int {
	var ports []int
	for k, v := range conf {
		mod, ok := strings.CutSuffix(k, ".enabled")
		if !ok || v != true {
			continue
		}
		if p, ok := conf[mod+".port"].(float64); ok {
			ports = append(ports, int(p))
		}
	}
	sort.Ints(ports)
	return ports
}

func TestPersonaPortListsMatchTheirConf(t *testing.T) {
	want := map[string][]int{
		// nas: ftp, ssh, http from OpenCanary, 445 from the SMB lure.
		"nas": {21, 22, 80, 445},
		// server adds redis (spec slice 3: 21, 22, 80, 445, 6379).
		"server": {21, 22, 80, 445, 6379},
	}
	for name, ports := range want {
		p, err := persona.Load(personaFS(), name)
		if err != nil {
			t.Fatalf("Load(%s): %v", name, err)
		}
		if !reflect.DeepEqual(p.Ports, ports) {
			t.Errorf("%s ports = %v, want %v", name, p.Ports, ports)
		}
		// The port list is the enabled OpenCanary modules plus smb's 445
		// (smb.enabled stays false in OpenCanary's own conf: the real
		// Samba lure serves it).
		conf := render(t, name, "office-nas", "192.0.2.10")
		got := append(enabledPorts(conf), 445)
		sort.Ints(got)
		if !reflect.DeepEqual(got, ports) {
			t.Errorf("%s: enabled modules' ports + 445 = %v, want the persona list %v", name, got, ports)
		}
	}
}

func TestDockerfileExposeAndReadmeDropTheSixLures(t *testing.T) {
	dockerfile, err := os.ReadFile(repoRoot + "/build/opencanary/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	var expose string
	for _, line := range strings.Split(string(dockerfile), "\n") {
		if strings.HasPrefix(line, "EXPOSE ") {
			expose += line + "\n"
		}
	}
	if expose == "" {
		t.Fatal("Dockerfile has no EXPOSE line")
	}
	for _, port := range []string{"23/tcp", "69/udp", "1433/tcp", "3306/tcp", "3389/tcp", "5060/udp"} {
		if strings.Contains(expose, port) {
			t.Errorf("Dockerfile still EXPOSEs %s", port)
		}
	}
	for _, port := range []string{"21/tcp", "22/tcp", "80/tcp", "6379/tcp"} {
		if !strings.Contains(expose, port) {
			t.Errorf("Dockerfile EXPOSE lacks %s (the union of the personas' OpenCanary ports)", port)
		}
	}

	readme, err := os.ReadFile(repoRoot + "/build/opencanary/README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "personas/") {
		t.Error("build/opencanary/README.md does not describe build/opencanary/personas/")
	}
	// The README must not list a switched-off lure's port as served.
	for _, re := range []string{`(?m)^.*\b(1433|3306|3389)\b/?(tcp)?.*\benabled\b.*$`} {
		if m := regexp.MustCompile(re).FindString(string(readme)); m != "" {
			t.Errorf("README still lists a switched-off lure as enabled: %q", m)
		}
	}
}

func TestOpenCanaryDocRecordsWhichModulesAreOffAndWhy(t *testing.T) {
	raw, err := os.ReadFile(repoRoot + "/docs/opencanary.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	if !strings.Contains(doc, "ADR-0019") {
		t.Error("docs/opencanary.md does not cite ADR-0019")
	}
	for _, module := range sixOff {
		found := false
		for _, line := range strings.Split(doc, "\n") {
			l := strings.ToLower(line)
			if strings.Contains(l, module) && (strings.Contains(l, "off") || strings.Contains(l, "disabled")) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("docs/opencanary.md does not record %s as switched off", module)
		}
	}
	if !strings.Contains(doc, "Shrike") {
		t.Error("docs/opencanary.md does not say the modules stay off until Shrike")
	}
}

// --- slice 2: the persona file schema ---------------------------------

var (
	dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	urlRe  = regexp.MustCompile(`^https://[^\s/]+/\S*$`)
)

// bannerKeys are the conf keys that carry a banner; each needs a
// source in modelled_on.
var bannerKeys = []string{"ssh.version", "http.banner", "ftp.banner"}

func TestEveryPersonaRecordsWhatItIsModelledOn(t *testing.T) {
	for _, name := range names(t) {
		p, err := persona.Load(personaFS(), name)
		if err != nil {
			t.Fatalf("Load(%s): %v", name, err)
		}
		if p.Name != name {
			t.Errorf("%s: name field = %q", name, p.Name)
		}
		m := p.ModelledOn
		if m.Distro == "" || m.Suite == "" {
			t.Errorf("%s: modelled_on needs a distro and a suite, got %q / %q", name, m.Distro, m.Suite)
		}
		if !dateRe.MatchString(m.Checked) {
			t.Errorf("%s: modelled_on.checked = %q, want YYYY-MM-DD", name, m.Checked)
		}
		for _, key := range bannerKeys {
			src, ok := m.Banners[key]
			if !ok {
				t.Errorf("%s: modelled_on has no record for %s", name, key)
				continue
			}
			if src.Package == "" || src.Version == "" {
				t.Errorf("%s: %s source needs a package and a version, got %+v", name, key, src)
			}
			if !urlRe.MatchString(src.URL) {
				t.Errorf("%s: %s source URL = %q, want a non-empty https URL", name, key, src.URL)
			}
		}
	}
}

func TestNasRecordsTheProFTPDAddressFormItConfirmed(t *testing.T) {
	p, err := persona.Load(personaFS(), "nas")
	if err != nil {
		t.Fatal(err)
	}
	ftp := p.ModelledOn.Banners["ftp.banner"]
	if strings.TrimSpace(ftp.AddressForm) == "" {
		t.Error("nas modelled_on.banners[ftp.banner].address_form is empty: the form ProFTPD 1.3.8 prints must be recorded once confirmed in a local container")
	}
}

func TestPersonaSuitesAreTheOnesTheADRNames(t *testing.T) {
	want := map[string]string{"nas": "trixie", "server": "noble"}
	for name, suite := range want {
		p, err := persona.Load(personaFS(), name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.EqualFold(p.ModelledOn.Suite, suite) {
			t.Errorf("%s suite = %q, want %q", name, p.ModelledOn.Suite, suite)
		}
	}
}
