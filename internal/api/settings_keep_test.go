package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49, the keep-for screen (spec note 80852), server side in the API:
// K3, K6-K15, tests TK2 (storage half), TK4-TK8. The sign-in layer's refusals
// (TK4's roles, TK9) are in internal/auth/settings_keep_test.go.
//
// Names these tests pin (the builder adds them in non-test code):
//
//	StorageConfig.Retention store.RetentionPolicy
//	    the policy cmd/birdcage runs (host values and "set on the host" flags).
//	    GET /api/storage's keep_days is store.ResolveKeep(...).Alerts.Days read on
//	    each request; limit_bytes of GET /api/settings/keep is StorageConfig.MaxBytes.
//	GET /api/settings/keep on the dashboard handler (newHandlerWithStorage); it has no
//	    role check of its own: internal/auth guards it (admin only).
//	NewAdminHandlerWithKeep(database, now, runner, stepUp StepUpFunc, retention store.RetentionPolicy) http.Handler
//	    NewAdminHandlerWithStepUp plus PUT /api/admin/settings/keep/{kind}, in adminRouteSpecs.
//	errors there are problem+json bodies (#217) with detail "invalid days", "set on the host"
//	    or "internal error"; the step-up refusal is whatever stepUp wrote.
//	audit row: Action "settings.keep_changed", Target the kind, TriggeredBy the actor,
//	    Reason one JSON object {"kind","old","new","variable"} with old and new the
//	    decimal days as strings, "for good" for 0.

const (
	keepGetPath = "/api/settings/keep"
	keepAction  = "settings.keep_changed"
)

var keepVariables = map[string]string{
	"alerts":  "BIRDCAGE_ALERTS_KEEP_DAYS",
	"mail":    "BIRDCAGE_MAIL_KEEP_DAYS",
	"history": "BIRDCAGE_HISTORY_KEEP_DAYS",
}

var keepKeys = map[string]string{
	"alerts": "alerts_keep_days", "mail": "mail_keep_days", "history": "history_keep_days",
}

func defaultKeepPolicy() store.RetentionPolicy {
	return store.RetentionPolicy{AlertsDays: 180, MailDays: 30, HistoryDays: 365}
}

type keepFixture struct {
	database *db.DB
	step     *fakeStepUp
	admin    http.Handler
	dash     http.Handler
	now      time.Time
}

func newKeepFixture(t *testing.T, database *db.DB, pol store.RetentionPolicy) *keepFixture {
	t.Helper()
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	step := &fakeStepUp{}
	return &keepFixture{
		database: database, step: step, now: now,
		admin: NewAdminHandlerWithKeep(database, fixedNow(now), nil, step.fn, StorageConfig{MaxBytes: 1 << 30, Retention: pol}),
		dash:  newHandlerWithStorage(database, fixedNow(now), StorageConfig{MaxBytes: 1 << 30, Retention: pol}),
	}
}

func (f *keepFixture) put(t *testing.T, kind, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/api/admin/settings/keep/"+kind, strings.NewReader(body))
	req = req.WithContext(WithActor(req.Context(), adminActor))
	rec := httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	return rec
}

func (f *keepFixture) get(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, keepGetPath, nil)
	req = req.WithContext(WithActor(req.Context(), adminActor))
	rec := httptest.NewRecorder()
	f.dash.ServeHTTP(rec, req)
	return rec
}

func (f *keepFixture) saved(t *testing.T, kind string) (string, bool) {
	t.Helper()
	var v string
	err := f.database.QueryRow(`SELECT value FROM settings WHERE key = ?`, keepKeys[kind]).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

func (f *keepFixture) save(t *testing.T, kind, value string) {
	t.Helper()
	key := store.SettingKey(keepKeys[kind])
	if err := store.SetSetting(context.Background(), f.database, key, value, f.now); err != nil {
		t.Fatalf("SetSetting(%s): %v", key, err)
	}
}

func (f *keepFixture) auditCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.database.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, keepAction).Scan(&n); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	return n
}

type keepPeriodBody struct {
	Days     int    `json:"days"`
	Source   string `json:"source"`
	Variable string `json:"variable"`
}

