package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
)

const (
	// HandoffTTL is how long a handoff token can be exchanged.
	HandoffTTL = 2 * time.Minute

	handoffTokenBytes       = 32
	maxHandoffReturnPathLen = 512
)

var handoffTokenLen = base64.RawURLEncoding.EncodedLen(handoffTokenBytes)

// HandoffCounter counts handoffs without identifying anyone. It returns
// nothing so it cannot fail a handoff.
type HandoffCounter interface {
	RecordHandoff(ctx context.Context, completed bool)
}

// Handoffs moves a signed-in session to another browser with a one-time token.
type Handoffs struct {
	auth       *Service
	store      repository.AuthHandoffRepository
	excluded   func(email string) bool
	networkKey []byte
	counter    HandoffCounter
	now        func() time.Time
}

// NewHandoffs wires the handoff flow and makes logout on auth drop outstanding
// tokens. excluded names the accounts that must not use it; secret keys the
// stored network hash.
func NewHandoffs(auth *Service, store repository.AuthHandoffRepository, excluded func(email string) bool, secret string) *Handoffs {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("auth-handoff-network"))
	if auth != nil {
		auth.handoffs = store
	}
	return &Handoffs{auth: auth, store: store, excluded: excluded, networkKey: mac.Sum(nil), now: time.Now}
}

// AttachCounter records created and completed handoffs.
func (h *Handoffs) AttachCounter(c HandoffCounter) { h.counter = c }

// SetClockForTest replaces the clock.
func (h *Handoffs) SetClockForTest(now func() time.Time) { h.now = now }

