package token

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// claimCaroGuest is the typ, aud, and token_use of a Caro guest token.
const claimCaroGuest = "caro_guest"

// CaroGuest is one anonymous player of one friend-invite match.
type CaroGuest struct {
	InviteCode string
	MatchID    uuid.UUID
	GuestID    uuid.UUID
}

type caroGuestClaims struct {
	TokenUse   string `json:"token_use"`
	Typ        string `json:"typ"`
	InviteCode string `json:"invite_code"`
	MatchID    string `json:"match_id"`
	GuestID    string `json:"guest_id"`
	jwt.RegisteredClaims
}

// caroGuestKey is derived from the JWT secret, so a guest token never
// verifies as an access or refresh token, whatever claims a parser checks.
func (s *Service) caroGuestKey() []byte {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte("dadiary/caro-guest/v1"))
	return mac.Sum(nil)
}

// SignCaroGuest creates a guest token that lasts ttl.
func (s *Service) SignCaroGuest(g CaroGuest, ttl time.Duration) (string, time.Time, error) {
	now := time.Now().UTC().Truncate(time.Second)
	expires := now.Add(ttl)
	claims := caroGuestClaims{
		TokenUse: claimCaroGuest, Typ: claimCaroGuest,
		InviteCode: g.InviteCode, MatchID: g.MatchID.String(), GuestID: g.GuestID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Audience:  jwt.ClaimStrings{claimCaroGuest},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
	}
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &claims).SignedString(s.caroGuestKey())
	return raw, expires, err
}

// ParseCaroGuest validates a guest token.
func (s *Service) ParseCaroGuest(raw string) (CaroGuest, error) {
	claims, err := s.caroGuestClaimsOf(raw)
	if err != nil {
		return CaroGuest{}, err
	}
	if claims.TokenUse != claimCaroGuest || claims.Typ != claimCaroGuest || claims.InviteCode == "" {
		return CaroGuest{}, ErrInvalidToken
	}
	matchID, errMatch := uuid.Parse(claims.MatchID)
	guestID, errGuest := uuid.Parse(claims.GuestID)
	if errMatch != nil || errGuest != nil || matchID == uuid.Nil || guestID == uuid.Nil {
		return CaroGuest{}, ErrInvalidToken
	}
	return CaroGuest{InviteCode: claims.InviteCode, MatchID: matchID, GuestID: guestID}, nil
}

// CaroGuestExpiry is when a valid guest token stops working.
func (s *Service) CaroGuestExpiry(raw string) (time.Time, error) {
	claims, err := s.caroGuestClaimsOf(raw)
	if err != nil {
		return time.Time{}, err
	}
	return claims.ExpiresAt.UTC(), nil
}

func (s *Service) caroGuestClaimsOf(raw string) (caroGuestClaims, error) {
	var claims caroGuestClaims
	_, err := jwt.ParseWithClaims(strings.TrimSpace(raw), &claims, func(*jwt.Token) (any, error) {
		return s.caroGuestKey(), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithAudience(claimCaroGuest), jwt.WithExpirationRequired())
	if err != nil {
		return claims, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	return claims, nil
}
