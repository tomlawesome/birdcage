// Contract test for the dashboard API (#222): docs/api/dashboard.yaml held to
// the real handlers. The route table in internal/api, the document and
// SECURITY.md must name the same routes and methods; every operation's
// success response, and each kind of failure, is checked against its schema
// from a real server on a seeded database; a member the document does not
// name fails the test.
//
// This is its own Go module so the validator, kin-openapi, stays out of
// birdcage's go.mod and out of every shipped binary. It reaches birdcage's
// internal packages because its path starts with the main module's.
package contracttest

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	legacyrouter "github.com/getkin/kin-openapi/routers/legacy"

	"github.com/tomlawesome/birdcage/internal/api"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
	"github.com/tomlawesome/birdcage/internal/stream"
)

const (
	docPath      = "../../docs/api/dashboard.yaml"
	securityPath = "../../SECURITY.md"
)

// notDriven names what this test cannot reach, and why. A key is an
// operation ("GET /api/x") or one of its documented statuses ("GET /api/x
// 500"). The test fails if a key names something the document does not
// hold, and if a documented response is neither driven nor listed here.
var notDriven = map[string]string{
	"GET /api/stream 500": "only for a ResponseWriter that cannot flush; every real one can, so no request reaches it",
}

// alwaysThere names optional members that every response happens to carry,
// each with why that is not a missing "required".
var alwaysThere = map[string]string{
	"CanaryFacts.token_rotates_at": "one global schedule setting: it is omitted only when the setting does not parse, which would hide it from every canary page",
	"GateProblem.detail":           "gauntlet's gate refusals this test can reach all carry a detail; omitted only when it has nothing to add to the title",
}

func loadDoc(t *testing.T) *openapi3.T {
	t.Helper()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(docPath)
	if err != nil {
		t.Fatalf("loading %s: %v", docPath, err)
	}
	if err := doc.Validate(loader.Context); err != nil {
		t.Fatalf("%s is not a valid OpenAPI document: %v", docPath, err)
	}
	if !doc.IsOpenAPI31OrLater() {
		t.Fatalf("%s declares openapi %q, want 3.1", docPath, doc.OpenAPI)
	}
	return doc
}

// documentedOperations lists every "METHOD /path" the document holds.
func documentedOperations(doc *openapi3.T) []string {
	var ops []string
	for path, item := range doc.Paths.Map() {
		for method := range item.Operations() {
			ops = append(ops, method+" "+path)
		}
	}
	sort.Strings(ops)
	return ops
}

// diff reports what is in a and not in b.
func diff(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// TestRoutesMatchDocument: a route or method in the code and not in the
// document fails, and so does the reverse.
func TestRoutesMatchDocument(t *testing.T) {
	doc := loadDoc(t)
	code := api.DashboardRoutes()
	docOps := documentedOperations(doc)
	sort.Strings(code)
	if len(code) == 0 {
		t.Fatal("api.DashboardRoutes() is empty")
	}
	for _, r := range diff(code, docOps) {
		t.Errorf("%s is served (internal/api/api.go, dashboardRouteSpecs) but not in %s", r, docPath)
	}
	for _, r := range diff(docOps, code) {
		t.Errorf("%s is in %s but not served (internal/api/api.go, dashboardRouteSpecs)", r, docPath)
	}
}

// securityRoutes reads the dashboard route table out of SECURITY.md: the
// table whose rows include /api/alerts. The "/" row is the frontend, not
// part of the API, and is left out.
func securityRoutes(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(securityPath)
	if err != nil {
		t.Fatalf("reading %s: %v", securityPath, err)
	}
	var tables [][]string
	var cur []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			if cur != nil {
				tables = append(tables, cur)
				cur = nil
			}
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 2 {
			continue
		}
		path := strings.Trim(strings.TrimSpace(cells[0]), "`")
		method := strings.TrimSpace(cells[1])
		if strings.HasPrefix(path, "/api/") {
			cur = append(cur, method+" "+path)
		} else if cur == nil && path == "Route" {
			cur = []string{}
		}
	}
	if cur != nil {
		tables = append(tables, cur)
	}
	for _, tb := range tables {
		if slices.Contains(tb, "GET /api/alerts") {
			sort.Strings(tb)
			return tb
		}
	}
	t.Fatalf("%s has no route table holding /api/alerts", securityPath)
	return nil
}

