package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
)

// Issue #49 slice 2b, the route DELETE /api/admin/alerts/protected, written
// from the specification (rules D1..D10) alone.
//
// Names these tests pin that the specification does not spell out:
//
//	NewAdminHandlerWithStepUp(database, now, runner, stepUp) http.Handler
//	    NewAdminHandler stays as it is and has no step-up: the route then
//	    refuses and deletes nothing (fails closed).
//	StepUpProof{Password, Code string; Assertion json.RawMessage}, json
//	    names password, code, assertion
//	the 409 body: problem fields plus "missing", "not_protected" and
//	    "too_young", each {"count": n, "ids": [..]} (ids at most 50)
//	the audit entry's Reason is one JSON object, see
//	    internal/store/protected_delete_test.go

const (
	pdPath   = "/api/admin/alerts/protected"
	pdAction = "alerts.protected_deleted"
)

// fakeStepUp records every call and refuses with 401 when told to.
type fakeStepUp struct {
	calls  []StepUpProof
	refuse bool
}

func (f *fakeStepUp) fn(w http.ResponseWriter, _ *http.Request, p StepUpProof) bool {
	f.calls = append(f.calls, p)
	if f.refuse {
		WriteProblem(w, http.StatusUnauthorized, "step-up refused")
		return false
	}
	return true
}

type pdFixture struct {
	database *db.DB
	now      time.Time
	step     *fakeStepUp
	admin    http.Handler
	dash     http.Handler
}

