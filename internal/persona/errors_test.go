package persona_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tomlawesome/birdcage/internal/persona"
)

const goodBase = `{"device.node_id": "{hostname}", "ftp.banner": "{address}/{mapped_address}"}`

func mapFS(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

// brokenFS fails to list its root.
type brokenFS struct{}

var errBroken = errors.New("disk on fire")

func (brokenFS) Open(string) (fs.File, error) { return nil, errBroken }

func TestNamesSkipsBaseAndNonJSONAndReportsAListingError(t *testing.T) {
	fsys := mapFS(map[string]string{"base.json": "{}", "zeta.json": "{}", "alpha.json": "{}", "README.md": "x", "sub/x.json": "{}"})
	got, err := persona.Names(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "alpha,zeta" {
		t.Errorf("Names = %v, want [alpha zeta] (sorted, no base, no non-json, no directories)", got)
	}
	if _, err := persona.Names(brokenFS{}); !errors.Is(err, errBroken) {
		t.Errorf("Names on an unreadable fs: err = %v, want the listing error", err)
	}
}

func TestLoadRefusesWhatIsNotAPersona(t *testing.T) {
	fsys := mapFS(map[string]string{
		"base.json":   goodBase,
		"broken.json": "{not json",
		"liar.json":   `{"name": "someone-else", "ports": [22]}`,
		"ok.json":     `{"name": "ok", "ports": [22, 80]}`,
	})
	for _, name := range []string{"base", "", "../etc", "a/b", `a\b`, "v1.2", "missing"} {
		if _, err := persona.Load(fsys, name); err == nil || !strings.Contains(err.Error(), "unknown persona") {
			t.Errorf("Load(%q): err = %v, want an unknown-persona error", name, err)
		}
	}
	if _, err := persona.Load(fsys, "broken"); err == nil || !strings.Contains(err.Error(), "persona broken") {
		t.Errorf("Load(broken): err = %v, want a parse error naming the persona", err)
	}
	if _, err := persona.Load(fsys, "liar"); err == nil || !strings.Contains(err.Error(), `names itself "someone-else"`) {
		t.Errorf("Load(liar): err = %v, want a name-mismatch error", err)
	}
	if _, err := persona.Load(brokenFS{}, "ok"); !errors.Is(err, errBroken) {
		t.Errorf("Load on an unreadable fs: err = %v, want the read error (not 'unknown persona')", err)
	}
	p, err := persona.Load(fsys, "ok")
	if err != nil || len(p.Ports) != 2 || p.Ports[1] != 80 {
		t.Errorf("Load(ok) = %+v, %v; want ports [22 80]", p, err)
	}
}

func TestRenderRefusesBrokenInputsAndFillsPlaceholders(t *testing.T) {
	persona1 := `{"name": "p", "ports": [22], "conf": {"device.node_id": "{hostname}"}}`
	ok := mapFS(map[string]string{"base.json": goodBase, "p.json": persona1})

	if _, err := persona.Render(ok, "p", "", "192.0.2.5"); err == nil || !strings.Contains(err.Error(), "hostname and an address") {
		t.Errorf("empty hostname: err = %v", err)
	}
	if _, err := persona.Render(ok, "p", "host", ""); err == nil || !strings.Contains(err.Error(), "hostname and an address") {
		t.Errorf("empty address: err = %v", err)
	}
	if _, err := persona.Render(mapFS(map[string]string{"p.json": persona1}), "p", "host", "192.0.2.5"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing base.json: err = %v, want not-exist", err)
	}
	if _, err := persona.Render(mapFS(map[string]string{"base.json": "{oops", "p.json": persona1}), "p", "host", "192.0.2.5"); err == nil || !strings.Contains(err.Error(), "base.json") {
		t.Errorf("bad base.json: err = %v, want an error naming base.json", err)
	}
	unknownKey := mapFS(map[string]string{"base.json": goodBase, "p.json": `{"name": "p", "conf": {"nope.enabled": true}}`})
	if _, err := persona.Render(unknownKey, "p", "host", "192.0.2.5"); err == nil || !strings.Contains(err.Error(), `"nope.enabled"`) {
		t.Errorf("conf key absent from base: err = %v, want an error naming it", err)
	}

	out, err := persona.Render(ok, "p", "host-1", "192.0.2.5")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"device.node_id": "host-1"`, `"ftp.banner": "192.0.2.5/::ffff:192.0.2.5"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("rendered conf lacks %s:\n%s", want, out)
		}
	}
	// An IPv6 address is not given the IPv4-mapped prefix.
	out, err = persona.Render(ok, "p", "host-1", "2001:db8::5")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"ftp.banner": "2001:db8::5/2001:db8::5"`) {
		t.Errorf("IPv6 render wrong:\n%s", out)
	}
}