// TestSecurityTableMatchesDocument: SECURITY.md and the document name the
// same routes and methods.
func TestSecurityTableMatchesDocument(t *testing.T) {
	doc := loadDoc(t)
	docOps := documentedOperations(doc)
	table := securityRoutes(t)
	for _, r := range diff(docOps, table) {
		t.Errorf("%s is in %s but has no row in %s's route table", r, docPath, securityPath)
	}
	for _, r := range diff(table, docOps) {
		t.Errorf("%s has a row for %s that %s does not hold", securityPath, r, docPath)
	}
}

// ---------------------------------------------------------------------------
// What each operation is asked.

// opCase is how to reach one operation. path is the request for its success
// response; ok are further queries that must also succeed; bad are queries
// the handler must refuse with 400.
type opCase struct {
	path string
	ok   []string
	bad  []string
	// missing is a path that must answer 404 (an unknown canary).
	missing string
}

var cases = map[string]opCase{
	"GET /api/alerts": {
		path: "/api/alerts",
		ok: []string{"?limit=2", "?canary=" + canaryOK, "?instance=" + canaryOK, "?source_ip=203.0.113.5", "?service=ssh",
			"?since=2020-01-01T00:00:00Z&until=2099-01-01T00:00:00Z", "?before=100000", "?limit=1000"},
		bad: []string{"?limit=0", "?before=x", "?since=yesterday", "?canary=a&instance=b"},
	},
	"GET /api/instances": {path: "/api/instances"},
	"GET /api/stats":     {path: "/api/stats"},
	"GET /api/canaries": {
		path: "/api/canaries",
		ok:   []string{"?range=15m", "?range=90d"},
		bad:  []string{"?range=2h"},
	},
	"GET /api/canary": {
		path: "/api/canary?id=" + canaryOK,
		ok:   []string{"?id=" + canarySilent, "?id=" + canaryScanner, "?id=" + canaryPending, "?id=" + canaryConflict, "?id=" + canaryOK + "&range=15m"},
		bad:  []string{"", "?id=" + canaryOK + "&range=2h"},
		// the unknown id is checked through missing
		missing: "/api/canary?id=no-such-canary",
	},
	"GET /api/canaries/{id}": {
		path:    "/api/canaries/" + canaryOK,
		ok:      []string{"/api/canaries/" + canarySilent, "/api/canaries/" + canaryScanner, "/api/canaries/" + canaryPending, "/api/canaries/" + canaryConflict, "/api/canaries/" + canaryClean, "/api/canaries/" + canaryTrouble, "/api/canaries/" + canaryRenewal, "/api/canaries/" + scannerOld, "/api/canaries/" + scannerBare, "?range=15m"},
		bad:     []string{"?range=2h"},
		missing: "/api/canaries/no-such-canary",
	},
	"GET /api/canaries/{id}/runs": {
		path:    "/api/canaries/" + canaryScanner + "/runs",
		ok:      []string{"?limit=1", "/api/canaries/" + canaryOK + "/runs", "/api/canaries/" + scannerOld + "/runs", "/api/canaries/" + scannerBare + "/runs"},
		bad:     []string{"?limit=0", "?cursor=garbage"},
		missing: "/api/canaries/no-such-canary/runs",
	},
	"GET /api/scans": {
		path: "/api/scans",
		ok:   []string{"?limit=1"},
		bad:  []string{"?limit=0"},
	},
	"GET /api/findings": {
		path: "/api/findings",
		ok:   []string{"?state=all", "?state=fixed", "?limit=1", "?canary=" + canaryScanner, "?agent_id=" + canaryScanner},
		bad:  []string{"?state=open", "?limit=0"},
	},
	"GET /api/visitors": {
		path: "/api/visitors",
		ok:   []string{"?limit=1", "?range=15m", "?before=2099-01-01T00:00:00Z"},
		bad:  []string{"?limit=0", "?before=x"},
	},
	"GET /api/trace": {
		path: "/api/trace",
		ok:   []string{"?range=15m", "?range=90d"},
		bad:  []string{"?range=2h"},
	},
	"GET /api/stream":                 {path: "/api/stream"},
	"GET /api/history":                {path: "/api/history", ok: []string{"?range=90d", "?canary=" + canaryOK, "?canary=no-such-canary"}, bad: []string{"?range=2h"}},
	"GET /api/mail":                   {path: "/api/mail"},
	"GET /api/storage":                {path: "/api/storage"},
	"GET /api/settings/keep":          {path: "/api/settings/keep"},
	"GET /api/settings/phone-alerts":  {path: "/api/settings/phone-alerts"},
	"GET /api/settings/sign-in-holds": {path: "/api/settings/sign-in-holds"},
}

