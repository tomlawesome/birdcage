package auth_test

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/tomlawesome/birdcage/internal/auth"
)

// Issue #350, part B: when a public address is set but passkeys cannot be
// offered, the start-up log says so once, at Info, with the reason and the
// setting the address comes from.

type startLevelRecord struct {
	level slog.Level
	text  string // message plus attributes
}

type startLevelLog struct {
	mu   *sync.Mutex
	recs *[]startLevelRecord
}

func newStartLevelLog() (*slog.Logger, *startLevelLog) {
	c := &startLevelLog{mu: &sync.Mutex{}, recs: &[]startLevelRecord{}}
	return slog.New(c), c
}

func (c *startLevelLog) Enabled(context.Context, slog.Level) bool { return true }
func (c *startLevelLog) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	})
	c.mu.Lock()
	*c.recs = append(*c.recs, startLevelRecord{r.Level, b.String()})
	c.mu.Unlock()
	return nil
}
func (c *startLevelLog) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *startLevelLog) WithGroup(string) slog.Handler      { return c }

const passkeysOffPrefix = "passkeys are off: "

// offLines returns the records starting "passkeys are off: ".
func (c *startLevelLog) offLines() []startLevelRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []startLevelRecord
	for _, r := range *c.recs {
		if strings.HasPrefix(r.text, passkeysOffPrefix) {
			out = append(out, r)
		}
	}
	return out
}

func openForPasskeys(t *testing.T, cfg auth.Config) (*startLevelLog, error) {
	t.Helper()
	cfg.Key = testKey('p')
	logger, c := newStartLevelLog()
	svc, err := auth.Open(t.Context(), openDatabase(t), cfg, logger)
	if err == nil {
		svc.ReleaseCodes()
		svc.Close()
	}
	return c, err
}

func TestPasskeysOffLineGivesTheReason(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want []string // lower-case phrases, all required
	}{
		{"host name that cannot be used", "https://nas", []string{"host name", "cannot be a relying-party id", "full domain name"}},
		{"IP address", "https://192.0.2.10", []string{"ip address", "domain name"}},
		{"IPv6 address", "https://[2001:db8::1]", []string{"ip address", "domain name"}},
		{"plain http", "http://birdcage.example.com", []string{"https"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, err := openForPasskeys(t, auth.Config{PublicURL: tc.url})
			if err != nil {
				t.Fatalf("auth.Open: %v", err)
			}
			lines := c.offLines()
			if len(lines) != 1 {
				t.Fatalf("got %d %q lines, want exactly 1: %+v", len(lines), passkeysOffPrefix, lines)
			}
			if lines[0].level != slog.LevelInfo {
				t.Errorf("level = %v, want Info", lines[0].level)
			}
			low := strings.ToLower(lines[0].text)
			for _, w := range tc.want {
				if !strings.Contains(low, w) {
					t.Errorf("line lacks %q: %q", w, lines[0].text)
				}
			}
			if !strings.Contains(lines[0].text, "BIRDCAGE_PUBLIC_URL") {
				t.Errorf("line does not name BIRDCAGE_PUBLIC_URL: %q", lines[0].text)
			}
		})
	}
}

// Only the host-refused case carries the library's own reason.
func TestPasskeysOffHostRefusedCarriesTheLibraryReason(t *testing.T) {
	c, err := openForPasskeys(t, auth.Config{PublicURL: "https://nas"})
	if err != nil {
		t.Fatalf("auth.Open: %v", err)
	}
	lines := c.offLines()
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %+v", len(lines), lines)
	}
	if !strings.Contains(lines[0].text, `"nas"`) {
		t.Errorf("line does not carry the library's reason naming the host %q: %q", "nas", lines[0].text)
	}
}

func TestNoPasskeysOffLineWhenReadyOrNoAddress(t *testing.T) {
	for _, tc := range []struct{ name, url string }{
		{"ready", "https://birdcage.example.com"},
		{"ready on localhost over http", "http://localhost"},
		{"no public address", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := openForPasskeys(t, auth.Config{PublicURL: tc.url})
			if err != nil {
				t.Fatalf("auth.Open: %v", err)
			}
			if lines := c.offLines(); len(lines) != 0 {
				t.Errorf("got %+v, want no %q line", lines, passkeysOffPrefix)
			}
		})
	}
}

// Start-up succeeds or fails as before: an address that cannot do passkeys
// still starts under the default rule, and the required setting still
// refuses with its own error.
func TestPasskeysOffDoesNotChangeStartUpOutcome(t *testing.T) {
	if _, err := openForPasskeys(t, auth.Config{PublicURL: "https://192.0.2.10"}); err != nil {
		t.Errorf("start on an IP address = %v, want success", err)
	}
	_, err := openForPasskeys(t, auth.Config{PublicURL: "https://192.0.2.10", AdminPasskeyOverride: "required"})
	if err == nil || !strings.Contains(err.Error(), "BIRDCAGE_AUTH_ADMIN_PASSKEY=required") {
		t.Errorf("start with required on an IP address = %v, want the admin-passkey refusal", err)
	}
}

// B6: nothing from the address but its host reaches the log line, which must
// exist for the check to mean anything.
func TestPasskeysOffLineLeaksNothingFromTheAddress(t *testing.T) {
	for _, tc := range []struct{ name, url string }{
		{"IP", "https://fakeuser:fakepass-1234@192.0.2.10/signin?token=fake-query-5678"},
		{"host refused", "https://fakeuser:fakepass-1234@nas/signin?token=fake-query-5678"},
		{"insecure", "http://fakeuser:fakepass-1234@birdcage.example.com/signin?token=fake-query-5678"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := openForPasskeys(t, auth.Config{PublicURL: tc.url})
			if err != nil {
				t.Fatalf("auth.Open: %v", err)
			}
			lines := c.offLines()
			if len(lines) != 1 {
				t.Fatalf("got %d %q lines, want exactly 1: %+v", len(lines), passkeysOffPrefix, lines)
			}
			for _, secret := range []string{"fakeuser", "fakepass-1234", "fake-query-5678", "token="} {
				if strings.Contains(lines[0].text, secret) {
					t.Errorf("line contains %q: %q", secret, lines[0].text)
				}
			}
		})
	}
}
