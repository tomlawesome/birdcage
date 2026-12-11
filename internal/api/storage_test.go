package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/db/dbtest"
	"github.com/tomlawesome/birdcage/internal/store"
)

// Issue #49 slice 3c-1, GET /api/storage, written from the slice 3c
// specification (C9 to C11, C14) alone.
//
// Names these tests pin (the builder adds them in non-test code):
//
//	type StorageConfig struct {
//		MaxBytes          int64 // BIRDCAGE_ALERTS_MAX_BYTES in force; 0 = no limit
//		ProtectedMaxBytes int64 // BIRDCAGE_ALERTS_PROTECTED_MAX_BYTES; 0 = warnings off
//		Retention         store.RetentionPolicy // keep_days is store.ResolveKeep(...).Alerts.Days (issue 49 K3)
//	}
//	handler.storage StorageConfig, set from cmd/birdcage at construction (C14)
//	newHandlerWithStorage(database, now, StorageConfig) http.Handler  // like newHandlerWithMail
//
// A request without a signed-in actor stands for "any role the sign-in
// layer admits": the handler itself has no role check (C10). The signed-out
// refusal, a read token and the first-admin wait are tested in internal/auth
// through its dashboardPaths list, which gains /api/storage.

var storageKeys = []string{
	"show", "storage", "protected", "used_bytes", "limit_bytes", "protected_used_bytes",
	"protected_limit_bytes", "keep_days", "removed", "removed_since", "removed_step",
}

func getStorage(t *testing.T, h http.Handler, actor string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/storage", nil)
	if actor != "" {
		req = req.WithContext(WithActor(req.Context(), actor))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/storage = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode /api/storage: %v (%s)", err, rec.Body.String())
	}
	return body
}

// seedStorage stores one unprotected and one protected alert of raw "raw", so
// each side counts AlertRowOverheadBytes + 3 = 403 bytes.
func seedStorage(t *testing.T, database *db.DB) {
	t.Helper()
	insertAlert(t, database, "node-1", "203.0.113.9", 22, "ssh", "2026-01-01T00:00:00Z")
	if _, err := database.Exec(`INSERT INTO alerts (instance_id, source_ip, dest_port, service, raw, received_at, protected, event_id)
		VALUES ('node-1', '203.0.113.9', 22, 'ssh', 'raw', '2026-01-01T00:00:01Z', 1, 'p-1')`); err != nil {
		t.Fatalf("seed protected alert: %v", err)
	}
}

func TestTS7_StorageRouteAnswersEveryFieldToAnyReader(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
		StorageConfig{MaxBytes: 500, ProtectedMaxBytes: 450, Retention: store.RetentionPolicy{AlertsDays: 180}})

	for _, actor := range []string{"", "erebus-admin", "a-viewer"} {
		body := getStorage(t, h, actor)
		want := map[string]any{
			"show": "close", "storage": "close", "protected": "protected",
			"used_bytes": 403.0, "limit_bytes": 500.0,
			"protected_used_bytes": 403.0, "protected_limit_bytes": 450.0,
			"keep_days": 180.0, "removed": nil, "removed_since": nil, "removed_step": nil,
		}
		for _, k := range storageKeys {
			v, present := body[k]
			if !present {
				t.Errorf("actor %q: field %q is missing", actor, k)
				continue
			}
			if v != want[k] {
				t.Errorf("actor %q: %s = %#v, want %#v", actor, k, v, want[k])
			}
		}
	}
}

