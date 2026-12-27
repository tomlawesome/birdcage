package phonealert

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tomlawesome/birdcage/internal/audit"
	"github.com/tomlawesome/birdcage/internal/db"
)

const (
	auditTestAction = "phone_alerts.test"
	auditTestTarget = "phone-alerts"
	testInterval    = 10 * time.Second
)

// What a test alert came to on one channel.
const (
	resultAccepted = "accepted"
	resultFailed   = "failed"
	resultNotSetUp = "not-set-up"
)

// ErrTooSoon is Test's answer less than 10 seconds after the last one, or
// while it is still being sent. Nothing was sent and nothing recorded.
var ErrTooSoon = errors.New("phone alerts: a test alert was sent less than 10 seconds ago")

// errStopped is Test's answer once Stop has begun.
var errStopped = errors.New("phone alerts: birdcage is stopping")

// TestResult is what a test alert came to on both channels.
type TestResult struct {
	Ntfy    ChannelResult `json:"ntfy"`
	Apprise ChannelResult `json:"apprise"`
}

// ChannelResult is one channel's part. Result is accepted, failed or
// not-set-up; Reason is null when it was accepted, Status when no answer came.
type ChannelResult struct {
	Result string  `json:"result"`
	Reason *string `json:"reason"`
	Status *int    `json:"status"`
}

// Test sends the test alert to both channels at the same time, outside the
// queue and its limits, with one attempt each, and writes the audit row for
// actor. The result counts in each channel's state like any send, so an
// accepted test clears the notice that alerts are failing.
//
// A second test within 10 seconds is refused with ErrTooSoon, by a lock and
// by the age of the last audit row, which another process may have written.
// That row comes only once the servers have answered, so a second process can
// still start its own test while this one waits.
//
// A test that has begun runs to its end whatever happens to ctx, at most
// about 10 seconds, so what was sent is always recorded. Only Stop cuts it
// short: the result then says timed-out, and the channel's state stands. An
// error after sending means only that the audit row was not written.
func (s *Service) Test(ctx context.Context, database *db.DB, actor string) (TestResult, error) {
	off := ChannelResult{Result: resultNotSetUp, Reason: new(string(ReasonNotSetUp))}
	result := TestResult{Ntfy: off, Apprise: off}
	if s == nil || len(s.channels()) == 0 {
		return result, nil
	}
	if !s.testing.TryLock() {
		return TestResult{}, ErrTooSoon
	}
	defer s.testing.Unlock()
	// Under mu, so Stop either waits for this test or is seen here.
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return TestResult{}, errStopped
	}
	s.workers.Add(1)
	s.mu.Unlock()
	defer s.workers.Done()

	readCtx, cancelRead := context.WithTimeout(ctx, storeTimeout)
	defer cancelRead()
	defer context.AfterFunc(s.testCtx, cancelRead)()
	last, err := lastTestRow(readCtx, database)
	if s.testCtx.Err() != nil {
		return TestResult{}, errStopped
	}
	if err != nil {
		return TestResult{}, err
	}
	if now := s.now(); within(testInterval, last, now) || within(testInterval, s.lastTest, now) {
		return TestResult{}, ErrTooSoon
	}

	var sending sync.WaitGroup
	for _, one := range []struct {
		c    *channel
		into *ChannelResult
	}{{s.ntfy, &result.Ntfy}, {s.apprise, &result.Apprise}} {
		if one.c != nil {
			sending.Go(func() { *one.into = s.testChannel(one.c) })
		}
	}
	sending.Wait()
	s.lastTest = s.now()

	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	_, err = audit.Append(ctx, database, audit.Entry{
		Action:      auditTestAction,
		Target:      auditTestTarget,
		Reason:      "ntfy: " + result.Ntfy.code() + "; apprise: " + result.Apprise.code(),
		TriggeredBy: actor,
		CreatedAt:   s.lastTest,
	})
	if err != nil {
		return result, fmt.Errorf("phone alerts: record the test: %w", err)
	}
	return result, nil
}

func (s *Service) testChannel(c *channel) ChannelResult {
	a := testAlert()
	o := c.target.attempt(s.testCtx, s.transport, a, "", s.now)
	if s.testCtx.Err() != nil && o.reason != "" && o.status == 0 {
		// Stop ended the attempt; that is not the server's failure.
		return ChannelResult{Result: resultFailed, Reason: new(string(ReasonTimedOut))}
	}
	s.settle(c, a.kind, o, 1)
	if o.reason == "" {
		return ChannelResult{Result: resultAccepted, Status: &o.status}
	}
	return ChannelResult{Result: resultFailed, Reason: new(string(o.reason)), Status: statusOrNil(o.status)}
}

// code is the result in one word, for the audit row.
func (r ChannelResult) code() string {
	if r.Reason != nil {
		return *r.Reason
	}
	return r.Result
}

// lastTestRow is when the newest audit row for a test alert was written, or
// the zero time.
func lastTestRow(ctx context.Context, database *db.DB) (time.Time, error) {
	var created string
	err := database.QueryRowContext(ctx,
		`SELECT created_at FROM audit_log WHERE action = ? ORDER BY id DESC LIMIT 1`, auditTestAction).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("phone alerts: read the last test: %w", err)
	}
	at, err := time.Parse(time.RFC3339, created)
	if err != nil {
		return time.Time{}, fmt.Errorf("phone alerts: read the last test's time: %w", err)
	}
	return at, nil
}

// within reports whether at is less than d before now. A time ahead of now
// is not: a clock set back must not block tests until it catches up.
func within(d time.Duration, at, now time.Time) bool {
	age := now.Sub(at)
	return age >= 0 && age < d
}
