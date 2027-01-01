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
	less := func(a, b domain.User) bool {
		tierA, atA := candidateSortKey(a, today, sentFor)
		tierB, atB := candidateSortKey(b, today, sentFor)
		if tierA != tierB {
			return tierA < tierB
		}
		return atA.After(atB)
	}
	sort.SliceStable(users, func(i, j int) bool {
		return less(users[i], users[j])
	})
	return users
}

func candidateSortKey(u domain.User, today time.Time, sentFor func(uuid.UUID) map[int]bool) (tier int, signupAt time.Time) {
	tier = 99
	signupAt = u.CreatedAt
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
	return tier, signupAt
}
