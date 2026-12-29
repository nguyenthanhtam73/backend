package auth

import (
	"context"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/google/uuid"
)

// AuthRepository is the persistence port for AuthUsecase.
// Satisfied by repository.GormAuthRepository (and tests with fakes).
type AuthRepository = repository.AuthRepository

// RefreshSessionStore tracks refresh JWTs so logout / rotation can revoke them.
type RefreshSessionStore = repository.RefreshSessionRepository

// SignupRecorder stores the first-touch source of a new account. Every signup
// path calls it, and only after it created the account. It returns nothing so
// it cannot fail the signup.
type SignupRecorder interface {
	RecordSignup(ctx context.Context, userID uuid.UUID, attr *dto.RegisterAttribution)
}

// TokenIssuer creates signed access and refresh JWTs for a subject user.
type TokenIssuer interface {
	SignAccess(userID uuid.UUID) (string, error)
	SignRefresh(userID uuid.UUID) (token string, jti uuid.UUID, err error)
	SignRefreshWithTTL(userID uuid.UUID, ttl time.Duration) (token string, jti uuid.UUID, expiresAt time.Time, err error)
	ParseRefreshToken(tokenString string) (userID, jti uuid.UUID, err error)
	AccessTTL() time.Duration
	RefreshTTL() time.Duration
	AppRefreshTTL() time.Duration
}

// UserReaderWriter is retained as an alias for older call sites / tests.
// Prefer AuthRepository in new code.
type UserReaderWriter interface {
	Create(ctx context.Context, user *domain.User) error
	GetByEmail(ctx context.Context, email string) (*domain.User, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	UsernameExists(ctx context.Context, username string) (bool, error)
}
