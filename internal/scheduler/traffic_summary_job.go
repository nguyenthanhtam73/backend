package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/streaktime"
)

// TrafficSummaryMarker is the log message of every summary line. Search the
// server logs for it.
const TrafficSummaryMarker = "TRAFFIC_SUMMARY"

const (
	trafficSummaryStartDelay = 30 * time.Second
	trafficSummaryCheckEvery = time.Minute
	// Lines are written at minute 5 of each hour.
	trafficSummaryOffset   = 5 * time.Minute
	trafficSummaryTimeout  = 15 * time.Second
	trafficSummaryTopPages = 3
)

// TrafficDayStats reads the totals of one Vietnam civil day.
type TrafficDayStats interface {
	DayStats(ctx context.Context, day time.Time) (dto.AdminTrafficStats, error)
}

// TrafficSummaryJob writes anonymous traffic totals to the server log:
// today so far every hour, and the previous Vietnam day once after midnight.
// Both are also written shortly after startup, so a deploy leaves no gap.
//
// Unlike the other jobs it takes no database lock. It changes nothing, a lock
// would silence the startup lines, and a repeated line is harmless.
type TrafficSummaryJob struct {
	stats TrafficDayStats
	now   func() time.Time

	lastSlot time.Time
	// finalFor is the day whose run already wrote the previous day's total.
	finalFor time.Time
}

// NewTrafficSummaryJob wires the job.
func NewTrafficSummaryJob(stats TrafficDayStats) *TrafficSummaryJob {
	return &TrafficSummaryJob{stats: stats, now: time.Now}
}

// Start launches the loop in a background goroutine.
func (j *TrafficSummaryJob) Start(ctx context.Context) {
	if j == nil || j.stats == nil {
		slog.Warn("traffic_summary_job: not started — traffic service missing")
		return
	}
	slog.Info("traffic_summary_job: started",
		"marker", TrafficSummaryMarker,
		"timezone", "Asia/Ho_Chi_Minh",
	)
	go j.loop(ctx)
}

func (j *TrafficSummaryJob) loop(ctx context.Context) {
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
			slog.Info("traffic_summary_job: stopped", "reason", ctx.Err())
			return
		case <-ticker.C:
			j.maybeRun(ctx)
		}
	}
}

// maybeRun writes the lines due at this moment. It never returns an error or
// panics: a failed summary must not affect the server.
func (j *TrafficSummaryJob) maybeRun(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("traffic_summary_job: panic", "panic", r, "stack", string(debug.Stack()))
		}
	}()

	now := j.now()
	// Vietnam is a whole number of hours from UTC, so this is also its hour.
	slot := now.Add(-trafficSummaryOffset).Truncate(time.Hour)
	if slot.Equal(j.lastSlot) {
		return
	}
	j.lastSlot = slot

	today := streaktime.DateOf(now)
	// A failed final line is tried again at the next hour.
	if !j.finalFor.Equal(today) && j.write(ctx, "final", today.AddDate(0, 0, -1)) {
		j.finalFor = today
	}
	j.write(ctx, "today", today)
}

func (j *TrafficSummaryJob) write(ctx context.Context, kind string, day time.Time) bool {
	ctx, cancel := context.WithTimeout(ctx, trafficSummaryTimeout)
	defer cancel()
	st, err := j.stats.DayStats(ctx, day)
	if err != nil {
		slog.Warn("traffic_summary_job: read failed",
			"kind", kind,
			"day", day.Format(time.DateOnly),
			"error", err.Error(),
		)
		return false
	}

	visits := make([]string, len(st.BySource))
	signups := make([]string, len(st.BySource))
	for i, s := range st.BySource {
		visits[i] = fmt.Sprintf("%s:%d", s.SourceGroup, s.Visits)
		signups[i] = fmt.Sprintf("%s:%d", s.SourceGroup, s.Signups)
	}
	var pages []string
	for _, p := range st.TopLandingPages[:min(len(st.TopLandingPages), trafficSummaryTopPages)] {
		pages = append(pages, fmt.Sprintf("%s:%d/%d", p.LandingPath, p.Visits, p.Signups))
	}
	if len(pages) == 0 {
		pages = []string{"-"}
	}

	slog.Info(TrafficSummaryMarker,
		"kind", kind,
		"day", day.Format(time.DateOnly),
		"visits", st.Totals.Visits,
		"visits_by_source", strings.Join(visits, ","),
		"signups", st.Totals.Signups,
		"signups_by_source", strings.Join(signups, ","),
		"guide_views", st.Totals.GuideViews,
		"tool_free", st.Totals.ToolUsesFree,
		"tool_ai", st.Totals.ToolUsesAI,
		"cta_clicks", st.Totals.SignupCTAClicks,
		"top_landing", strings.Join(pages, ","),
	)
	return true
}
