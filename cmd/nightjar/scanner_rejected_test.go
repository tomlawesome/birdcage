package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomlawesome/birdcage/internal/scan"
)

// scanPostRecorder is a fake POST /ingest/scans: it records every
// request body and answers each with status(n), n counting from 1. A
// 400 carries a JSON error body, like birdcage's own handler.
type scanPostRecorder struct {
	mu     sync.Mutex
	bodies []map[string]any
	status func(n int) int
}

func (r *scanPostRecorder) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		r.mu.Lock()
		r.bodies = append(r.bodies, body)
		n := len(r.bodies)
		r.mu.Unlock()
		code := r.status(n)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if code == http.StatusBadRequest {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "scan is over the bounds"})
		}
	}
}

func (r *scanPostRecorder) get() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.bodies...)
}

func okResult() (scan.Result, error) {
	return scan.Result{
		Status: scan.StatusOK,
		Engine: scan.Engine{Name: "grype", Version: "0.119.0", DBBuiltAt: time.Date(2026, 9, 20, 1, 0, 0, 0, time.UTC)},
		Findings: []scan.Finding{
			{Target: "dir:/host", Package: "openssl", Version: "1.0.1f", Type: "deb", Vulnerability: "CVE-2014-0160", Severity: "critical"},
		},
	}, nil
}

func rejectedTestLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// TestRunScanOnceRejectedOKSnapshotIsRepostedOnceAsFailed proves #235
// (PF1-F1): when birdcage answers 400 to an ok snapshot, the scanner
// posts the same snapshot once more as failed -- no findings, the
// refusal as reason, same time, engine, masked paths and run id -- and
// stops: exactly two POSTs. The run tracker clears afterwards.
func TestRunScanOnceRejectedOKSnapshotIsRepostedOnceAsFailed(t *testing.T) {
	rec := &scanPostRecorder{status: func(n int) int {
		if n == 1 {
			return http.StatusBadRequest
		}
		return http.StatusOK
	}}
	ts := httptest.NewTLSServer(rec.handler(t))
	defer ts.Close()
	cli := newTestClient(t, ts)

	deps, _ := testDeps(fixedNow(time.Date(2026, 9, 24, 8, 5, 0, 0, time.UTC)),
		func() error { return nil },
		func(context.Context) (scan.Result, error) { return okResult() })
	deps.runTracker.set("run-7", stageScanning)

	runScanOnce(context.Background(), cli, "tok", deps, rejectedTestLog(), "run-7")

	bodies := rec.get()
	if len(bodies) != 2 {
		t.Fatalf("POSTs = %d, want exactly 2", len(bodies))
	}
	first, second := bodies[0], bodies[1]
	if first["status"] != "ok" {
		t.Fatalf("first status = %v, want ok", first["status"])
	}
	if second["status"] != "failed" {
		t.Errorf("second status = %v, want failed", second["status"])
	}
	if f, _ := second["findings"].([]any); len(f) != 0 {
		t.Errorf("second findings = %v, want none", second["findings"])
	}
	reason, _ := second["reason"].(string)
	const want = "birdcage refused the snapshot: scan is over the bounds"
	if reason != want {
		t.Errorf("second reason = %q, want %q", reason, want)
	}
	for _, k := range []string{"taken_at", "engine", "masked_paths", "run_id"} {
		if !reflect.DeepEqual(first[k], second[k]) {
			t.Errorf("%s differs: first %v, second %v", k, first[k], second[k])
		}
	}
	if second["run_id"] != "run-7" {
		t.Errorf("second run_id = %v, want run-7", second["run_id"])
	}
	if id, _ := deps.runTracker.get(); id != "" {
		t.Errorf("run tracker still holds %q, want cleared", id)
	}
}

// TestRunScanOnceRejectedTwiceStopsAtTwoPosts proves that when the
// failed re-post is refused too, the scanner stops there -- two POSTs,
// never a loop -- and the run tracker still clears.
func TestRunScanOnceRejectedTwiceStopsAtTwoPosts(t *testing.T) {
	rec := &scanPostRecorder{status: func(int) int { return http.StatusBadRequest }}
	ts := httptest.NewTLSServer(rec.handler(t))
	defer ts.Close()
	cli := newTestClient(t, ts)

	deps, _ := testDeps(fixedNow(time.Now()),
		func() error { return nil },
		func(context.Context) (scan.Result, error) { return okResult() })
	deps.runTracker.set("run-8", stageScanning)

	runScanOnce(context.Background(), cli, "tok", deps, rejectedTestLog(), "run-8")

	bodies := rec.get()
	if len(bodies) != 2 {
		t.Fatalf("POSTs = %d, want exactly 2", len(bodies))
	}
	if bodies[1]["status"] != "failed" {
		t.Errorf("second status = %v, want failed", bodies[1]["status"])
	}
	if id, _ := deps.runTracker.get(); id != "" {
		t.Errorf("run tracker still holds %q, want cleared", id)
	}
}

