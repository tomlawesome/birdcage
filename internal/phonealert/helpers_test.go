package phonealert

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// The fixed fake secrets. Every test uses these three and no other, so one
// search finds any of them in a place it must not be.
const (
	markerToken    = "tk_MARKERTOKEN"
	markerPassword = "MARKERPASSWORD"
	markerKey      = "MARKERKEY"
	// markerBody is in every answer the fake servers give: a response body
	// must never be shown or logged.
	markerBody = "MARKERBODY"
)

const (
	ntfyHost    = "ntfy.test"
	appriseHost = "apprise.test"
)

// secretMarkers is everything that may not appear outside a request,
// including the Basic header's own encoding of the password.
func secretMarkers() []string {
	return []string{
		markerToken, markerPassword, markerKey, markerBody,
		base64.StdEncoding.EncodeToString([]byte("sender:" + markerPassword)),
	}
}

func assertNoSecret(t *testing.T, where, text string) {
	t.Helper()
	for _, m := range secretMarkers() {
		if strings.Contains(text, m) {
			t.Errorf("%s holds the secret %q:\n%s", where, m, text)
		}
	}
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

func getenv(env map[string]string) func(string) string {
	return func(name string) string { return env[name] }
}

// with returns env with more settings over it; an empty value unsets one.
func with(env map[string]string, more map[string]string) map[string]string {
	out := maps.Clone(env)
	maps.Copy(out, more)
	return out
}

func httpsNtfyEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		EnvNtfyURL:       "https://ntfy.example.com",
		EnvNtfyTopic:     "birdcage-alerts",
		EnvNtfyTokenFile: writeFile(t, markerToken+"\n"),
	}
}

func httpsAppriseEnv() map[string]string {
	return map[string]string{
		EnvAppriseURL: "https://apprise.example.com",
		EnvAppriseKey: markerKey,
	}
}

// ntfyEnv and appriseEnv name the lab's servers, which speak plain http
// over in-memory pipes.
func ntfyEnv(t *testing.T) map[string]string {
	t.Helper()
	return with(httpsNtfyEnv(t), map[string]string{EnvNtfyURL: "http://" + ntfyHost, EnvAllowHTTP: "true"})
}

func appriseEnv() map[string]string {
	return with(httpsAppriseEnv(), map[string]string{EnvAppriseURL: "http://" + appriseHost, EnvAllowHTTP: "true"})
}

func bothEnv(t *testing.T) map[string]string {
	t.Helper()
	return with(ntfyEnv(t), appriseEnv())
}

func mustLoad(t *testing.T, env map[string]string) Config {
	t.Helper()
	loaded, err := Load(getenv(env))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !loaded.Enabled {
		t.Fatal("Load: Enabled is false with a channel set up")
	}
	return loaded.Config
}

// logBuffer is a log a test can read while the workers write to it.
type logBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *logBuffer) logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// linesWith returns the log lines that hold every one of parts.
func (b *logBuffer) linesWith(parts ...string) []string {
	var out []string
	for line := range strings.Lines(b.String()) {
		if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) }) {
			out = append(out, line)
		}
	}
	return out
}

// request is what a fake server received.
type request struct {
	Method string
	Path   string
	Query  string
	Header http.Header
	Body   string
	At     time.Time
}

func (r request) fields(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(r.Body), &out); err != nil {
		t.Fatalf("request body is not a JSON object: %v\n%s", err, r.Body)
	}
	return out
}

// server is one fake alert server. It reads and records each request, then
// answers with the handler for that request's number, the last one standing
// for every later request.
type server struct {
	mu       sync.Mutex
	got      []request
	handlers []http.HandlerFunc
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.got = append(s.got, request{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
		Header: r.Header.Clone(), Body: string(body), At: time.Now(),
	})
	h := s.handlers[min(len(s.got), len(s.handlers))-1]
	s.mu.Unlock()
	h(w, r)
}

func (s *server) requests() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.got)
}

func (s *server) titles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, r := range s.requests() {
		title, _ := r.fields(t)["title"].(string)
		out = append(out, title)
	}
	return out
}

func (s *server) wantCount(t *testing.T, want int, when string) {
	t.Helper()
	if got := len(s.requests()); got != want {
		t.Fatalf("%s: the server got %d requests, want %d", when, got, want)
	}
}

func answer(status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, markerBody)
	}
}

func answerRetryAfter(status int, after string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", after)
		answer(status)(w, r)
	}
}

func redirectTo(status int, location string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", location)
		answer(status)(w, r)
	}
}

// neverAnswer holds the request until the client gives up on it.
func neverAnswer(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

// answerAfter holds the request until gate is closed.
func answerAfter(gate <-chan struct{}, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-gate:
			answer(status)(w, r)
		case <-r.Context().Done():
		}
	}
}

