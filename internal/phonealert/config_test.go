package phonealert

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPA01_LoadRefuses: each row is one wrong setting on an otherwise good
// configuration (TestPA01_LoadAccepts shows the good one loads).
func TestPA01_LoadRefuses(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	ntfy, apprise := httpsNtfyEnv(t), httpsAppriseEnv()

	type row struct {
		name string
		env  map[string]string
		set  map[string]string
		want []string // the error names at least one of these
	}
	rows := []row{
		{"ntfy without URL", ntfy, map[string]string{EnvNtfyURL: ""}, []string{EnvNtfyURL}},
		{"ntfy without topic", ntfy, map[string]string{EnvNtfyTopic: ""}, []string{EnvNtfyTopic}},
		{"ntfy without token file", ntfy, map[string]string{EnvNtfyTokenFile: ""}, []string{EnvNtfyTokenFile}},
		{"ntfy URL alone", ntfy, map[string]string{EnvNtfyTopic: "", EnvNtfyTokenFile: ""}, []string{EnvNtfyTopic, EnvNtfyTokenFile}},
		{"ntfy topic alone", ntfy, map[string]string{EnvNtfyURL: "", EnvNtfyTokenFile: ""}, []string{EnvNtfyURL, EnvNtfyTokenFile}},
		{"ntfy token file alone", ntfy, map[string]string{EnvNtfyURL: "", EnvNtfyTopic: ""}, []string{EnvNtfyURL, EnvNtfyTopic}},
		{"half of ntfy beside a whole Apprise", with(ntfy, apprise), map[string]string{EnvNtfyTopic: ""}, []string{EnvNtfyTopic}},
		{"Apprise URL without key", apprise, map[string]string{EnvAppriseKey: ""}, []string{EnvAppriseKey}},
		{"Apprise key without URL", apprise, map[string]string{EnvAppriseURL: ""}, []string{EnvAppriseURL}},
		{"Apprise key with a slash", apprise, map[string]string{EnvAppriseKey: markerKey + "/x"}, []string{EnvAppriseKey}},
		{"Apprise tag with a control character", apprise, map[string]string{EnvAppriseTag: "a\x01b"}, []string{EnvAppriseTag}},
		{"Apprise password with no user", apprise, map[string]string{EnvApprisePasswordFile: writeFile(t, markerPassword)}, []string{EnvAppriseUser, EnvApprisePasswordFile}},
		{"Apprise password file missing", apprise, map[string]string{EnvAppriseUser: "sender", EnvApprisePasswordFile: missing}, []string{EnvApprisePasswordFile}},
		{"Apprise password file empty", apprise, map[string]string{EnvAppriseUser: "sender", EnvApprisePasswordFile: writeFile(t, "")}, []string{EnvApprisePasswordFile}},
		{"Apprise password with a control character", apprise, map[string]string{EnvAppriseUser: "sender", EnvApprisePasswordFile: writeFile(t, markerPassword+"\nx")}, []string{EnvApprisePasswordFile}},

		{"topic with a slash", ntfy, map[string]string{EnvNtfyTopic: "a/b"}, []string{EnvNtfyTopic}},
		{"topic with a space", ntfy, map[string]string{EnvNtfyTopic: "a b"}, []string{EnvNtfyTopic}},
		{"topic of 65 characters", ntfy, map[string]string{EnvNtfyTopic: strings.Repeat("a", 65)}, []string{EnvNtfyTopic}},

		{"token file missing", ntfy, map[string]string{EnvNtfyTokenFile: missing}, []string{EnvNtfyTokenFile}},
		{"token file empty", ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, "")}, []string{EnvNtfyTokenFile}},
		{"token file with only LF", ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, "\n")}, []string{EnvNtfyTokenFile}},
		{"token file with only CR LF", ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, "\r\n")}, []string{EnvNtfyTokenFile}},
		{"token with a control character", ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, markerToken+"\x07")}, []string{EnvNtfyTokenFile}},
		{"token with a second line", ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, markerToken+"\n\n")}, []string{EnvNtfyTokenFile}},
		{"token with a space", ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, markerToken+" x")}, []string{EnvNtfyTokenFile}},

		{"ntfy URL with a path", ntfy, map[string]string{EnvNtfyURL: "https://ntfy.example.com/sub"}, []string{EnvNtfyURL}},
		{"allow http set to yes", ntfy, map[string]string{EnvAllowHTTP: "yes"}, []string{EnvAllowHTTP}},
		{"CA file missing", ntfy, map[string]string{EnvCAFile: missing}, []string{EnvCAFile}},
		{"CA file with no certificate", ntfy, map[string]string{EnvCAFile: writeFile(t, "not a certificate\n")}, []string{EnvCAFile}},
	}
	for _, ch := range []struct {
		name, setting string
		env           map[string]string
	}{{"ntfy", EnvNtfyURL, ntfy}, {"Apprise", EnvAppriseURL, apprise}} {
		for _, u := range []struct{ name, url string }{
			{"scheme ftp", "ftp://alerts.example.com"},
			{"http without allow", "http://alerts.example.com"},
			{"a user part", "https://user:" + markerPassword + "@alerts.example.com"},
			{"a query", "https://alerts.example.com?a=b"},
			{"a fragment", "https://alerts.example.com#a"},
			{"no host", "https://"},
			{"no scheme", "alerts.example.com"},
			{"text that does not parse", "https://user:" + markerPassword + "@alerts.example.com:port"},
		} {
			rows = append(rows, row{ch.name + " URL with " + u.name, ch.env, map[string]string{ch.setting: u.url}, []string{ch.setting}})
		}
	}

	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			_, err := Load(getenv(with(r.env, r.set)))
			if err == nil {
				t.Fatal("Load succeeded, want an error")
			}
			named := false
			for _, name := range r.want {
				named = named || strings.Contains(err.Error(), name)
			}
			if !named {
				t.Errorf("the error does not name the setting to fix (%s): %v", strings.Join(r.want, " or "), err)
			}
			assertNoSecret(t, "the error", err.Error())
		})
	}
}

