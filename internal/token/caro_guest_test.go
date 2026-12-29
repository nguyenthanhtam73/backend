package token

import (
	"errors"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestCaroGuestTokenIsOnlyAGuestToken(t *testing.T) {
	s, err := NewService(config.JWTConfig{Secret: "test-secret-for-caro-guest-32bb!", AccessTTL: time.Hour, RefreshTTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	want := CaroGuest{InviteCode: "AbCdEfGh1234", MatchID: uuid.New(), GuestID: uuid.New()}
	raw, expires, err := s.SignCaroGuest(want, 2*time.Hour)
	if err != nil || time.Until(expires) > 2*time.Hour {
		t.Fatal(expires, err)
	}
	if got, err := s.ParseCaroGuest(raw); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := s.CaroGuestExpiry(raw); err != nil || !got.Equal(expires) {
		t.Fatal(got, expires, err)
	}

	if _, err := s.ParseAccessToken(raw); err == nil {
		t.Fatal("accepted as an access token")
	}
	if _, _, _, err := s.ParseRefreshToken(raw); err == nil {
		t.Fatal("accepted as a refresh token")
	}
	// Signed with another key, so claims alone cannot turn it into a session.
	if _, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return s.secret, nil }); !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		t.Fatalf("verifies under the session secret: %v", err)
	}

	access, err := s.SignAccess(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	expired, _, err := s.SignCaroGuest(want, -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{"access": access, "expired": expired, "tampered": raw + "x", "empty": ""} {
		if _, err := s.ParseCaroGuest(bad); !errors.Is(err, ErrInvalidToken) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