// target builds a request target from an operation's base request: a suffix
// beginning "/" is a whole request, one beginning "?" replaces the base's
// query, and "" is the base without its query.
func target(base, suffix string) string {
	if strings.HasPrefix(suffix, "/") {
		return suffix
	}
	path, _, _ := strings.Cut(base, "?")
	return path + suffix
}

// ---------------------------------------------------------------------------
// The checker.

type contract struct {
	t      *testing.T
	doc    *openapi3.T
	router routers.Router
	seen   map[string]map[int]bool // operation -> statuses seen
	shapes map[string]bool         // problem type of every failure seen
	walk   *memberWalker
}

func newContract(t *testing.T) *contract {
	t.Helper()
	doc := loadDoc(t)
	router, err := legacyrouter.NewRouter(doc)
	if err != nil {
		t.Fatalf("building a router over %s: %v", docPath, err)
	}
	return &contract{t: t, doc: doc, router: router, seen: map[string]map[int]bool{}, shapes: map[string]bool{}, walk: newMemberWalker()}
}

var options = &openapi3filter.Options{
	AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
	IncludeResponseStatus: true, // an undocumented status is a failure
	MultiError:            true,
}

// send makes the request, checks it and its response against the document,
// and returns both. as names the operation to judge the response by when the
// request itself is not in the document (an unknown path, a refused method);
// bad marks a request that is not meant to match the document.
type sendOpts struct {
	as  string
	bad bool
	hdr map[string]string
}

func (c *contract) send(client *http.Client, base, method, target string, o sendOpts) (*http.Response, []byte) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(c.t.Context(), method, base+target, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	for k, v := range o.hdr {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, target, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("%s %s: reading body: %v", method, target, err)
	}
	c.check(req, resp, body, o)
	return resp, body
}

// check judges one exchange.
func (c *contract) check(req *http.Request, resp *http.Response, body []byte, o sendOpts) {
	c.t.Helper()
	what := req.Method + " " + req.URL.RequestURI()

	routeReq := req
	if o.as != "" {
		method, path, _ := strings.Cut(o.as, " ")
		r := req.Clone(req.Context())
		r.Method = method
		r.URL = &url.URL{Scheme: req.URL.Scheme, Host: req.URL.Host, Path: path}
		routeReq = r
	} else if req.Method != http.MethodGet {
		r := req.Clone(req.Context())
		r.Method = http.MethodGet
		routeReq = r
	}
	route, params, err := c.router.FindRoute(routeReq)
	if err != nil {
		c.t.Errorf("%s: no such operation in %s: %v", what, docPath, err)
		return
	}
	in := &openapi3filter.RequestValidationInput{Request: routeReq, PathParams: params, Route: route, Options: options}
	if !o.bad && o.as == "" && req.Method == http.MethodGet {
		if err := openapi3filter.ValidateRequest(req.Context(), in); err != nil {
			c.t.Errorf("%s: request does not match %s: %v", what, docPath, err)
		}
	}

	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: resp.StatusCode, Header: resp.Header, Options: options}
	out.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(req.Context(), out); err != nil {
		c.t.Errorf("%s -> %d %q: response does not match %s: %v", what, resp.StatusCode, truncate(body), docPath, err)
	}
	c.checkHeaders(what, resp)

	op := route.Method + " " + route.Path
	if c.seen[op] == nil {
		c.seen[op] = map[int]bool{}
	}
	c.seen[op][resp.StatusCode] = true

	ct, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if ct == "application/problem+json" {
		var p map[string]any
		if json.Unmarshal(body, &p) == nil {
			if typ, ok := p["type"].(string); ok {
				c.shapes[typ+" "+strconv.Itoa(resp.StatusCode)] = true
			}
		}
	}
	// Members the document does not name, whatever its schema allows.
	if respRef := c.responseSchema(route.Operation, resp.StatusCode, ct); respRef != nil && len(body) > 0 {
		var v any
		if err := json.Unmarshal(body, &v); err != nil {
			c.t.Errorf("%s -> %d: body is not JSON: %v", what, resp.StatusCode, err)
			return
		}
		for _, p := range c.walk.walk(respRef, v, "") {
			c.t.Errorf("%s -> %d: %s", what, resp.StatusCode, p)
		}
	}
}