type keepBody struct {
	Alerts     keepPeriodBody `json:"alerts"`
	Mail       keepPeriodBody `json:"mail"`
	History    keepPeriodBody `json:"history"`
	LimitBytes int64          `json:"limit_bytes"`
}

func decodeKeep(t *testing.T, rec *httptest.ResponseRecorder) keepBody {
	t.Helper()
	var b keepBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("decode keep body: %v (%s)", err, rec.Body.String())
	}
	return b
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, msg string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, status, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body) != 4 || body["detail"] != msg {
		t.Errorf("body = %s (%v), want a problem with detail %q (#217)", rec.Body.String(), err, msg)
	}
}

func forEachKeepEngine(t *testing.T, fn func(t *testing.T, database *db.DB)) {
	t.Helper()
	for _, tgt := range dbtest.Targets(t) {
		tgt := tgt
		t.Run(tgt.Name, func(t *testing.T) { fn(t, tgt.DB) })
	}
}

// TK2 (K3, API half): a save is what GET /api/storage reads next, with no restart.
func TestTK2_StorageKeepDaysFollowsASave(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		if got := getStorage(t, f.dash, "")["keep_days"]; got != 180.0 {
			t.Fatalf("keep_days before a save = %v, want 180", got)
		}
		if rec := f.put(t, "alerts", `{"days":181,"from":180}`); rec.Code != http.StatusOK {
			t.Fatalf("PUT = %d: %s", rec.Code, rec.Body.String())
		}
		if got := getStorage(t, f.dash, "")["keep_days"]; got != 181.0 {
			t.Errorf("keep_days after saving 181 = %v, want 181", got)
		}
		f.save(t, "alerts", "30")
		if got := getStorage(t, f.dash, "")["keep_days"]; got != 30.0 {
			t.Errorf("keep_days after a saved 30 = %v, want 30", got)
		}
	})
}

// K5 on GET /api/storage: a host value beats the saved row.
func TestTK2_StorageKeepDaysHostBeatsSaved(t *testing.T) {
	database := openTempDB(t)
	pol := defaultKeepPolicy()
	pol.AlertsDays, pol.AlertsFromHost = 90, true
	f := newKeepFixture(t, database, pol)
	f.save(t, "alerts", "30")
	if got := getStorage(t, f.dash, "")["keep_days"]; got != 90.0 {
		t.Errorf("keep_days = %v, want the host's 90", got)
	}
}

// TK4 (K6): every field, sources right.
func TestTK4_GetKeepAsAdminAnswersEveryField(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		pol := defaultKeepPolicy()
		pol.HistoryDays, pol.HistoryFromHost = 90, true
		f := newKeepFixture(t, database, pol)
		f.save(t, "mail", "0")
		f.save(t, "history", "5") // the host wins

		rec := f.get(t)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET = %d: %s", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", ct)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"alerts", "mail", "history", "limit_bytes"} {
			if _, ok := raw[k]; !ok {
				t.Errorf("body has no %q: %s", k, rec.Body.String())
			}
		}
		if len(raw) != 4 {
			t.Errorf("body has %d keys, want exactly 4: %s", len(raw), rec.Body.String())
		}
		var periods map[string]map[string]json.RawMessage
		_ = json.Unmarshal(rec.Body.Bytes(), &periods)
		for _, k := range []string{"alerts", "mail", "history"} {
			if len(periods[k]) != 3 {
				t.Errorf("%s has %d fields, want days, source, variable: %s", k, len(periods[k]), rec.Body.String())
			}
		}
		got := decodeKeep(t, rec)
		want := keepBody{
			Alerts:     keepPeriodBody{180, "default", keepVariables["alerts"]},
			Mail:       keepPeriodBody{0, "saved", keepVariables["mail"]},
			History:    keepPeriodBody{90, "host", keepVariables["history"]},
			LimitBytes: 1 << 30,
		}
		if got != want {
			t.Errorf("body = %+v, want %+v", got, want)
		}
	})
}

// TK4 (K7): a failed read is a generic 500.
func TestTK4_GetKeepStoreErrorIsAGenericFiveHundred(t *testing.T) {
	database := openTempDB(t)
	f := newKeepFixture(t, database, defaultKeepPolicy())
	if err := database.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	wantError(t, f.get(t), http.StatusInternalServerError, "internal error")
}

