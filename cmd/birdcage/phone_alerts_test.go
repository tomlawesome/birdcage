package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/agentkind"
	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/logging"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #60: the phone alerts' start-up wiring and `birdcage alerts test`.

// alertGuard bounds a wait for something that must happen; reaching it is a
// failure, never a measurement.
const alertGuard = 30 * time.Second

// setAlertEnv sets the phone alert settings to exactly these; every other
// one is unset.
func setAlertEnv(t *testing.T, settings map[string]string) {
	t.Helper()
	for _, name := range []string{
		phonealert.EnvNtfyURL, phonealert.EnvNtfyTopic, phonealert.EnvNtfyTokenFile,
		phonealert.EnvAppriseURL, phonealert.EnvAppriseKey, phonealert.EnvAppriseTag,
		phonealert.EnvAppriseUser, phonealert.EnvApprisePasswordFile,
		phonealert.EnvCAFile, phonealert.EnvAllowHTTP,
	} {
		t.Setenv(name, settings[name])
	}
}

func alertSecretFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func ntfySettings(t *testing.T, address string) map[string]string {
	t.Helper()
	return map[string]string{
		phonealert.EnvNtfyURL:       address,
		phonealert.EnvNtfyTopic:     "birdcage-alerts",
		phonealert.EnvNtfyTokenFile: alertSecretFile(t, "ntfy-token", "tk_MARKERTOKEN"),
		phonealert.EnvAllowHTTP:     "true",
	}
}

func appriseSettings(t *testing.T, address string) map[string]string {
	t.Helper()
	return map[string]string{
		phonealert.EnvAppriseURL:          address,
		phonealert.EnvAppriseKey:          "MARKERKEY",
		phonealert.EnvAppriseUser:         "sender",
		phonealert.EnvApprisePasswordFile: alertSecretFile(t, "apprise-password", "MARKERPASSWORD"),
		phonealert.EnvAllowHTTP:           "true",
	}
}

