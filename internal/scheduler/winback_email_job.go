package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/dadiary/backend/internal/streaktime"
	winbackuc "github.com/dadiary/backend/internal/usecase/winback"
)

const winbackEmailJobName = "winback_email_evening"

type winbackEmailDeliverer interface {
	DeliverWinbackEmails(ctx context.Context) (winbackuc.DeliveryResult, error)
}

// WinbackEmailJob sends signup win-back mail in the same 19:30–21:30 ICT window.
type WinbackEmailJob struct {
	svc   winbackEmailDeliverer
	locks JobLockStore
	now   func() time.Time

	mu          sync.Mutex
	lastRunDate string
	checkEvery  time.Duration
}

// NewWinbackEmailJob wires the evening win-back pass.
func NewWinbackEmailJob(svc winbackEmailDeliverer, locks JobLockStore) *WinbackEmailJob {
	return &WinbackEmailJob{
		svc:        svc,
		locks:      locks,
		now:        streaktime.Now,
		checkEvery: eveningCheckInEmailEvery,
	}
}

// Start launches the ticker.
func (j *WinbackEmailJob) Start(ctx context.Context) {
	if j == nil || j.svc == nil {
		slog.Warn("winback_email_job: not started — service missing")
		return
	}
	slog.Info("winback_email_job: started",
		"window", "19:30-21:30",
		"timezone", streaktime.Location.String(),
	)
	go j.loop(ctx)
}

func (j *WinbackEmailJob) loop(ctx context.Context) {
	j.maybeRun(ctx)
	ticker := time.NewTicker(j.checkEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			j.maybeRun(ctx)
		}
	}
}

func (j *WinbackEmailJob) maybeRun(ctx context.Context) {
	now := j.clock().In(streaktime.Location)
	today := streaktime.DateOf(now).Format("2006-01-02")
	switch eveningEmailWindow(now) {
	case eveningWindowWaiting, eveningWindowMissed:
		if eveningEmailWindow(now) == eveningWindowMissed {
			j.closeDay(today)
		}
		return
	}
	if !j.claim(ctx, today) {
		return
	}
	res, err := j.svc.DeliverWinbackEmails(ctx)
	if err != nil {
		slog.Error("winback_email_job: fail", "date", today, "err", err)
	} else {
		slog.Info("winback_email_job: end",
			"date", today,
			"sent", res.EmailSent,
			"skipped", res.EmailSkipped,
			"dry_run", res.DryRun,
		)
	}
}

func (j *WinbackEmailJob) clock() time.Time {
	if j != nil && j.now != nil {
		return j.now()
	}
	return streaktime.Now()
}

func (j *WinbackEmailJob) closeDay(today string) {
	j.mu.Lock()
	if j.lastRunDate == today {
		j.mu.Unlock()
		return
	}
	j.lastRunDate = today
	j.mu.Unlock()
	if j.locks != nil {
		_, _ = j.locks.TryClaim(context.Background(), winbackEmailJobName, today)
	}
}

func (j *WinbackEmailJob) claim(ctx context.Context, today string) bool {
	j.mu.Lock()
	if j.lastRunDate == today {
		j.mu.Unlock()
		return false
	}
	j.lastRunDate = today
	j.mu.Unlock()
	if j.locks == nil {
		return true
	}
	ok, err := j.locks.TryClaim(ctx, winbackEmailJobName, today)
	if err != nil || !ok {
		j.mu.Lock()
		if j.lastRunDate == today {
			j.lastRunDate = ""
		}
		j.mu.Unlock()
		return false
	}
	return true
}
