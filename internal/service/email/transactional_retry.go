package email

import (
	"errors"
	"net/http"
	"strings"
	"time"
)

const (
	// TransactionalSendRetryDefault is the client wait hint for transient ESP errors.
	TransactionalSendRetryDefault = 120 * time.Second
	// TransactionalSendRetryQuota is the client wait hint when Resend reports quota exhaustion.
	TransactionalSendRetryQuota = 900 * time.Second
)

// TransactionalSendRetryAfter picks a Retry-After hint for auth login/reset codes.
func TransactionalSendRetryAfter(err error) time.Duration {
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