func TestTS7_StorageRouteShowsAnOpenEpisode(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	if _, err := database.Exec(`UPDATE alert_prune_state SET state = 'trimming', last_run_at = '2026-12-05T14:02:00Z', last_step = 2,
		episode_started_at = '2026-12-05T14:02:00Z', episode_removed = 41200, episode_max_step = 2 WHERE id = 1`); err != nil {
		t.Fatalf("set the episode: %v", err)
	}
	h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
		StorageConfig{MaxBytes: 500, ProtectedMaxBytes: 0, Retention: store.RetentionPolicy{AlertsDays: 180}})
	body := getStorage(t, h, "")
	if body["show"] != "removed" || body["storage"] != "removed" || body["protected"] != "ok" {
		t.Errorf("state = (%v, %v, %v), want (removed, removed, ok)", body["show"], body["storage"], body["protected"])
	}
	if body["removed"] != 41200.0 || body["removed_since"] != "2026-12-05T14:02:00Z" {
		t.Errorf("removed, removed_since = %v, %v, want 41200 and 2026-12-05T14:02:00Z", body["removed"], body["removed_since"])
	}

	if body["removed_step"] != 2.0 {
		t.Errorf("removed_step = %v, want 2", body["removed_step"])
	}

	if _, err := database.Exec(`UPDATE alert_prune_state SET episode_max_step = 4 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if body := getStorage(t, h, ""); body["show"] != "keep-broken" {
		t.Errorf("show with max step 4 = %v, want keep-broken", body["show"])
	}

	// Closed: removed and removed_since go back to null.
	if _, err := database.Exec(`UPDATE alert_prune_state SET state = 'ok', episode_started_at = '' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	body = getStorage(t, h, "")
	if body["removed"] != nil || body["removed_since"] != nil {
		t.Errorf("after the episode closed removed, removed_since = %v, %v, want null, null", body["removed"], body["removed_since"])
	}
}

// P-F4 (design-pf4 section 5, G2 to G7): removed_step is the stored highest
// clean-up step reached in the open episode, null when none is open.

// G2
func TestStorage_RemovedStepIsNullWithNoEpisode(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
		StorageConfig{MaxBytes: 500, Retention: store.RetentionPolicy{AlertsDays: 180}})
	body := getStorage(t, h, "")
	v, present := body["removed_step"]
	if !present {
		t.Fatalf("removed_step is missing")
	}
	if v != nil {
		t.Errorf("removed_step = %#v, want null", v)
	}
}

func setEpisode(t *testing.T, database *db.DB, state string, step int) {
	t.Helper()
	if _, err := database.Exec(`UPDATE alert_prune_state SET state = ?, last_run_at = '2026-12-05T14:02:00Z', last_step = ?,
		episode_started_at = '2026-12-05T14:02:00Z', episode_removed = 41200, episode_max_step = ? WHERE id = 1`, state, step, step); err != nil {
		t.Fatalf("set the episode: %v", err)
	}
}

// G3
func TestStorage_RemovedStepUnderFourIsSentWithRemoved(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	setEpisode(t, database, "trimming", 2)
	h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
		StorageConfig{MaxBytes: 500, Retention: store.RetentionPolicy{AlertsDays: 180}})
	body := getStorage(t, h, "")
	if body["show"] != "removed" {
		t.Errorf("show = %v, want removed", body["show"])
	}
	if body["removed_step"] != 2.0 {
		t.Errorf("removed_step = %#v, want 2", body["removed_step"])
	}
}

// G4 and G5
func TestStorage_RemovedStepFromFourFollowsTheStoredStepAndClosesToNull(t *testing.T) {
	for _, step := range []int{4, 5, 6} {
		database := openTempDB(t)
		seedStorage(t, database)
		setEpisode(t, database, "keep period not held", step)
		h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
			StorageConfig{MaxBytes: 500, Retention: store.RetentionPolicy{AlertsDays: 180}})
		body := getStorage(t, h, "")
		if body["show"] != "keep-broken" || body["storage"] != "keep-broken" {
			t.Errorf("step %d: show, storage = %v, %v, want keep-broken", step, body["show"], body["storage"])
		}
		if body["removed_step"] != float64(step) {
			t.Errorf("step %d: removed_step = %#v, want %d", step, body["removed_step"], step)
		}
		if step == 6 {
			if _, err := database.Exec(`UPDATE alert_prune_state SET state = 'ok', episode_started_at = '' WHERE id = 1`); err != nil {
				t.Fatal(err)
			}
			body = getStorage(t, h, "")
			if body["removed"] != nil || body["removed_since"] != nil || body["removed_step"] != nil {
				t.Errorf("closed episode: removed, removed_since, removed_step = %v, %v, %v, want all null",
					body["removed"], body["removed_since"], body["removed_step"])
			}
		}
	}
}