// TK5 (K8): invalid bodies and kinds store nothing and audit nothing; 0 and 366000 are accepted.
func TestTK5_InvalidSavesAreRefusedAndStoreNothing(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		bad := []string{
			`{"days":"30","from":180}`, `{"days":1.5,"from":180}`, `{"days":-1,"from":180}`, `{"days":366001,"from":180}`, `{}`,
			`{"days":null,"from":180}`, `{"days":30,"from":180,"extra":1}`, `{"days":30,"from":180,"unit":"d"}`, `[30]`, `30`, ``, `{"days":`,
		}
		for _, body := range bad {
			rec := f.put(t, "alerts", body)
			wantError(t, rec, http.StatusBadRequest, "invalid days")
		}
		for _, kind := range []string{"audit", "ALERTS", "findings", ""} {
			rec := f.put(t, kind, `{"days":30}`)
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("kind %q: status = %d, want 404", kind, rec.Code)
			}
		}
		for _, kind := range []string{"alerts", "mail", "history"} {
			if v, ok := f.saved(t, kind); ok {
				t.Errorf("a refused save left %s = %q", keepKeys[kind], v)
			}
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows after refused saves = %d, want 0", n)
		}
		if len(f.step.calls) != 0 {
			t.Errorf("step-up was asked %d times for a refused body", len(f.step.calls))
		}

		for _, days := range []int{0, 366000} {
			body, _ := json.Marshal(map[string]int{"days": days, "from": 30})
			rec := f.put(t, "mail", string(body))
			if rec.Code != http.StatusOK {
				t.Errorf("days %d: status = %d, want 200: %s", days, rec.Code, rec.Body.String())
			}
			f.save(t, "mail", "30") // back to a known value between runs
		}
	})
}

func TestTK5_UnknownKindIsA404(t *testing.T) {
	f := newKeepFixture(t, openTempDB(t), defaultKeepPolicy())
	if rec := f.put(t, "bogus", `{"days":30}`); rec.Code != http.StatusNotFound {
		t.Errorf("PUT /api/admin/settings/keep/bogus = %d, want 404", rec.Code)
	}
}

