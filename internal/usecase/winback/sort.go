package winback

import (
	"sort"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

// sortCandidatesByUrgency orders users so day-7 steps go first, then day-3, then day-1.
// Newest signup wins within the same step tier. Users with no due step sort last.
func sortCandidatesByUrgency(users []domain.User, today time.Time, sentFor func(uuid.UUID) map[int]bool) []domain.User {
	if len(users) < 2 {
		return users
	}
	today = streaktime.DateOf(today)
	type rank struct {
		tier int
		at   time.Time
	}
	ranks := make([]rank, len(users))
	for i := range users {
		u := users[i]
		tier := 99
		signup := streaktime.DateOf(u.CreatedAt)
		days := int(today.Sub(signup).Hours() / 24)
		sent := sentFor(u.ID)
		if step, ok := SelectNextStep(days, sent); ok {
			switch step {
			case StepD7:
				tier = 0
			case StepD3:
				tier = 1
			case StepD1:
				tier = 2
			}
		}
		ranks[i] = rank{tier: tier, at: u.CreatedAt}
	}
	sort.SliceStable(users, func(i, j int) bool {
		if ranks[i].tier != ranks[j].tier {
			return ranks[i].tier < ranks[j].tier
		}
		return ranks[i].at.After(ranks[j].at)
	})
	return users
}