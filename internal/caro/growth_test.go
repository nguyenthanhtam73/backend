package caro

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

func (r *rig) status(user uuid.UUID) StatusView {
	r.t.Helper()
	got, err := r.m.Status(context.Background(), user)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func (r *rig) win(user uuid.UUID) MatchView {
	r.t.Helper()
	view := r.winNow(user, r.startBot(user, domain.AICompanionCam, 0))
	r.clock.advance(time.Second)
	return view
}

func (r *rig) badge(user uuid.UUID) domain.CaroBadge {
	r.hall.mu.Lock()
	defer r.hall.mu.Unlock()
	return r.hall.badges[user]
}

func TestWinUnlocksTheDailyQuest(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	user := r.user(0)
	if q := r.status(user).DailyQuest; q.DayVN != "2026-12-27" || q.Completed || q.CanClaim || q.RewardXu != 10 || q.TargetWins != 1 {
		t.Fatalf("%+v", q)
	}
	_, err := r.m.ClaimDailyQuest(ctx, user)
	r.refusal(err, domain.CaroCodeQuestNotReady)

	r.hall.take(user)
	first := r.win(user)
	if !first.Result.DailyQuestReady || !r.get(user, first.MatchID).Result.DailyQuestReady {
		t.Fatalf("%+v", first.Result)
	}
	var ended bool
	for _, f := range r.hall.take(user) {
		if f.Match != nil && f.Match.Result != nil {
			ended = strings.Contains(f.raw, `"daily_quest_ready":true`)
		}
	}
	if !ended {
		t.Fatal("caro_match_end has no daily_quest_ready")
	}
	second := r.win(user)
	raw, err := json.Marshal(second.Result)
	if err != nil || strings.Contains(string(raw), "daily_quest_ready") {
		t.Fatalf("%s %v", raw, err)
	}

	got, err := r.m.ClaimDailyQuest(ctx, user)
	if err != nil || !got.Claimed || got.RewardXu != 10 || got.BalanceXu != 10 || !got.DailyQuest.Claimed {
		t.Fatalf("%+v %v", got, err)
	}
	_, err = r.m.ClaimDailyQuest(ctx, user)
	r.refusal(err, domain.CaroCodeQuestClaimed)
	if q := r.status(user).DailyQuest; !q.Claimed || q.CanClaim || q.WinsToday != 2 || q.ClaimedAt == nil {
		t.Fatalf("%+v", q)
	}
	if r.get(user, first.MatchID).Result.DailyQuestReady {
		t.Fatal("a claimed quest still reads as ready")
	}
}

func TestStatusShowsTheWeekAndTheLobbyGetsBadges(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	user := r.user(0)
	monday := time.Date(2026, 12, 28, 0, 0, 0, 0, streaktime.Location)

	week := r.status(user).Weekly
	if week.WeekKey != "2026-12-21" || !week.ResetsAt.Equal(monday) || week.Rank != 0 || week.Wins != 0 || week.Badge != "" {
		t.Fatalf("%+v", week)
	}

	r.win(user)
	if got := r.badge(user); got != (domain.CaroBadge{WeeklyRank: 1}) || !r.hall.badgesUntil.Equal(monday) {
		t.Fatalf("after one win %+v until %v", got, r.hall.badgesUntil)
	}
	r.win(user)
	r.win(user)
	if got := r.badge(user); got != (domain.CaroBadge{WeeklyRank: 1, WinStreak: 3}) {
		t.Fatalf("after three wins %+v", got)
	}
	week = r.status(user).Weekly
	if week.Wins != 3 || week.CurrentStreak != 3 || week.BestStreak != 3 || week.Rank != 1 || week.Badge != "top1" {
		t.Fatalf("%+v", week)
	}

	// Leaving the lobby mid-match is a loss like any other.
	r.startBot(user, domain.AICompanionCam, 0)
	r.m.Leave(user)
	if got := r.badge(user); got != (domain.CaroBadge{WeeklyRank: 1}) {
		t.Fatalf("after leaving %+v", got)
	}
	week = r.status(user).Weekly
	if week.Wins != 3 || week.CurrentStreak != 0 || week.BestStreak != 3 {
		t.Fatalf("%+v", week)
	}

	// Two timeouts in a row forfeit and reset the streak too.
	r.win(user)
	r.force(domain.AICompanionCam, TierTapSu)
	view := r.startBot(user, domain.AICompanionCam, 0)
	r.clock.advance(2 * domain.CaroTurnTime)
	if got := r.get(user, view.MatchID); got.EndReason != domain.CaroEndTimeout {
		t.Fatalf("%+v", got)
	}
	if week = r.status(user).Weekly; week.CurrentStreak != 0 || week.Wins != 4 {
		t.Fatalf("%+v", week)
	}

	// A void changes nothing, and a restart reloads the badges from the store.
	r.startBot(user, domain.AICompanionCam, 0)
	r.m.Shutdown()
	if again := r.status(user).Weekly; again != week {
		t.Fatalf("void changed the week: %+v", again)
	}
	restarted := NewManager(r.repo, r.hall, Config{Clock: r.clock, Rand: testRand(2)})
	t.Cleanup(restarted.Stop)
	r.hall.badges = nil
	restarted.Start()
	if got := r.badge(user); got != (domain.CaroBadge{WeeklyRank: 1}) {
		t.Fatalf("after restart %+v", got)
	}

	r.clock.advance(monday.Sub(r.clock.Now()) + sweepEvery)
	if week, err := restarted.weekly(ctx, user, r.clock.Now()); err != nil || week.WeekKey != "2026-12-28" || week.Wins != 0 || week.Rank != 0 {
		t.Fatalf("%+v %v", week, err)
	}
	if got := r.badge(user); got != (domain.CaroBadge{}) {
		t.Fatalf("the sweeper kept last week's badge %+v", got)
	}
}

func TestLeaderboardNamesArePublicOnly(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	rename := func(id uuid.UUID, nickname, displayName string) {
		card := r.hall.people[id]
		card.Nickname = nickname
		r.hall.people[id] = card
		if err := r.db.Model(&domain.User{}).Where("id = ?", id).Update("display_name", displayName).Error; err != nil {
			t.Fatal(err)
		}
	}
	named, unnamed, emailed, blank := r.user(0), r.user(0), r.user(0), r.user(0)
	rename(named, "Minh", "Trần Quang Minh")
	rename(unnamed, "", "nguyễn thị đào")
	rename(emailed, "", "someone@example.org")
	rename(blank, "", "")
	for _, id := range []uuid.UUID{named, unnamed, emailed, blank} {
		r.win(id)
		r.clock.advance(time.Minute)
	}

	board, err := r.m.Leaderboard(ctx, unnamed, 0)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, row := range board.Top {
		names = append(names, row.DisplayName)
	}
	want := []string{"Minh", "Đ***", anonymousName, anonymousName}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("%v", names)
	}
	if !board.Top[1].IsYou || board.Top[0].IsYou || board.Me.DisplayName != selfName || board.Me.Rank != 2 || !board.Me.IsYou || board.Me.Badge != "top2" {
		t.Fatalf("%+v", board)
	}
	if me, err := r.m.Leaderboard(ctx, named, 1); err != nil || len(me.Top) != 1 || me.Me.DisplayName != "Minh" || me.Me.Rank != 1 {
		t.Fatalf("%+v %v", me, err)
	}
	raw, err := json.Marshal(board)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"@", "Quang", "nguyễn", named.String(), "user_id"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("the board shows %q: %s", secret, raw)
		}
	}
	if !strings.Contains(string(raw), `"resets_at":"2026-12-28T00:00:00+07:00"`) {
		t.Fatalf("%s", raw)
	}
}

func TestLeaderboardLimitsAndMeOutsideTheTop(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	var last uuid.UUID
	for range 25 {
		last = r.user(0)
		r.win(last)
		r.clock.advance(time.Second)
	}
	for limit, want := range map[int]int{0: 10, -1: 10, 5: 5, 20: 20, 99: 20} {
		board, err := r.m.Leaderboard(ctx, last, limit)
		if err != nil || len(board.Top) != want {
			t.Fatalf("limit %d: %d rows %v", limit, len(board.Top), err)
		}
		if board.Me.Rank != 25 || board.Me.Wins != 1 || board.Me.Badge != "" {
			t.Fatalf("%+v", board.Me)
		}
	}
	stranger, err := r.m.Leaderboard(ctx, r.user(0), 10)
	if err != nil || stranger.Me.Rank != 0 || stranger.Me.Wins != 0 || !stranger.Me.IsYou {
		t.Fatalf("%+v %v", stranger.Me, err)
	}
}
