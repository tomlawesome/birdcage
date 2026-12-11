package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := Handler()
	if err != nil {
		t.Fatalf("Handler() = %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

// TestShellCarriesCSPAndReferrerPolicy pins issue #218 for GET /.
func TestShellCarriesCSPAndReferrerPolicy(t *testing.T) {
	rec := serve(t, "/")
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("Content-Security-Policy = %q, want it to contain %q", csp, want)
		}
	}
	if strings.Contains(csp, "'unsafe-inline'") && !strings.Contains(csp, "style-src") {
		t.Errorf("Content-Security-Policy = %q: 'unsafe-inline' would apply to scripts", csp)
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
}

// TestShellIsNotCachedWithoutRevalidation pins index.html to no-cache.
func TestShellIsNotCachedWithoutRevalidation(t *testing.T) {
	rec := serve(t, "/")
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control on / = %q, want %q", got, "no-cache")
	}
}

// TestAssetsAreImmutable pins hashed assets to a long immutable cache.
// dist/ holds only .gitkeep in a checkout with no frontend build, so
// there is no real hashed asset to request; the path below is a
// representative Vite-style name and the headers must be set by path
// prefix, not only when the file exists.
func TestAssetsAreImmutable(t *testing.T) {
	rec := serve(t, "/assets/index-3f9a1c2b.js")
	cc := rec.Header().Get("Cache-Control")
	for _, want := range []string{"immutable", "max-age=31536000"} {
		if !strings.Contains(cc, want) {
			t.Errorf("Cache-Control on /assets/ = %q, want it to contain %q", cc, want)
		}
	}
}
