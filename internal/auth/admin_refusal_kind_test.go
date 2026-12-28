package auth_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// refusal is the parts of an admin refusal's problem document these tests read.
type refusal struct {
	Type      string `json:"type"`
	Detail    string `json:"detail"`
	PublicURL string `json:"public_url"`
}

func (r refusal) kind() string {
	if i := strings.Index(r.Type, "#"); i >= 0 {
		return r.Type[i+1:]
	}
	return ""
}

func decodeRefusal(t *testing.T, body string) (refusal, map[string]any) {
	t.Helper()
	var r refusal
	var raw map[string]any
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("refusal body is not JSON: %v; body=%s", err, body)
	}
	_ = json.Unmarshal([]byte(body), &raw)
	return r, raw
}

// #235 PF1-F1: with no usable public URL a signed-in admin's write is refused
// with kind admin-writes-off and a detail naming BIRDCAGE_PUBLIC_URL.
func TestAdminRefusalWithoutPublicURLIsAdminWritesOff(t *testing.T) {
	database := openDatabase(t)
	seedCanary(t, database)
	sys, _ := startAdminSystemWith(t, database, testKey('a'), false)
	admin := sys.signInFirstAdmin(t)
	for _, r := range adminRoutes {
		status, body := adminCall(t, admin, sys.server.URL, r, originOf(sys))
		if status != http.StatusForbidden {
			t.Fatalf("%s %s: status %d, want 403; body=%s", r.method, r.path, status, body)
		}
		p, raw := decodeRefusal(t, body)
		if p.kind() != "admin-writes-off" {
			t.Errorf("%s %s: kind %q, want admin-writes-off; body=%s", r.method, r.path, p.kind(), body)
		}
		if !strings.Contains(p.Detail, "BIRDCAGE_PUBLIC_URL") {
			t.Errorf("%s %s: detail %q does not name BIRDCAGE_PUBLIC_URL", r.method, r.path, p.Detail)
		}
		if _, has := raw["public_url"]; has {
			t.Errorf("%s %s: admin-writes-off carries public_url; body=%s", r.method, r.path, body)
		}
	}
}

// #235 PF1-F1: a public URL is set but the request's origin is another
// address: kind wrong-address, with public_url the configured origin.
func TestAdminRefusalAtAnotherAddressIsWrongAddress(t *testing.T) {
	database := openDatabase(t)
	seedCanary(t, database)
	sys, _ := startAdminSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	headers := map[string]map[string]string{
		"foreign Origin":     {csrfHeader: csrfValue, "Origin": "https://evil.example.net"},
		"no Origin, cross":   {csrfHeader: csrfValue, "Sec-Fetch-Site": "cross-site"},
		"no Origin, no meta": {csrfHeader: csrfValue},
	}
	for name, header := range headers {
		for _, r := range adminRoutes {
			status, body := adminCall(t, admin, sys.server.URL, r, header)
			if status != http.StatusForbidden {
				t.Fatalf("%s %s (%s): status %d, want 403; body=%s", r.method, r.path, name, status, body)
			}
			p, _ := decodeRefusal(t, body)
			if p.kind() != "wrong-address" {
				t.Errorf("%s %s (%s): kind %q, want wrong-address; body=%s", r.method, r.path, name, p.kind(), body)
			}
			if p.PublicURL != sys.server.URL {
				t.Errorf("%s %s (%s): public_url %q, want %q", r.method, r.path, name, p.PublicURL, sys.server.URL)
			}
		}
	}
}

// #235 PF1-F1: the non-admin refusal keeps kind "forbidden" and its detail, and
// never carries public_url. (A missing X-Requested-With is answered by the
// sign-in gate before this guard, so it is not covered here.)
func TestAdminOtherRefusalsKeepKindAndDetail(t *testing.T) {
	database := openDatabase(t)
	seedCanary(t, database)
	sys, _ := startAdminSystem(t, database, testKey('a'))
	admin := sys.signInFirstAdmin(t)
	plain := sys.signInPlainUser(t, admin)

	cases := []struct {
		name   string
		client *http.Client
		header map[string]string
		detail string
	}{
		{"not an admin", plain, originOf(sys), "this route needs an admin account"},
	}
	for _, c := range cases {
		status, body := adminCall(t, c.client, sys.server.URL, adminRoutes[0], c.header)
		if status != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403; body=%s", c.name, status, body)
		}
		p, raw := decodeRefusal(t, body)
		if p.kind() != "forbidden" || p.Detail != c.detail {
			t.Errorf("%s: kind %q detail %q, want forbidden / %q", c.name, p.kind(), p.Detail, c.detail)
		}
		if _, has := raw["public_url"]; has {
			t.Errorf("%s: carries public_url; body=%s", c.name, body)
		}
	}
}
