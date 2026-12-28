// Package compatibility runs the AI cosmetic compatibility check behind its
// rolling-window quota and per-IP cap.
package compatibility

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/service/ai"
	"github.com/google/uuid"
)

const (
	freeLimit     = 1
	premiumLimit  = 10
	adminLimit    = 20
	planWindow    = 7 * 24 * time.Hour
	adminWindow   = 24 * time.Hour
	ipLimit       = 5
	ipWindow      = time.Hour
	analyzeBudget = 90 * time.Second
	// pendingTTL must stay above analyzeBudget, or a slow call stops holding
	// its slot and a second request gets through.
	pendingTTL = 5 * time.Minute
)

var (
	// ErrAnalysis wraps a model or provider failure. No quota is spent.
	ErrAnalysis = errors.New("compatibility analysis failed")
	// ErrQuotaExceeded means the user's window is full.
	ErrQuotaExceeded = errors.New("compatibility quota exceeded")
	// ErrIPRateLimited means the client IP hit its hourly cap.
	ErrIPRateLimited = errors.New("compatibility ip rate limited")
)

// Analyzer is the model call.
type Analyzer interface {
	Analyze(ctx context.Context, in ai.CompatibilityInput) (dto.CompatibilityAnalysis, error)
}

// AnalyzerFunc adapts a function to Analyzer.
type AnalyzerFunc func(ctx context.Context, in ai.CompatibilityInput) (dto.CompatibilityAnalysis, error)

// Analyze calls f.
func (f AnalyzerFunc) Analyze(ctx context.Context, in ai.CompatibilityInput) (dto.CompatibilityAnalysis, error) {
	return f(ctx, in)
}

// PlanResolver returns the user's effective plan (premium.Service).
type PlanResolver interface {
	PlanTier(ctx context.Context, userID uuid.UUID) (domain.PlanTier, error)
}

// Caller identifies who is asking.
type Caller struct {
	UserID   uuid.UUID
	IsAdmin  bool
	ClientIP string
}

// Result is the outcome of Check. Quota is also set with ErrQuotaExceeded and
// ErrIPRateLimited; RetryAt is set with ErrIPRateLimited.
type Result struct {
	Analysis dto.CompatibilityAnalysis
	Quota    dto.CompatibilityQuota
	RetryAt  time.Time
}

// Service enforces the limits around the model call.
type Service struct {
	repo     *repository.CompatibilityCheckRepository
	plans    PlanResolver
	analyzer Analyzer
	ipKey    []byte
	now      func() time.Time
}

// NewService wires the use case. secret keys the IP hash.
func NewService(repo *repository.CompatibilityCheckRepository, plans PlanResolver, analyzer Analyzer, secret string) *Service {
	return &Service{
		repo:     repo,
		plans:    plans,
		analyzer: analyzer,
		ipKey:    []byte("compatibility-ip:" + secret),
		now:      time.Now,
	}
}

// SetClockForTest replaces the clock.
func (s *Service) SetClockForTest(now func() time.Time) { s.now = now }

// Quota returns the caller's current quota.
func (s *Service) Quota(ctx context.Context, caller Caller) (dto.CompatibilityQuota, error) {
	tier, lim, err := s.limits(ctx, caller)
	if err != nil {
		return dto.CompatibilityQuota{}, err
	}
	return s.snapshot(ctx, caller.UserID, tier, lim)
}

