package auth

import (
	"context"
	"net/http"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/service/email"
)

func TestEmailCodeRequest_InvalidFromOpensBreaker(t *testing.T) {
	env := newTimingEnv(t)
	ctx := context.Background()
	env.seedUser(t, "m@example.com")
	env.mailer.err = &email.Failure{
		Status: http.StatusUnprocessableEntity,
		Body:   `{"name":"invalid_from_address","message":"Invalid from","statusCode":422}`,
	}
	if err := env.codes.Request(ctx, domain.AuthEmailPurposeLogin, "m@example.com", "", "203.0.113.30"); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, down := env.codes.providerDown(); !down {
		t.Fatal("sender config error should open breaker")
	}
}