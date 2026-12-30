// Package retention reports how many accounts come back after signup, by
// Vietnam civil day.
package retention

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/dadiary/backend/internal/config"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/dadiary/backend/internal/testaccount"
	rules "github.com/dadiary/backend/internal/traffic"
	"github.com/google/uuid"
)

// Bounds of the weekly_cohorts list, in calendar weeks including this one.
const (
	DefaultWeeks = 12
	MaxWeeks     = 52
)

// days are the retention windows. Every windows list follows this order.
var days = []int{1, 7, 14, 30}

var sourceGroups = []string{
	rules.SourceGoogle, rules.SourceOtherSearch, rules.SourceSocial,
	rules.SourceDirect, rules.SourceOther, rules.SourceUnknown, rules.SourceAndroid,
}

var notes = dto.AdminRetentionNotes{
	Exact:      "returned / rate_pct: active on the Vietnam day exactly N days after the signup day.",
	Within:     "returned_within / within_rate_pct: active on at least one Vietnam day from 1 to N days after the signup day.",
	Activity:   "Active: skin check, ticked care step, sign-in or session refresh, or another stored action by the account holder. An account counts for day N once that day has ended.",
	Exclusions: "Deleted accounts, test addresses, and the admin and skin-review email lists. AI companions have no account.",
}

// Service computes the retention report. It only reads.
type Service struct {
	repo *repository.RetentionRepository
	cfg  *config.Config
	now  func() time.Time
}

// NewService wires dependencies. cfg supplies the staff email lists.
func NewService(repo *repository.RetentionRepository, cfg *config.Config) *Service {
	return &Service{repo: repo, cfg: cfg, now: time.Now}
}

// SetClockForTest replaces the clock.
func (s *Service) SetClockForTest(now func() time.Time) { s.now = now }

type account struct {
	signup time.Time // Vietnam civil day as UTC midnight
	source string
	// active[n] is true when the account was active n days after signup.
	active map[int]bool
}

// Report covers every account. weeks limits only the weekly_cohorts list and
// must be between 1 and MaxWeeks.
func (s *Service) Report(ctx context.Context, weeks int) (dto.AdminRetentionStats, error) {
	var zero dto.AdminRetentionStats
	rows, err := s.repo.Accounts(ctx)
	if err != nil {
		return zero, err
	}
	activity, err := s.repo.ActivityDays(ctx)
	if err != nil {
		return zero, err
	}

	now := s.now()
	today := streaktime.DateOf(now)
	out := dto.AdminRetentionStats{
		Timezone: "Asia/Ho_Chi_Minh",
		AsOf:     now.UTC(),
		Today:    today.Format(time.DateOnly),
		Days:     slices.Clone(days),
		Notes:    notes,
	}

	byID := make(map[uuid.UUID]*account, len(rows))
	all := make([]*account, 0, len(rows))
	for _, row := range rows {
		switch {
		case s.cfg != nil && s.cfg.CanSkinReviewEmail(row.Email):
			out.Accounts.ExcludedStaff++
		case testaccount.IsTestAccount(row.Email):
			out.Accounts.ExcludedTest++
		default:
			a := &account{signup: streaktime.DateOf(row.CreatedAt), source: row.SourceGroup, active: map[int]bool{}}
			byID[row.ID] = a
			all = append(all, a)
		}
	}
	out.Accounts.Included = len(all)

	for _, row := range activity {
		a := byID[row.UserID]
		if a == nil {
			continue
		}
		day, err := time.Parse(time.DateOnly, row.Day)
		if err != nil {
			continue
		}
		if offset := int(day.Sub(a.signup).Hours() / 24); offset >= 1 {
			a.active[offset] = true
		}
	}

	out.Overall = windows(all, today)

	bySource := map[string][]*account{}
	for _, a := range all {
		group := a.source
		if !slices.Contains(sourceGroups, group) {
			group = rules.SourceOther
		}
		bySource[group] = append(bySource[group], a)
	}
	for _, group := range sourceGroups {
		out.BySource = append(out.BySource, dto.AdminRetentionSource{
			SourceGroup: group,
			Accounts:    len(bySource[group]),
			Windows:     windows(bySource[group], today),
		})
	}

	byWeek := map[time.Time][]*account{}
	for _, a := range all {
		byWeek[monday(a.signup)] = append(byWeek[monday(a.signup)], a)
	}
	out.WeeklyCohorts = []dto.AdminRetentionCohort{}
	for i := range weeks {
		start := monday(today).AddDate(0, 0, -7*i)
		if len(byWeek[start]) == 0 {
			continue
		}
		out.WeeklyCohorts = append(out.WeeklyCohorts, dto.AdminRetentionCohort{
			WeekStart: start.Format(time.DateOnly),
			WeekEnd:   start.AddDate(0, 0, 6).Format(time.DateOnly),
			Accounts:  len(byWeek[start]),
			Windows:   windows(byWeek[start], today),
		})
	}
	return out, nil
}

func windows(accounts []*account, today time.Time) []dto.AdminRetentionWindow {
	out := make([]dto.AdminRetentionWindow, len(days))
	for i, n := range days {
		w := dto.AdminRetentionWindow{Day: n}
		for _, a := range accounts {
			// Day n must be over: today's partial day would understate it.
			if !a.signup.AddDate(0, 0, n).Before(today) {
				continue
			}
			w.Eligible++
			if a.active[n] {
				w.Returned++
			}
			for offset := range a.active {
				if offset <= n {
					w.ReturnedWithin++
					break
				}
			}
		}
		w.RatePct = percent(w.Returned, w.Eligible)
		w.WithinRatePct = percent(w.ReturnedWithin, w.Eligible)
		w.Complete = len(accounts) > 0 && w.Eligible == len(accounts)
		out[i] = w
	}
	return out
}

func percent(part, whole int) *float64 {
	if whole == 0 {
		return nil
	}
	v := math.Round(float64(part)*1000/float64(whole)) / 10
	return &v
}

// monday is the Monday of the week holding the civil day.
func monday(day time.Time) time.Time {
	return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
}
