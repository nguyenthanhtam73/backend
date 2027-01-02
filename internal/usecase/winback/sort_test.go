package winback

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

func TestSortCandidatesByUrgency_FullOrderSixUsers(t *testing.T) {
	now := vnAt(2026, 10, 8, 19, 45)
	today := now
	// Day 8 VN → D7 for signup Oct 1, D3 for Oct 5, D1 for Oct 7.
	type spec struct {
		email  string
		signup time.Time
		tier   int
	}
	specs := []spec{
		{"d7a@users.fixture.net", vnAt(2026, 10, 1, 18, 0), 0},
		{"d7b@users.fixture.net", vnAt(2026, 10, 1, 10, 0), 0},
		{"d3a@users.fixture.net", vnAt(2026, 10, 5, 16, 0), 1},
		{"d3b@users.fixture.net", vnAt(2026, 10, 5, 9, 0), 1},
		{"d1a@users.fixture.net", vnAt(2026, 10, 7, 14, 0), 2},
		{"d1b@users.fixture.net", vnAt(2026, 10, 7, 8, 0), 2},
	}
	wantOrder := []string{
		"d1a@users.fixture.net",
		"d1b@users.fixture.net",
		"d3a@users.fixture.net",
		"d3b@users.fixture.net",
		"d7a@users.fixture.net",
		"d7b@users.fixture.net",
	}

	users := make([]domain.User, len(specs))
	for i, sp := range specs {
		users[i] = domain.User{
			ID:        uuid.New(),
			Email:     sp.email,
			CreatedAt: sp.signup,
			IsActive:  true,
		}
	}

	shuffleUsers(users, 42)
	sentFor := func(uuid.UUID) map[int]bool { return nil }
	got := sortCandidatesByUrgency(users, today, sentFor)
	if len(got) != len(wantOrder) {
		t.Fatalf("len=%d", len(got))
	}
	for i, w := range wantOrder {
		if got[i].Email != w {
			t.Fatalf("i=%d got %q want %q full=%v", i, got[i].Email, w, emailsOf(got))
		}
	}

	svc, userRepo, _, _, mailer := setupWinback(t, now)
	svc.Configure(true, 4, 20, "https://dadiary.vn", nil)
	for _, sp := range specs {
		createUser(t, userRepo, sp.email, sp.signup)
	}
	res, err := svc.DeliverWinbackEmails(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.EmailSent != 4 || len(mailer.sent) != 4 {
		t.Fatalf("cap 4 on 6: %+v mails=%d", res, len(mailer.sent))
	}
	wantSent := []string{
		"d1a@users.fixture.net",
		"d1b@users.fixture.net",
		"d3a@users.fixture.net",
		"d3b@users.fixture.net",
	}
	for i, w := range wantSent {
		if mailer.sent[i].To != w {
			t.Fatalf("send i=%d got %q want %q", i, mailer.sent[i].To, w)
		}
	}
}

func TestSortCandidatesByUrgency_PropertyShuffle(t *testing.T) {
	now := vnAt(2026, 10, 8, 19, 45)
	specs := []struct {
		signup time.Time
		tier   int
	}{
		{vnAt(2026, 10, 7, 10, 0), 0},
		{vnAt(2026, 10, 7, 6, 0), 0},
		{vnAt(2026, 10, 5, 11, 0), 1},
		{vnAt(2026, 10, 5, 7, 0), 1},
		{vnAt(2026, 10, 1, 12, 0), 2},
		{vnAt(2026, 10, 1, 8, 0), 2},
	}
	base := make([]domain.User, len(specs))
	for i, sp := range specs {
		base[i] = domain.User{
			ID:        uuid.New(),
			Email:     fmt.Sprintf("u%d@users.fixture.net", i),
			CreatedAt: sp.signup,
		}
	}
	sentFor := func(uuid.UUID) map[int]bool { return nil }
	rng := rand.New(rand.NewSource(7))
	for trial := 0; trial < 200; trial++ {
		users := append([]domain.User(nil), base...)
		shuffleUsers(users, rng.Int())
		got := sortCandidatesByUrgency(users, now, sentFor)
		if !sortOrderValid(got, now, sentFor) {
			t.Fatalf("trial %d invalid order: %v", trial, emailsOf(got))
		}
	}
}

func sortOrderValid(users []domain.User, today time.Time, sentFor func(uuid.UUID) map[int]bool) bool {
	for i := 1; i < len(users); i++ {
		ti, ai := candidateSortKey(users[i-1], today, sentFor)
		tj, aj := candidateSortKey(users[i], today, sentFor)
		if ti > tj {
			return false
		}
		if ti == tj && ai.Before(aj) {
			return false
		}
	}
	return true
}

func shuffleUsers(users []domain.User, seed int) {
	rng := rand.New(rand.NewSource(int64(seed)))
	rng.Shuffle(len(users), func(i, j int) {
		users[i], users[j] = users[j], users[i]
	})
}

func emailsOf(users []domain.User) []string {
	out := make([]string, len(users))
	for i := range users {
		out[i] = users[i].Email
	}
	return out
}
