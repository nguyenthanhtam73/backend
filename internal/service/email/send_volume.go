package email

import (
	"context"
	"time"
)

// ResendDailySendBudget is the shared provider daily ceiling (auth codes + reminders).
const ResendDailySendBudget = 100

// defaultAuthCodeDailyCap mirrors auth.DefaultEmailCodeDailyCap without an import cycle.
const defaultAuthCodeDailyCap = 20

// ReservedForAuthCodes is the minimum slots left for login/reset codes.
func ReservedForAuthCodes(authDailyCap int) int {
	if authDailyCap <= 0 {
		authDailyCap = defaultAuthCodeDailyCap
	}
	return authDailyCap
}

// ReminderSendCeiling is the most total sends allowed before win-back must stop.
func ReminderSendCeiling(authDailyCap int) int64 {
	return int64(ResendDailySendBudget - ReservedForAuthCodes(authDailyCap))
}

// VolumeReader counts outbound email volume for quota guards.
type VolumeReader interface {
	CountDailyAuthSends(ctx context.Context, since time.Time) (int64, error)
	CountReminderEmailsOnDate(ctx context.Context, vnDate string) (int64, error)
	CountWinbackOnDate(ctx context.Context, vnDate string) (int64, error)
}

// TotalSendsSince sums auth-code sends (rolling window) and reminder emails on vnDate.
// Win-back rows are included in reminder_email_daily, not double-counted here.
func TotalSendsSince(ctx context.Context, reader VolumeReader, since time.Time, vnDate string) (int64, error) {
	if reader == nil {
		return 0, nil
	}
	authN, err := reader.CountDailyAuthSends(ctx, since)
	if err != nil {
		return 0, err
	}
	remN, err := reader.CountReminderEmailsOnDate(ctx, vnDate)
	if err != nil {
		return 0, err
	}
	return authN + remN, nil
}