// G6
func TestStorage_RemovedStepIsSentWhenOver(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	setEpisode(t, database, "over budget", 6)
	h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
		StorageConfig{MaxBytes: 400, Retention: store.RetentionPolicy{AlertsDays: 180}})
	body := getStorage(t, h, "")
	if body["show"] != "over" {
		t.Errorf("show = %v, want over", body["show"])
	}
	if body["removed_step"] != 6.0 {
		t.Errorf("removed_step = %#v, want 6", body["removed_step"])
	}
}

// G7
func TestStorage_RemovedStepFollowsTheEpisodeNotTheState(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	setEpisode(t, database, "trimming", 3)
	h := newHandlerWithStorage(database, fixedNow(time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)),
		StorageConfig{MaxBytes: 5000, Retention: store.RetentionPolicy{AlertsDays: 180}})
	body := getStorage(t, h, "")
	if body["show"] != nil || body["storage"] != "room" {
		t.Errorf("show, storage = %v, %v, want null, room", body["show"], body["storage"])
	}
	if body["removed"] != 41200.0 {
		t.Errorf("removed = %v, want 41200", body["removed"])
	}
	if body["removed_step"] != 3.0 {
		t.Errorf("removed_step = %#v, want 3", body["removed_step"])
	}
}

func TestTS7_StorageRouteAnswersOnlyGet(t *testing.T) {
	database := openTempDB(t)
	h := newHandlerWithStorage(database, time.Now, StorageConfig{})
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(m, "/api/storage", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /api/storage = %d, want 405", m, rec.Code)
		}
	}
	// It is in the read-only table, and only as GET.
	found := false
	for _, spec := range dashboardRouteSpecs(&handler{}) {
		if spec.path == "/api/storage" {
			found = true
			if spec.method != http.MethodGet {
				t.Errorf("/api/storage is registered as %s, want GET", spec.method)
			}
		}
	}
	if !found {
		t.Error("dashboardRouteSpecs has no /api/storage")
	}
}

func TestTS8_StorageBodyHasNoKeyOutsideTheSpecification(t *testing.T) {
	database := openTempDB(t)
	seedStorage(t, database)
	h := newHandlerWithStorage(database, time.Now, StorageConfig{MaxBytes: 500, ProtectedMaxBytes: 450, Retention: store.RetentionPolicy{AlertsDays: 180}})
	body := getStorage(t, h, "")
	var got []string
	for k := range body {
		got = append(got, k)
	}
	want := append([]string(nil), storageKeys...)
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("body keys = %v, want exactly %v", got, want)
	}
}

func TestTS8_AStoreErrorIsAGenericFiveHundred(t *testing.T) {
	database := openTempDB(t)
	h := newHandlerWithStorage(database, time.Now, StorageConfig{MaxBytes: 500})
	if err := database.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/storage", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("GET /api/storage with a broken store = %d, want 500", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body) != 4 || body["detail"] != "internal error" {
		t.Errorf("body = %s (%v), want the problem with detail \"internal error\" and no other members", rec.Body.String(), err)
	}
}

// TS9 (C14, 78333): with no budget set (what Postgres starts with), the
// route says no limit and draws nothing for storage.
func TestTS9_NoBudgetMeansLimitZeroAndNoLimit(t *testing.T) {
	for _, tgt := range dbtest.Targets(t) {
		tgt := tgt
		t.Run(tgt.Name, func(t *testing.T) {
			seedStorage(t, tgt.DB)
			h := newHandlerWithStorage(tgt.DB, time.Now, StorageConfig{MaxBytes: 0, ProtectedMaxBytes: 0, Retention: store.RetentionPolicy{AlertsDays: 180}})
			body := getStorage(t, h, "")
			if body["limit_bytes"] != 0.0 || body["storage"] != "no-limit" {
				t.Errorf("limit_bytes, storage = %v, %v, want 0, no-limit", body["limit_bytes"], body["storage"])
			}
			if body["used_bytes"] != 403.0 {
				t.Errorf("used_bytes = %v, want 403", body["used_bytes"])
			}
			if body["show"] != nil || body["protected"] != "ok" {
				t.Errorf("show, protected = %v, %v, want null, ok", body["show"], body["protected"])
			}
		})
	}
}
