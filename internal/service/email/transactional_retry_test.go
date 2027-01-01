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
	if OpensAuthCodeProviderBreaker(quota) != true {
		t.Fatal("quota should open breaker")
	}
	if OpensAuthCodeProviderBreaker(&Failure{Status: 422, Body: `{"name":"validation_error"}`}) {
		t.Fatal("unknown 422 should not open breaker")
	}
	if !OpensAuthCodeProviderBreaker(&Failure{Status: 422, Body: `{"name":"invalid_from_address","message":"x"}`}) {
		t.Fatal("invalid_from_address should open breaker")
	}
	if !OpensAuthCodeProviderBreaker(&Failure{Status: 500}) {
		t.Fatal("5xx should open breaker")
	}
	if !OpensAuthCodeProviderBreaker(errors.New("dial tcp")) {
		t.Fatal("transport should open breaker")
	}
}