// TestRunScanOnceRejectedFailedSnapshotIsNotReposted proves a failed
// snapshot the server refuses is not posted again.
func TestRunScanOnceRejectedFailedSnapshotIsNotReposted(t *testing.T) {
	rec := &scanPostRecorder{status: func(int) int { return http.StatusBadRequest }}
	ts := httptest.NewTLSServer(rec.handler(t))
	defer ts.Close()
	cli := newTestClient(t, ts)

	deps, _ := testDeps(fixedNow(time.Now()),
		func() error { return errors.New("host mount is not covered") },
		func(context.Context) (scan.Result, error) { return okResult() })

	runScanOnce(context.Background(), cli, "tok", deps, rejectedTestLog(), "")

	bodies := rec.get()
	if len(bodies) != 1 {
		t.Fatalf("POSTs = %d, want exactly 1", len(bodies))
	}
	if bodies[0]["status"] != "failed" {
		t.Errorf("status = %v, want failed", bodies[0]["status"])
	}
}

// TestRunScanOnceLaterCadenceDoesNotRepostRefusedSnapshot proves a
// refused snapshot is dealt with in its own cycle: the next cycle posts
// one fresh scan (a new time, an ok status) and nothing from the
// refused one is posted again.
func TestRunScanOnceLaterCadenceDoesNotRepostRefusedSnapshot(t *testing.T) {
	rec := &scanPostRecorder{status: func(n int) int {
		if n == 1 {
			return http.StatusBadRequest
		}
		return http.StatusOK
	}}
	ts := httptest.NewTLSServer(rec.handler(t))
	defer ts.Close()
	cli := newTestClient(t, ts)

	var mu sync.Mutex
	now := time.Date(2026, 9, 24, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	deps, _ := testDeps(clock,
		func() error { return nil },
		func(context.Context) (scan.Result, error) { return okResult() })

	runScanOnce(context.Background(), cli, "tok", deps, rejectedTestLog(), "")
	if n := len(rec.get()); n != 2 {
		t.Fatalf("after the first cycle POSTs = %d, want 2", n)
	}

	mu.Lock()
	now = now.Add(time.Hour)
	mu.Unlock()
	runScanOnce(context.Background(), cli, "tok", deps, rejectedTestLog(), "")

	bodies := rec.get()
	if len(bodies) != 3 {
		t.Fatalf("after the second cycle POSTs = %d, want 3", len(bodies))
	}
	third := bodies[2]
	if third["status"] != "ok" {
		t.Errorf("third status = %v, want ok (a fresh scan)", third["status"])
	}
	if third["taken_at"] != "2026-09-24T09:00:00Z" {
		t.Errorf("third taken_at = %v, want the later cycle's time", third["taken_at"])
	}
	if r, _ := third["reason"].(string); strings.Contains(r, "refused") {
		t.Errorf("third reason = %q, want no carried-over refusal", r)
	}
}

// postMountFailure runs one cycle whose mount check fails with msg and
// returns the POSTed failed snapshot's reason.
func postMountFailure(t *testing.T, msg string) string {
	t.Helper()
	rec := &scanPostRecorder{status: func(int) int { return http.StatusOK }}
	ts := httptest.NewTLSServer(rec.handler(t))
	defer ts.Close()
	cli := newTestClient(t, ts)

	deps, _ := testDeps(fixedNow(time.Now()),
		func() error { return errors.New(msg) },
		func(context.Context) (scan.Result, error) { return okResult() })
	runScanOnce(context.Background(), cli, "tok", deps, rejectedTestLog(), "")

	bodies := rec.get()
	if len(bodies) != 1 {
		t.Fatalf("POSTs = %d, want 1", len(bodies))
	}
	if bodies[0]["status"] != "failed" {
		t.Fatalf("status = %v, want failed", bodies[0]["status"])
	}
	reason, _ := bodies[0]["reason"].(string)
	return reason
}

// TestMountCheckReasonIsCutToTheReasonLimit proves a ~6,000-byte mount
// error is cut like Grype's own error text (scan.CutReason): no longer
// than that allows, under the server's 4096-byte refusal, and still
// starting with the uncut error.
func TestMountCheckReasonIsCutToTheReasonLimit(t *testing.T) {
	long := "host mount /" + strings.Repeat("deep/", 1200) + " is not covered"
	if len(long) < 5900 {
		t.Fatalf("test setup: error is %d bytes", len(long))
	}
	reason := postMountFailure(t, long)

	if max := len(scan.CutReason(long)); len(reason) > max {
		t.Errorf("len(reason) = %d, want <= %d", len(reason), max)
	}
	if len(reason) >= 4096 {
		t.Errorf("len(reason) = %d, want < 4096", len(reason))
	}
	if !strings.HasPrefix(reason, long[:100]) {
		t.Errorf("reason does not start with the mount error's first 100 bytes")
	}
}

// TestMountCheckShortReasonIsSentUnchanged proves a short mount error
// is not altered.
func TestMountCheckShortReasonIsSentUnchanged(t *testing.T) {
	const msg = "host mount /root is not covered"
	if got := postMountFailure(t, msg); got != msg {
		t.Errorf("reason = %q, want %q", got, msg)
	}
}