// TK5/K13: a save answers with the body GET gives, and GET agrees afterwards.
func TestTK5_SaveAnswersWithTheReadBody(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		rec := f.put(t, "history", `{"days":400,"from":365}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT = %d: %s", rec.Code, rec.Body.String())
		}
		got := decodeKeep(t, rec)
		if want := (keepPeriodBody{400, "saved", keepVariables["history"]}); got.History != want {
			t.Errorf("history in the answer = %+v, want %+v", got.History, want)
		}
		if got.Alerts.Days != 180 || got.Alerts.Source != "default" {
			t.Errorf("alerts in the answer = %+v, want 180 default", got.Alerts)
		}
		if v, ok := f.saved(t, "history"); !ok || v != "400" {
			t.Errorf("stored history_keep_days = %q (%v), want 400", v, ok)
		}
		if again := decodeKeep(t, f.get(t)); again != got {
			t.Errorf("GET after the save = %+v, the save answered %+v", again, got)
		}
	})
}

// TK6 (K9): a period set on the host cannot be saved.
func TestTK6_HostSetPeriodIsA409AndStoresNothing(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		pol := defaultKeepPolicy()
		pol.AlertsDays, pol.AlertsFromHost = 90, true
		f := newKeepFixture(t, database, pol)
		wantError(t, f.put(t, "alerts", `{"days":400,"from":90}`), http.StatusConflict, "set on the host")
		wantError(t, f.put(t, "alerts", `{"days":30,"from":90,"password":"pw","code":"123456"}`), http.StatusConflict, "set on the host")
		if v, ok := f.saved(t, "alerts"); ok {
			t.Errorf("a refused save stored %q", v)
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows = %d, want 0", n)
		}
		if rec := f.put(t, "mail", `{"days":60,"from":30}`); rec.Code != http.StatusOK {
			t.Errorf("a period the host did not set: status = %d, want 200", rec.Code)
		}
	})
}

// TK7 (K10, parked for the owner; drop this function alone if the answer is no).
// Lowering needs the step-up proof; raising, for good and the same value do not.
func TestTK7_StepUpOnLowering(t *testing.T) {
	proof := `,"password":"pw","code":"123456"`
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())

		// 180 -> 30, refused by the step-up: nothing stored, no audit row.
		f.step.refuse = true
		for _, body := range []string{`{"days":30,"from":180,"from":180}`, `{"days":30,"from":180,"password":"wrong","code":"000000"}`} {
			rec := f.put(t, "alerts", body)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("lowering %s refused: status = %d, want the step-up's 401: %s", body, rec.Code, rec.Body.String())
			}
		}
		if v, ok := f.saved(t, "alerts"); ok {
			t.Errorf("a refused lowering stored %q", v)
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows after a refused lowering = %d, want 0", n)
		}
		if len(f.step.calls) != 2 {
			t.Fatalf("step-up asked %d times, want 2", len(f.step.calls))
		}
		if f.step.calls[1].Password != "wrong" || f.step.calls[1].Code != "000000" {
			t.Errorf("proof handed to the step-up = %+v, want the body's password and code", f.step.calls[1])
		}

		// 180 -> 30 with a valid proof: 200.
		f.step.refuse = false
		f.step.calls = nil
		if rec := f.put(t, "alerts", `{"days":30,"from":180`+proof+`}`); rec.Code != http.StatusOK {
			t.Fatalf("lowering with a valid proof = %d: %s", rec.Code, rec.Body.String())
		}
		if len(f.step.calls) != 1 || f.step.calls[0].Password != "pw" || f.step.calls[0].Code != "123456" {
			t.Errorf("step-up calls = %+v, want one with the body's proof", f.step.calls)
		}
		if v, _ := f.saved(t, "alerts"); v != "30" {
			t.Errorf("stored = %q, want 30", v)
		}

		// No step-up asked: 30 -> 180 (raise), 180 -> 0 (for good), 0 -> 0 (same).
		f.step.refuse = true
		f.step.calls = nil
		for _, c := range []struct{ body, want string }{
			{`{"days":180,"from":30}`, "180"}, {`{"days":0,"from":180}`, "0"}, {`{"days":0,"from":0}`, "0"},
		} {
			if rec := f.put(t, "alerts", c.body); rec.Code != http.StatusOK {
				t.Errorf("%s: status = %d, want 200 with no step-up: %s", c.body, rec.Code, rec.Body.String())
			}
			if v, _ := f.saved(t, "alerts"); v != c.want {
				t.Errorf("after %s stored = %q, want %q", c.body, v, c.want)
			}
		}
		if len(f.step.calls) != 0 {
			t.Errorf("step-up asked %d times for raising, for good and the same value, want 0", len(f.step.calls))
		}

		// 0 -> 30: from for good to a number is lowering.
		rec := f.put(t, "alerts", `{"days":30,"from":0}`)
		if rec.Code != http.StatusUnauthorized || len(f.step.calls) != 1 {
			t.Errorf("0 -> 30 without a proof: status = %d, step-up calls = %d, want 401 and 1", rec.Code, len(f.step.calls))
		}
		if v, _ := f.saved(t, "alerts"); v != "0" {
			t.Errorf("a refused 0 -> 30 left %q, want 0", v)
		}
	})
}

type keepAuditRow struct {
	Target, By, Reason string
}

func (f *keepFixture) auditRows(t *testing.T) []keepAuditRow {
	t.Helper()
	rs, err := f.database.Query(`SELECT target, triggered_by, reason FROM audit_log WHERE action = ? ORDER BY id`, keepAction)
	if err != nil {
		t.Fatalf("query audit: %v", err)
	}
	defer func() { _ = rs.Close() }()
	var out []keepAuditRow
	for rs.Next() {
		var r keepAuditRow
		if err := rs.Scan(&r.Target, &r.By, &r.Reason); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		out = append(out, r)
	}
	return out
}

// TK8 (K11, K12): one row per change with kind, old, new, variable and actor; none for the same value.
func TestTK8_ASaveWritesOneAuditRowAndTheSameValueNone(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())

		// Raising 30 -> 60 on mail (no step-up needed): one row.
		if rec := f.put(t, "mail", `{"days":60,"from":30}`); rec.Code != http.StatusOK {
			t.Fatalf("PUT = %d: %s", rec.Code, rec.Body.String())
		}
		rows := f.auditRows(t)
		if len(rows) != 1 {
			t.Fatalf("audit rows = %d, want 1", len(rows))
		}
		if rows[0].Target != "mail" || rows[0].By != adminActor {
			t.Errorf("row = %+v, want target mail and actor %s", rows[0], adminActor)
		}
		var reason map[string]string
		if err := json.Unmarshal([]byte(rows[0].Reason), &reason); err != nil {
			t.Fatalf("reason is not a JSON object of strings: %q (%v)", rows[0].Reason, err)
		}
		want := map[string]string{"kind": "mail", "old": "30", "new": "60", "variable": keepVariables["mail"]}
		for k, v := range want {
			if reason[k] != v {
				t.Errorf("reason[%s] = %q, want %q (%s)", k, reason[k], v, rows[0].Reason)
			}
		}

		// For good is written as "for good", as the new value and as the old one.
		if rec := f.put(t, "mail", `{"days":0,"from":60}`); rec.Code != http.StatusOK {
			t.Fatalf("PUT 0 = %d: %s", rec.Code, rec.Body.String())
		}
		rows = f.auditRows(t)
		if len(rows) != 2 {
			t.Fatalf("audit rows = %d, want 2", len(rows))
		}
		_ = json.Unmarshal([]byte(rows[1].Reason), &reason)
		if reason["old"] != "60" || reason["new"] != "for good" {
			t.Errorf("reason = %v, want old 60 and new \"for good\"", reason)
		}

		// The same value as in force: 200, nothing written, no new row (also for the default).
		for _, c := range []struct{ kind, body string }{{"mail", `{"days":0,"from":0}`}, {"history", `{"days":365,"from":365}`}} {
			rec := f.put(t, c.kind, c.body)
			if rec.Code != http.StatusOK {
				t.Errorf("same value %s %s: status = %d, want 200", c.kind, c.body, rec.Code)
			}
		}
		if n := len(f.auditRows(t)); n != 2 {
			t.Errorf("audit rows after saving the same value = %d, want 2", n)
		}
		if v, ok := f.saved(t, "history"); ok {
			t.Errorf("saving the value already in force wrote history_keep_days = %q", v)
		}
	})
}

// K15: a save does not start a clean-up.
func TestTK8_ASaveDoesNotRemoveAnything(t *testing.T) {
	database := openTempDB(t)
	f := newKeepFixture(t, database, defaultKeepPolicy())
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", f.now.AddDate(0, 0, -100).Format(time.RFC3339Nano))
	if rec := f.put(t, "alerts", `{"days":365,"from":180}`); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d", rec.Code)
	}
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM alerts`).Scan(&n); err != nil || n != 1 {
		t.Errorf("alerts = %d (%v), want 1", n, err)
	}
}

