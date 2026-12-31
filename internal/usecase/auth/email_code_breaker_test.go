package auth

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/service/email"
)

func TestEmailCodeRequest_Recipient422DoesNotOpenBreaker(t *testing.T) {
	env := newTimingEnv(t)
	ctx := context.Background()
	env.seedUser(t, "bad@example.com")
	env.seedUser(t, "good@example.com")
	invalidTo := "Invalid `to` field. The email address needs to follow the `email@example.com` or `Name <email@example.com>` format."
	env.mailer.err = &email.Failure{
		Status: http.StatusUnprocessableEntity,
		Body:   `{"name":"validation_error","message":"` + invalidTo + `"}`,
	}
	if err := env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "bad@example.com", "", "203.0.113.10"); err != nil {
		t.Fatalf("first: %v", err)
	}
	if env.mailer.sends != 1 {
		t.Fatalf("sends=%d", env.mailer.sends)
	}
	env.mailer.err = nil
	if err := env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "good@example.com", "", "203.0.113.11"); err != nil {
		t.Fatal(err)
	}
	if env.mailer.sends != 2 {
		t.Fatalf("good user sends=%d", env.mailer.sends)
	}
	if _, down := env.codes.providerDown(); down {
		t.Fatal("breaker open after 422")
	}
}

func TestEmailCodeRequest_ProviderBreakerOpensAndCloses(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		err    error
		window time.Duration
	}{
		{"5xx", &email.Failure{Status: http.StatusInternalServerError}, email.TransactionalSendRetryDefault},
		{"transport", errors.New("connection reset"), email.TransactionalSendRetryDefault},
		{"408", &email.Failure{Status: http.StatusRequestTimeout}, email.TransactionalSendRetryDefault},
		{"401", &email.Failure{Status: http.StatusUnauthorized}, email.TransactionalSendRetryDefault},
		{"403", &email.Failure{Status: http.StatusForbidden}, email.TransactionalSendRetryDefault},
		{"rate429", &email.Failure{Status: http.StatusTooManyRequests, Body: `{"name":"rate_limit_exceeded"}`}, email.TransactionalSendRetryDefault},
		{"quota429", &email.Failure{Status: http.StatusTooManyRequests, Body: `{"name":"daily_quota_exceeded"}`}, email.TransactionalSendRetryQuota},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newTimingEnv(t)
			e.seedUser(t, "u@example.com")
			e.mailer.err = tc.err
			if err := e.codes.Request(ctx, domain.AuthEmailPurposeLogin, "u@example.com", "", "203.0.113.20"); err != nil {
				t.Fatalf("first should be 200 path: %v", err)
			}
			var limited *RetryAfterError
			if err := e.codes.Request(ctx, domain.AuthEmailPurposeLogin, "nobody@example.com", "", "203.0.113.21"); !errors.As(err, &limited) {
				t.Fatalf("second: %v", err)
			}
			if limited.After > tc.window || limited.After < tc.window-emailCodeMinResponse-time.Second {
				t.Fatalf("retry_after %v want <= %v (minus min wait)", limited.After, tc.window)
			}
			if e.mailer.sends != 1 {
				t.Fatalf("outage should block second send, sends=%d", e.mailer.sends)
			}
		})
	}
}