func newPDFixture(t *testing.T) *pdFixture {
	t.Helper()
	database := openTempDB(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	step := &fakeStepUp{}
	return &pdFixture{
		database: database, now: now, step: step,
		admin: NewAdminHandlerWithStepUp(database, fixedNow(now), nil, step.fn),
		dash:  newHandler(database, fixedNow(now), nil),
	}
}

// seed inserts one alert aged ago before the fixture's clock.
func (f *pdFixture) seed(t *testing.T, label string, ago time.Duration, protected bool) int64 {
	t.Helper()
	p := 0
	if protected {
		p = 1
	}
	at := f.now.Add(-ago).UTC().Format(time.RFC3339Nano)
	if _, err := f.database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, synthetic, protected)
		VALUES (?, '203.0.113.9', 22, 'ssh', 'raw', ?, 0, ?)`, label, at, p); err != nil {
		t.Fatalf("seed %s: %v", label, err)
	}
	var id int64
	if err := f.database.QueryRow(`SELECT id FROM alerts WHERE instance_id = ?`, label).Scan(&id); err != nil {
		t.Fatalf("id of %s: %v", label, err)
	}
	return id
}

func (f *pdFixture) alerts(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.database.QueryRow(`SELECT COUNT(*) FROM alerts`).Scan(&n); err != nil {
		t.Fatalf("count alerts: %v", err)
	}
	return n
}

func (f *pdFixture) auditReasons(t *testing.T) (reasons []string, by []string) {
	t.Helper()
	rs, err := f.database.Query(`SELECT reason, triggered_by FROM audit_log WHERE action = ? ORDER BY id`, pdAction)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer func() { _ = rs.Close() }()
	for rs.Next() {
		var r, b string
		if err := rs.Scan(&r, &b); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		reasons, by = append(reasons, r), append(by, b)
	}
	return reasons, by
}

// del sends the request through the admin handler as the signed-in admin.
func (f *pdFixture) del(t *testing.T, handler http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, pdPath, strings.NewReader(body))
	req = req.WithContext(WithActor(req.Context(), adminActor))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func (f *pdFixture) send(t *testing.T, body string) *httptest.ResponseRecorder {
	return f.del(t, f.admin, body)
}

func idsBody(ids ...int64) string {
	b, _ := json.Marshal(map[string]any{"ids": ids, "password": "pw", "code": "123456"})
	return string(b)
}

func beforeBody(at time.Time) string {
	return fmt.Sprintf(`{"before":%q,"password":"pw","code":"123456"}`, at.UTC().Format(time.RFC3339))
}

func problemDetail(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode problem: %v; body=%s", err, rec.Body.String())
	}
	return p.Detail
}

func deletedCount(t *testing.T, rec *httptest.ResponseRecorder) int {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v; body=%s", err, rec.Body.String())
	}
	var n int
	if raw, ok := body["deleted"]; !ok || json.Unmarshal(raw, &n) != nil {
		t.Fatalf("body %s has no numeric \"deleted\"", rec.Body.String())
	}
	return n
}

type reasonGroup struct {
	Count int     `json:"count"`
	IDs   []int64 `json:"ids"`
}

type refusal409 struct {
	Missing      reasonGroup `json:"missing"`
	NotProtected reasonGroup `json:"not_protected"`
	TooYoung     reasonGroup `json:"too_young"`
}

func decode409(t *testing.T, rec *httptest.ResponseRecorder) refusal409 {
	t.Helper()
	assertProblem(t, rec, http.StatusConflict)
	var r refusal409
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("decode 409: %v; body=%s", err, rec.Body.String())
	}
	return r
}

func sortedIDs(in []int64) string {
	out := append([]int64(nil), in...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return fmt.Sprint(out)
}

// --- the route table -----------------------------------------------------

func TestProtectedDelete_RouteIsDELETEOnAdminAlertsProtected(t *testing.T) {
	found := false
	for _, spec := range adminRouteSpecs(&handler{}) {
		if spec.method == http.MethodDelete && spec.path == pdPath {
			found = true
		}
	}
	if !found {
		t.Errorf("adminRouteSpecs has no DELETE %s", pdPath)
	}
}

func TestProtectedDelete_OtherMethodsAre405(t *testing.T) {
	f := newPDFixture(t)
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch} {
		req := httptest.NewRequest(m, pdPath, strings.NewReader(idsBody(1)))
		req = req.WithContext(WithActor(req.Context(), adminActor))
		rec := httptest.NewRecorder()
		f.admin.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 405", m, pdPath, rec.Code)
		}
	}
	if len(f.step.calls) != 0 {
		t.Errorf("step-up called %d times for wrong methods", len(f.step.calls))
	}
}

// --- D1: shape, then step-up, then rows ----------------------------------

func TestProtectedDelete_D1_AMalformedRequestNeverReachesTheStepUp(t *testing.T) {
	f := newPDFixture(t)
	id := f.seed(t, "p", 48*time.Hour, true)
	f.step.refuse = true // a wrong password: would be 401 if it were ever asked
	for name, body := range map[string]string{
		"not json":      `{{{`,
		"empty body":    ``,
		"neither":       `{"password":"wrong"}`,
		"both":          fmt.Sprintf(`{"ids":[%d],"before":"2026-01-01T00:00:00Z","password":"wrong"}`, id),
		"bad before":    `{"before":"yesterday","password":"wrong"}`,
		"too recent":    beforeBody(f.now.Add(-time.Hour)),
		"empty ids":     `{"ids":[],"password":"wrong"}`,
		"zero id":       `{"ids":[0],"password":"wrong"}`,
		"oversize body": `{"ids":[1],"password":"` + strings.Repeat("x", 70*1024) + `"}`,
	} {
		rec := f.send(t, body)
		if rec.Code != http.StatusBadRequest && (name != "oversize body" || rec.Code != http.StatusRequestEntityTooLarge) {
			t.Errorf("%s: status = %d, want 400; body=%.200s", name, rec.Code, rec.Body.String())
		}
	}
	if len(f.step.calls) != 0 {
		t.Errorf("step-up called %d times for malformed requests, want 0", len(f.step.calls))
	}
	if f.alerts(t) != 1 {
		t.Errorf("alerts left = %d, want 1", f.alerts(t))
	}
}

// D1: a failed step-up tells the caller nothing about which alerts exist.
func TestProtectedDelete_D1_AFailedStepUpRevealsNothingAndDeletesNothing(t *testing.T) {
	f := newPDFixture(t)
	good := f.seed(t, "good", 48*time.Hour, true)
	young := f.seed(t, "young", time.Hour, true)
	f.step.refuse = true

	a := f.send(t, idsBody(good))
	b := f.send(t, idsBody(young, 999999))
	c := f.send(t, beforeBody(f.now.Add(-30*time.Hour)))
	for i, rec := range []*httptest.ResponseRecorder{a, b, c} {
		assertProblem(t, rec, http.StatusUnauthorized)
		if strings.Contains(rec.Body.String(), "missing") || strings.Contains(rec.Body.String(), "too_young") || strings.Contains(rec.Body.String(), "deleted") {
			t.Errorf("response %d says something about the rows: %s", i, rec.Body.String())
		}
	}
	if a.Body.String() != b.Body.String() {
		t.Errorf("a refused step-up answers differently for different ids:\n%s\n%s", a.Body.String(), b.Body.String())
	}
	if f.alerts(t) != 2 {
		t.Errorf("alerts left = %d, want 2", f.alerts(t))
	}
}

// --- D2: shape -----------------------------------------------------------

func TestProtectedDelete_D2_ShapeRefusalsAre400WithASentence(t *testing.T) {
	f := newPDFixture(t)
	f.seed(t, "p", 48*time.Hour, true)
	many := make([]int64, 1001)
	for i := range many {
		many[i] = int64(i + 1)
	}
	manyJSON, _ := json.Marshal(many)
	for name, body := range map[string]string{
		"neither":           `{"password":"pw"}`,
		"both":              `{"ids":[1],"before":"2026-01-01T00:00:00Z","password":"pw"}`,
		"empty ids":         `{"ids":[],"password":"pw"}`,
		"1001 ids":          `{"ids":` + string(manyJSON) + `,"password":"pw"}`,
		"zero id":           `{"ids":[0],"password":"pw"}`,
		"negative id":       `{"ids":[-5],"password":"pw"}`,
		"string id":         `{"ids":["7"],"password":"pw"}`,
		"fractional id":     `{"ids":[1.5],"password":"pw"}`,
		"unparsable before": `{"before":"yesterday","password":"pw"}`,
		"date only before":  `{"before":"2026-01-01","password":"pw"}`,
	} {
		rec := f.send(t, body)
		assertProblem(t, rec, http.StatusBadRequest)
		if problemDetail(t, rec) == "" {
			t.Errorf("%s: no detail sentence", name)
		}
	}
	if len(f.step.calls) != 0 {
		t.Errorf("step-up called %d times, want 0 (D1)", len(f.step.calls))
	}
}

func TestProtectedDelete_D2_BeforeMustBeAtLeast24HoursAgo(t *testing.T) {
	f := newPDFixture(t)
	f.seed(t, "p", 48*time.Hour, true)

	rec := f.send(t, beforeBody(f.now.Add(-24*time.Hour+time.Second)))
	assertProblem(t, rec, http.StatusBadRequest)
	if got := problemDetail(t, rec); got != "before must be at least 24 hours ago" {
		t.Errorf("detail = %q, want %q", got, "before must be at least 24 hours ago")
	}
	if rec = f.send(t, beforeBody(f.now.Add(time.Hour))); rec.Code != http.StatusBadRequest {
		t.Errorf("a time in the future = %d, want 400", rec.Code)
	}
	// exactly 24 hours ago is allowed
	if n := deletedCount(t, f.send(t, beforeBody(f.now.Add(-24*time.Hour)))); n != 1 {
		t.Errorf("deleted = %d for before = exactly 24 h ago, want 1", n)
	}
}

func TestProtectedDelete_D2_ThousandIDsIsAccepted(t *testing.T) {
	f := newPDFixture(t)
	ids := make([]int64, 1000)
	for i := range ids {
		ids[i] = int64(500000 + i)
	}
	rec := f.send(t, idsBody(ids...))
	r := decode409(t, rec) // none exist: refused by D4, not by D2
	if r.Missing.Count != 1000 || len(r.Missing.IDs) != 50 {
		t.Errorf("missing = count %d with %d ids, want 1000 with 50 listed", r.Missing.Count, len(r.Missing.IDs))
	}
}

// --- D3: step-up ---------------------------------------------------------

func TestProtectedDelete_D3_TheProofIsHandedToTheStepUpAsSent(t *testing.T) {
	f := newPDFixture(t)
	id := f.seed(t, "p", 48*time.Hour, true)
	body := fmt.Sprintf(`{"ids":[%d],"password":"correct horse","code":"654321","assertion":{"id":"abc"}}`, id)
	deletedCount(t, f.send(t, body))
	if len(f.step.calls) != 1 {
		t.Fatalf("step-up called %d times, want 1", len(f.step.calls))
	}
	p := f.step.calls[0]
	if p.Password != "correct horse" || p.Code != "654321" || strings.ReplaceAll(string(p.Assertion), " ", "") != `{"id":"abc"}` {
		t.Errorf("proof = %+v, want the password, code and assertion sent", p)
	}
}

func TestProtectedDelete_D3_ARefusedStepUpDeletesNothingAndWritesNoAuditRow(t *testing.T) {
	f := newPDFixture(t)
	id := f.seed(t, "p", 48*time.Hour, true)
	f.step.refuse = true
	assertProblem(t, f.send(t, idsBody(id)), http.StatusUnauthorized)
	assertProblem(t, f.send(t, beforeBody(f.now.Add(-30*time.Hour))), http.StatusUnauthorized)
	if f.alerts(t) != 1 {
		t.Errorf("alerts left = %d, want 1", f.alerts(t))
	}
	if reasons, _ := f.auditReasons(t); len(reasons) != 0 {
		t.Errorf("audit rows = %d after refused step-ups, want 0", len(reasons))
	}
}

// With no step-up wired (NewAdminHandler) the route must not delete.
func TestProtectedDelete_D3_WithoutAStepUpTheRouteFailsClosed(t *testing.T) {
	f := newPDFixture(t)
	f.seed(t, "p", 48*time.Hour, true)
	bare := NewAdminHandler(f.database, fixedNow(f.now), nil)
	rec := f.del(t, bare, beforeBody(f.now.Add(-30*time.Hour)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d without a step-up, want exactly 503 (D16)", rec.Code)
	}
	if f.alerts(t) != 1 {
		t.Errorf("alerts left = %d, want 1", f.alerts(t))
	}
}

// --- D4: ids, all or nothing ---------------------------------------------

func TestProtectedDelete_D4_EachReasonAloneAndMixed(t *testing.T) {
	f := newPDFixture(t)
	ok := f.seed(t, "ok", 48*time.Hour, true)
	plain := f.seed(t, "plain", 48*time.Hour, false)
	young := f.seed(t, "young", 2*time.Hour, true)
	const missing = int64(987654)

	cases := []struct {
		name                          string
		ids                           []int64
		wantMiss, wantNotP, wantYoung []int64
	}{
		{"missing", []int64{ok, missing}, []int64{missing}, nil, nil},
		{"not protected", []int64{ok, plain}, nil, []int64{plain}, nil},
		{"too young", []int64{ok, young}, nil, nil, []int64{young}},
		{"mixed", []int64{ok, missing, plain, young}, []int64{missing}, []int64{plain}, []int64{young}},
	}
	for _, c := range cases {
		rec := f.send(t, idsBody(c.ids...))
		r := decode409(t, rec)
		for _, g := range []struct {
			what string
			got  reasonGroup
			want []int64
		}{{"missing", r.Missing, c.wantMiss}, {"not_protected", r.NotProtected, c.wantNotP}, {"too_young", r.TooYoung, c.wantYoung}} {
			if g.got.Count != len(g.want) || sortedIDs(g.got.IDs) != sortedIDs(g.want) {
				t.Errorf("%s: %s = %+v, want count %d ids %v", c.name, g.what, g.got, len(g.want), g.want)
			}
		}
		if f.alerts(t) != 3 {
			t.Fatalf("%s: alerts left = %d, want 3 (nothing deleted)", c.name, f.alerts(t))
		}
	}
	if len(f.step.calls) != len(cases) {
		t.Errorf("step-up called %d times, want once per request (%d)", len(f.step.calls), len(cases))
	}
}

func TestProtectedDelete_D4_IDListsAreCappedAt50ButCountsAreFull(t *testing.T) {
	f := newPDFixture(t)
	var plain, young []int64
	for i := 0; i < 55; i++ {
		plain = append(plain, f.seed(t, fmt.Sprintf("plain-%d", i), 48*time.Hour, false))
		young = append(young, f.seed(t, fmt.Sprintf("young-%d", i), time.Hour, true))
	}
	var missing []int64
	for i := 0; i < 60; i++ {
		missing = append(missing, int64(800000+i))
	}
	all := append(append(append([]int64{}, plain...), young...), missing...)
	r := decode409(t, f.send(t, idsBody(all...)))
	for _, g := range []struct {
		what string
		got  reasonGroup
		n    int
	}{{"missing", r.Missing, 60}, {"not_protected", r.NotProtected, 55}, {"too_young", r.TooYoung, 55}} {
		if g.got.Count != g.n || len(g.got.IDs) != 50 {
			t.Errorf("%s = count %d with %d ids, want %d with 50", g.what, g.got.Count, len(g.got.IDs), g.n)
		}
	}
	if f.alerts(t) != 110 {
		t.Errorf("alerts left = %d, want 110", f.alerts(t))
	}
}

func TestProtectedDelete_D4_TwentyFourHourBoundary(t *testing.T) {
	f := newPDFixture(t)
	exact := f.seed(t, "exact", 24*time.Hour, true)
	short := f.seed(t, "short", 24*time.Hour-time.Second, true)
	if n := deletedCount(t, f.send(t, idsBody(exact))); n != 1 {
		t.Errorf("exactly 24 h old: deleted = %d, want 1", n)
	}
	r := decode409(t, f.send(t, idsBody(short)))
	if r.TooYoung.Count != 1 || sortedIDs(r.TooYoung.IDs) != sortedIDs([]int64{short}) {
		t.Errorf("too_young = %+v, want the one row", r.TooYoung)
	}
}

// --- D5, D7, D8, D9 ------------------------------------------------------

func TestProtectedDelete_D5_D8_CutoffTakesOnlyProtectedRowsBefore(t *testing.T) {
	f := newPDFixture(t)
	f.seed(t, "prot-old-1", 72*time.Hour, true)
	f.seed(t, "prot-old-2", 96*time.Hour, true)
	f.seed(t, "prot-after", 30*time.Hour, true)
	f.seed(t, "unprot-old", 100*time.Hour, false)
	rec := f.send(t, beforeBody(f.now.Add(-48*time.Hour)))
	if n := deletedCount(t, rec); n != 2 {
		t.Errorf("deleted = %d, want 2", n)
	}
	if f.alerts(t) != 2 {
		t.Errorf("alerts left = %d, want the unprotected and the later protected one", f.alerts(t))
	}
}

func TestProtectedDelete_D7_OneAuditRowWithTheActor(t *testing.T) {
	f := newPDFixture(t)
	id := f.seed(t, "p", 48*time.Hour, true)
	deletedCount(t, f.send(t, idsBody(id)))
	reasons, by := f.auditReasons(t)
	if len(reasons) != 1 || by[0] != adminActor {
		t.Fatalf("audit rows = %v by %v, want one by %s", reasons, by, adminActor)
	}
	var d struct {
		Rows int     `json:"rows"`
		Mode string  `json:"mode"`
		IDs  []int64 `json:"ids"`
	}
	if err := json.Unmarshal([]byte(reasons[0]), &d); err != nil || d.Rows != 1 || d.Mode != "ids" || len(d.IDs) != 1 || d.IDs[0] != id {
		t.Errorf("audit detail = %s (%v), want rows 1, mode ids, ids [%d]", reasons[0], err, id)
	}
}

func TestProtectedDelete_D7_ACutoffThatMatchesNothingAnswers200WithZeroAndStillWritesTheRow(t *testing.T) {
	f := newPDFixture(t)
	if n := deletedCount(t, f.send(t, beforeBody(f.now.Add(-48*time.Hour)))); n != 0 {
		t.Errorf("deleted = %d, want 0", n)
	}
	if reasons, _ := f.auditReasons(t); len(reasons) != 1 {
		t.Errorf("audit rows = %d, want 1 even for count 0", len(reasons))
	}
}

func TestProtectedDelete_D9_AFoldRowCountsAsOne(t *testing.T) {
	f := newPDFixture(t)
	id := f.seed(t, "folded", 72*time.Hour, true)
	if _, err := f.database.Exec(`UPDATE alerts SET repeats = 40 WHERE id = ?`, id); err != nil {
		t.Fatalf("fold: %v", err)
	}
	if n := deletedCount(t, f.send(t, idsBody(id))); n != 1 {
		t.Errorf("deleted = %d, want 1 (a fold row is one row)", n)
	}
}

// --- D10 -----------------------------------------------------------------

func TestProtectedDelete_D10_TheDashboardHandlerStillRefusesDELETE(t *testing.T) {
	f := newPDFixture(t)
	f.seed(t, "p", 48*time.Hour, true)
	for _, path := range []string{pdPath, "/api/alerts", "/api/alerts/1"} {
		rec := httptest.NewRecorder()
		f.dash.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, path, strings.NewReader(idsBody(1))))
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("dashboard DELETE %s = %d, want 404 or 405", path, rec.Code)
		}
	}
	if f.alerts(t) != 1 || len(f.step.calls) != 0 {
		t.Errorf("alerts left = %d, step-up calls = %d; want 1, 0", f.alerts(t), len(f.step.calls))
	}
}
