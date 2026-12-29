// Package api serves birdcage's dashboard HTTP API (#3): a read-only
// JSON view over the alerts table -- no handler here can mutate it or
// anything else. The one exception sits in admin.go, not in the dashboard
// handler: DELETE /api/admin/alerts/protected (#49), an admin's session,
// password and a second step, the only way a protected alert is removed.
// Issue #34 once added a write path, POST
// /api/heartbeat, that let a caller record a heartbeat for any known
// canary id with no credential at all; issue #135 removed it once #32's
// per-canary ingest token gave real agents their own authenticated path
// (POST /ingest/heartbeat, internal/ingest).
package api

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/phonealert"
	"github.com/tomlawesome/birdcage/internal/problem"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/stream"
)

// handler carries the dependencies every route needs: db for queries, now
// so handleStats' "current time" is pinnable in tests instead of always
// reading time.Now(), internalRanges (issue #35's
// BIRDCAGE_INTERNAL_RANGES, parsed once by cmd/birdcage/main.go) so
// handleVisitors/handleTrace can classify a source as "from inside" an
// operator's own address space beyond the always-internal defaults, and
// hub (issue #44) so handleStream can subscribe a dashboard connection
// to it.
type handler struct {
	db             *db.DB
	now            func() time.Time
	internalRanges []*net.IPNet
	hub            *stream.Hub
	// mailConfigured is whether cmd/birdcage found a complete outbound
	// mail configuration at boot (issue #55). It is the one thing GET
	// /api/mail cannot read out of the database: an outbox with nothing
	// in it looks identical whether mail is switched off or simply has
	// had nothing to say. The credential itself never reaches this
	// package -- only the fact that there is one.
	mailConfigured bool
	// birdcageVersion is birdcage's own stamped version (issue #54),
	// cmd/birdcage/version.go's package-level var, passed in rather than
	// read from a global this package cannot see. Threaded into every
	// store.ListCanaries/ListTrace call so a canary's agent_out_of_date
	// state, and the birdcage_version JSON field, agree everywhere.
	birdcageVersion string
	// upgrade is issue #54's upgrade-command facts -- the running
	// server's own advertise host, enrol port, CA pin and image refs.
	// The zero value prints no command; see UpgradeConfig.
	upgrade UpgradeConfig
	// runner queues a self-test on request (#227). Only the admin
	// handler uses it; nil elsewhere.
	runner SelfTestRunner
	// stepUp re-checks the admin's password and a second step (#49). Only
	// the admin handler uses it; nil elsewhere.
	stepUp StepUpFunc
	// storage is the alert disk budget's settings and the alert keep period
	// in force (issue #49 slice 3c, C14), for GET /api/storage: like
	// mailConfigured, facts the database does not hold.
	storage StorageConfig
	// alerts is the phone alert service (issue #60), nil when no channel
	// is set up; every method of it is safe on nil.
	alerts *phonealert.Service
}

// StorageConfig is what GET /api/storage and the keep-for routes need from
// cmd/birdcage's settings (C14, #49 K6). MaxBytes is BIRDCAGE_ALERTS_MAX_BYTES
// in force, 0 = no limit; ProtectedMaxBytes BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES,
// 0 = warnings off; Retention the keep periods as start-up read them, with
// whether the host set each. The period in force is store.ResolveKeep over
// Retention, read on each request, so a save shows at once.
type StorageConfig struct {
	MaxBytes          int64
	ProtectedMaxBytes int64
	Retention         store.RetentionPolicy
}

// NewHandler wires the dashboard API. It does no sign-in of its own:
// internal/auth.Service.Wrap puts the gate (a session or a read API
// token, issue #8, ADR-0016) in front of it, and a read API token is
// answered by this handler directly -- which is why every route here must
// stay read-only. internalRanges is BIRDCAGE_INTERNAL_RANGES,
// already parsed by the caller (store.ParseInternalRanges) -- nil is
// fine and means no ranges beyond the always-internal defaults. The
// returned handler owns its own stream.Hub, freshly created and not
// reachable from outside this package -- nothing yet publishes to it in
// production (issue #32's own ingest endpoint, once it lands, will).
// Use NewHandlerWithHub instead when a caller needs to publish to the
// same hub GET /api/stream serves from.
func NewHandler(database *db.DB, internalRanges []*net.IPNet, birdcageVersion string) http.Handler {
	return NewHandlerWithHub(database, internalRanges, stream.NewHub(), false, birdcageVersion, UpgradeConfig{})
}

