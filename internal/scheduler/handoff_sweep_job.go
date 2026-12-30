package scheduler

import (
	"context"
	"log/slog"
	"time"
)

const handoffSweepEvery = 10 * time.Minute

// ExpiredHandoffDeleter removes handoff tokens past their expiry.
type ExpiredHandoffDeleter interface {
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}

// StartHandoffSweep deletes expired handoff tokens at startup and then every
// few minutes until ctx ends. The delete is idempotent, so it takes no lock.
func StartHandoffSweep(ctx context.Context, repo ExpiredHandoffDeleter) {
	go func() {
		ticker := time.NewTicker(handoffSweepEvery)
		defer ticker.Stop()
		for {
			if _, err := repo.DeleteExpired(ctx, time.Now()); err != nil && ctx.Err() == nil {
				slog.Warn("handoff_sweep_job: delete failed", "error", err.Error())
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
