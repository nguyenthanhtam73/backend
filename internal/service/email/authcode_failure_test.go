package email

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpensAuthCodeProviderBreaker_Resend4xx(t *testing.T) {
	invalidTo := resendBody(t, "validation_error",
		"Invalid `to` field. The email address needs to follow the `email@example.com` or `Name <email@example.com>` format.")
	cases := []struct {
		name    string
		err     error
		provider bool
		recipient bool
	}{
		{
			name: "invalid_from_address",
			err:  &Failure{Status: 422, Body: resendBody(t, "invalid_from_address", "Invalid `from` field.")},
			provider: true,
		},
		{
			name: "domain not verified validation",
			err: &Failure{Status: 422, Body: resendBody(t, "validation_error",
				"The dadiary.vn domain is not verified. Please verify your domain in Resend.")},
			provider: true,
		},
		{
			name: "from domain validation",
			err: &Failure{Status: 422, Body: resendBody(t, "validation_error",
				"Invalid `from` field: domain example.com is not verified.")},
			provider: true,
		},
		{name: "401", err: &Failure{Status: http.StatusUnauthorized, Body: resendBody(t, "invalid_access", "x")}, provider: true},
		{name: "403 restricted_api_key", err: &Failure{Status: http.StatusForbidden, Body: resendBody(t, "restricted_api_key", "x")}, provider: true},
		{name: "recipient invalid to", err: &Failure{Status: 422, Body: invalidTo}, recipient: true},
		{name: "unknown missing field", err: &Failure{Status: 422, Body: resendBody(t, "missing_required_field", "missing field")}},
		{name: "transport", err: errors.New("connection refused"), provider: true},
		{name: "5xx", err: &Failure{Status: 500}, provider: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := OpensAuthCodeProviderBreaker(tc.err)
			if got != tc.provider {
				t.Fatalf("provider breaker=%v want %v", got, tc.provider)
			}
			recipient := AuthCodeSendFailureRecipient(tc.err)
			if recipient != tc.recipient {
				t.Fatalf("recipient=%v want %v", recipient, tc.recipient)
			}
			if tc.recipient && got {
				t.Fatal("recipient failures must not open breaker")
			}
		})
	}
}

func TestResendClient_AuthCodeProviderFailureViaHTTP(t *testing.T) {
	const fromBody = `{"name":"invalid_from_address","message":"Invalid from","statusCode":422}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(fromBody))
	}))
	defer srv.Close()
	c := NewResendClient("re_test_key", "DaDiary <noreply@example.com>")
	c.endpoint = srv.URL
	_, err := c.Send(context.Background(), Message{To: "user@example.com", Subject: "s", Text: "t"})
	if !OpensAuthCodeProviderBreaker(err) {
		t.Fatalf("invalid_from should open breaker: %v", err)
	}
	if ResendName(err) != "invalid_from_address" {
		t.Fatalf("name=%q", ResendName(err))
	}
}