// NewHandlerWithHub is NewHandler with an explicit stream.Hub, for a
// caller (issue #32's future ingest endpoint, or a test) that needs to
// publish alerts to the exact hub GET /api/stream is subscribed to.
// mailConfigured is issue #55's boot-time answer to "is there anywhere
// for an alert to go" -- see handler.mailConfigured. birdcageVersion
// (issue #54) is handler.birdcageVersion, and upgrade (also #54) is what
// GET /api/canary builds an out-of-date canary's upgrade command from.
func NewHandlerWithHub(database *db.DB, internalRanges []*net.IPNet, hub *stream.Hub, mailConfigured bool, birdcageVersion string, upgrade UpgradeConfig) http.Handler {
	return NewHandlerWithStorage(database, internalRanges, hub, mailConfigured, birdcageVersion, upgrade, StorageConfig{})
}

// NewHandlerWithStorage is NewHandlerWithHub with the settings GET
// /api/storage reports (issue #49 slice 3c, C14).
func NewHandlerWithStorage(database *db.DB, internalRanges []*net.IPNet, hub *stream.Hub, mailConfigured bool, birdcageVersion string, upgrade UpgradeConfig, storage StorageConfig) http.Handler {
	return NewHandlerWithPhoneAlerts(database, internalRanges, hub, mailConfigured, birdcageVersion, upgrade, storage, nil)
}

// NewHandlerWithPhoneAlerts is NewHandlerWithStorage with the service GET
// /api/settings/phone-alerts reports (issue #60), nil when no channel is set
// up; cmd/birdcage uses it.
func NewHandlerWithPhoneAlerts(database *db.DB, internalRanges []*net.IPNet, hub *stream.Hub, mailConfigured bool, birdcageVersion string, upgrade UpgradeConfig, storage StorageConfig, alerts *phonealert.Service) http.Handler {
	return serveDashboard(&handler{db: database, now: time.Now, internalRanges: internalRanges, hub: hub, mailConfigured: mailConfigured, birdcageVersion: birdcageVersion, upgrade: upgrade, storage: storage, alerts: alerts})
}

// newHandler is newHandlerWithHub with a hub of its own, mail off and no
// birdcage version -- every existing test in this package builds a
// handler with this, and none of them care about streaming, mail or the
// agent-out-of-date field, so they're untouched by issues #44, #55 and
// #54.
func newHandler(database *db.DB, now func() time.Time, internalRanges []*net.IPNet) http.Handler {
	return newHandlerWithHub(database, now, internalRanges, stream.NewHub(), false, "", UpgradeConfig{}, StorageConfig{})
}

// newHandlerWithMail is newHandler with issue #55's flag, for the tests
// that exercise GET /api/mail in both of its states.
func newHandlerWithMail(database *db.DB, now func() time.Time, mailConfigured bool) http.Handler {
	return newHandlerWithHub(database, now, nil, stream.NewHub(), mailConfigured, "", UpgradeConfig{}, StorageConfig{})
}

// newHandlerWithStorage is newHandler with issue #49 slice 3c's settings, for
// the tests of GET /api/storage.
func newHandlerWithStorage(database *db.DB, now func() time.Time, storage StorageConfig) http.Handler {
	return newHandlerWithHub(database, now, nil, stream.NewHub(), false, "", UpgradeConfig{}, storage)
}

// newHandlerWithVersion is newHandler with issue #54's birdcageVersion
// set, for the tests that exercise the birdcage_version field and the
// agent_out_of_date state it drives.
func newHandlerWithVersion(database *db.DB, now func() time.Time, birdcageVersion string) http.Handler {
	return newHandlerWithHub(database, now, nil, stream.NewHub(), false, birdcageVersion, UpgradeConfig{}, StorageConfig{})
}

