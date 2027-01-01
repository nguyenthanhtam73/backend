package adminstats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/dadiary/backend/internal/testaccount"
)

var (
	// ErrInvalidFunnelDays means days is not 14 or 30.
	ErrInvalidFunnelDays = errors.New("invalid funnel days")
)

var funnelSourceOrder = []string{sourceFacebook, sourceTikTok, sourceThreads, sourceOther, sourceNone}

var funnelStepDefs = []struct {
	key     string
	labelVI string
}{
	{key: "signed_up", labelVI: "Đăng ký"},
	{key: "onboarding_complete", labelVI: "Xong phần giới thiệu"},
	{key: "first_checkin", labelVI: "Check-in lần 1"},
	{key: "second_checkin", labelVI: "Check-in lần 2"},
}

type funnelCounters struct {
	signedUp            int
	onboardingComplete  int
	firstCheckin        int
	secondCheckin       int
	onboardingSkipped   int
	maturedForSecond    int
}

// NewUserFunnel counts the new-user funnel for the last days (14 or 30).
func (s *Service) NewUserFunnel(ctx context.Context, days int) (dto.AdminNewUserFunnelResponse, error) {
	var zero dto.AdminNewUserFunnelResponse
	if s == nil || s.users == nil {
		return zero, ErrUnavailable
	}
	if days != 14 && days != 30 {
		return zero, ErrInvalidFunnelDays
	}
	now := s.now()
	today := streaktime.DateOf(now)
	since := now.Add(-time.Duration(days) * 24 * time.Hour)
	maturedCutoff := today.AddDate(0, 0, -2)

	rows, err := s.users.ListNewUserFunnelRows(ctx, since.UTC())
	if err != nil {
		return zero, fmt.Errorf("list funnel rows: %w", err)
	}

	out := dto.AdminNewUserFunnelResponse{
		Days:     days,
		Timezone: streaktime.Location.String(),
		AsOf:     now.UTC(),
	}
	overall := funnelCounters{}
	bySource := map[string]*funnelCounters{}
	for _, src := range funnelSourceOrder {
		bySource[src] = &funnelCounters{}
	}

	for _, row := range rows {
		switch {
		case s.cfg != nil && s.cfg.CanSkinReviewEmail(row.Email):
			out.Excluded.Staff++
			continue
		case testaccount.IsTestAccount(row.Email):
			out.Excluded.Test++
			continue
		}
		src := classifyRegistrationSource(row.UTMSource, row.FBCLID, row.TTCLID)
		buckets := []*funnelCounters{&overall, bySource[src]}
		onboardingDone := hasOnboardingSnapshot(row.OnboardingSnapshot)
		first := row.DistinctCheckDays >= 1
		second := row.DistinctCheckDays >= 2
		matured := !streaktime.DateOf(row.CreatedAt).After(maturedCutoff)

		for _, b := range buckets {
			b.signedUp++
			if onboardingDone {
				b.onboardingComplete++
			}
			if first {
				b.firstCheckin++
			}
			if second {
				b.secondCheckin++
			}
			if row.OnboardingSkipped {
				b.onboardingSkipped++
			}
			if matured {
				b.maturedForSecond++
			}
		}
	}

	out.Cohort = overall.signedUp
	out.OnboardingSkipped = overall.onboardingSkipped
	out.MaturedForSecond = overall.maturedForSecond
	out.Steps = buildFunnelSteps(overall)
	out.BySource = make([]dto.AdminNewUserFunnelBySource, 0, len(funnelSourceOrder))
	for _, src := range funnelSourceOrder {
		c := bySource[src]
		if c.signedUp == 0 {
			continue
		}
		out.BySource = append(out.BySource, dto.AdminNewUserFunnelBySource{
			Source: src,
			Steps:  buildFunnelSteps(*c),
		})
	}
	sort.Slice(out.BySource, func(i, j int) bool {
		return sourceOrderIndex(out.BySource[i].Source) < sourceOrderIndex(out.BySource[j].Source)
	})
	return out, nil
}

func sourceOrderIndex(src string) int {
	for i, s := range funnelSourceOrder {
		if s == src {
			return i
		}
	}
	return len(funnelSourceOrder)
}

// hasOnboardingSnapshot is true when onboarding_snapshot holds a non-empty JSON object or array payload.
func hasOnboardingSnapshot(raw json.RawMessage) bool {
	s := strings.ReplaceAll(strings.TrimSpace(string(raw)), " ", "")
	return s != "" && s != "null" && s != "{}" && s != "[]"
}

func buildFunnelSteps(c funnelCounters) []dto.AdminNewUserFunnelStep {
	counts := []int{c.signedUp, c.onboardingComplete, c.firstCheckin, c.secondCheckin}
	steps := make([]dto.AdminNewUserFunnelStep, len(funnelStepDefs))
	var prev int
	for i, def := range funnelStepDefs {
		steps[i] = dto.AdminNewUserFunnelStep{Key: def.key, LabelVI: def.labelVI, Count: counts[i]}
		if i > 0 && prev > 0 {
			pct := roundPct(float64(counts[i]) / float64(prev) * 100)
			steps[i].PctFromPrevious = &pct
		}
		prev = counts[i]
	}
	return steps
}

func roundPct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*10) / 10
}

// SetClockForTest replaces the clock used for as-of and matured cohort.
func (s *Service) SetClockForTest(now func() time.Time) {
	if s != nil && now != nil {
		s.now = now
	}
}

// SetConfigForTest wires staff lists after NewService.
func (s *Service) SetConfigForTest(cfg *config.Config) {
	if s != nil {
		s.cfg = cfg
	}
}