// checkHeaders is the document's header rule for every JSON body, kept
// apart from the schema check so a missing header names itself.
func (c *contract) checkHeaders(what string, resp *http.Response) {
	c.t.Helper()
	ct, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if ct != "application/json" && ct != "application/problem+json" {
		return
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		c.t.Errorf("%s -> %d: Cache-Control = %q, want no-store", what, resp.StatusCode, got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		c.t.Errorf("%s -> %d: X-Content-Type-Options = %q, want nosniff", what, resp.StatusCode, got)
	}
}

// responseSchema is the schema the document gives a status and media type.
func (c *contract) responseSchema(op *openapi3.Operation, status int, mime string) *openapi3.SchemaRef {
	ref := op.Responses.Status(status)
	if ref == nil || ref.Value == nil {
		return nil
	}
	mt := ref.Value.Content.Get(mime)
	if mt == nil {
		return nil
	}
	return mt.Schema
}

func truncate(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "..."
	}
	return string(b)
}

// ---------------------------------------------------------------------------
// Members the document does not name, and members it names that nothing sent.

type memberWalker struct {
	seen     map[string]bool // "Schema.member" present in some response
	optional map[string]bool // "Schema.member" the document allows to be absent
	objects  map[string]int  // "Schema.member" -> objects that could carry an optional member
	present  map[string]int  // "Schema.member" -> of those, how many did
}

func newMemberWalker() *memberWalker {
	return &memberWalker{seen: map[string]bool{}, optional: map[string]bool{}, objects: map[string]int{}, present: map[string]int{}}
}

type flat struct {
	name   string
	schema *openapi3.Schema
}

// flatten gathers a schema and every schema it combines with (allOf, anyOf,
// oneOf), each with the name of the nearest named schema above it.
func flatten(ref *openapi3.SchemaRef, name string, out *[]flat) {
	if ref == nil || ref.Value == nil {
		return
	}
	if ref.Ref != "" {
		name = ref.Ref[strings.LastIndex(ref.Ref, "/")+1:]
	}
	*out = append(*out, flat{name, ref.Value})
	for _, group := range []openapi3.SchemaRefs{ref.Value.AllOf, ref.Value.AnyOf, ref.Value.OneOf} {
		for _, sub := range group {
			flatten(sub, name, out)
		}
	}
}

// walk returns one problem per member of v that no schema in ref names.
func (w *memberWalker) walk(ref *openapi3.SchemaRef, v any, path string) []string {
	var problems []string
	var fl []flat
	flatten(ref, "", &fl)
	switch val := v.(type) {
	case map[string]any:
		var addl *openapi3.SchemaRef
		for _, f := range fl {
			if f.schema.AdditionalProperties.Schema != nil {
				addl = f.schema.AdditionalProperties.Schema
			}
			for name := range f.schema.Properties {
				if f.schema.Properties[name] != nil && !requiredAnywhere(fl, name) {
					key := f.name + "." + name
					w.optional[key] = true
					w.objects[key]++
					if _, ok := val[name]; ok {
						w.present[key]++
					}
				}
			}
		}
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			declared := false
			for _, f := range fl {
				if prop := f.schema.Properties[k]; prop != nil {
					declared = true
					w.seen[f.name+"."+k] = true
					problems = append(problems, w.walk(prop, val[k], path+"."+k)...)
				}
			}
			if !declared {
				if addl != nil {
					problems = append(problems, w.walk(addl, val[k], path+"."+k)...)
					continue
				}
				problems = append(problems, fmt.Sprintf("member %q%s is not in the document", strings.TrimPrefix(path+"."+k, "."), ""))
			}
		}
	case []any:
		for _, f := range fl {
			if f.schema.Items != nil {
				for i, el := range val {
					problems = append(problems, w.walk(f.schema.Items, el, fmt.Sprintf("%s[%d]", path, i))...)
				}
				break
			}
		}
	}
	return problems
}