// newHandlerWithUpgrade is newHandlerWithVersion with issue #54's
// upgrade-command facts set, for the tests of upgrade_available.
func newHandlerWithUpgrade(database *db.DB, now func() time.Time, birdcageVersion string, upgrade UpgradeConfig) http.Handler {
	return newHandlerWithHub(database, now, nil, stream.NewHub(), false, birdcageVersion, upgrade, StorageConfig{})
}

func newHandlerWithHub(database *db.DB, now func() time.Time, internalRanges []*net.IPNet, hub *stream.Hub, mailConfigured bool, birdcageVersion string, upgrade UpgradeConfig, storage StorageConfig) http.Handler {
	return serveDashboard(&handler{db: database, now: now, internalRanges: internalRanges, hub: hub, mailConfigured: mailConfigured, birdcageVersion: birdcageVersion, upgrade: upgrade, storage: storage})
}

func serveDashboard(h *handler) http.Handler {
	protected := dashboardRoutes(h)

	// Each known route is registered individually (rather than mounting
	// dashboardRoutes at the "/api/" prefix) so anything dashboardRoutes
	// does *not* register -- any other path under /api/ -- falls through
	// to notFoundJSON below instead of dashboardRoutes' own mux producing
	// a plain-text 404. A wrong method on a known path reaches
	// dashboardRoutes' mux too, where its explicit 405 handler answers it
	// as a problem with an Allow header (#217).
	mux := http.NewServeMux()
	mux.Handle("/api/alerts", protected)
	mux.Handle("/api/instances", protected)
	mux.Handle("/api/stats", protected)
	mux.Handle("/api/canaries", protected)
	mux.Handle("/api/canaries/{id}", protected)
	mux.Handle("/api/canaries/{id}/runs", protected)
	mux.Handle("/api/canary", protected)
	mux.Handle("/api/scans", protected)
	mux.Handle("/api/findings", protected)
	mux.Handle("/api/visitors", protected)
	mux.Handle("/api/trace", protected)
	mux.Handle("/api/stream", protected)
	mux.Handle("/api/history", protected)
	mux.Handle("/api/mail", protected)
	mux.Handle("/api/storage", protected)
	mux.Handle(SettingsKeepPath, protected)
	mux.Handle(SettingsPhoneAlertsPath, protected)
	mux.Handle(SettingsSignInHoldsPath, protected)
	mux.HandleFunc("/", notFoundJSON)
	return mux
}

// dashboardRouteSpec is one dashboardRoutes registration. Kept as data
// rather than inline mux.HandleFunc calls so api_test.go's
// TestDashboardRoutesAllReadOnly can inspect the exact same list
// dashboardRoutes registers from -- there is no second copy for the two
// to drift apart from, so a route added here without updating that test
// is still caught by it, not just by remembering to.
type dashboardRouteSpec struct {
	method  string
	path    string
	handler http.HandlerFunc
}

