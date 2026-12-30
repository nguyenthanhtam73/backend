// Package traffic records first-touch signup attribution and anonymous daily
// traffic counters.
package traffic

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	rules "github.com/dadiary/backend/internal/traffic"
	"github.com/google/uuid"
)

// writeBudget bounds the best-effort writes that run inside another request.
const writeBudget = 2 * time.Second

// ValidationError is a client-input rejection. The message is safe to return.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// Service records traffic.
type Service struct {
	repo *repository.TrafficRepository
	now  func() time.Time
}

// NewService wires dependencies.
func NewService(repo *repository.TrafficRepository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// SetClockForTest replaces the clock.
func (s *Service) SetClockForTest(now func() time.Time) { s.now = now }

// Record validates one client event and adds it to today's counter.
func (s *Service) Record(ctx context.Context, req dto.TrafficEventRequest) error {
	row := domain.TrafficDailyCount{Day: s.today(), Event: strings.TrimSpace(req.Event)}
	row.SourceGroup, _ = rules.Classify(req.Referrer)

	landing, hasLanding := rules.NormalizePath(req.LandingPath)
	row.LandingPath = landing.Value
	var page rules.Path

	switch row.Event {
	case rules.EventVisit:
		if !hasLanding {
			return &ValidationError{"landing_path must be a site path"}
		}
	case rules.EventGuideView:
		var ok bool
		page, ok = rules.NormalizePath(req.Path)
		if !ok || !rules.IsGuidePath(page.Value) {
			return &ValidationError{"path must be a guide page"}
		}
	case rules.EventToolUse:
		pair, ok := rules.IngredientPair(req.IngredientA, req.IngredientB)
		if !ok {
			return &ValidationError{"unknown ingredient id"}
		}
		row.IngredientPair, row.Tier = pair, rules.TierFree
	case rules.EventSignupCTAClick:
		page, _ = rules.NormalizePath(req.Path)
	default:
		return &ValidationError{"unknown event"}
	}
	row.PagePath = page.Value
	return s.repo.Increment(ctx, row, landing.Slug, page.Slug)
}

// RecordSignup stores the first touch of a new account. It is best effort:
// absent or unusable values are skipped and a failed write is only logged.
func (s *Service) RecordSignup(ctx context.Context, userID uuid.UUID, attr *dto.RegisterAttribution) {
	if s == nil || attr == nil || userID == uuid.Nil {
		return
	}
	// Clients that only send utm values have no first touch to record. Calling
	// them "direct" would be wrong. A path that cannot be stored (too long, or
	// "//x") still comes from a client that records first touch.
	landing, _ := rules.NormalizePath(attr.LandingPath)
	if !strings.HasPrefix(strings.TrimSpace(attr.LandingPath), "/") && strings.TrimSpace(attr.Referrer) == "" {
		return
	}
	group, domainName := rules.Classify(attr.Referrer)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeBudget)
	defer cancel()
	err := s.repo.CreateSignupAttribution(ctx, &domain.SignupAttribution{
		UserID:         userID,
		SourceGroup:    group,
		ReferrerDomain: domainName,
		LandingPath:    landing.Value,
		CreatedAt:      s.now().UTC(),
	})
	if err != nil {
		slog.Warn("signup_attribution_insert_failed", "err", err)
	}
}

// RecordAIToolUse counts one AI compatibility check under the account's first
// touch, with the ingredient pair when the result names one. The counter does
// not keep the account id. Best effort.
func (s *Service) RecordAIToolUse(ctx context.Context, userID uuid.UUID, actives dto.CompatibilityActives) {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeBudget)
	defer cancel()
	row := domain.TrafficDailyCount{
		Day:            s.today(),
		Event:          rules.EventToolUse,
		SourceGroup:    rules.SourceUnknown,
		IngredientPair: rules.DetectedPair(actives.Item1, actives.Item2),
		Tier:           rules.TierAI,
	}
	first, err := s.repo.SignupAttribution(ctx, userID)
	if err != nil {
		slog.Warn("signup_attribution_read_failed", "err", err)
	} else if first != nil {
		row.SourceGroup, row.LandingPath = first.SourceGroup, first.LandingPath
	}
	// The stored path was canonical at signup, so it is already bounded.
	if err := s.repo.Increment(ctx, row, false, false); err != nil {
		slog.Warn("traffic_ai_tool_use_failed", "err", err)
	}
}

// RecordHandoff counts one browser handoff, created or completed. Best effort.
func (s *Service) RecordHandoff(ctx context.Context, completed bool) {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeBudget)
	defer cancel()
	row := domain.TrafficDailyCount{Day: s.today(), Event: rules.EventHandoffCreated, SourceGroup: rules.SourceUnknown}
	if completed {
		row.Event = rules.EventHandoffCompleted
	}
	if err := s.repo.Increment(ctx, row, false, false); err != nil {
		slog.Warn("traffic_handoff_failed", "err", err)
	}
}

func (s *Service) today() time.Time {
	return streaktime.DateOf(s.now())
}