// TestPA01_LoadAccepts is the other half of the refusals: a Load that
// refused everything would pass those.
func TestPA01_LoadAccepts(t *testing.T) {
	ntfy, apprise := httpsNtfyEnv(t), httpsAppriseEnv()
	for _, r := range []struct {
		name string
		env  map[string]string
	}{
		{"ntfy", ntfy},
		{"ntfy URL ending in a slash", with(ntfy, map[string]string{EnvNtfyURL: "https://ntfy.example.com/"})},
		{"topic of 64 characters", with(ntfy, map[string]string{EnvNtfyTopic: strings.Repeat("a", 62) + "_-"})},
		{"token file ending in CR LF", with(ntfy, map[string]string{EnvNtfyTokenFile: writeFile(t, markerToken+"\r\n")})},
		{"allow http set to false", with(ntfy, map[string]string{EnvAllowHTTP: "false"})},
		{"Apprise", apprise},
		{"Apprise URL with a path prefix", with(apprise, map[string]string{EnvAppriseURL: "https://apprise.example.com/pfx"})},
		{"Apprise user with no password", with(apprise, map[string]string{EnvAppriseUser: "sender"})},
		{"both", with(ntfy, apprise)},
	} {
		t.Run(r.name, func(t *testing.T) {
			loaded, err := Load(getenv(r.env))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !loaded.Enabled {
				t.Error("Enabled is false, want true")
			}
			if len(loaded.Warnings) != 0 {
				t.Errorf("Warnings = %q, want none", loaded.Warnings)
			}
		})
	}

	// Decision 11 of the specification: these two with no channel warn and
	// start.
	ca := httptest.NewTLSServer(http.NotFoundHandler())
	defer ca.Close()
	for name, value := range map[string]string{EnvAllowHTTP: "true", EnvCAFile: writeCert(t, ca)} {
		t.Run(name+" with no channel", func(t *testing.T) {
			loaded, err := Load(getenv(map[string]string{name: value}))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if loaded.Enabled {
				t.Error("Enabled is true with no channel set up")
			}
			if len(loaded.Warnings) != 1 || !strings.Contains(loaded.Warnings[0], name) {
				t.Errorf("Warnings = %q, want one that names %s", loaded.Warnings, name)
			}
		})
	}
}