// Mint creates the account's only outstanding token. network is the caller's
// address as used for rate limits.
func (h *Handoffs) Mint(ctx context.Context, userID uuid.UUID, req dto.HandoffMintRequest, network string) (dto.HandoffMintResponse, error) {
	var zero dto.HandoffMintResponse
	returnPath, ok := cleanHandoffReturnPath(req.ReturnPath)
	if !ok {
		return zero, domain.BadRequest("invalid_return_path", "Đường dẫn quay lại không hợp lệ.")
	}
	user, err := h.auth.repo.GetByID(ctx, userID)
	if err != nil {
		return zero, appDatabase(err)
	}
	if user == nil {
		return zero, appUserNotFound()
	}
	if !user.IsActive {
		return zero, appUserInactive()
	}
	if h.isExcluded(user) {
		return zero, domain.Forbidden("handoff_not_allowed", "Tài khoản này cần đăng nhập trực tiếp trên trình duyệt kia.")
	}

	now := h.now().UTC()
	live := false
	if raw := strings.TrimSpace(req.RefreshToken); raw != "" {
		live, err = h.store.HasActiveRefreshSession(ctx, userID, hashToken(raw), now)
		if err != nil {
			return zero, appDatabase(err)
		}
	}
	// Not 401: web clients answer 401 by refreshing and retrying, which would
	// rotate the very token sent here and then sign the person out.
	if !live {
		return zero, domain.Forbidden("handoff_session_required", "Bạn đăng nhập lại rồi thử chuyển trình duyệt nhé.")
	}

	buf := make([]byte, handoffTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return zero, domain.Internal("token_error", "could not issue handoff token", err)
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	if err := h.store.Replace(ctx, &domain.AuthHandoffToken{
		UserID:         userID,
		TokenHash:      hashToken(raw),
		CredentialHash: hashToken(user.PasswordHash),
		NetworkHash:    h.networkHash(network),
		ReturnPath:     returnPath,
		ExpiresAt:      now.Add(HandoffTTL),
		CreatedAt:      now,
	}); err != nil {
		return zero, appDatabase(err)
	}
	if h.counter != nil {
		h.counter.RecordHandoff(ctx, false)
	}
	return dto.HandoffMintResponse{
		HandoffToken: raw,
		ExpiresIn:    int64(HandoffTTL / time.Second),
		ReturnPath:   returnPath,
	}, nil
}

// Preview describes an unused token without spending it. currentUserID is the
// account already signed in on the receiving browser, or uuid.Nil.
func (h *Handoffs) Preview(ctx context.Context, token string, currentUserID uuid.UUID, network string) (dto.HandoffPreviewResponse, error) {
	var zero dto.HandoffPreviewResponse
	now := h.now().UTC()
	row, user, err := h.lookup(ctx, token, now)
	if err != nil {
		return zero, err
	}
	current := dto.HandoffAccountNone
	switch currentUserID {
	case uuid.Nil:
	case user.ID:
		current = dto.HandoffAccountSame
	default:
		current = dto.HandoffAccountOther
	}
	return dto.HandoffPreviewResponse{
		EmailMasked:    maskEmail(user.Email),
		ExpiresIn:      int64((row.ExpiresAt.Sub(now) + time.Second - 1) / time.Second),
		ReturnPath:     row.ReturnPath,
		CurrentAccount: current,
		SameNetwork:    hmac.Equal([]byte(row.NetworkHash), []byte(h.networkHash(network))),
	}, nil
}

// Exchange spends the token and starts a new web session, independent of the
// one that minted it. A refused confirmation leaves the token usable.
func (h *Handoffs) Exchange(ctx context.Context, req dto.HandoffExchangeRequest, currentUserID uuid.UUID) (Result, string, error) {
	var zero Result
	now := h.now().UTC()
	row, user, err := h.lookup(ctx, req.Token, now)
	if err != nil {
		return zero, "", err
	}
	if !req.Confirm {
		return zero, "", domain.BadRequest("handoff_confirmation_required", "Bạn xác nhận tài khoản trước khi đăng nhập nhé.")
	}
	if currentUserID != uuid.Nil && currentUserID != user.ID && !req.ReplaceAccount {
		return zero, "", domain.NewAppError(http.StatusConflict, "handoff_account_mismatch",
			"Trình duyệt này đang đăng nhập tài khoản khác. Bạn xác nhận đổi tài khoản nhé.", nil)
	}
	won, err := h.store.Consume(ctx, row.TokenHash, now)
	if err != nil {
		return zero, "", appDatabase(err)
	}
	if !won {
		return zero, "", appHandoffInvalid()
	}
	// Always a web session: the receiving side is a browser, and a client marker
	// must not turn this into the longer Android session.
	res, err := h.auth.issueResult(ctx, user, domain.RefreshClientWeb)
	if err != nil {
		return zero, "", err
	}
	if h.counter != nil {
		h.counter.RecordHandoff(ctx, true)
	}
	return res, row.ReturnPath, nil
}

// lookup answers handoff_invalid alike for unknown, expired, used and voided
// tokens, and for accounts that lost the right to use them since the mint.
func (h *Handoffs) lookup(ctx context.Context, token string, now time.Time) (*domain.AuthHandoffToken, *domain.User, error) {
	token = strings.TrimSpace(token)
	if len(token) != handoffTokenLen {
		return nil, nil, appHandoffInvalid()
	}
	row, err := h.store.FindActive(ctx, hashToken(token), now)
	if err != nil {
		return nil, nil, appDatabase(err)
	}
	if row == nil {
		return nil, nil, appHandoffInvalid()
	}
	user, err := h.auth.repo.GetByID(ctx, row.UserID)
	if err != nil {
		return nil, nil, appDatabase(err)
	}
	if user == nil || !user.IsActive || h.isExcluded(user) || hashToken(user.PasswordHash) != row.CredentialHash {
		return nil, nil, appHandoffInvalid()
	}
	return row, user, nil
}

func (h *Handoffs) isExcluded(user *domain.User) bool {
	return h.excluded != nil && h.excluded(user.Email)
}

func (h *Handoffs) networkHash(network string) string {
	mac := hmac.New(sha256.New, h.networkKey)
	mac.Write([]byte(network))
	return hex.EncodeToString(mac.Sum(nil))
}

// dropHandoffs is best effort: a token lives two minutes at most, and a failure
// here must not stop a logout.
func (s *Service) dropHandoffs(ctx context.Context, userID uuid.UUID) {
	if s.handoffs == nil {
		return
	}
	if err := s.handoffs.DeleteForUser(ctx, userID); err != nil {
		slog.Warn("auth handoff: could not drop tokens on logout", "err", err)
	}
}

func appHandoffInvalid() error {
	return domain.BadRequest("handoff_invalid", "Liên kết đã hết hạn hoặc đã dùng. Bạn tạo liên kết mới nhé.")
}

// cleanHandoffReturnPath accepts an empty value or a path on the web app's own
// origin, with an optional query and fragment.
func cleanHandoffReturnPath(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", true
	}
	if len(raw) > maxHandoffReturnPathLen || !utf8.ValidString(raw) || !strings.HasPrefix(raw, "/") {
		return "", false
	}
	unsafe := func(r rune) bool { return r == '\\' || unicode.IsControl(r) }
	if strings.IndexFunc(raw, unsafe) >= 0 {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "", false
	}
	// u.Path is percent-decoded, so encoded slashes and dot segments are caught.
	if strings.Contains(u.Path, "//") || strings.IndexFunc(u.Path, unsafe) >= 0 {
		return "", false
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return "", false
		}
	}
	return raw, true
}

// maskEmail keeps enough of the address for its owner to recognise it.
func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 1 {
		return "***"
	}
	local := []rune(email[:at])
	switch {
	case len(local) >= 5:
		return string(local[:2]) + "***" + string(local[len(local)-1:]) + email[at:]
	default:
		return string(local[:1]) + "***" + email[at:]
	}
}
