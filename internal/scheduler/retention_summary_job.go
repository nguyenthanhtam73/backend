package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/streaktime"
)

// RetentionSummaryMarker is the log message of every retention line.
const RetentionSummaryMarker = "RETENTION_SUMMARY"

const retentionSummaryTimeout = 30 * time.Second

// RetentionReport computes the retention numbers.
type RetentionReport interface {
	Report(ctx context.Context, weeks int) (dto.AdminRetentionStats, error)
}

// RetentionSummaryJob writes the overall retention numbers to the server log
// shortly after startup and once after each Vietnam midnight. It changes
// nothing, so like TrafficSummaryJob it takes no database lock.
type RetentionSummaryJob struct {
	stats RetentionReport
	now   func() time.Time

	// doneFor is the Vietnam day whose line was written.
	doneFor  time.Time
	lastSlot time.Time
}

// NewRetentionSummaryJob wires the job.
func NewRetentionSummaryJob(stats RetentionReport) *RetentionSummaryJob {
	return &RetentionSummaryJob{stats: stats, now: time.Now}
}

// Start launches the loop in a background goroutine.
func (j *RetentionSummaryJob) Start(ctx context.Context) {
	if j == nil || j.stats == nil {
		slog.Warn("retention_summary_job: not started — retention service missing")
		return
	}
	slog.Info("retention_summary_job: started",
		"marker", RetentionSummaryMarker,
		"timezone", "Asia/Ho_Chi_Minh",
	)
	go j.loop(ctx)
}

func (j *RetentionSummaryJob) loop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(trafficSummaryStartDelay):
	}
	j.maybeRun(ctx)

	ticker := time.NewTicker(trafficSummaryCheckEvery)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("retention_summary_job: stopped", "reason", ctx.Err())
			return
		case <-ticker.C:
			j.maybeRun(ctx)
		}
	}
}

// maybeRun writes the line when this Vietnam day has none yet. A failed read is
// tried again at the next hour. It never returns an error or panics.
func (j *RetentionSummaryJob) maybeRun(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("retention_summary_job: panic", "panic", r, "stack", string(debug.Stack()))
		}
	}()

	now := j.now()
	shifted := now.Add(-trafficSummaryOffset)
	slot := shifted.Truncate(time.Hour)
	if slot.Equal(j.lastSlot) {
		return
	}
	// The first run writes at once, even just after midnight.
	if j.lastSlot.IsZero() {
		shifted = now
	}
	j.lastSlot = slot

	day := streaktime.DateOf(shifted)
	if j.doneFor.Equal(day) {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, retentionSummaryTimeout)
	defer cancel()
	st, err := j.stats.Report(ctx, 1)
	if err != nil {
		slog.Warn("retention_summary_job: read failed", "error", err.Error())
		return
	}
	j.doneFor = day

	args := []any{"today", st.Today, "accounts", st.Accounts.Included}
	for _, w := range st.Overall {
		args = append(args,
			fmt.Sprintf("d%d", w.Day), retentionRatio(w.Returned, w.Eligible, w.RatePct),
			fmt.Sprintf("within%d", w.Day), retentionRatio(w.ReturnedWithin, w.Eligible, w.WithinRatePct),
		)
	}
	slog.Info(RetentionSummaryMarker, args...)
}

// retentionRatio is "returned/eligible:percent", with "-" for no percent.
func retentionRatio(returned, eligible int, pct *float64) string {
	if pct == nil {
		return fmt.Sprintf("%d/%d:-", returned, eligible)
	}
	return fmt.Sprintf("%d/%d:%.1f%%", returned, eligible, *pct)
}