func merged(settings ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range settings {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func assertNoAlertMarker(t *testing.T, where, text string) {
	t.Helper()
	for _, marker := range []string{
		"tk_MARKERTOKEN", "MARKERPASSWORD", "MARKERKEY", "MARKERBODY",
		base64.StdEncoding.EncodeToString([]byte("sender:MARKERPASSWORD")),
	} {
		if strings.Contains(text, marker) {
			t.Errorf("%s holds the secret %q:\n%s", where, marker, text)
		}
	}
}

// --- start-up ---------------------------------------------------------------

// TestStartupRefusesBadPhoneAlertSettings runs the real binary: a bad setting
// stops it by name, before the database is opened or anything listens.
func TestStartupRefusesBadPhoneAlertSettings(t *testing.T) {
	// The alert server never accepts until the end, so every connection made
	// to it waits there, in order.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = lis.Close() }()
	address := "http://" + lis.Addr().String()
	good := merged(ntfySettings(t, address), appriseSettings(t, address))

	for _, r := range []struct{ name, setting, value string }{
		{"ntfy without its topic", phonealert.EnvNtfyTopic, ""},
		{"a token file that is not there", phonealert.EnvNtfyTokenFile, filepath.Join(t.TempDir(), "missing")},
		{"Apprise without its key", phonealert.EnvAppriseKey, ""},
		{"allow http set to yes", phonealert.EnvAllowHTTP, "yes"},
	} {
		t.Run(r.name, func(t *testing.T) {
			setAlertEnv(t, merged(good, map[string]string{r.setting: r.value}))
			got := runBirdcage(t)
			out := got.stdout + got.stderr
			if got.exitCode != 1 {
				t.Errorf("exit code %d, want 1; output:\n%s", got.exitCode, out)
			}
			if !strings.Contains(out, r.setting) {
				t.Errorf("the output does not name %s:\n%s", r.setting, out)
			}
			if got.listened {
				t.Error("birdcage listened before it refused")
			}
			if got.dbCreated {
				t.Error("the database was opened before the setting was refused")
			}
			assertNoAlertMarker(t, "the output", out)
		})
	}

	// The settings the rows above spoil do start birdcage, with the alert
	// server never answering.
	t.Run("good settings start", func(t *testing.T) {
		setAlertEnv(t, good)
		got := runBirdcage(t)
		if !got.listened || !got.dbCreated {
			t.Fatalf("birdcage did not start: exit code %d; output:\n%s", got.exitCode, got.stdout+got.stderr)
		}
	})

	own, err := net.Dial("tcp", lis.Addr().String())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = own.Close() }()
	first, err := lis.Accept()
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	defer func() { _ = first.Close() }()
	if first.RemoteAddr().String() != own.LocalAddr().String() {
		t.Error("start-up connected to the alert server; it must use no network")
	}
}

func TestStartupLogHasNoPhoneAlertSecret(t *testing.T) {
	const ntfyURL, appriseURL = "http://ntfy.example.com", "http://apprise.example.com/prefix"
	settings := merged(ntfySettings(t, ntfyURL), appriseSettings(t, appriseURL))
	setAlertEnv(t, settings)
	out, _ := captureStdout(t, func() error {
		if _, enabled := loadPhoneAlertConfig(logging.New("phone-alerts")); !enabled {
			t.Error("enabled = false with both channels set up")
		}
		return nil
	})
	assertNoAlertMarker(t, "the start-up log", out)

	var infos, warnings []string
	for line := range strings.Lines(out) {
		switch {
		case strings.Contains(line, "INFO"):
			infos = append(infos, line)
		case strings.Contains(line, "WARN"):
			warnings = append(warnings, line)
		}
	}
	for _, names := range [][]string{
		{phonealert.EnvNtfyURL, phonealert.EnvNtfyTopic, phonealert.EnvNtfyTokenFile},
		{phonealert.EnvAppriseURL, phonealert.EnvAppriseUser, phonealert.EnvApprisePasswordFile},
	} {
		var about []string
		for _, line := range infos {
			if strings.Contains(line, names[0]) {
				about = append(about, line)
			}
		}
		if len(about) != 1 {
			t.Errorf("%d INFO lines name %s, want one:\n%s", len(about), names[0], out)
			continue
		}
		for _, name := range names {
			if !strings.Contains(about[0], name) || !strings.Contains(about[0], settings[name]) {
				t.Errorf("the line does not give %s and its value %s:\n%s", name, settings[name], about[0])
			}
		}
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], phonealert.EnvAllowHTTP) {
		t.Errorf("warnings = %q, want one that names %s", warnings, phonealert.EnvAllowHTTP)
	}

	t.Run("nothing set", func(t *testing.T) {
		setAlertEnv(t, nil)
		_, _ = captureStdout(t, func() error {
			if _, enabled := loadPhoneAlertConfig(logging.New("phone-alerts")); enabled {
				t.Error("enabled = true with nothing set")
			}
			return nil
		})
	})
}