// requiredAnywhere: some schema in the group requires name. A refinement that
// only restates a member's type does not make it optional.
func requiredAnywhere(fl []flat, name string) bool {
	for _, f := range fl {
		if slices.Contains(f.schema.Required, name) {
			return true
		}
	}
	return false
}

// alwaysPresent lists optional members that every object carried: the
// document allows them to be absent, but nothing sent one without. A name
// wrongly taken out of a schema's required list shows up here.
func (w *memberWalker) alwaysPresent() []string {
	var out []string
	for m, n := range w.objects {
		if n > 0 && w.present[m] == n {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

// unseen lists optional members that no response carried.
func (w *memberWalker) unseen() []string {
	var out []string
	for m := range w.optional {
		if !w.seen[m] {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------

func runIDOf(t *testing.T, cmd store.CanaryCommand) string {
	t.Helper()
	var p store.ScanParams
	if err := json.Unmarshal([]byte(cmd.Params), &p); err != nil || p.RunID == "" {
		t.Fatalf("scan command has no run id: %v", err)
	}
	return p.RunID
}

// concrete is the request for an operation's success response.
func concrete(op string) string { return cases[op].path }

// TestContract drives every operation: who may ask, what a success looks
// like, and each kind of failure, all on one running server.
func TestContract(t *testing.T) {
	c := newContract(t)

	// The table of cases and the document name the same operations.
	docOps := documentedOperations(c.doc)
	for _, op := range docOps {
		if _, ok := cases[op]; !ok {
			t.Errorf("%s is in %s but the contract test has no case for it", op, docPath)
		}
	}
	for op := range cases {
		if !slices.Contains(docOps, op) {
			t.Errorf("the contract test has a case for %s, which %s does not hold", op, docPath)
		}
	}
	for key := range notDriven {
		parts := strings.Fields(key)
		if len(parts) < 2 || len(parts) > 3 {
			t.Errorf("notDriven key %q is not \"METHOD /path\" or \"METHOD /path STATUS\"", key)
			continue
		}
		op := parts[0] + " " + parts[1]
		if !slices.Contains(docOps, op) {
			t.Errorf("notDriven names %q, which is not an operation in %s", key, docPath)
			continue
		}
		if len(parts) == 3 {
			if item := c.doc.Paths.Find(parts[1]); item == nil || item.Get == nil || item.Get.Responses.Status(atoi(parts[2])) == nil {
				t.Errorf("notDriven names %q, but %s does not document that status", key, docPath)
			}
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	database := dbtest.SQLite(t)
	seed(t, database)
	sys := startSystem(t, database)
	base := sys.server.URL
	anon := newClient(t)

	// 1. No account yet: the gate answers every operation 503 setup-required.
	for _, op := range docOps {
		c.expect(anon, base, op, concrete(op), http.StatusServiceUnavailable, sendOpts{})
	}

	// 2. An account stopped at a forced-auth door: 403 on every operation.
	door, enrol := sys.registerAdmin()
	for _, op := range docOps {
		resp, _ := c.expect(door, base, op, concrete(op), http.StatusForbidden, sendOpts{})
		if resp.Header.Get("X-Auth-Gate") == "" {
			t.Errorf("%s: 403 at the door has no X-Auth-Gate header", op)
		}
	}
	secret := enrol()

	// 3. No credential, and a token that is not one: 401.
	for _, op := range docOps {
		c.expect(anon, base, op, concrete(op), http.StatusUnauthorized, sendOpts{})
	}
	c.expect(newClient(t), base, "GET /api/alerts", "/api/alerts", http.StatusUnauthorized, sendOpts{hdr: map[string]string{"Authorization": "Bearer not-a-token"}})

	admin := sys.signIn(door, adminName, adminPassword, secret)
	plain := sys.plainUser(admin)
	token := sys.readToken(admin)
	bearer := sendOpts{hdr: map[string]string{"Authorization": "Bearer " + token}}

	// 4. A signed-in admin: success, every extra query, every refusal.
	for _, op := range docOps {
		if op == "GET /api/stream" {
			continue
		}
		cs := cases[op]
		c.expect(admin, base, op, cs.path, http.StatusOK, sendOpts{})
		for _, q := range cs.ok {
			c.expect(admin, base, op, target(cs.path, q), http.StatusOK, sendOpts{})
		}
		for _, q := range cs.bad {
			c.expect(admin, base, op, target(cs.path, q), http.StatusBadRequest, sendOpts{bad: true})
		}
		if cs.missing != "" {
			c.expect(admin, base, op, cs.missing, http.StatusNotFound, sendOpts{})
		}
		// A method the route does not take: 405 with Allow.
		resp, _ := c.expect(admin, base, op, strings.SplitN(cs.path, "?", 2)[0], http.StatusMethodNotAllowed,
			sendOpts{bad: true, hdr: map[string]string{csrfHeader: csrfValue}}, http.MethodPost)
		if got := resp.Header.Get("Allow"); got != "GET, HEAD" {
			t.Errorf("POST %s: Allow = %q, want \"GET, HEAD\"", cs.path, got)
		}
	}
	// The stream takes no other method either.
	c.expect(admin, base, "GET /api/stream", "/api/stream", http.StatusMethodNotAllowed,
		sendOpts{bad: true, hdr: map[string]string{csrfHeader: csrfValue}}, http.MethodPost)
	// A path under /api/ no route claims is 404; the document lists it once,
	// as the canary page's NotFound.
	c.expect(admin, base, "GET /api/canaries/{id}", "/api/no-such-route", http.StatusNotFound, sendOpts{as: "GET /api/canaries/x"})

	// 5. An account below admin, and a read token: everything but the keep
	// periods and the phone alerts; there 403 and 404.
	for _, op := range docOps {
		if op == "GET /api/stream" {
			continue
		}
		cs := cases[op]
		wantPlain, wantToken := http.StatusOK, http.StatusOK
		if op == "GET /api/settings/keep" || op == "GET /api/settings/phone-alerts" || op == "GET /api/settings/sign-in-holds" {
			wantPlain, wantToken = http.StatusForbidden, http.StatusNotFound
		}
		c.expect(plain, base, op, cs.path, wantPlain, sendOpts{})
		c.expect(newClient(t), base, op, cs.path, wantToken, bearer)
	}

	// 6. The event stream.
	c.driveStream(sys, admin)
	c.driveStream(sys, plain)

	// 7. The stream at capacity, and a store that fails.
	c.driveCapacity()
	c.driveStoreFailure()

	// Every documented response was driven, or is listed with a reason.
	for _, op := range docOps {
		item := c.doc.Paths.Find(strings.SplitN(op, " ", 2)[1])
		for code := range item.Get.Responses.Map() {
			status := atoi(code)
			if c.seen[op][status] {
				continue
			}
			if _, ok := notDriven[op+" "+code]; ok {
				continue
			}
			if _, ok := notDriven[op]; ok {
				continue
			}
			t.Errorf("%s: documented %d was never driven, and notDriven does not list it", op, status)
		}
		for status := range c.seen[op] {
			if reason, ok := notDriven[op+" "+strconv.Itoa(status)]; ok {
				t.Errorf("%s %d is listed in notDriven (%s) but was driven: remove it", op, status, reason)
			}
		}
	}
	for _, m := range c.walk.unseen() {
		t.Errorf("optional member never sent by any response: %s", m)
	}
	for _, m := range c.walk.alwaysPresent() {
		if reason, ok := alwaysThere[m]; ok {
			_ = reason
			continue
		}
		t.Errorf("optional member present in every object that could carry it: %s (a name wrongly left out of required, or seed data that never omits it)", m)
	}
	for m := range alwaysThere {
		if !slices.Contains(c.walk.alwaysPresent(), m) {
			t.Errorf("alwaysThere lists %s, which is no longer always present: remove it", m)
		}
	}
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

// expect sends GET (or the given method) and requires status want.
func (c *contract) expect(client *http.Client, base, _, tgt string, want int, o sendOpts, method ...string) (*http.Response, []byte) {
	c.t.Helper()
	m := http.MethodGet
	if len(method) > 0 {
		m = method[0]
	}
	resp, body := c.send(client, base, m, tgt, o)
	if resp.StatusCode != want {
		c.t.Errorf("%s %s: status %d, want %d: %s", m, tgt, resp.StatusCode, want, truncate(body))
	}
	return resp, body
}

// driveStream opens /api/stream, has an alert stored, and checks the
// headers and the event it sends.
func (c *contract) driveStream(sys *system, client *http.Client) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sys.server.URL+"/api/stream", nil)
	if err != nil {
		c.t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		c.t.Fatalf("GET /api/stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		c.t.Fatalf("GET /api/stream: status %d: %s", resp.StatusCode, truncate(b))
	}
	// Headers, by the document; the body is a stream and is read below.
	route, params, err := c.router.FindRoute(req)
	if err != nil {
		c.t.Fatalf("GET /api/stream: %v", err)
	}
	in := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: options}
	noBody := *options
	noBody.ExcludeResponseBody = true
	out := &openapi3filter.ResponseValidationInput{RequestValidationInput: in, Status: resp.StatusCode, Header: resp.Header, Options: &noBody}
	if err := openapi3filter.ValidateResponse(ctx, out); err != nil {
		c.t.Errorf("GET /api/stream: headers do not match %s: %v", docPath, err)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		c.t.Errorf("GET /api/stream: Content-Type = %q, want text/event-stream", ct)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "" {
		c.t.Errorf("GET /api/stream: X-Content-Type-Options = %q; the document says none is sent", got)
	}
	c.markSeen("GET /api/stream", http.StatusOK)

	sys.hub.PublishAlert(store.AlertInsert{})
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil {
		c.t.Fatalf("GET /api/stream: reading the event: %v", err)
	}
	data, ok := strings.CutPrefix(line, "data: ")
	if !ok {
		c.t.Fatalf("GET /api/stream: first line is %q, want a data: line", line)
	}
	var ev any
	if err := json.Unmarshal([]byte(data), &ev); err != nil {
		c.t.Fatalf("GET /api/stream: data line is not JSON: %v", err)
	}
	schema := c.doc.Components.Schemas["StreamEvent"]
	if err := schema.Value.VisitJSON(ev, openapi3.EnableJSONSchema2020()); err != nil {
		c.t.Errorf("GET /api/stream: event %s does not match StreamEvent: %v", strings.TrimSpace(data), err)
	}
	for _, p := range c.walk.walk(schema, ev, "") {
		c.t.Errorf("GET /api/stream: %s", p)
	}
}

func (c *contract) markSeen(op string, status int) {
	if c.seen[op] == nil {
		c.seen[op] = map[int]bool{}
	}
	c.seen[op][status] = true
}

// driveCapacity fills a hub and asks for one more stream: 503 unavailable.
func (c *contract) driveCapacity() {
	c.t.Helper()
	hub := stream.NewHub()
	for i := 0; ; i++ {
		_, cancel, ok := hub.Subscribe()
		if !ok {
			break
		}
		c.t.Cleanup(cancel)
		if i > 10_000 {
			c.t.Fatal("the hub never reached capacity")
		}
	}
	db2 := dbtest.SQLite(c.t)
	srv := httptest.NewServer(api.NewHandlerWithHub(db2, nil, hub, false, serverVersion, api.UpgradeConfig{}))
	defer srv.Close()
	c.expect(srv.Client(), srv.URL, "GET /api/stream", "/api/stream", http.StatusServiceUnavailable, sendOpts{})
}

// driveStoreFailure serves the handlers over a database that has been
// closed: every read fails, and the answer is a 500 problem. The phone alert
// state is held in memory, so that one still answers.
func (c *contract) driveStoreFailure() {
	c.t.Helper()
	db2 := dbtest.SQLite(c.t)
	srv := httptest.NewServer(api.NewHandlerWithStorage(db2, nil, stream.NewHub(), true, serverVersion, upgradeConfig(), storageConfig()))
	defer srv.Close()
	if err := db2.Close(); err != nil {
		c.t.Fatalf("closing the database: %v", err)
	}
	for _, op := range documentedOperations(c.doc) {
		if op == "GET /api/stream" {
			continue
		}
		want := http.StatusInternalServerError
		if op == "GET /api/settings/phone-alerts" {
			want = http.StatusOK
		}
		c.expect(srv.Client(), srv.URL, op, cases[op].path, want, sendOpts{})
	}
}