// Check reserves a slot, calls the model and spends the slot when the model
// answers, whether or not the input turned out to be cosmetics.
func (s *Service) Check(ctx context.Context, caller Caller, in ai.CompatibilityInput) (Result, error) {
	var res Result
	tier, lim, err := s.limits(ctx, caller)
	if err != nil {
		return res, err
	}
	row := &domain.CompatibilityCheck{
		ID:        uuid.New(),
		UserID:    caller.UserID,
		CreatedAt: s.now().UTC(),
	}
	// Admins are exempt from the IP cap, and their checks must not use up the
	// cap of other people on the same address.
	if !caller.IsAdmin {
		row.IPHash = s.hashIP(caller.ClientIP)
	}

	retryAt, err := s.repo.Reserve(ctx, row, lim)
	if err != nil {
		var blocked error
		switch {
		case errors.Is(err, repository.ErrCompatibilityQuota):
			blocked = ErrQuotaExceeded
		case errors.Is(err, repository.ErrCompatibilityIPLimit):
			blocked = ErrIPRateLimited
			res.RetryAt = retryAt
		default:
			return res, err
		}
		if res.Quota, err = s.snapshot(ctx, caller.UserID, tier, lim); err != nil {
			return res, err
		}
		return res, blocked
	}

	// The reservation must be settled even if the request context ends.
	settle := context.WithoutCancel(ctx)
	callCtx, cancel := context.WithTimeout(ctx, analyzeBudget)
	defer cancel()
	res.Analysis, err = s.analyzer.Analyze(callCtx, in)
	if err != nil {
		s.release(settle, row.ID)
		return res, fmt.Errorf("%w: %w", ErrAnalysis, err)
	}
	if err := s.repo.Complete(settle, row.ID, res.Analysis.IsValidCosmetics, res.Analysis.Verdict); err != nil {
		s.release(settle, row.ID)
		return res, fmt.Errorf("record compatibility check: %w", err)
	}
	res.Quota, err = s.snapshot(settle, caller.UserID, tier, lim)
	return res, err
}

func (s *Service) release(ctx context.Context, id uuid.UUID) {
	if err := s.repo.Fail(ctx, id); err != nil {
		slog.Error("compatibility: release reservation failed", "check_id", id.String(), "error", err)
	}
}

func (s *Service) limits(ctx context.Context, caller Caller) (string, repository.CompatibilityLimits, error) {
	lim := repository.CompatibilityLimits{
		UserLimit:  freeLimit,
		UserWindow: planWindow,
		IPLimit:    ipLimit,
		IPWindow:   ipWindow,
		PendingTTL: pendingTTL,
	}
	if caller.IsAdmin {
		lim.UserLimit, lim.UserWindow, lim.IPLimit = adminLimit, adminWindow, 0
		return "admin", lim, nil
	}
	plan, err := s.plans.PlanTier(ctx, caller.UserID)
	if err != nil {
		return "", lim, fmt.Errorf("resolve plan: %w", err)
	}
	if plan.IsPaidPlan() {
		lim.UserLimit = premiumLimit
		return "premium", lim, nil
	}
	return "free", lim, nil
}

func (s *Service) snapshot(ctx context.Context, userID uuid.UUID, tier string, lim repository.CompatibilityLimits) (dto.CompatibilityQuota, error) {
	used, err := s.repo.UsageTimes(ctx, userID, lim, s.now())
	if err != nil {
		return dto.CompatibilityQuota{}, err
	}
	q := dto.CompatibilityQuota{
		Tier:        tier,
		Limit:       lim.UserLimit,
		Used:        len(used),
		Remaining:   max(lim.UserLimit-len(used), 0),
		WindowHours: int(lim.UserWindow / time.Hour),
	}
	if q.Remaining == 0 {
		// Normally the oldest record. After a downgrade more than Limit can
		// sit in the window, and all the extra ones must age out too.
		next := FormatTime(used[len(used)-lim.UserLimit].Add(lim.UserWindow))
		q.NextAvailableAt = &next
	}
	return q, nil
}

// FormatTime renders RFC3339 in UTC, rounded up so a client that waits until
// then is not a fraction of a second early.
func FormatTime(t time.Time) string {
	up := t.UTC().Truncate(time.Second)
	if up.Before(t) {
		up = up.Add(time.Second)
	}
	return up.Format(time.RFC3339)
}

// hashIP keys the IP cap without storing the address. IPv6 clients are grouped
// by /64, which is what one subscriber normally controls.
func (s *Service) hashIP(raw string) string {
	ip := raw
	if parsed := net.ParseIP(raw); parsed != nil {
		if parsed.To4() == nil {
			parsed = parsed.Mask(net.CIDRMask(64, 128))
		}
		ip = parsed.String()
	}
	mac := hmac.New(sha256.New, s.ipKey)
	mac.Write([]byte(ip))
	return hex.EncodeToString(mac.Sum(nil))
}