func TestPA01_NothingSetIsOff(t *testing.T) {
	loaded, err := Load(getenv(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Enabled {
		t.Error("Enabled is true with nothing set")
	}
	if len(loaded.Warnings) != 0 {
		t.Errorf("Warnings = %q, want none", loaded.Warnings)
	}
}

// TestPA01_LoadMakesNoRequest counts connections in order: after the
// service has come and gone the test makes one of its own, and that one
// must be the first the listener ever sees.
func TestPA01_LoadMakesNoRequest(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = lis.Close() }()
	addr := lis.Addr().String()
	run := func(t *testing.T, addr string) {
		t.Helper()
		s := start(t, mustLoad(t, with(bothEnv(t), map[string]string{
			EnvNtfyURL: "http://" + addr, EnvAppriseURL: "http://" + addr,
		})), Options{})
		s.stop()
	}

	t.Run("a server that listens", func(t *testing.T) {
		run(t, addr)
		own, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer func() { _ = own.Close() }()
		first, err := lis.Accept()
		if err != nil {
			t.Fatalf("accept: %v", err)
		}
		defer func() { _ = first.Close() }()
		if got, want := first.RemoteAddr().String(), own.LocalAddr().String(); got != want {
			t.Errorf("the first connection came from %s, want the test's own %s: start-up dialled the server", got, want)
		}
	})
	t.Run("a closed port", func(t *testing.T) { run(t, closedPort(t)) })
}

// closedPort returns a loopback address nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	if err := lis.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	return lis.Addr().String()
}

func TestPA12_HTTPNeedsAllow(t *testing.T) {
	plain := with(httpsNtfyEnv(t), map[string]string{EnvNtfyURL: "http://ntfy.example.com"})

	_, err := Load(getenv(plain))
	if err == nil {
		t.Error("http without the allow setting: Load succeeded, want an error")
	} else if !strings.Contains(err.Error(), EnvNtfyURL) {
		t.Errorf("the error does not name %s: %v", EnvNtfyURL, err)
	}

	loaded, err := Load(getenv(with(plain, map[string]string{EnvAllowHTTP: "true"})))
	if err != nil {
		t.Fatalf("http with the allow setting: %v", err)
	}
	if len(loaded.Warnings) != 1 {
		t.Fatalf("Warnings = %q, want one", loaded.Warnings)
	}
	for _, part := range []string{EnvAllowHTTP, "token", "unprotected"} {
		if !strings.Contains(loaded.Warnings[0], part) {
			t.Errorf("the warning does not say %q: %s", part, loaded.Warnings[0])
		}
	}

	loaded, err = Load(getenv(with(httpsNtfyEnv(t), map[string]string{EnvAllowHTTP: "true"})))
	if err != nil {
		t.Fatalf("https with the allow setting: %v", err)
	}
	if len(loaded.Warnings) != 0 {
		t.Errorf("https only: Warnings = %q, want none", loaded.Warnings)
	}
}

// recordSleep fails a test that waits to retry something that does not heal.
func recordSleep(t *testing.T) func(context.Context, time.Duration) error {
	return func(_ context.Context, d time.Duration) error {
		t.Errorf("waited %s to try again, want no retry", d)
		return nil
	}
}

// TestAppriseKeyLimit: Apprise API v2.4.0 takes an ID of at most 128
// characters (CONFIG_KEY_MAX_LENGTH in its apprise_api/api/utils.py).
func TestAppriseKeyLimit(t *testing.T) {
	load := func(n int) error {
		_, err := Load(getenv(with(httpsAppriseEnv(), map[string]string{EnvAppriseKey: strings.Repeat("k", n)})))
		return err
	}
	if err := load(128); err != nil {
		t.Errorf("a key of 128 characters: %v, want it accepted", err)
	}
	if err := load(129); err == nil || !strings.Contains(err.Error(), EnvAppriseKey) {
		t.Errorf("a key of 129 characters: error %v, want one that names %s", err, EnvAppriseKey)
	}
}
