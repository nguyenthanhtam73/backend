// Package token issues and validates JWT access/refresh tokens for the API.
package token

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	claimTokenUseAccess  = "access"
	claimTokenUseRefresh = "refresh"
)

// ErrInvalidToken is returned when a token string cannot be parsed or fails validation.
var ErrInvalidToken = errors.New("invalid token")

// Service signs and parses HS256 JWTs using application JWT config.
type Service struct {
	secret        []byte
	accessTTL     time.Duration
	refreshTTL    time.Duration
	appRefreshTTL time.Duration
}

// NewService validates config and constructs a token Service.
func NewService(cfg config.JWTConfig) (*Service, error) {
	if strings.TrimSpace(cfg.Secret) == "" {
		return nil, fmt.Errorf("jwt secret is empty: set jwt.secret or DADIARY_JWT_SECRET")
	}
	if cfg.AccessTTL <= 0 || cfg.RefreshTTL <= 0 {
		return nil, fmt.Errorf("jwt ttl must be positive")
	}
	appTTL := cfg.AppRefreshTTL
	if appTTL <= 0 {
		appTTL = config.DefaultAppRefreshTTL
	}
	return &Service{
		secret:        []byte(cfg.Secret),
		accessTTL:     cfg.AccessTTL,
		refreshTTL:    cfg.RefreshTTL,
		appRefreshTTL: appTTL,
	}, nil
}

// diaryClaims embeds registered JWT claims plus a token_use discriminator.
type diaryClaims struct {
	TokenUse string `json:"token_use"`
	// PasswordVersion is domain.User.PasswordVersion at issue. Absent means 0.
	PasswordVersion int `json:"pwv,omitempty"`
	jwt.RegisteredClaims
}

// AccessTTL returns configured access token lifetime.
func (s *Service) AccessTTL() time.Duration {
	return s.accessTTL
}

// RefreshTTL returns the web refresh token lifetime.
func (s *Service) RefreshTTL() time.Duration {
	return s.refreshTTL
}

// AppRefreshTTL returns the Android refresh token lifetime.
func (s *Service) AppRefreshTTL() time.Duration {
	if s == nil || s.appRefreshTTL <= 0 {
		return config.DefaultAppRefreshTTL
	}
	return s.appRefreshTTL
}

// SignAccess is SignAccessFor for an account that never reset its password.
func (s *Service) SignAccess(userID uuid.UUID) (string, error) {
	return s.SignAccessFor(userID, 0)
}

// SignAccessFor creates a short-lived access JWT for the user.
func (s *Service) SignAccessFor(userID uuid.UUID, passwordVersion int) (string, error) {
	now := time.Now().UTC()
	return s.sign(userID, claimTokenUseAccess, passwordVersion, now, now.Add(s.accessTTL), uuid.Nil)
}

// SignRefresh creates a web-lifetime refresh JWT with a unique jti (session id).
func (s *Service) SignRefresh(userID uuid.UUID) (token string, jti uuid.UUID, err error) {
	token, jti, _, err = s.SignRefreshFor(userID, 0, s.refreshTTL)
	return token, jti, err
}

// SignRefreshFor creates a refresh JWT and returns the exp instant stored in the token.
// Callers persist that same instant on the refresh session.
func (s *Service) SignRefreshFor(userID uuid.UUID, passwordVersion int, ttl time.Duration) (token string, jti uuid.UUID, expiresAt time.Time, err error) {
	if ttl <= 0 {
		ttl = s.refreshTTL
	}
	now := time.Now().UTC().Truncate(time.Second)
	expiresAt = now.Add(ttl).Truncate(time.Second)
	jti = uuid.New()
	token, err = s.sign(userID, claimTokenUseRefresh, passwordVersion, now, expiresAt, jti)
	return token, jti, expiresAt, err
}

func (s *Service) sign(userID uuid.UUID, use string, passwordVersion int, now, expiresAt time.Time, jti uuid.UUID) (string, error) {
	claims := diaryClaims{
		TokenUse:        use,
		PasswordVersion: passwordVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	if jti != uuid.Nil {
		claims.ID = jti.String()
	}
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, &claims)
	return t.SignedString(s.secret)
}

// ParseAccessToken validates an access JWT and returns the embedded user ID.
func (s *Service) ParseAccessToken(tokenString string) (uuid.UUID, error) {
	userID, _, err := s.ParseAccessTokenVersion(tokenString)
	return userID, err
}

// ParseAccessTokenVersion is ParseAccessToken plus the password version, which
// callers check with domain.User.TokenRevoked.
func (s *Service) ParseAccessTokenVersion(tokenString string) (uuid.UUID, int, error) {
	userID, _, version, err := s.parse(tokenString, claimTokenUseAccess)
	return userID, version, err
}

// ParseRefreshToken validates a refresh JWT and returns user ID, jti and the
// password version.
func (s *Service) ParseRefreshToken(tokenString string) (userID, jti uuid.UUID, passwordVersion int, err error) {
	return s.parse(tokenString, claimTokenUseRefresh)
}

func (s *Service) parse(tokenString, expectedUse string) (userID, jti uuid.UUID, passwordVersion int, err error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return uuid.Nil, uuid.Nil, 0, ErrInvalidToken
	}

	parsed, err := jwt.ParseWithClaims(tokenString, &diaryClaims{}, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.secret, nil
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, 0, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}

	claims, ok := parsed.Claims.(*diaryClaims)
	if !ok || !parsed.Valid {
		return uuid.Nil, uuid.Nil, 0, ErrInvalidToken
	}
	if claims.TokenUse != expectedUse {
		return uuid.Nil, uuid.Nil, 0, ErrInvalidToken
	}

	id, err := uuid.Parse(strings.TrimSpace(claims.Subject))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, uuid.Nil, 0, ErrInvalidToken
	}
	if expectedUse == claimTokenUseRefresh {
		jti, err = uuid.Parse(strings.TrimSpace(claims.ID))
		if err != nil || jti == uuid.Nil {
			return uuid.Nil, uuid.Nil, 0, ErrInvalidToken
		}
	}
	return id, jti, claims.PasswordVersion, nil
}