// TestServerSendsAReuseAlertAndDropsItAtShutdown runs the real binary against
// an ntfy that never answers: a reused deploy token is refused all the same,
// the alert does go out, and SIGTERM still stops birdcage cleanly.
func TestServerSendsAReuseAlertAndDropsItAtShutdown(t *testing.T) {
	arrived := make(chan []byte, 8)
	release := make(chan struct{})
	ntfy := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		arrived <- body
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(ntfy.Close)
	t.Cleanup(func() { close(release) })
	setAlertEnv(t, ntfySettings(t, ntfy.URL))
	t.Setenv(envPublicURL, "https://birdcage.example.net")

	ctx, cancel := context.WithTimeout(t.Context(), 2*alertGuard)
	defer cancel()
	enrolAddr := usageFreeAddr(t)
	cmd, dir := startupCommand(ctx, t, usageFreeAddr(t), usageFreeAddr(t), enrolAddr)
	var out lockedBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start birdcage: %v", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	// ReleaseCodes runs once every listener is bound.
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for !authSetupCodeLine.MatchString(out.String()) {
		select {
		case err := <-exited:
			t.Fatalf("birdcage stopped (%v); output:\n%s", err, out.String())
		case <-tick.C:
		}
	}

	database, err := db.Open(filepath.Join(dir, "birdcage.db"))
	if err != nil {
		t.Fatalf("open the database: %v", err)
	}
	raw, _, err := store.MintEnrolmentSession(ctx, database, "canary-a", "lane-a", agentkind.Honeypot, "", "", nil, "", "", time.Now().UTC())
	if err != nil {
		t.Fatalf("MintEnrolmentSession: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close the database: %v", err)
	}
	caPEM, err := fs.ReadFile(os.DirFS(dir), "ca/ca.pem")
	if err != nil {
		t.Fatalf("read the CA certificate: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		t.Fatal("no certificate in ca.pem")
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	defer client.CloseIdleConnections()
	present := func() int {
		t.Helper()
		body, err := json.Marshal(map[string]string{"token": raw})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+enrolAddr+"/enrol/hello", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("POST /enrol/hello: %v; output:\n%s", err, out.String())
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}
	if got := present(); got != http.StatusOK {
		t.Fatalf("first contact: status %d, want 200", got)
	}
	if got := present(); got != http.StatusUnauthorized {
		t.Fatalf("reuse: status %d, want 401", got)
	}
	var alert struct{ Title, Click string }
	select {
	case body := <-arrived:
		if err := json.Unmarshal(body, &alert); err != nil {
			t.Fatalf("the alert is not JSON: %v; body=%s", err, body)
		}
	case <-time.After(alertGuard):
		t.Fatalf("no alert reached ntfy; output:\n%s", out.String())
	}
	if want := "Birdcage: a deploy token was used twice"; alert.Title != want {
		t.Errorf("title = %q, want %q", alert.Title, want)
	}
	if want := "https://birdcage.example.net/"; alert.Click != want {
		t.Errorf("click = %q, want %q (from %s)", alert.Click, want, envPublicURL)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("SIGTERM: %v", err)
	}
	if err := <-exited; err != nil {
		t.Errorf("birdcage ended with %v, want exit code 0; output:\n%s", err, out.String())
	}
	if want := "dropped 1 queued phone alerts at shutdown"; !strings.Contains(out.String(), want) {
		t.Errorf("the log has no line %q:\n%s", want, out.String())
	}
	assertNoAlertMarker(t, "the server log", out.String())
}

// TestMainHandsOnePhoneAlertServiceToAllThree reads main.go's syntax tree, as
// TestMainWiresTheStepUpIntoTheAdminHandler does and for its reason: main
// builds the state read, the test action and the enrolment listener inline,
// and passing nil (safe by design) or a second service to one of them would
// show nowhere else.
func TestMainHandsOnePhoneAlertServiceToAllThree(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}
	position := map[string]int{"NewHandlerWithPhoneAlerts": 7, "NewAdminHandlerWithPhoneAlerts": 5, "buildIngestServers": 6}
	got := map[string][]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var name string
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			name = fun.Sel.Name
		case *ast.Ident:
			name = fun.Name
		}
		at, ok := position[name]
		if !ok {
			return true
		}
		arg := "(not a variable)"
		if at < len(call.Args) {
			if id, ok := call.Args[at].(*ast.Ident); ok {
				arg = id.Name
			}
		}
		got[name] = append(got[name], arg)
		return true
	})
	var service string
	for _, name := range []string{"NewHandlerWithPhoneAlerts", "NewAdminHandlerWithPhoneAlerts", "buildIngestServers"} {
		args := got[name]
		if len(args) != 1 || args[0] == "nil" || args[0] == "(not a variable)" {
			t.Errorf("main.go calls %s with %q as its phone alerts, want one call with the service", name, args)
			continue
		}
		if service == "" {
			service = args[0]
		}
		if args[0] != service {
			t.Errorf("main.go gives %s %q, want the same service as the others, %q", name, args[0], service)
		}
	}
}

// --- birdcage alerts test -----------------------------------------------------

func TestUsageListsAlertsTest(t *testing.T) {
	if want := "\n  alerts test                send a test phone alert\n"; !strings.Contains(usageText, want) {
		t.Errorf("usageText has no line %q:\n%s", strings.TrimSpace(want), usageText)
	}
}

