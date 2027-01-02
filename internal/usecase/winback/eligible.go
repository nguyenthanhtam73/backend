package winback

import (
	"net/mail"
	"strings"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/testaccount"
)

// ExcludeReason names why a user is skipped (tests, logs).
type ExcludeReason string

const (
	ExcludeNone               ExcludeReason = ""
	ExcludeUnsubscribed       ExcludeReason = "email_unsubscribed"
	ExcludeNoEmail            ExcludeReason = "no_email"
	ExcludeInvalidEmail       ExcludeReason = "invalid_email"
	ExcludeTestAccount        ExcludeReason = "test_account"
	ExcludeStaff              ExcludeReason = "staff"
	ExcludeInactive           ExcludeReason = "inactive"
	ExcludeReminderSuppressed ExcludeReason = "reminder_suppressed"
	ExcludePlusAddress        ExcludeReason = "plus_address"
)

// StaffFilter matches the new-user funnel staff rule (CanSkinReviewEmail).
type StaffFilter func(email string) bool

// ExcludeUser applies win-back-specific skips beyond reminder.ExcludeMuted.
func ExcludeUser(u *domain.User, staff StaffFilter) ExcludeReason {
	if u == nil || !u.IsActive {
		return ExcludeInactive
	}
	if u.EmailUnsubscribedAt != nil {
		return ExcludeUnsubscribed
	}
	if u.EmailReminderSuppressedAt != nil {
		return ExcludeReminderSuppressed
	}
	addr := strings.TrimSpace(u.Email)
	if addr == "" {
		return ExcludeNoEmail
	}
	if _, err := mail.ParseAddress(addr); err != nil {
		return ExcludeInvalidEmail
	}
	if emailLocalPartContainsPlus(addr) {
		return ExcludePlusAddress
	}
	if testaccount.IsTestAccount(addr) {
		return ExcludeTestAccount
	}
	if staff != nil && staff(addr) {
		return ExcludeStaff
	}
	return ExcludeNone
}

// emailLocalPartContainsPlus reports whether the mailbox local part contains '+'.
func emailLocalPartContainsPlus(addr string) bool {
	addr = strings.TrimSpace(addr)
	at := strings.LastIndex(addr, "@")
	local := addr
	if at >= 0 {
		local = addr[:at]
	}
	return strings.Contains(local, "+")
}
