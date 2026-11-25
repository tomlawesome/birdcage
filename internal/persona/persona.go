// Package persona loads and renders the lure personas of ADR-0019: one
// JSON file per persona under build/opencanary/personas/, merged over a
// shared base.json, with the canary's hostname and address filled in.
package persona

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"sort"
	"strings"
)

// The values the image's baked opencanary.conf carries where a rendered
// conf has the canary's own hostname and address (RFC 5737 range).
const (
	PlaceholderHostname = "canary-host"
	PlaceholderAddress  = "192.0.2.1"
)

const baseFile = "base"

// BannerSource records where one banner string came from.
type BannerSource struct {
	Package     string `json:"package"`
	Version     string `json:"version"`
	URL         string `json:"url"`
	AddressForm string `json:"address_form,omitempty"`
}

// ModelledOn is the record of what a persona imitates.
type ModelledOn struct {
	// Distro is machine-readable: the key banner-currency-check.py and
	// scripts/banner-currency-suites.json use ("debian" or "ubuntu").
	Distro string `json:"distro"`
	// Description is the human-readable name of the product imitated.
	Description string                  `json:"description,omitempty"`
	Suite       string                  `json:"suite"`
	Checked     string                  `json:"checked"`
	Banners     map[string]BannerSource `json:"banners"`
}

// Persona is one persona file.
type Persona struct {
	Name       string         `json:"name"`
	Ports      []int          `json:"ports"`
	Conf       map[string]any `json:"conf"`
	ModelledOn ModelledOn     `json:"modelled_on"`
}

// Names lists the personas in fsys (every *.json except base.json), sorted.
func Names(fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || n == baseFile {
			continue
		}
		names = append(names, n)
	}
	sort.Strings(names)
	return names, nil
}

// Load reads one persona file. base is not a persona.
func Load(fsys fs.FS, name string) (Persona, error) {
	var p Persona
	if name == baseFile || name == "" || strings.ContainsAny(name, "/\\.") {
		return p, fmt.Errorf("unknown persona %q", name)
	}
	raw, err := fs.ReadFile(fsys, name+".json")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return p, fmt.Errorf("unknown persona %q", name)
		}
		return p, err
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("persona %s: %w", name, err)
	}
	if p.Name != name {
		return p, fmt.Errorf("persona file %s.json names itself %q", name, p.Name)
	}
	return p, nil
}

// Render returns the OpenCanary conf for a persona as JSON: base.json with
// the persona's conf merged over it, {hostname} and {address} filled in.
func Render(fsys fs.FS, name, hostname, address string) ([]byte, error) {
	p, err := Load(fsys, name)
	if err != nil {
		return nil, err
	}
	if hostname == "" || address == "" {
		return nil, errors.New("persona render needs a hostname and an address")
	}
	raw, err := fs.ReadFile(fsys, baseFile+".json")
	if err != nil {
		return nil, err
	}
	var conf map[string]any
	if err := json.Unmarshal(raw, &conf); err != nil {
		return nil, fmt.Errorf("base.json: %w", err)
	}
	for k, v := range p.Conf {
		if _, ok := conf[k]; !ok {
			return nil, fmt.Errorf("persona %s sets %q, which base.json does not know", name, k)
		}
		conf[k] = v
	}
	// {mapped_address} is the address as a dual-stack listener prints it: an
	// IPv4 address gets the ::ffff: prefix, an IPv6 one is left alone.
	mapped := address
	if ip, err := netip.ParseAddr(address); err == nil && ip.Is4() {
		mapped = "::ffff:" + address
	}
	r := strings.NewReplacer("{hostname}", hostname, "{address}", address, "{mapped_address}", mapped)
	for k, v := range conf {
		if s, ok := v.(string); ok {
			conf[k] = r.Replace(s)
		}
	}
	return json.MarshalIndent(conf, "", "    ")
}
