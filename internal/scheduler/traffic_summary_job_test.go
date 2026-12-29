package scheduler

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/streaktime"
)

type stubDayStats struct {
	err    error
	panics bool
	stats  dto.AdminTrafficStats
}

func (s *stubDayStats) DayStats(context.Context, time.Time) (dto.AdminTrafficStats, error) {
	if s.panics {
		panic("boom")
	}
	return s.stats, s.err
}

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// summaries lists the "kind day" of each summary line and empties the buffer.
func summaries(buf *bytes.Buffer) []string {
	var out []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if !strings.Contains(line, "msg="+TrafficSummaryMarker+" ") {
			continue
		}
		fields := map[string]string{}
		for _, f := range strings.Fields(line) {
			k, v, _ := strings.Cut(f, "=")
			fields[k] = v
		}
		out = append(out, fields["kind"]+" "+fields["day"])
	}
	buf.Reset()
	return out
}

func TestTrafficSummarySchedule(t *testing.T) {
	buf := captureSlog(t)
	job := NewTrafficSummaryJob(&stubDayStats{})
	at := func(day, hour, minute int) string {
		job.now = func() time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, streaktime.Location) }
		job.maybeRun(context.Background())
		return strings.Join(summaries(buf), "; ")
	}
	for _, step := range []struct {
		day, hour, minute int
		want              string
	}{
		// Startup writes both, even just after midnight.
		{28, 0, 2, "final 2026-12-27; today 2026-12-28"},
		{28, 0, 3, ""},
		{28, 0, 5, "today 2026-12-28"},
		{28, 0, 6, ""},
		{28, 1, 4, ""},
		{28, 1, 5, "today 2026-12-28"},
		{28, 23, 5, "today 2026-12-28"},
		{29, 0, 0, ""},
		{29, 0, 4, ""},
		{29, 0, 5, "final 2026-12-28; today 2026-12-29"},
		{29, 1, 5, "today 2026-12-29"},
	} {
		if got := at(step.day, step.hour, step.minute); got != step.want {
			t.Fatalf("%d %02d:%02d: got %q, want %q", step.day, step.hour, step.minute, got, step.want)
		}
	}
}

func TestTrafficSummaryFailureIsContained(t *testing.T) {
	buf := captureSlog(t)
	stats := &stubDayStats{err: errors.New("db down")}
	job := NewTrafficSummaryJob(stats)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, streaktime.Location)
	job.now = func() time.Time { return now }

	job.maybeRun(context.Background())
	if !strings.Contains(buf.String(), "read failed") || len(summaries(buf)) != 0 {
		t.Fatal("a failed read must warn and write no summary")
	}
	// No retry inside the same hour.
	now = now.Add(time.Minute)
	job.maybeRun(context.Background())
	if buf.Len() != 0 {
		t.Fatalf("retried early: %s", buf)
	}

	stats.panics = true
	now = now.Add(time.Hour)
	job.maybeRun(context.Background())
	if !strings.Contains(buf.String(), "traffic_summary_job: panic") {
		t.Fatalf("panic not reported: %s", buf)
	}
	buf.Reset()

	// The missed final line is written once reads work again.
	stats.panics, stats.err = false, nil
	now = now.Add(time.Hour)
	job.maybeRun(context.Background())
	if got := strings.Join(summaries(buf), "; "); got != "final 2026-12-27; today 2026-12-28" {
		t.Fatalf("got %q", got)
	}
}

func TestTrafficSummaryStartStopsWithContext(t *testing.T) {
	buf := captureSlog(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	job := NewTrafficSummaryJob(&stubDayStats{panics: true})
	job.loop(ctx) // returns at once, before the start delay
	if buf.Len() != 0 {
		t.Fatalf("logged %s", buf)
	}
}

func TestTrafficSummaryLine(t *testing.T) {
	buf := captureSlog(t)
	stats := &stubDayStats{stats: dto.AdminTrafficStats{
		Totals: dto.AdminTrafficTotals{Visits: 7, Signups: 2, GuideViews: 4, ToolUsesFree: 3, ToolUsesAI: 1, SignupCTAClicks: 5},
		BySource: []dto.AdminTrafficSource{
			{SourceGroup: "google", Visits: 6, Signups: 1}, {SourceGroup: "direct", Visits: 1, Signups: 1},
		},
		TopLandingPages: []dto.AdminTrafficPage{
			{LandingPath: "/guides/a", Visits: 4, Signups: 1}, {LandingPath: "/", Visits: 2, Signups: 1},
			{LandingPath: "/tools", Visits: 1}, {LandingPath: "/pricing"},
		},
	}}
	job := NewTrafficSummaryJob(stats)
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	if !job.write(context.Background(), "today", day) {
		t.Fatal("write failed")
	}
	want := `msg=TRAFFIC_SUMMARY kind=today day=2026-12-28 visits=7 visits_by_source=google:6,direct:1 ` +
		`signups=2 signups_by_source=google:1,direct:1 guide_views=4 tool_free=3 tool_ai=1 cta_clicks=5 ` +
		`top_landing=/guides/a:4/1,/:2/1,/tools:1/0` + "\n"
	if !strings.HasSuffix(buf.String(), want) || strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("line %s", buf)
	}

	buf.Reset()
	stats.stats = dto.AdminTrafficStats{}
	job.write(context.Background(), "final", day)
	if !strings.HasSuffix(buf.String(), "top_landing=-\n") {
		t.Fatalf("empty line %s", buf)
	}
}