// TK10 (K14, note 80922): a save carries "from", the days the screen showed.
// It is compared with the period in force inside the save; a mismatch is 409
// {"error":"changed"} with nothing stored and no audit row.
func TestTK10_SaveWhoseFromIsStaleIsRefused(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		f.save(t, "mail", "45") // changed after the screen read 30
		wantError(t, f.put(t, "mail", `{"days":60,"from":30}`), http.StatusConflict, "changed")
		if v, _ := f.saved(t, "mail"); v != "45" {
			t.Errorf("stored = %q after a stale save, want 45 untouched", v)
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows = %d, want 0", n)
		}
		// Against the default (no row): a stale from is refused too.
		wantError(t, f.put(t, "history", `{"days":400,"from":364}`), http.StatusConflict, "changed")
		if _, ok := f.saved(t, "history"); ok {
			t.Error("a stale save wrote a row")
		}
	})
}

// The reviewer's case: in force 30, another admin saves 365, then a "raise"
// 30 -> 60 would lower 365 with no step-up.
func TestTK10_InterleavedRaiseCannotLowerWithoutTheStepUp(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		f.save(t, "alerts", "30")
		f.save(t, "alerts", "365") // the other admin's save lands
		f.step.refuse = true
		wantError(t, f.put(t, "alerts", `{"days":60,"from":30}`), http.StatusConflict, "changed")
		if v, _ := f.saved(t, "alerts"); v != "365" {
			t.Errorf("stored = %q, want 365", v)
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows = %d, want 0", n)
		}
	})
}

