package scheduler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/streaktime"
)

type stubRetention struct {
	stats  dto.AdminRetentionStats
	err    error
	panics bool
	calls  int
}

func (s *stubRetention) Report(context.Context, int) (dto.AdminRetentionStats, error) {
	s.calls++
	if s.panics {
		panic("boom")
	}
	return s.stats, s.err
}

func TestRetentionSummaryLine(t *testing.T) {
	buf := captureSlog(t)
	rate := func(v float64) *float64 { return &v }
	stats := &stubRetention{stats: dto.AdminRetentionStats{
		Today:    "2026-12-30",
		Accounts: dto.AdminRetentionAccounts{Included: 120},
		Overall: []dto.AdminRetentionWindow{
			{Day: 1, Eligible: 110, Returned: 22, RatePct: rate(20), ReturnedWithin: 22, WithinRatePct: rate(20)},
			{Day: 7, Eligible: 90, Returned: 9, RatePct: rate(10), ReturnedWithin: 30, WithinRatePct: rate(33.3)},
			{Day: 14, Eligible: 60, Returned: 0, RatePct: rate(0), ReturnedWithin: 24, WithinRatePct: rate(40)},
			{Day: 30},
		},
	}}
	job := NewRetentionSummaryJob(stats)
	job.now = func() time.Time { return time.Date(2026, 12, 30, 10, 0, 0, 0, streaktime.Location) }
	job.maybeRun(context.Background())

	want := `msg=RETENTION_SUMMARY today=2026-12-30 accounts=120 d1=22/110:20.0% within1=22/110:20.0% ` +
		`d7=9/90:10.0% within7=30/90:33.3% d14=0/60:0.0% within14=24/60:40.0% d30=0/0:- within30=0/0:-` + "\n"
	if !strings.HasSuffix(buf.String(), want) || strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("line %s", buf)
	}
}

func TestRetentionSummaryOncePerDayAndRetries(t *testing.T) {
	buf := captureSlog(t)
	stats := &stubRetention{err: errors.New("db down")}
	job := NewRetentionSummaryJob(stats)
	at := func(day, hour, minute int) int {
		job.now = func() time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, streaktime.Location) }
		buf.Reset()
		job.maybeRun(context.Background())
		return strings.Count(buf.String(), "msg="+RetentionSummaryMarker+" ")
	}
	step := func(day, hour, minute, lines, calls int) {
		t.Helper()
		if got := at(day, hour, minute); got != lines || stats.calls != calls {
			t.Fatalf("%d %02d:%02d: lines %d calls %d, want %d and %d", day, hour, minute, got, stats.calls, lines, calls)
		}
	}

	step(28, 0, 2, 0, 1) // startup, read fails
	step(28, 0, 3, 0, 1) // no retry inside the hour
	stats.panics = true
	step(28, 0, 5, 0, 2)
	if !strings.Contains(buf.String(), "retention_summary_job: panic") {
		t.Fatalf("panic not reported: %s", buf)
	}
	stats.panics, stats.err = false, nil
	step(28, 1, 5, 1, 3)
	step(28, 23, 5, 0, 3) // already written for the day
	step(29, 0, 4, 0, 3)
	step(29, 0, 5, 1, 4)
}

func TestRetentionSummaryStartStopsWithContext(t *testing.T) {
	buf := captureSlog(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	NewRetentionSummaryJob(&stubRetention{panics: true}).loop(ctx)
	if buf.Len() != 0 {
		t.Fatalf("logged %s", buf)
	}
}
