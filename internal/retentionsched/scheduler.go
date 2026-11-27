// Package retentionsched runs issue #49's keep-period prune inside the
// server process, hourly and once shortly after start-up. Compile stub:
// no behaviour yet.
package retentionsched

import (
	"context"
	"log/slog"
	"time"

	"github.com/tomlawesome/birdcage/internal/db"
	"github.com/tomlawesome/birdcage/internal/store"
)

const (
	// StartupDelay is how long after start the first run happens; at most ten minutes.
	StartupDelay = 5 * time.Minute
	// Interval is how often later runs happen; at most one hour.
	Interval = time.Hour
)

type Scheduler struct{}

func New(database *db.DB, policy store.RetentionPolicy, now func() time.Time, log *slog.Logger) *Scheduler {
	return &Scheduler{}
}

// Tick runs one retention pass.
func (s *Scheduler) Tick(ctx context.Context) {}

// Run runs Tick once after startupDelay, then every interval, until ctx is done.
func (s *Scheduler) Run(ctx context.Context, startupDelay, interval time.Duration) {
	<-ctx.Done()
}
