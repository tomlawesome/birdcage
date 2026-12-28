package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const testAsset = "/assets/index-3f9a1c2b.js"

// testDist is a minimal built frontend: a shell with no inline script
// and one hashed asset.
func testDist() fstest.MapFS {
	return fstest.MapFS{
		"index.html": {Data: []byte(`<!doctype html><html><head></head><body><div id="root"></div>` +
			`<script type="module" src="` + testAsset + `"></script></body></html>`)},
		"assets/index-3f9a1c2b.js": {Data: []byte(`console.log("app");`)},
	}
}

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handlerFor(testDist()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// shellPaths are every request that is answered with index.html: the
// shell itself, an SPA route, and a missing asset that falls back to it.
var shellPaths = []string{"/", "/index.html", "/visitors", "/assets/missing.js"}

func TestRealAssetIsImmutable(t *testing.T) {
	rec := get(t, testAsset)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	const want = "public, max-age=31536000, immutable"
	if got := rec.Header().Get("Cache-Control"); got != want {
		t.Errorf("Cache-Control = %q, want %q", got, want)
	}
}

func TestShellResponsesAreNoCache(t *testing.T) {
	for _, p := range shellPaths {
		t.Run(p, func(t *testing.T) {
			cc := get(t, p).Header().Get("Cache-Control")
			if cc != "no-cache" {
				t.Errorf("Cache-Control = %q, want %q", cc, "no-cache")
			}
			if strings.Contains(cc, "immutable") {
				t.Errorf("shell served for %s must never be immutable", p)
			}
		})
	}
}

func TestShellResponsesCarryCSPAndReferrerPolicy(t *testing.T) {
	for _, p := range shellPaths {
		t.Run(p, func(t *testing.T) {
			rec := get(t, p)
			csp := rec.Header().Get("Content-Security-Policy")
			for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'"} {
				if !strings.Contains(csp, want) {
					t.Errorf("Content-Security-Policy = %q, want it to contain %q", csp, want)
				}
			}
			for _, d := range strings.Split(csp, ";") {
				d = strings.TrimSpace(d)
				if (strings.HasPrefix(d, "script-src") || strings.HasPrefix(d, "default-src")) && strings.Contains(d, "'unsafe-inline'") {
					t.Errorf("directive %q allows inline script", d)
				}
			}
			if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
				t.Errorf("Referrer-Policy = %q, want %q", got, "no-referrer")
			}
		})
	}
}

func TestEveryWebResponseIsNoSniff(t *testing.T) {
	for _, p := range append([]string{testAsset}, shellPaths...) {
		t.Run(p, func(t *testing.T) {
			if got := get(t, p).Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want %q", got, "nosniff")
			}
		})
	}
}