// A lowering whose from matches still needs the step-up (drop with TK7 if K10 is dropped).
func TestTK10_StepUpOnLoweringWithAMatchingFrom(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		f.step.refuse = true
		if rec := f.put(t, "alerts", `{"days":60,"from":180}`); rec.Code != http.StatusUnauthorized {
			t.Errorf("lowering with a matching from, no proof: status = %d, want the step-up's 401", rec.Code)
		}
		if _, ok := f.saved(t, "alerts"); ok {
			t.Error("a refused lowering stored a row")
		}
		f.step.refuse = false
		if rec := f.put(t, "alerts", `{"days":60,"from":180,"password":"pw","code":"123456"}`); rec.Code != http.StatusOK {
			t.Errorf("lowering with a matching from and a valid proof = %d: %s", rec.Code, rec.Body.String())
		}
	})
}

// A missing or non-integer from is 400 invalid days; nothing stored.
func TestTK10_MissingOrBadFromIsInvalidDays(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		for _, body := range []string{
			`{"days":200}`, `{"days":200,"from":null}`, `{"days":200,"from":"180"}`,
			`{"days":200,"from":180.5}`, `{"days":200,"from":-1}`,
		} {
			wantError(t, f.put(t, "alerts", body), http.StatusBadRequest, "invalid days")
		}
		if _, ok := f.saved(t, "alerts"); ok {
			t.Error("a refused save stored a row")
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows = %d, want 0", n)
		}
	})
}

// problemBody decodes an application/problem+json answer.
func problemBody(t *testing.T, rec *httptest.ResponseRecorder, status int, title, detail string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, status, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %s: %v", rec.Body.String(), err)
	}
	if body["title"] != title || body["detail"] != detail || int(body["status"].(float64)) != status {
		t.Errorf("problem = %v, want title %q detail %q status %d", body, title, detail, status)
	}
}

func TestTK11_PutWithNoActorIsA401(t *testing.T) {
	f := newKeepFixture(t, openTempDB(t), defaultKeepPolicy())
	req := httptest.NewRequest(http.MethodPut, "/api/admin/settings/keep/alerts", strings.NewReader(`{"days":180,"from":180}`))
	rec := httptest.NewRecorder()
	f.admin.ServeHTTP(rec, req)
	problemBody(t, rec, http.StatusUnauthorized, "Unauthorized", "no signed-in account")
	if n := f.auditCount(t); n != 0 {
		t.Errorf("audit rows = %d, want 0", n)
	}
}

func TestTK11_OversizeBodyIsInvalidDays(t *testing.T) {
	f := newKeepFixture(t, openTempDB(t), defaultKeepPolicy())
	body := `{"days":30,"from":180,"password":"` + strings.Repeat("x", maxKeepBody) + `"}`
	wantError(t, f.put(t, "alerts", body), http.StatusBadRequest, "invalid days")
	if _, ok := f.saved(t, "alerts"); ok {
		t.Error("an oversize body stored a period")
	}
}

func TestTK11_ProofOfTheWrongTypeIsInvalidDays(t *testing.T) {
	f := newKeepFixture(t, openTempDB(t), defaultKeepPolicy())
	wantError(t, f.put(t, "alerts", `{"days":30,"from":180,"password":5}`), http.StatusBadRequest, "invalid days")
	if len(f.step.calls) != 0 {
		t.Errorf("step-up asked %d times, want 0", len(f.step.calls))
	}
}

func TestTK11_PeriodInForceUnreadableIsAGenericFiveHundred(t *testing.T) {
	database := openTempDB(t)
	f := newKeepFixture(t, database, defaultKeepPolicy())
	if err := database.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	wantError(t, f.put(t, "alerts", `{"days":30,"from":180}`), http.StatusInternalServerError, "internal error")
}

