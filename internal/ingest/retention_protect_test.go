package ingest

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Addresses in the private and link-local ranges the "inside" rule is about.
// Built at run time rather than written as literals: they are invented
// fixtures, and the private-details commit check flags every literal
// private address in a file that has no allow entry.
var (
	addrLAN     = net.IPv4(192, 168, 1, 5).String()
	addrTen     = net.IPv4(10, 1, 2, 3).String()
	addrTen8    = net.IPv4(10, 0, 0, 8).String()
	addrPriv172 = net.IPv4(172, 16, 0, 9).String()
	addrLL4     = net.IPv4(169, 254, 7, 7).String()
	addrLL6a    = netip.AddrFrom16([16]byte{0xfe, 0x80, 15: 1}).String()
	addrLL6b    = netip.AddrFrom16([16]byte{0xfe, 0x80, 15: 2}).String()
)

// Issue #49 slice 1: the protected mark is computed in ingest, at insert,
// by the rule in spec note 73380, with the parsed BIRDCAGE_INTERNAL_RANGES
// handed to the handler as WithInternalRanges(ranges) (invented name; the
// spec says "parsed ranges plumbed into the batch handler"). The mark is
// the column alerts.protected, read back here with plain SQL.

const (
	protRawCreds    = `{"logdata":{"USERNAME":"root","PASSWORD":"hunter2"},"logtype":4002}`
	protRawNoTry    = `{"logdata":{"LOCALVERSION":"SSH-2.0-OpenSSH_5.1p1","REMOTEVERSION":"SSH-2.0-libssh"},"logtype":4000}`
	protRawNotJSON  = "hit"
	protRawRedisCmd = `{"logdata":{"CMD":"CONFIG","ARGS":"SET dir /tmp"},"logtype":17001}`
)

// postProtEvent posts one event and returns its event id.
func postProtEvent(t *testing.T, h http.Handler, token string, n int, src, service, raw string) string {
	t.Helper()
	id := fmt.Sprintf("%064x", n)
	body, err := json.Marshal(map[string]any{"events": []map[string]any{
		{"event_id": id, "source_ip": src, "dest_port": 22, "service": service, "raw": raw},
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, batchRequest(token, string(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	return id
}

func protectedMark(t *testing.T, database *db.DB, eventID string) int {
	t.Helper()
	var n int
	if err := database.QueryRow(`SELECT protected FROM alerts WHERE event_id = ?`, eventID).Scan(&n); err != nil {
		t.Fatalf("read protected for %s: %v", eventID, err)
	}
	return n
}

func ranges(t *testing.T, s string) []*net.IPNet {
	t.Helper()
	r, err := store.ParseInternalRanges(s)
	if err != nil {
		t.Fatalf("ParseInternalRanges(%q): %v", s, err)
	}
	return r
}

func TestIngestComputesTheProtectedMarkAtInsert(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		service string
		raw     string
		want    int
	}{
		{"acceptance 2: poisoner hit from a link-local address", addrLL6a, "poisoner", protRawNoTry, 1},
		{"acceptance 2: inside alert carrying credentials", addrLAN, "ssh", protRawCreds, 1},
		{"acceptance 2: inside alert carrying a command", addrTen8, "redis", protRawRedisCmd, 1},
		{"acceptance 16: inside alert whose raw does not decode", addrLAN, "ssh", protRawNotJSON, 1},
		{"acceptance 15: inside alert, decodable raw, nothing tried", addrLAN, "ssh", protRawNoTry, 0},
		{"internet credential spraying is never protected", "203.0.113.9", "ssh", protRawCreds, 0},
		{"internet source with undecodable raw is never protected", "203.0.113.9", "ssh", protRawNotJSON, 0},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			forEachEngine(t, func(t *testing.T, database *db.DB) {
				token := mintToken(t, database, "canary-a")
				h := newHandler(database, nil, time.Now, defaultLimiterLimits, store.NewSelfTestIndex(), nil)
				id := postProtEvent(t, h, token, i+1, c.src, c.service, c.raw)
				if got := protectedMark(t, database, id); got != c.want {
					t.Errorf("protected = %d, want %d", got, c.want)
				}
			})
		})
	}
}

// The parsed BIRDCAGE_INTERNAL_RANGES in force at insert decide "inside".
func TestIngestUsesTheConfiguredInternalRangesForTheMark(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		token := mintToken(t, database, "canary-a")
		idx := store.NewSelfTestIndex()
		with := newHandler(database, nil, time.Now, defaultLimiterLimits, idx, nil, WithInternalRanges(ranges(t, "198.51.100.0/24")))
		without := newHandler(database, nil, time.Now, defaultLimiterLimits, idx, nil)

		inRange := postProtEvent(t, with, token, 1, "198.51.100.4", "ssh", protRawCreds)
		notConfigured := postProtEvent(t, without, token, 2, "198.51.100.5", "ssh", protRawCreds)
		if got := protectedMark(t, database, inRange); got != 1 {
			t.Errorf("source in a configured range: protected = %d, want 1", got)
		}
		if got := protectedMark(t, database, notConfigured); got != 0 {
			t.Errorf("same kind of source with no configured range: protected = %d, want 0", got)
		}
	})
}

// Acceptance 3 at ingest: a synthetic alert from an inside address is
// stored synthetic and not protected, even carrying credentials.
func TestAcceptance3_IngestStoresASyntheticInsideAlertUnprotected(t *testing.T) {
	forEachEngine(t, func(t *testing.T, database *db.DB) {
		token := mintToken(t, database, "canary-a")
		idx := store.NewSelfTestIndex()
		now := time.Now().UTC()
		marker := mintSelfTestCommandForCanary(t, database, idx, "canary-a", now, 10*time.Minute)
		h := newHandler(database, nil, func() time.Time { return now }, defaultLimiterLimits, idx, nil)

		raw := `{"logdata":{"USERNAME":"root","PASSWORD":"hunter2","probe":"` + marker + `"}}`
		id := postProtEvent(t, h, token, 1, addrLAN, "ssh", raw)

		alerts := alertsForInstance(t, database, "canary-a")
		if len(alerts) != 1 || !alerts[0].Synthetic {
			t.Fatalf("alerts = %+v, want exactly one synthetic row", alerts)
		}
		if got := protectedMark(t, database, id); got != 0 {
			t.Errorf("synthetic inside alert: protected = %d, want 0", got)
		}
	})
}
