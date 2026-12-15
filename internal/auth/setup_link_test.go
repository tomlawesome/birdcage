package auth_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// Issue #324: the line that hands out the first-admin setup code carries a
// full URL built from BIRDCAGE_PUBLIC_URL with the code in the fragment, and
// still names the plain code. With no public URL the line is as it was.
// No new signature: auth.Config.PublicURL already exists.

const setupLineTail = " (valid until an account exists or this process restarts)"

func setupLines(c *logCapture) []string {
	var out []string
	for _, l := range c.all() {
		if strings.Contains(l, "setup code") && strings.Contains(l, "no account exists yet") {
			out = append(out, l)
		}
	}
	return out
}

func TestSetupCodeLineCarriesALinkWhenAPublicURLIsSet(t *testing.T) {
	for _, tc := range []struct{ name, publicURL, wantBase string }{
		{"plain origin", "https://bc.example.net", "https://bc.example.net/setup"},
		{"trailing slash", "https://bc.example.net/", "https://bc.example.net/setup"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logger, capture := newLogCapture()
			svc, err := auth.Open(t.Context(), openDatabase(t), auth.Config{Key: testKey('a'), PublicURL: tc.publicURL}, logger)
			if err != nil {
				t.Fatalf("auth.Open: %v", err)
			}
			t.Cleanup(svc.Close)
			svc.ReleaseCodes()
			codes := capture.setupCodes()
			if len(codes) != 1 {
				t.Fatalf("setup codes = %v, want exactly one", codes)
			}
			lines := setupLines(capture)
			if len(lines) != 1 {
				t.Fatalf("setup lines = %v, want exactly one", lines)
			}
			code := codes[0]
			if want := tc.wantBase + "#code=" + code; !strings.Contains(lines[0], want) {
				t.Errorf("line %q does not contain the link %q", lines[0], want)
			}
			if strings.Contains(lines[0], "?") {
				t.Errorf("line %q puts something in a query string; the code belongs in the fragment", lines[0])
			}
			// The plain code stays for someone typing it on another device.
			if !strings.Contains(lines[0], "with setup code "+code) {
				t.Errorf("line %q lost the plain \"with setup code %s\"", lines[0], code)
			}
		})
	}
}

// Guard (passes today): with no public URL the line is exactly as before,
// and no address is guessed.
func TestSetupCodeLineIsUnchangedWithoutAPublicURL(t *testing.T) {
	logger, capture := newLogCapture()
	svc, err := auth.Open(t.Context(), openDatabase(t), auth.Config{Key: testKey('a')}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()
	codes := capture.setupCodes()
	lines := setupLines(capture)
	if len(codes) != 1 || len(lines) != 1 {
		t.Fatalf("codes=%v lines=%v, want one each", codes, lines)
	}
	want := "no account exists yet -- create the first admin with setup code " + codes[0] + setupLineTail
	if lines[0] != want {
		t.Errorf("line = %q, want %q", lines[0], want)
	}
}

// No request the service handles puts the code in its log or in what the
// server sees: a browser never sends the fragment, so opening the link
// requests plain /setup. Every log line except the announcement must be free
// of the code, and so must the request line the server received.
func TestOpeningTheSetupLinkLeavesTheCodeOutOfEveryRequestLog(t *testing.T) {
	logger, capture := newLogCapture()
	database := openDatabase(t)
	svc, err := auth.Open(t.Context(), database, auth.Config{Key: testKey('a'), PublicURL: "https://bc.example.net"}, logger)
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	t.Cleanup(svc.Close)
	svc.ReleaseCodes()
	codes := capture.setupCodes()
	if len(codes) != 1 {
		t.Fatalf("setup codes = %v, want one", codes)
	}
	code := codes[0]

	var seen []string
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.RequestURI+" "+r.Referer())
		_, _ = io.WriteString(w, "ok")
	})
	server := httptest.NewServer(svc.Wrap(mux))
	t.Cleanup(server.Close)

	for _, target := range []string{"/setup#code=" + code, "/api/auth/session", "/"} {
		resp, err := http.Get(server.URL + target)
		if err != nil {
			t.Fatalf("GET %s: %v", target, err)
		}
		_ = resp.Body.Close()
	}
	for _, s := range seen {
		if strings.Contains(s, code) {
			t.Errorf("the server saw the code in %q", s)
		}
	}
	for _, l := range capture.all() {
		if strings.Contains(l, code) && !strings.Contains(l, "no account exists yet") {
			t.Errorf("a log line other than the announcement carries the setup code: %q", l)
		}
	}
	if lines := setupLines(capture); len(lines) != 1 {
		t.Errorf("announcement lines = %d, want 1 (the code is announced once)", len(lines))
	}
}
