package email

import (
	"log/slog"

	"github.com/dadiary/backend/internal/testaccount"
)

// SkipAutomatedTestRecipient reports whether a scheduled or batch email job
// should not deliver to to. User-requested mail (login codes, password reset)
// must call Sender.Send directly so test domains still work in QA.
//
// kind is a short label for logs only (e.g. checkin_d0, outage_apology).
func SkipAutomatedTestRecipient(kind, to string) bool {
	if !testaccount.IsTestDomain(to) {
		return false
	}
	k := kind
	if k == "" {
		k = "automated"
	}
	slog.Info("email: skipped test domain", "kind", k)
	return true
}