// runAlertsCommand runs `birdcage alerts <args>` through the binary's own
// dispatch and returns its exit code, standard output and everything it
// printed on either stream. The logger escapes quotes; text undoes that.
func runAlertsCommand(t *testing.T, args ...string) (code int, stdout, text string) {
	t.Helper()
	errFile, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatalf("stderr file: %v", err)
	}
	defer func() { _ = errFile.Close() }()
	old := os.Stderr
	os.Stderr = errFile
	defer func() { os.Stderr = old }()

	handled := false
	stdout, _ = captureStdout(t, func() error {
		handled, code = runSubcommand(append([]string{"birdcage", "alerts"}, args...), os.Stdout)
		return nil
	})
	if !handled {
		t.Fatalf("birdcage alerts %q is not a command", args)
	}
	errText, err := os.ReadFile(errFile.Name())
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	text = strings.ReplaceAll(stdout+string(errText), `\"`, `"`)
	assertNoAlertMarker(t, "the command's output", text)
	return code, stdout, text
}

func openAlertsDB(t *testing.T, path string) *db.DB {
	t.Helper()
	database, err := db.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func alertTestRows(t *testing.T, path string) (reasons, by []string) {
	t.Helper()
	rows, err := openAlertsDB(t, path).Query(`SELECT target, reason, triggered_by FROM audit_log WHERE action = 'phone_alerts.test' ORDER BY id`)
	if err != nil {
		t.Fatalf("read audit_log: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var target, reason, who string
		if err := rows.Scan(&target, &reason, &who); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if target != "phone-alerts" {
			t.Errorf("audit target = %q, want phone-alerts", target)
		}
		assertNoAlertMarker(t, "the audit row", reason)
		reasons, by = append(reasons, reason), append(by, who)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read audit_log: %v", err)
	}
	return reasons, by
}

func TestAlertsTestCommand(t *testing.T) {
	const accepted = "Accepted by the server; check your phone."
	server := func(t *testing.T, status int) string {
		t.Helper()
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, "MARKERBODY")
		}))
		t.Cleanup(s.Close)
		return s.URL
	}

	for _, r := range []struct {
		name          string
		ntfy, apprise int // what each server answers; 0 leaves the channel off
		code          int
		lines         []string
		audit         string
	}{
		{"accepted, Apprise off", 200, 0, 0,
			[]string{"ntfy: " + accepted, "apprise: not set up"}, "ntfy: accepted; apprise: not-set-up"},
		{"both accepted", 200, 200, 0,
			[]string{"ntfy: " + accepted, "apprise: " + accepted}, "ntfy: accepted; apprise: accepted"},
		{"refused token", 403, 0, 1,
			[]string{"ntfy: the token was refused, or may not write to this topic", "apprise: not set up"}, "ntfy: token-refused; apprise: not-set-up"},
		{"one refuses, one accepts", 200, 401, 1,
			[]string{"ntfy: " + accepted, "apprise: the user name or password was refused"}, "ntfy: accepted; apprise: token-refused"},
		{"another status", 418, 0, 1,
			[]string{"ntfy: the server refused with status 418", "apprise: not set up"}, "ntfy: refused-status; apprise: not-set-up"},
	} {
		t.Run(r.name, func(t *testing.T) {
			path := readyDBPath(t)
			t.Setenv(envDBPath, path)
			settings := map[string]string{}
			if r.ntfy != 0 {
				settings = merged(settings, ntfySettings(t, server(t, r.ntfy)))
			}
			if r.apprise != 0 {
				settings = merged(settings, appriseSettings(t, server(t, r.apprise)))
			}
			setAlertEnv(t, settings)

			code, stdout, text := runAlertsCommand(t, "test")
			if code != r.code {
				t.Errorf("exit code %d, want %d; output:\n%s", code, r.code, text)
			}
			got := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
			for _, want := range r.lines {
				// A reason's sentence may end in a full stop.
				if !slices.Contains(got, want) && !slices.Contains(got, want+".") {
					t.Errorf("no line %q in the output:\n%s", want, text)
				}
			}
			reasons, by := alertTestRows(t, path)
			if len(reasons) != 1 || reasons[0] != r.audit || by[0] != "cli" {
				t.Errorf("audit rows = %q by %q, want only %q by cli", reasons, by, r.audit)
			}

			// The outcome is stored like any send's (section 5.2).
			states, err := store.NewPhoneAlerts(openAlertsDB(t, path)).LoadPhoneAlertStates(t.Context())
			if err != nil {
				t.Fatalf("LoadPhoneAlertStates: %v", err)
			}
			for channel, status := range map[string]int{"ntfy": r.ntfy, "apprise": r.apprise} {
				if status == 0 {
					continue
				}
				i := slices.IndexFunc(states, func(s store.PhoneAlertState) bool { return s.Channel == channel })
				if i < 0 {
					t.Errorf("no state stored for %s", channel)
					continue
				}
				if s := states[i]; (s.FailingSince != nil) != (status != 200) || (s.LastSuccessAt != nil) != (status == 200) {
					t.Errorf("%s answered %d but its stored state is %+v", channel, status, s)
				}
			}
		})
	}

	t.Run("nothing set", func(t *testing.T) {
		t.Setenv(envDBPath, readyDBPath(t))
		setAlertEnv(t, nil)
		code, _, text := runAlertsCommand(t, "test")
		if want := `phone alerts are not set up; see docs/configuration.md, "Phone alerts"`; code != 1 || !strings.Contains(text, want) {
			t.Errorf("exit code %d, want 1 and %q; output:\n%s", code, want, text)
		}
	})

	t.Run("bad settings", func(t *testing.T) {
		path := testDBPath(t)
		t.Setenv(envDBPath, path)
		setAlertEnv(t, merged(ntfySettings(t, server(t, 200)), map[string]string{phonealert.EnvNtfyTopic: ""}))
		code, _, text := runAlertsCommand(t, "test")
		if code != 1 || !strings.Contains(text, phonealert.EnvNtfyTopic) {
			t.Errorf("exit code %d, want 1 and %s named; output:\n%s", code, phonealert.EnvNtfyTopic, text)
		}
	})

	t.Run("inside ten seconds", func(t *testing.T) {
		path := readyDBPath(t)
		t.Setenv(envDBPath, path)
		sent := make(chan struct{}, 8)
		s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent <- struct{}{} }))
		t.Cleanup(s.Close)
		setAlertEnv(t, ntfySettings(t, s.URL))
		// The bubble's clock stands still while the command runs, so the row
		// is 9 seconds old however slow the host is.
		synctest.Test(t, func(t *testing.T) {
			database, err := db.Open(path)
			if err != nil {
				t.Fatalf("open the database: %v", err)
			}
			if _, err := audit.Append(t.Context(), database, audit.Entry{
				Action: "phone_alerts.test", Target: "phone-alerts", Reason: "ntfy: accepted; apprise: not-set-up",
				TriggeredBy: "alice", CreatedAt: time.Now().UTC().Add(-9 * time.Second),
			}); err != nil {
				t.Fatalf("audit.Append: %v", err)
			}
			if err := database.Close(); err != nil {
				t.Fatalf("close the database: %v", err)
			}
			code, _, text := runAlertsCommand(t, "test")
			if code != 1 || !strings.Contains(text, "wait a few seconds") {
				t.Errorf("exit code %d, want 1 and %q; output:\n%s", code, "wait a few seconds", text)
			}
		})
		if len(sent) != 0 {
			t.Error("an alert was sent inside the ten seconds")
		}
		if reasons, _ := alertTestRows(t, path); len(reasons) != 1 {
			t.Errorf("%d audit rows, want only the first test's", len(reasons))
		}
	})

	for _, args := range [][]string{nil, {"tset"}} {
		t.Run(strings.Join(append([]string{"usage for alerts"}, args...), " "), func(t *testing.T) {
			sent := make(chan struct{}, 8)
			s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sent <- struct{}{} }))
			t.Cleanup(s.Close)
			t.Setenv(envDBPath, readyDBPath(t))
			setAlertEnv(t, ntfySettings(t, s.URL))
			code, _, text := runAlertsCommand(t, args...)
			if code != 1 || !strings.Contains(text, "usage: birdcage alerts test") {
				t.Errorf("exit code %d, want 1 and the usage line; output:\n%s", code, text)
			}
			if len(sent) != 0 {
				t.Error("an alert was sent")
			}
		})
	}
}
