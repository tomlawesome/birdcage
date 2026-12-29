package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tomlawesome/birdcage/internal/phonealert"
)

// TestAlertsTestCommandAuditFails: the command prints what the servers said,
// then the error, and fails, when only the audit row could not be written.
func TestAlertsTestCommandAuditFails(t *testing.T) {
	path := readyDBPath(t)
	t.Setenv(envDBPath, path)
	if _, err := openAlertsDB(t, path).Exec(`CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'no audit today'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(server.Close)
	setAlertEnv(t, ntfySettings(t, server.URL))

	code, stdout, text := runAlertsCommand(t, "test")
	if code != 1 {
		t.Errorf("exit code %d, want 1; output:\n%s", code, text)
	}
	accepted := strings.Index(stdout, "ntfy: Accepted by the server; check your phone.\napprise: not set up\n")
	failed := strings.Index(stdout, "phone alerts: record the test")
	if accepted < 0 || failed < accepted {
		t.Errorf("want the results and then the error:\n%s", text)
	}
}

// TestAlertResultText holds the command's sentence for every fixed reason
// (docs/configuration.md, "Checking phone alerts work").
func TestAlertResultText(t *testing.T) {
	status := 418
	for reason, want := range map[phonealert.Reason]string{
		phonealert.ReasonNotSetUp:      "not set up",
		phonealert.ReasonNameNotFound:  "the server's name was not found",
		phonealert.ReasonCannotConnect: "could not connect to the server",
		phonealert.ReasonTimedOut:      "the server did not answer in 10 seconds",
		phonealert.ReasonCertificate:   "the server's certificate is not trusted",
		phonealert.ReasonRedirected:    "the server redirected; set its final address",
		phonealert.ReasonCredential:    "the credential sentence",
		phonealert.ReasonNotFound:      "the server has nothing at this address",
		phonealert.ReasonRateLimited:   "the server is limiting how often birdcage may send",
		phonealert.ReasonServerError:   "the server had an error",
		phonealert.ReasonServiceFailed: "Apprise reported a failed service, or no service has the tag",
		phonealert.ReasonRefusedStatus: "the server refused with status 418",
		"a-reason-added-later":         "a-reason-added-later",
	} {
		code := string(reason)
		if got := alertResultText(phonealert.ChannelResult{Result: "failed", Reason: &code, Status: &status}, "the credential sentence"); got != want {
			t.Errorf("%s = %q, want %q", reason, got, want)
		}
	}
	if got := alertResultText(phonealert.ChannelResult{Result: "accepted", Status: &status}, ""); got != "Accepted by the server; check your phone." {
		t.Errorf("accepted = %q", got)
	}
}
