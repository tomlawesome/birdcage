package phonealert

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tomlawesome/birdcage/internal/store"
)

// storeTimeout bounds each read and write of the stored state, so a database
// that hangs cannot hold a worker, or Stop, for longer.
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

	// saving is held for each write of state, so the last write is the
	// newest state.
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
// before now.
func (s *Service) Status(now time.Time) Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{Ntfy: s.ntfy.status(now), Apprise: s.apprise.status(now)}
}

// loadStates fills in what the last run stored. Without it the channels
// start with nothing known, which is no reason not to send.
func (s *Service) loadStates() {
	if s.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	states, err := s.store.LoadPhoneAlertStates(ctx)
	if err != nil {
		s.log.Error("could not read the stored phone alert state", slog.Any("error", err))
		return
	}
	for _, state := range states {
		for _, c := range s.channels() {
			if c.name == state.Channel {
				c.state = state
			}
		}
	}
}

// saveState stores c's state. A failed write is logged and the copy in
// memory stands.
func (s *Service) saveState(c *channel) {
	if s.store == nil {
		return
	}
	c.saving.Lock()
	defer c.saving.Unlock()
	s.mu.Lock()
	state := c.state
	s.mu.Unlock()

	// Not tied to Stop: a result reached while stopping is still stored.
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := s.store.SavePhoneAlertState(ctx, state); err != nil {
		s.log.Error("could not store the phone alert state", slog.String("channel", c.name), slog.Any("error", err))
	}
}
