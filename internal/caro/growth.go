package caro

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

const (
	selfName      = "Bạn"
	anonymousName = "Bạn Da ẩn danh"
)

// DailyQuestClaimView is POST /mascot/caro/daily-quest/claim.
type DailyQuestClaimView struct {
	Claimed    bool                  `json:"claimed"`
	RewardXu   int                   `json:"reward_xu"`
	BalanceXu  int64                 `json:"balance_xu"`
	DailyQuest domain.CaroDailyQuest `json:"daily_quest"`
}

// WeeklyView is the viewer's own week on GET /mascot/caro/status.
type WeeklyView struct {
	WeekKey       string    `json:"week_key"`
	ResetsAt      time.Time `json:"resets_at"`
	Wins          int       `json:"wins"`
	CurrentStreak int       `json:"current_streak"`
	BestStreak    int       `json:"best_streak"`
	// Rank is 0 without a win this week.
	Rank  int    `json:"rank"`
	Badge string `json:"badge"`
}

// LeaderboardView is GET /mascot/caro/leaderboard. It carries no account id
// or email.
type LeaderboardView struct {
	WeekKey  string           `json:"week_key"`
	ResetsAt time.Time        `json:"resets_at"`
	Top      []LeaderboardRow `json:"top"`
	Me       LeaderboardRow   `json:"me"`
}

// LeaderboardRow is one public line of the weekly board.
type LeaderboardRow struct {
	Rank          int    `json:"rank"`
	DisplayName   string `json:"display_name"`
	Wins          int    `json:"wins"`
	CurrentStreak int    `json:"current_streak"`
	BestStreak    int    `json:"best_streak"`
	IsYou         bool   `json:"is_you"`
	Badge         string `json:"badge"`
}

// weekOf is the key and the reset instant of the Vietnam week holding now.
func weekOf(now time.Time) (string, time.Time) {
	start := streaktime.WeekStart(now)
	return start.Format("2006-01-02"), start.AddDate(0, 0, 7)
}

// ClaimDailyQuest pays today's quest to userID.
func (m *Manager) ClaimDailyQuest(ctx context.Context, userID uuid.UUID) (DailyQuestClaimView, error) {
	quest, balance, err := m.store.ClaimDailyQuest(ctx, userID, m.clock.Now())
	if err != nil {
		return DailyQuestClaimView{}, err
	}
	return DailyQuestClaimView{Claimed: true, RewardXu: quest.RewardXu, BalanceXu: balance, DailyQuest: quest}, nil
}

// Leaderboard is this week's first places and userID's own line. limit
// outside 1..CaroLeaderboardMaxLimit is brought back into range.
func (m *Manager) Leaderboard(ctx context.Context, userID uuid.UUID, limit int) (LeaderboardView, error) {
	if limit <= 0 {
		limit = domain.CaroLeaderboardDefaultLimit
	}
	limit = min(limit, domain.CaroLeaderboardMaxLimit)
	now := m.clock.Now()
	top, me, err := m.store.WeekBoard(ctx, userID, limit, now)
	if err != nil {
		return LeaderboardView{}, err
	}
	week, resets := weekOf(now)
	out := LeaderboardView{WeekKey: week, ResetsAt: resets, Top: make([]LeaderboardRow, 0, len(top))}
	for _, s := range top {
		out.Top = append(out.Top, leaderboardRow(s, publicName(s), s.UserID == userID))
	}
	name := selfName
	if nick, ok := lobby.CleanNickname(me.Nickname); ok {
		name = nick
	}
	out.Me = leaderboardRow(me, name, true)
	return out, nil
}

func leaderboardRow(s domain.CaroStanding, name string, you bool) LeaderboardRow {
	return LeaderboardRow{
		Rank: s.Rank, DisplayName: name, Wins: s.Wins,
		CurrentStreak: s.CurrentStreak, BestStreak: s.BestStreak, IsYou: you, Badge: s.Badge(),
	}
}

// publicName is the Bé Da nickname. Without one it is the first letter of the
// account's given name, never the whole name.
func publicName(s domain.CaroStanding) string {
	if nick, ok := lobby.CleanNickname(s.Nickname); ok {
		return nick
	}
	words := strings.Fields(s.DisplayName)
	if len(words) == 0 || strings.Contains(s.DisplayName, "@") {
		return anonymousName
	}
	// Vietnamese names end with the given name.
	first, _ := utf8.DecodeRuneInString(words[len(words)-1])
	if !unicode.IsLetter(first) {
		return anonymousName
	}
	return string(unicode.ToUpper(first)) + "***"
}

func (m *Manager) weekly(ctx context.Context, userID uuid.UUID, now time.Time) (WeeklyView, error) {
	_, me, err := m.store.WeekBoard(ctx, userID, 0, now)
	if err != nil {
		return WeeklyView{}, err
	}
	week, resets := weekOf(now)
	return WeeklyView{
		WeekKey: week, ResetsAt: resets, Wins: me.Wins, CurrentStreak: me.CurrentStreak,
		BestStreak: me.BestStreak, Rank: me.Rank, Badge: me.Badge(),
	}, nil
}

// refreshBadges gives the lobby this week's badges. The lock keeps an older
// read from overwriting a newer one.
func (m *Manager) refreshBadges() {
	m.badgeMu.Lock()
	defer m.badgeMu.Unlock()
	ctx, cancel := storeContext()
	defer cancel()
	now := m.clock.Now()
	badges, err := m.store.WeekBadges(ctx, now)
	if err != nil {
		slog.Warn("caro: could not read the weekly badges", "error", err)
		return
	}
	_, resets := weekOf(now)
	m.hall.SetCaroBadges(badges, resets)
}
