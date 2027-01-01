package email

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

const (
	// TransactionalSendRetryDefault is the outage window for transient ESP errors on auth codes.
	TransactionalSendRetryDefault = 60 * time.Second
	// TransactionalSendRetryQuota is the outage window when Resend reports quota exhaustion.
	TransactionalSendRetryQuota = 900 * time.Second
)

// OpensAuthCodeProviderBreaker reports whether a send error should open the shared
// auth-code outage window (provider-side failures only).
//
// Recipient 4xx stays closed. Unknown Resend 4xx also stays closed (safe default);
// those are logged at Warn from the auth email-code path.
func OpensAuthCodeProviderBreaker(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNotConfigured) {
		return true
	}
	switch Classify(err) {
	case FailureTransient:
		return true
	}
	return ResendSenderConfigFailure(err)
}

// ProviderBreakerRetryAfter picks how long the auth-code outage window stays open.
func ProviderBreakerRetryAfter(err error) time.Duration {
	if err == nil {
		return TransactionalSendRetryDefault
	}
	var f *Failure
	if errors.As(err, &f) && f != nil && f.Status == http.StatusTooManyRequests {
		name, _ := parseResendBody(f.Body)
		if strings.Contains(strings.ToLower(name), "quota") {
			return TransactionalSendRetryQuota
		}
	}
	return TransactionalSendRetryDefault
}

// TransactionalSendRetryAfter is an alias for ProviderBreakerRetryAfter.
func TransactionalSendRetryAfter(err error) time.Duration {
	return ProviderBreakerRetryAfter(err)
}
