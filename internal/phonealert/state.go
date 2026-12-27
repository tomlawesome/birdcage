package phonealert

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// storeTimeout bounds the use of the stored state for one result or one
// Status, and each use of the audit log for a test, so a database that hangs
// cannot hold a worker, or Stop, for longer.
const storeTimeout = 2 * time.Second

const (
	dropsCounted = 24 * time.Hour
	repeatAfter  = time.Hour
)

// Status is what the dashboard shows an admin about both channels.
type Status struct {
	Ntfy    ChannelStatus `json:"ntfy"`
	Apprise ChannelStatus `json:"apprise"`
}

// ChannelStatus is one channel's part, all zero when it is not set up.
type ChannelStatus struct {
	Configured    bool       `json:"configured"`
	Host          *string    `json:"host"`
	Topic         *string    `json:"topic"` // null for Apprise
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastFailureAt *time.Time `json:"last_failure_at"`
	// FailingSince is the first failure since the last success, null
	// while the latest send succeeded.
	FailingSince *time.Time `json:"failing_since"`
	// Reason and Status are the last failure's. They stay after a success,
	// like LastFailureAt. Status is null when no answer came.
	Reason     *string `json:"reason"`
	Status     *int    `json:"status"`
	Dropped24h int     `json:"dropped_24h"`
	// Repeats is how many offers were only counted since start-up.
	Repeats int `json:"-"`
}

// StateStore keeps each channel's last results over a restart, so an
// upgrade does not clear the notice that alerts are failing.
type StateStore interface {
	LoadPhoneAlertStates(ctx context.Context) ([]store.PhoneAlertState, error)
	SavePhoneAlertState(ctx context.Context, s store.PhoneAlertState) error
}

// channel is one way out: its queue, its limits and its state. Everything
// from queue on is guarded by Service.mu.
type channel struct {
	name, host, topic string
	target            target

	queue []queued
	// wake tells the worker the queue or Service.closed has changed.
	wake *sync.Cond
	// pending holds the key of every alert queued or being sent.
	pending map[string]bool
	// accepted is when the channel last accepted each key, for repeatAfter.
	accepted map[string]time.Time
	repeats  int
	// abandoned counts the alerts Stop cut short.
	abandoned int

	state store.PhoneAlertState
	// drops counts dropped alerts by the second, so it stays small however
	// many are dropped.
	drops map[int64]int

	// saving is held while a result is read, recorded and stored, so this
	// process's saves do not race each other. It is taken before Service.mu.
	saving sync.Mutex
}

func newChannel(name, host, topic string, t target, mu *sync.Mutex) *channel {
	return &channel{
		name: name, host: host, topic: topic, target: t,
		wake:     sync.NewCond(mu),
		pending:  map[string]bool{},
		accepted: map[string]time.Time{},
		drops:    map[int64]int{},
		state:    store.PhoneAlertState{Channel: name},
	}
}

// repeated reports whether key is on its way already, or was accepted within
// the hour.
func (c *channel) repeated(key string, now time.Time) bool {
	at, ok := c.accepted[key]
	return c.pending[key] || ok && now.Sub(at) < repeatAfter
}

func (c *channel) drop(now time.Time) {
	oldest := now.Add(-dropsCounted).Unix()
	for second := range c.drops {
		if second < oldest {
			delete(c.drops, second)
		}
	}
	c.drops[now.Unix()]++
}

// record writes an outcome into the state.
func (c *channel) record(o outcome, now time.Time) {
	now = now.UTC()
	if o.reason == "" {
		c.state.LastSuccessAt = &now
		c.state.FailingSince = nil
		return
	}
	reason := string(o.reason)
	c.state.LastFailureAt = &now
	c.state.LastFailureReason = &reason
	c.state.LastFailureStatus = statusOrNil(o.status)
	if c.state.FailingSince == nil {
		c.state.FailingSince = &now
	}
}

func (c *channel) status(now time.Time) ChannelStatus {
	if c == nil {
		return ChannelStatus{}
	}
	out := ChannelStatus{
		Configured:    true,
		Host:          &c.host,
		LastSuccessAt: c.state.LastSuccessAt,
		LastFailureAt: c.state.LastFailureAt,
		FailingSince:  c.state.FailingSince,
		Reason:        c.state.LastFailureReason,
		Status:        c.state.LastFailureStatus,
		Repeats:       c.repeats,
	}
	if c.topic != "" {
		out.Topic = &c.topic
	}
	oldest := now.Add(-dropsCounted).Unix()
	for second, n := range c.drops {
		if second >= oldest {
			out.Dropped24h += n
		}
	}
	return out
}

func statusOrNil(status int) *int {
	if status == 0 {
		return nil
	}
	return &status
}

// Status reports both channels as they stand, with the drops of the 24 hours
// before now. It reads the stored state first, for what another process (the
// test command) has sent, and answers from memory when that fails. The drops
// and the repeats are this process's own.
func (s *Service) Status(now time.Time) Status {
	if s == nil {
		return Status{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	s.refresh(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{Ntfy: s.ntfy.status(now), Apprise: s.apprise.status(now)}
}

// refresh takes over each stored state whose revision is higher than the one
// held in memory: the last run's at start-up, and another process's after
// that. Wall time does not decide, so a clock set back cannot hide a newer
// result. An unreadable row only moves the held revision up, so the next
// save mends it. When the read fails memory stands, which is no reason not
// to send; rows that could be read are used even then. The caller must not
// hold mu, which Offer needs.
func (s *Service) refresh(ctx context.Context) {
	if s.store == nil {
		return
	}
	states, err := s.store.LoadPhoneAlertStates(ctx)
	if err != nil {
		s.log.Error("could not read the stored phone alert state", slog.Any("error", err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, state := range states {
		for _, c := range s.channels() {
			if c.name != state.Channel || state.Revision <= c.state.Revision {
				continue
			}
			if state.Unreadable {
				c.state.Revision = state.Revision
			} else {
				c.state = state
			}
		}
	}
}

// settle records what a send or a test came to: in the state, in the log
// when it failed, and in the store. A write that lost to another process's
// is not retried: this result is logged, and the stored row is taken over. A
// write that failed is logged and the copy in memory stands, with its held
// revision, so the next save still works.
func (s *Service) settle(c *channel, kind alertKind, o outcome, attempts int) {
	// Not tied to Stop: a result reached while stopping is still stored.
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	c.saving.Lock()
	defer c.saving.Unlock()
	s.refresh(ctx)

	s.mu.Lock()
	c.record(o, s.now())
	state := c.state
	s.mu.Unlock()

	if o.reason != "" {
		status := "none"
		if o.status != 0 {
			status = strconv.Itoa(o.status)
		}
		s.log.Warn("phone alert not sent",
			slog.String("kind", string(kind)), slog.String("channel", c.name), slog.String("host", c.host),
			slog.String("status", status), slog.Int("attempt", attempts), slog.String("reason", string(o.reason)))
	}
	if s.store == nil {
		return
	}
	err := s.store.SavePhoneAlertState(ctx, state)
	switch {
	case err == nil:
		s.mu.Lock()
		// A refresh may have taken the row over since; never go back.
		c.state.Revision = max(c.state.Revision, state.Revision+1)
		s.mu.Unlock()
	case errors.Is(err, store.ErrPhoneAlertStale):
		s.log.Warn("the phone alert state was saved by another process first; using theirs", slog.String("channel", c.name))
		s.refresh(ctx)
	default:
		s.log.Error("could not store the phone alert state", slog.String("channel", c.name), slog.Any("error", err))
	}
}