func TestTK11_LoweringWithNoStepUpIsA503(t *testing.T) {
	database := openTempDB(t)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	h := NewAdminHandlerWithKeep(database, fixedNow(now), nil, nil, StorageConfig{MaxBytes: 1 << 30, Retention: defaultKeepPolicy()})
	req := httptest.NewRequest(http.MethodPut, "/api/admin/settings/keep/alerts", strings.NewReader(`{"days":30,"from":180}`))
	req = req.WithContext(WithActor(req.Context(), adminActor))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	problemBody(t, rec, http.StatusServiceUnavailable, "Service Unavailable", "lowering a keep period is not available on this server")
	var n int
	if err := database.QueryRow(`SELECT COUNT(*) FROM settings WHERE key = ?`, keepKeys["alerts"]).Scan(&n); err != nil || n != 0 {
		t.Errorf("settings rows = %d (%v), want 0", n, err)
	}
}

func TestTK11_AuditFailureIsAGenericFiveHundredAndStoresNothing(t *testing.T) {
	database := openTempDB(t)
	f := newKeepFixture(t, database, defaultKeepPolicy())
	if _, err := database.Exec(`DROP TABLE audit_log`); err != nil {
		t.Skipf("cannot break the audit table: %v", err)
	}
	// Raising 180 -> 365 needs no step-up, so the handler reaches the audit append.
	wantError(t, f.put(t, "alerts", `{"days":365,"from":180}`), http.StatusInternalServerError, "internal error")
	if v, ok := f.saved(t, "alerts"); ok {
		t.Errorf("a failed audit append left %q stored", v)
	}
}

func TestTK11_AdminOnlyRead(t *testing.T) {
	for path, want := range map[string]bool{
		"/api/settings":      true,
		"/api/settings/keep": true,
		"/api/settingsx":     false,
		"/api/storage":       false,
	} {
		if got := AdminOnlyRead(path); got != want {
			t.Errorf("AdminOnlyRead(%q) = %v, want %v", path, got, want)
		}
	}
}

// P-S2 / S2-e (batch b4 design-keep.md): a saved alerts row that does not
// parse reads as kept for good, saved; repairing it is a lowering.
func TestS2e_UnparsableSavedRowReadsAsForGoodAndCanBeRepaired(t *testing.T) {
	forEachKeepEngine(t, func(t *testing.T, database *db.DB) {
		f := newKeepFixture(t, database, defaultKeepPolicy())
		if _, err := database.Exec(`INSERT INTO settings (key, value, updated_at) VALUES ('alerts_keep_days', 'abc', ?)`, "2026-12-05T12:00:00Z"); err != nil {
			t.Fatal(err)
		}

		rec := f.get(t)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET = %d: %s", rec.Code, rec.Body.String())
		}
		if got := decodeKeep(t, rec).Alerts; got.Days != 0 || got.Source != "saved" {
			t.Errorf("alerts = %+v, want days 0, source saved", got)
		}

		// Repairing to a finite period is a lowering: the step-up is asked.
		f.step.refuse = true
		rec = f.put(t, "alerts", `{"days":90,"from":0}`)
		if rec.Code != http.StatusUnauthorized || len(f.step.calls) != 1 {
			t.Errorf("PUT 0 -> 90 without a proof: status = %d, step-up calls = %d, want 401 and 1: %s", rec.Code, len(f.step.calls), rec.Body.String())
		}
		if v, _ := f.saved(t, "alerts"); v != "abc" {
			t.Errorf("a refused repair changed the row to %q", v)
		}

		// Saving 0 from 0 is the no-op: 200, nothing written.
		f.step.calls = nil
		rec = f.put(t, "alerts", `{"days":0,"from":0}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT 0 -> 0 = %d: %s", rec.Code, rec.Body.String())
		}
		if v, _ := f.saved(t, "alerts"); v != "abc" {
			t.Errorf("a no-op save changed the row to %q", v)
		}
		if n := f.auditCount(t); n != 0 {
			t.Errorf("audit rows after a no-op save = %d, want 0", n)
		}
	})
}