// lab is a network inside a synctest bubble: real net/http clients and
// servers joined by net.Pipe, so the ten-second and ten-minute limits run
// at their true length on the bubble's clock and nothing leaves the
// process. A host that was not added refuses the connection.
type lab struct {
	t *testing.T

	mu        sync.Mutex
	listeners map[string]*pipeListener
	unknown   map[string]bool // hosts whose name is not found
	dials     map[string]int
}

func newLab(t *testing.T) *lab {
	t.Helper()
	return &lab{t: t, listeners: map[string]*pipeListener{}, unknown: map[string]bool{}, dials: map[string]int{}}
}

func (l *lab) serve(host string, handlers ...http.HandlerFunc) *server {
	l.t.Helper()
	s := &server{handlers: handlers}
	lis := &pipeListener{host: host, conns: make(chan net.Conn), closed: make(chan struct{})}
	l.mu.Lock()
	l.listeners[host] = lis
	l.mu.Unlock()
	hs := &http.Server{Handler: s, ReadHeaderTimeout: time.Minute}
	go func() { _ = hs.Serve(lis) }()
	l.t.Cleanup(func() { _ = hs.Close() })
	return s
}

func (l *lab) dialCount(host string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dials[host]
}

func (l *lab) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	l.dials[host]++
	lis, unknown := l.listeners[host], l.unknown[host]
	l.mu.Unlock()
	if unknown {
		return nil, &net.OpError{Op: "dial", Net: network, Err: &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}}
	}
	if lis == nil {
		return nil, &net.OpError{Op: "dial", Net: network, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}
	client, serverSide := net.Pipe()
	select {
	case lis.conns <- serverSide:
		return client, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *lab) transport() http.RoundTripper {
	return &http.Transport{DialContext: l.dial, DisableKeepAlives: true}
}

type pipeListener struct {
	host   string
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (p *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-p.conns:
		return c, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *pipeListener) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}

func (p *pipeListener) Addr() net.Addr { return pipeAddr(p.host) }

type pipeAddr string

func (pipeAddr) Network() string  { return "pipe" }
func (a pipeAddr) String() string { return string(a) }

// running is a started Service with its log.
type running struct {
	*Service
	log  *logBuffer
	once sync.Once
}

// stop stops the service once, waiting at most the five seconds main gives.
func (r *running) stop() (dropped int) {
	r.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		dropped = r.Stop(ctx)
	})
	return dropped
}

// start builds and starts a Service whose waits are not varied unless o
// says otherwise, and stops it when the test ends.
func start(t *testing.T, cfg Config, o Options) *running {
	t.Helper()
	log := &logBuffer{}
	o.Log = log.logger()
	if o.Jitter == nil {
		o.Jitter = func(d time.Duration) time.Duration { return d }
	}
	r := &running{Service: New(cfg, o), log: log}
	r.Start()
	t.Cleanup(func() { r.stop() })
	return r
}

// advance moves the bubble's clock and lets everything due then finish.
func advance(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func reuse(subject string) Alert { return DeployTokenReuse(subject, time.Now()) }

// warningAlert is the in-package constructor for a level no shipped kind
// has yet. The kind is a real one, because Offer refuses any other.
func warningAlert(subject string) Alert {
	return Alert{
		kind: kindDeployTokenReuse, subject: subject, level: LevelWarning,
		title: "Birdcage: warning " + subject, text: "Text of " + subject + ".", path: "/",
	}
}

func str(p *string) string {
	if p == nil {
		return "<null>"
	}
	return *p
}

func num(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func wantFailing(t *testing.T, name string, c ChannelStatus, reason string) {
	t.Helper()
	if c.FailingSince == nil || c.LastFailureAt == nil {
		t.Errorf("%s: failing_since %v, last_failure_at %v, want both set", name, c.FailingSince, c.LastFailureAt)
	}
	if str(c.Reason) != reason {
		t.Errorf("%s: reason %q, want %q", name, str(c.Reason), reason)
	}
}

func wantHealthy(t *testing.T, name string, c ChannelStatus) {
	t.Helper()
	if c.LastSuccessAt == nil {
		t.Errorf("%s: last_success_at is null, want the time of the accepted send", name)
	}
	if c.FailingSince != nil {
		t.Errorf("%s: failing_since %v, want null", name, c.FailingSince)
	}
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return string(b)
}

type auditRow struct{ Action, Target, Reason, By string }

func auditRows(t *testing.T, database *db.DB) []auditRow {
	t.Helper()
	rows, err := database.Query(`SELECT action, target, reason, triggered_by FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatalf("read audit_log: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		if err := rows.Scan(&r.Action, &r.Target, &r.Reason, &r.By); err != nil {
			t.Fatalf("scan audit_log: %v", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read audit_log: %v", err)
	}
	return out
}
