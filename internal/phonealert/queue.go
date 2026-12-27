package phonealert

import (
	"context"
	"crypto/rand"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/tomlawesome/birdcage/internal/logging"
)

// The sending limits. They are fixed: the same in every project that sends
// phone alerts, so there is no setting to explain.
const (
	maxQueue = 100
	// maxAge is the oldest an alert may be and still be sent: a late page
	// is noise.
	maxAge = 15 * time.Minute

	// burstWindow starts with its first warning and lets burstLimit
	// warnings out. The rest are held back and become one summary.
	burstWindow = 10 * time.Minute
	burstLimit  = 5
)

// retryWaits is the wait before the second and the third attempt.
var retryWaits = []time.Duration{5 * time.Second, 30 * time.Second}

// Options is what a Service needs beside its Config. Only PublicURL and
// Store matter to the product; the rest are seams for tests.
type Options struct {
	Log *slog.Logger // nil: this package's own
	// PublicURL is the dashboard's address, for the link in an alert. One
	// that is not https gives no link.
	PublicURL string
	Store     StateStore                                       // nil: state is kept in memory only
	Now       func() time.Time                                 // nil: time.Now
	Sleep     func(ctx context.Context, d time.Duration) error // nil: a timer
	Jitter    func(d time.Duration) time.Duration              // nil: up to 20% either way
	Transport http.RoundTripper                                // nil: built from Config
}

// Service sends alerts. A nil *Service is phone alerts switched off: every
// method is safe on it and does nothing.
type Service struct {
	log       *slog.Logger
	linkBase  string
	store     StateStore
	now       func() time.Time
	sleep     func(ctx context.Context, d time.Duration) error
	jitter    func(d time.Duration) time.Duration
	transport http.RoundTripper

	// ntfy and apprise are nil when not set up.
	ntfy, apprise *channel

	// ctx ends every attempt and wait when Stop runs out of time.
	ctx     context.Context
	cancel  context.CancelFunc
	start   sync.Once
	workers sync.WaitGroup

	mu     sync.Mutex
	closed bool
	burst  burst

	// testing is held for the whole of a test alert.
	testing  sync.Mutex
	lastTest time.Time // guarded by testing
}

// burst is the open window of warnings, guarded by Service.mu.
type burst struct {
	open       bool
	sent, held int
	// cancel ends the wait for the window's end.
	cancel context.CancelFunc
}

type queued struct {
	Alert
	at time.Time
}

