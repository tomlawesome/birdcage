package agentkind

import (
	"strings"
	"testing"
)

func TestHoneypotIsValid(t *testing.T) {
	if !Valid(Honeypot) {
		t.Fatal("Valid(Honeypot) = false, want true")
	}
}

func TestUnknownKindIsInvalid(t *testing.T) {
	if Valid(Kind("seagull")) {
		t.Fatal("Valid(\"seagull\") = true, want false")
	}
	if Valid(Kind("")) {
		t.Fatal(`Valid("") = true, want false`)
	}
}

func TestLookupHoneypot(t *testing.T) {
	p, ok := Lookup(Honeypot)
	if !ok {
		t.Fatal("Lookup(Honeypot) ok = false, want true")
	}
	// #141 slice 4: the six switched-off lures are not in the list.
	for _, port := range strings.Split(p.Ports, ",") {
		switch port {
		case "23", "69", "1433", "3306", "3389", "5060":
			t.Errorf("Ports = %q still carries switched-off lure port %s", p.Ports, port)
		}
	}
	if p.DefaultImage != "mockingbird:latest" {
		t.Errorf("DefaultImage = %q, want %q", p.DefaultImage, "mockingbird:latest")
	}
	if p.ImageEnv != "MOCKINGBIRD_IMAGE" {
		t.Errorf("ImageEnv = %q, want %q", p.ImageEnv, "MOCKINGBIRD_IMAGE")
	}
}

func TestLookupUnknownKind(t *testing.T) {
	p, ok := Lookup(Kind("seagull"))
	if ok {
		t.Fatal("Lookup(\"seagull\") ok = true, want false")
	}
	if p != (Profile{}) {
		t.Errorf("Lookup(\"seagull\") profile = %+v, want zero value", p)
	}
}

func TestKindsIncludesHoneypot(t *testing.T) {
	ks := Kinds()
	if len(ks) == 0 {
		t.Fatal("Kinds() is empty")
	}
	found := false
	for _, k := range ks {
		if k == Honeypot {
			found = true
		}
		if !Valid(k) {
			t.Errorf("Kinds() returned %q, which Valid rejects", k)
		}
	}
	if !found {
		t.Error("Kinds() does not include Honeypot")
	}
}

func TestScannerIsValid(t *testing.T) {
	if !Valid(Scanner) {
		t.Fatal("Valid(Scanner) = false, want true")
	}
}

// TestLookupScannerAcceptsEmptyPorts is #108's own instruction (plan
// section 6): "confirm store.Provision accepts an empty port list".
// Scanner's Ports is "" -- Nightjar listens on nothing -- and this
// proves the profile itself carries that rather than a placeholder port.
func TestLookupScannerAcceptsEmptyPorts(t *testing.T) {
	p, ok := Lookup(Scanner)
	if !ok {
		t.Fatal("Lookup(Scanner) ok = false, want true")
	}
	if p.Ports != "" {
		t.Errorf("Ports = %q, want empty (Nightjar has no listener)", p.Ports)
	}
	if p.DefaultImage != "nightjar:latest" {
		t.Errorf("DefaultImage = %q, want %q", p.DefaultImage, "nightjar:latest")
	}
	if p.ImageEnv != "NIGHTJAR_IMAGE" {
		t.Errorf("ImageEnv = %q, want %q", p.ImageEnv, "NIGHTJAR_IMAGE")
	}
}

func TestKindsIncludesScanner(t *testing.T) {
	found := false
	for _, k := range Kinds() {
		if k == Scanner {
			found = true
		}
	}
	if !found {
		t.Error("Kinds() does not include Scanner")
	}
}
