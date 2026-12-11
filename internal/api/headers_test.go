package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestJSONResponsesCarrySecurityHeaders pins issue #218: every JSON
// response written by writeJSON must not be cached and must not be
// content-sniffed.
func TestJSONResponsesCarrySecurityHeaders(t *testing.T) {
	h := newHandler(openTempDB(t), time.Now, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/canaries", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want %q", got, "no-store")
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want %q", got, "nosniff")
	}
}
