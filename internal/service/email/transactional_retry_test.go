package email

import (
	"errors"
	"net/http"
	"testing"
)

func TestTransactionalSendRetryAfter(t *testing.T) {
	t.Parallel()
	if got := TransactionalSendRetryAfter(errors.New("x")); got != TransactionalSendRetryDefault {
		t.Fatalf("default=%v", got)
	}
	quota := &Failure{Status: http.StatusTooManyRequests, Body: `{"name":"daily_quota_exceeded"}`}
	if got := TransactionalSendRetryAfter(quota); got != TransactionalSendRetryQuota {
		t.Fatalf("quota=%v", got)
	}
	rate := &Failure{Status: http.StatusTooManyRequests, Body: `{"name":"rate_limit_exceeded"}`}
	if got := TransactionalSendRetryAfter(rate); got != TransactionalSendRetryDefault {
		t.Fatalf("rate=%v", got)
	}
}