// New builds a Service from a Config that Load made. It reads the stored
// state and touches no network.
func New(cfg Config, o Options) *Service {
	s := &Service{
		log: o.Log, linkBase: linkBase(o.PublicURL), store: o.Store,
		now: o.Now, sleep: o.Sleep, jitter: o.Jitter, transport: o.Transport,
	}
	if s.log == nil {
		s.log = logging.New("phone-alerts")
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.sleep == nil {
		s.sleep = sleep
	}
	if s.jitter == nil {
		s.jitter = jitter
	}
	if s.transport == nil {
		s.transport = newTransport(cfg.RootCAs)
	}
	if cfg.Ntfy != nil {
		s.ntfy = newChannel("ntfy", cfg.Ntfy.host, cfg.Ntfy.Topic, ntfyTarget(cfg.Ntfy), &s.mu)
	}
	if cfg.Apprise != nil {
		s.apprise = newChannel("apprise", cfg.Apprise.host, "", appriseTarget(cfg.Apprise), &s.mu)
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.loadStates()
	return s
}

// channels is the channels that are set up.
func (s *Service) channels() []*channel {
	var out []*channel
	for _, c := range []*channel{s.ntfy, s.apprise} {
		if c != nil {
			out = append(out, c)
		}
	}
	return out
}

// Start starts the workers, one for each channel, so a dead server on one
// does not hold up the other.
func (s *Service) Start() {
	if s == nil {
		return
	}
	s.start.Do(func() {
		for _, c := range s.channels() {
			s.workers.Go(func() { s.work(c) })
		}
	})
}

// Offer queues a for every channel that has not had it within the hour, and
// reports whether at least one took it. It never waits: it makes no network
// or database call, so the action that raised the alert is not slowed.
//
// Offer a only once the event is in the app's own record.
func (s *Service) Offer(a Alert) bool {
	if s == nil || !a.offerable() {
		return false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	var fresh []*channel
	for _, c := range s.channels() {
		if c.repeated(a.Key(), now) {
			c.repeats++
			continue
		}
		fresh = append(fresh, c)
	}
	// A repeat is not sent, so it does not use up one of the window's five.
	if len(fresh) == 0 || a.level == LevelWarning && !s.admitWarning() {
		return false
	}
	return s.enqueue(a, now, fresh)
}

// enqueue adds a to each of channels, or counts it as dropped where the
// queue is full. The caller holds mu.
func (s *Service) enqueue(a Alert, now time.Time, channels []*channel) bool {
	taken := false
	for _, c := range channels {
		if len(c.queue) >= maxQueue {
			s.dropUnsent(c, a, now, "the queue is full")
			continue
		}
		c.queue = append(c.queue, queued{a.capped(), now})
		c.pending[a.Key()] = true
		c.wake.Signal()
		taken = true
	}
	return taken
}

// dropUnsent counts and logs an alert dropped before any attempt. No server
// failed, so the channel's state stands. The caller holds mu.
func (s *Service) dropUnsent(c *channel, a Alert, now time.Time, why string) {
	c.drop(now)
	s.log.Warn("phone alert dropped before it was sent",
		slog.String("kind", string(a.kind)), slog.String("channel", c.name), slog.String("cause", why))
}

// admitWarning applies the burst limit to one new warning: true to send it,
// false when it is held back. The caller holds mu.
func (s *Service) admitWarning() bool {
	if !s.burst.open {
		ctx, cancel := context.WithCancel(s.ctx)
		s.burst = burst{open: true, cancel: cancel}
		s.workers.Go(func() {
			defer cancel()
			if s.sleep(ctx, burstWindow) != nil {
				return // Stop closed the window.
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if !s.closed {
				s.closeBurst()
			}
		})
	}
	if s.burst.sent == burstLimit {
		s.burst.held++
		return false
	}
	s.burst.sent++
	return true
}

// closeBurst ends the open window and queues the summary of what it held
// back. The caller holds mu.
func (s *Service) closeBurst() {
	if !s.burst.open {
		return
	}
	s.burst.cancel()
	if s.burst.held > 0 {
		s.enqueue(summaryAlert(s.burst.held), s.now(), s.channels())
	}
	s.burst = burst{}
}

// Stop takes no more alerts, sends what is queued for as long as ctx allows,
// and returns how many it dropped, counting each channel's copy. The number
// includes an alert whose attempt or wait it cut short. A window of warnings
// still open ends here, so its summary is sent too.
//
// Call it once nothing can offer an alert, and before the database closes.
func (s *Service) Stop(ctx context.Context) (dropped int) {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	if !s.closed {
		s.closeBurst()
		s.closed = true
	}
	for _, c := range s.channels() {
		c.wake.Broadcast()
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.workers.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	s.cancel()
	<-done

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.channels() {
		dropped += len(c.queue) + c.abandoned
	}
	return dropped
}

// work sends c's alerts one at a time until Stop.
func (s *Service) work(c *channel) {
	for {
		q, ok := s.next(c)
		if !ok {
			return
		}
		s.deliver(c, q)
	}
}

// next waits for an alert and takes it off c's queue. It returns false when
// the service has stopped, with the queue empty or the time to empty it over.
func (s *Service) next(c *channel) (queued, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(c.queue) == 0 && !s.closed {
		c.wake.Wait()
	}
	if len(c.queue) == 0 || s.ctx.Err() != nil {
		return queued{}, false
	}
	q := c.queue[0]
	c.queue = c.queue[1:]
	return q, true
}

// deliver makes up to three attempts to send q, and then gives it up.
func (s *Service) deliver(c *channel, q queued) {
	var last outcome
	attempt := 0
	for s.now().Sub(q.at) <= maxAge {
		o := s.attempt(c, q.Alert)
		if s.ctx.Err() != nil && o.reason != "" && o.status == 0 {
			// Stop ended the attempt; that is not the server's failure.
			s.abandon(c)
			break
		}
		last = o
		attempt++
		if o.reason == "" || !o.retry || attempt > len(retryWaits) {
			break
		}
		if s.sleep(s.ctx, s.jitter(max(retryWaits[attempt-1], o.after))) != nil {
			s.abandon(c)
			break
		}
	}
	s.finish(c, q, last, attempt)
}

func (s *Service) attempt(c *channel, a Alert) outcome {
	return c.target.attempt(s.ctx, s.transport, a, a.link(s.linkBase), s.now)
}

func (s *Service) abandon(c *channel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.abandoned++
}

// finish settles an alert the channel is done with. attempts is how many
// ended, and last what the last of them came to.
func (s *Service) finish(c *channel, q queued, last outcome, attempts int) {
	now := s.now()
	s.mu.Lock()
	delete(c.pending, q.Key())
	switch {
	case attempts == 0:
		if s.ctx.Err() == nil {
			s.dropUnsent(c, q.Alert, now, "it waited too long")
		}
		s.mu.Unlock()
		return
	case last.reason != "":
		c.drop(now)
	case q.kind != kindSummary:
		maps.DeleteFunc(c.accepted, func(_ string, at time.Time) bool { return now.Sub(at) >= repeatAfter })
		c.accepted[q.Key()] = now
	}
	s.mu.Unlock()
	s.settle(c, q.kind, last, attempts, now)
}

// settle records what a send or a test came to: in the state, in the log
// when it failed, and in the store.
func (s *Service) settle(c *channel, kind alertKind, o outcome, attempts int, now time.Time) {
	s.mu.Lock()
	c.record(o, now)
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
	s.saveState(c)
}

// sleep waits for d, or until ctx ends.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// jitter changes d by up to a fifth either way, at random, so that several
// apps cut off by one fault do not all come back at the same moment.
func jitter(d time.Duration) time.Duration {
	spread := int64(d / 5)
	n, err := rand.Int(rand.Reader, big.NewInt(2*spread+1))
	if err != nil {
		return d
	}
	return d + time.Duration(n.Int64()-spread)
}
