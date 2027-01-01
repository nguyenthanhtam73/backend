package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/repository"
	"github.com/google/uuid"
)

const (
	// QuickLinkTTL is how long the one-tap button stays valid.
	QuickLinkTTL = 24 * time.Hour

	quickLinkTokenBytes = 32
)

var quickLinkTokenLen = base64.RawURLEncoding.EncodedLen(quickLinkTokenBytes)

// QuickLinks issues single-use login links for win-back email.
type QuickLinks struct {
	auth     *Service
	store    *repository.AuthQuickLinkRepository
	excluded func(email string) bool
	now      func() time.Time
}

// NewQuickLinks wires quick-link consume and stores hashes only.
func NewQuickLinks(auth *Service, store *repository.AuthQuickLinkRepository, excluded func(email string) bool) *QuickLinks {
	return &QuickLinks{auth: auth, store: store, excluded: excluded, now: time.Now}
}

// SetClockForTest replaces the clock.
func (q *QuickLinks) SetClockForTest(now func() time.Time) { q.now = now }

// Mint creates a new token for userID and returns the raw secret and its hash.
func (q *QuickLinks) Mint(ctx context.Context, userID uuid.UUID) (raw string, err error) {
	if q == nil || q.store == nil || q.auth == nil || userID == uuid.Nil {
		return "", domain.BadRequest("quick_link_unavailable", "Liên kết đăng nhập chưa sẵn sàng.")
	}
	user, err := q.auth.repo.GetByID(ctx, userID)
	if err != nil {
		return "", appDatabase(err)
	}
	if user == nil || !user.IsActive {
		return "", appUserNotFound()
	}
	if q.excluded != nil && q.excluded(user.Email) {
		return "", domain.Forbidden("quick_link_not_allowed", "Tài khoản này cần đăng nhập thông thường.")
	}
	buf := make([]byte, quickLinkTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", domain.Internal("token_error", "could not issue quick link", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	now := q.now().UTC()
	row := &domain.AuthQuickLinkToken{
		TokenHash: hashToken(raw),
		UserID:    userID,
		ExpiresAt: now.Add(QuickLinkTTL),
		CreatedAt: now,
	}
	if err := q.store.Insert(ctx, row); err != nil {
		return "", appDatabase(err)
	}
	return raw, nil
}

// Consume spends a token and returns the same session shape as email-code login.
func (q *QuickLinks) Consume(ctx context.Context, token, clientKind string) (Result, error) {
	var zero Result
	token = strings.TrimSpace(token)
	if len(token) != quickLinkTokenLen {
		return zero, domain.BadRequest("quick_link_malformed", "Liên kết không hợp lệ.")
	}
	now := q.now().UTC()
	userID, won, err := q.store.Consume(ctx, hashToken(token), now)
	if err != nil {
		return zero, appDatabase(err)
	}
	if !won {
		return zero, appQuickLinkInvalid()
	}
	user, err := q.auth.repo.GetByID(ctx, userID)
	if err != nil {
		return zero, appDatabase(err)
	}
	if user == nil || !user.IsActive || (q.excluded != nil && q.excluded(user.Email)) {
		return zero, appQuickLinkInvalid()
	}
	if clientKind == "" {
		clientKind = domain.RefreshClientWeb
	}
	return q.auth.issueResult(ctx, user, clientKind)
}

func appQuickLinkInvalid() error {
	return domain.Wrap(ErrInvalidCode, 410, "quick_link_invalid",
		"Liên kết đã hết hạn hoặc đã dùng. Bạn đăng nhập bằng mật khẩu hoặc mã email nhé.")
}
