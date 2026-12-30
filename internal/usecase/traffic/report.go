package traffic

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	rules "github.com/dadiary/backend/internal/traffic"
)

const (
	topLandingPages    = 10
	topIngredientPairs = 10
)

// Stats reports the last days Vietnam days, today included. days must be at
// least 1.
func (s *Service) Stats(ctx context.Context, days int) (dto.AdminTrafficStats, error) {
	today := s.today()
	return s.stats(ctx, today.AddDate(0, 0, 1-days), today)
}

// DayStats reports one Vietnam civil day, given as returned by streaktime.DateOf.
func (s *Service) DayStats(ctx context.Context, day time.Time) (dto.AdminTrafficStats, error) {
	return s.stats(ctx, day, day)
}

func (s *Service) stats(ctx context.Context, from, to time.Time) (dto.AdminTrafficStats, error) {
	agg, err := s.repo.Aggregates(ctx, from, to, vietnamMidnight(from), vietnamMidnight(to.AddDate(0, 0, 1)))
	if err != nil {
		return dto.AdminTrafficStats{}, err
	}
	out := summarize(agg)
	out.Days = int(to.Sub(from).Hours()/24) + 1
	out.From = from.Format(time.DateOnly)
	out.To = to.Format(time.DateOnly)
	out.Timezone = "Asia/Ho_Chi_Minh"
	out.AsOf = s.now().UTC()
	return out, nil
}

func vietnamMidnight(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, streaktime.Location)
}

func summarize(agg repository.TrafficAggregates) dto.AdminTrafficStats {
	var out dto.AdminTrafficStats

	// Every group is listed, zeros included, in a fixed order.
	groups := []string{
		rules.SourceGoogle, rules.SourceOtherSearch, rules.SourceSocial,
		rules.SourceDirect, rules.SourceOther, rules.SourceUnknown, rules.SourceAndroid,
	}
	out.BySource = make([]dto.AdminTrafficSource, len(groups))
	bySource := make(map[string]*dto.AdminTrafficSource, len(groups))
	for i, group := range groups {
		out.BySource[i].SourceGroup = group
		bySource[group] = &out.BySource[i]
	}
	source := func(group string) *dto.AdminTrafficSource {
		if s, ok := bySource[group]; ok {
			return s
		}
		return bySource[rules.SourceOther]
	}

	pages := map[string]*dto.AdminTrafficPage{}
	page := func(path string) *dto.AdminTrafficPage {
		if pages[path] == nil {
			pages[path] = &dto.AdminTrafficPage{LandingPath: path}
		}
		return pages[path]
	}

	for _, e := range agg.Events {
		switch e.Event {
		case rules.EventVisit:
			out.Totals.Visits += e.Hits
			source(e.SourceGroup).Visits += e.Hits
		case rules.EventGuideView:
			out.Totals.GuideViews += e.Hits
		case rules.EventToolUse:
			if e.Tier == rules.TierAI {
				out.Totals.ToolUsesAI += e.Hits
			} else {
				out.Totals.ToolUsesFree += e.Hits
			}
		case rules.EventSignupCTAClick:
			out.Totals.SignupCTAClicks += e.Hits
		case rules.EventHandoffCreated:
			out.Totals.HandoffsCreated += e.Hits
		case rules.EventHandoffCompleted:
			out.Totals.HandoffsCompleted += e.Hits
		}
	}
	for _, v := range agg.Visits {
		if v.LandingPath != "" {
			page(v.LandingPath).Visits += v.Hits
		}
	}
	for _, s := range agg.Signups {
		out.Totals.Signups += s.Signups
		source(s.SourceGroup).Signups += s.Signups
		if s.LandingPath != "" {
			page(s.LandingPath).Signups += s.Signups
		}
	}

	out.TopLandingPages = make([]dto.AdminTrafficPage, 0, len(pages))
	for _, p := range pages {
		out.TopLandingPages = append(out.TopLandingPages, *p)
	}
	slices.SortFunc(out.TopLandingPages, func(a, b dto.AdminTrafficPage) int {
		return cmp.Or(
			cmp.Compare(b.Visits, a.Visits),
			cmp.Compare(b.Signups, a.Signups),
			cmp.Compare(a.LandingPath, b.LandingPath),
		)
	})
	out.TopLandingPages = out.TopLandingPages[:min(len(out.TopLandingPages), topLandingPages)]

	pairs := map[string]*dto.AdminTrafficPair{}
	for _, row := range agg.Pairs {
		p := pairs[row.IngredientPair]
		if p == nil {
			a, b, _ := strings.Cut(row.IngredientPair, "+")
			p = &dto.AdminTrafficPair{IngredientA: a, IngredientB: b}
			pairs[row.IngredientPair] = p
		}
		if row.Tier == rules.TierAI {
			p.AI += row.Hits
		} else {
			p.Free += row.Hits
		}
		p.Total += row.Hits
	}
	out.TopIngredientPairs = make([]dto.AdminTrafficPair, 0, len(pairs))
	for _, p := range pairs {
		out.TopIngredientPairs = append(out.TopIngredientPairs, *p)
	}
	slices.SortFunc(out.TopIngredientPairs, func(a, b dto.AdminTrafficPair) int {
		return cmp.Or(
			cmp.Compare(b.Total, a.Total),
			cmp.Compare(a.IngredientA, b.IngredientA),
			cmp.Compare(a.IngredientB, b.IngredientB),
		)
	})
	out.TopIngredientPairs = out.TopIngredientPairs[:min(len(out.TopIngredientPairs), topIngredientPairs)]
	return out
}