// dashboardRouteSpecs is birdcage's entire dashboard API -- eighteen GET
// routes (including /api/stream, issue #44, /api/history, issue #56,
// /api/mail, issue #55, /api/scans, issue #108 slice 1,
// /api/canaries/{id}, issue #221, and its old alias /api/canary,
// issue #118, /api/canaries/{id}/runs, issue #116, /api/findings,
// issue #109, /api/storage, issue #49 slice 3c, and the three internal/auth
// lets only an admin session read, see AdminOnlyRead: /api/settings/keep,
// issue #49, /api/settings/phone-alerts, issue #60, and
// /api/settings/sign-in-holds, issue #189) -- and nothing else.
//
// Owner, 2026-09-26: the dashboard API stays read-only. Login exists now
// (#8), but a read API token is answered by this very handler (see
// internal/auth.Service.Wrap), so a mutating route registered here would
// let a token that was meant to read change birdcage's state. Issue #124
// briefly added POST /api/canary/settings
// here and was told to take it back out; issue #135 removed the one
// mutating route that did exist, POST /api/heartbeat, for the same
// reason (it required no credential at all). TestDashboardRoutesAllRead
// Only (api_test.go) is what stops a mutating route landing here
// silently again. birdcage's one per-canary-settings write path is the
// `birdcage agent settings set` CLI (cmd/birdcage/agentsettings.go), run
// on the host, not over this API.
func dashboardRouteSpecs(h *handler) []dashboardRouteSpec {
	return []dashboardRouteSpec{
		{http.MethodGet, "/api/alerts", h.handleAlerts},
		{http.MethodGet, "/api/instances", h.handleInstances},
		{http.MethodGet, "/api/stats", h.handleStats},
		{http.MethodGet, "/api/canaries", h.handleCanaries},
		{http.MethodGet, "/api/canary", h.handleCanary},
		{http.MethodGet, "/api/canaries/{id}", h.handleCanaryPage},
		{http.MethodGet, "/api/canaries/{id}/runs", h.handleCanaryRuns},
		{http.MethodGet, "/api/scans", h.handleScans},
		{http.MethodGet, "/api/findings", h.handleFindings},
		{http.MethodGet, "/api/visitors", h.handleVisitors},
		{http.MethodGet, "/api/trace", h.handleTrace},
		{http.MethodGet, "/api/stream", h.handleStream},
		{http.MethodGet, "/api/history", h.handleHistory},
		{http.MethodGet, "/api/mail", h.handleMail},
		{http.MethodGet, "/api/storage", h.handleStorage},
		{http.MethodGet, SettingsKeepPath, h.handleSettingsKeep},
		{http.MethodGet, SettingsPhoneAlertsPath, h.handleSettingsPhoneAlerts},
		{http.MethodGet, SettingsSignInHoldsPath, h.handleSettingsSignInHolds},
	}
}

// DashboardRoutePaths returns the path of every dashboard route, in the
// order they are registered. The sign-in tests in internal/auth check
// their own list of routes against it, so a new route cannot be added
// here and left out there (#210).
func DashboardRoutePaths() []string {
	specs := dashboardRouteSpecs(&handler{})
	paths := make([]string, len(specs))
	for i, s := range specs {
		paths[i] = s.path
	}
	return paths
}

// DashboardRoutes returns every dashboard route as "METHOD /path", in the
// order they are registered. The contract test (gate/contracttest, #222)
// holds docs/api/dashboard.yaml to it.
func DashboardRoutes() []string {
	specs := dashboardRouteSpecs(&handler{})
	routes := make([]string, len(specs))
	for i, s := range specs {
		routes[i] = s.method + " " + s.path
	}
	return routes
}

// dashboardRoutes registers dashboardRouteSpecs on a fresh mux. Mirrors
// mikroview's readOnlyRoutes (internal/api/auth.go there): a caller
// dispatched to this mux is structurally unable to reach anything but
// these routes, because nothing else is ever registered on it. That
// property is what the sign-in gate (issue #8, ADR-0016) relies on: a
// read API token is routed to this handler and nowhere else.
//
// A method the table does not list on one of its paths is a 405 problem
// with an Allow header (#217), not ServeMux's plain-text 405.
func dashboardRoutes(h *handler) *http.ServeMux {
	mux := http.NewServeMux()
	specs := dashboardRouteSpecs(h)
	routes := make([]problem.Route, 0, len(specs))
	for _, spec := range specs {
		mux.HandleFunc(spec.method+" "+spec.path, spec.handler)
		routes = append(routes, problem.Route{Method: spec.method, Path: spec.path})
	}
	problem.RegisterMethodNotAllowed(mux, routes, WriteProblem)
	return mux
}

// notFoundJSON answers any /api/ path no route claims: a 404 problem.
func notFoundJSON(w http.ResponseWriter, r *http.Request) {
	WriteProblem(w, http.StatusNotFound, "")
}

// writeJSON is the only place a response body is written in this
// package, so Content-Type and encode-failure handling live in one
// place. The status line and headers are already on the wire by the
// time Encode could fail, so a failure here can't become a different
// status code -- it's logged (server-side only; the error text itself
// never reaches the client) rather than silently dropped.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: write response: %v", err)
	}
}
