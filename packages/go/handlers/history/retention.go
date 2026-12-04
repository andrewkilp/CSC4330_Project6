package history

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Expirer erases terminal calls last changed before a cutoff, at most limit per
// call. *repository.Repository implements it.
type Expirer interface {
	ExpireEnded(ctx context.Context, cutoff time.Time, limit int) (int, error)
}

const (
	// DefaultKeep is how long an ended call's text is kept when nothing is configured.
	DefaultKeep = 7 * 24 * time.Hour
	// MaxKeep bounds the configurable retention so text is always short-lived.
	MaxKeep = 30 * 24 * time.Hour

	defaultBatch = 50
	maxBatches   = 20
)

// Retention erases each ended, failed or cancelled call, with its goal, transcript,
// responses, instructions and events, once Keep has passed since its last change
// (#38). Drafts and live calls are never expired. It logs counts only, never text.
type Retention struct {
	Store Expirer
	// Keep is required, 1 hour..MaxKeep.
	Keep time.Duration
	// Now defaults to time.Now; tests pass a fake clock.
	Now func() time.Time
	// Batch defaults to 50 calls per statement (1..100).
	Batch int
}

// ErrRetention reports a Retention that cannot run as configured.
var ErrRetention = errors.New("invalid retention configuration")

// Sweep erases every expired call, in at most 20 bounded batches, and returns how
// many it erased. Anything left over is picked up by the next sweep.
func (r *Retention) Sweep(ctx context.Context) (int, error) {
	if r.Store == nil || r.Keep < time.Hour || r.Keep > MaxKeep {
		return 0, ErrRetention
	}
	now, batch := r.Now, r.Batch
	if now == nil {
		now = time.Now
	}
	if batch < 1 || batch > 100 {
		batch = defaultBatch
	}
	cutoff := now().Add(-r.Keep)
	total := 0
	for range maxBatches {
		n, err := r.Store.ExpireEnded(ctx, cutoff, batch)
		total += n
		if err != nil || n < batch {
			return total, err
		}
	}
	return total, nil
}

// Run sweeps once immediately and then every interval (default 15 minutes) until
// ctx ends.
func (r *Retention) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 15 * time.Minute
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		n, err := r.Sweep(ctx)
		if n > 0 {
			slog.Info("expired ended calls", "calls", n)
		}
		if err != nil && ctx.Err() == nil {
			slog.Warn("call retention sweep incomplete")
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
