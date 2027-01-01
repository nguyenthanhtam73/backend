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
	ExcludeNone           ExcludeReason = ""
	ExcludeUnsubscribed   ExcludeReason = "email_unsubscribed"
	ExcludeNoEmail        ExcludeReason = "no_email"
	ExcludeInvalidEmail   ExcludeReason = "invalid_email"
	ExcludeTestAccount    ExcludeReason = "test_account"
	ExcludeStaff          ExcludeReason = "staff"
	ExcludeInactive       ExcludeReason = "inactive"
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
	addr := strings.TrimSpace(u.Email)
	if addr == "" {
		return ExcludeNoEmail
	}
	if _, err := mail.ParseAddress(addr); err != nil {
		return ExcludeInvalidEmail
	}
	if testaccount.IsTestAccount(addr) {
		return ExcludeTestAccount
	}
	if staff != nil && staff(addr) {
		return ExcludeStaff
	}
	return ExcludeNone
}