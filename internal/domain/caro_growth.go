package domain

import (
	"time"

	"github.com/google/uuid"
)

const (
	// CaroDailyQuestTargetWins wins in one Vietnam day unlock the daily quest.
	CaroDailyQuestTargetWins = 1
	// CaroDailyQuestRewardXu is claimed once per Vietnam day. It is not
	// counted against CaroDailyWinCap.
	CaroDailyQuestRewardXu = 10

	// CaroWeeklyPodium is how many weekly ranks carry a badge.
	CaroWeeklyPodium = 3
	// CaroStreakBadgeMin is the shortest win streak that is shown.
	CaroStreakBadgeMin = 3

	CaroLeaderboardDefaultLimit = 10
	CaroLeaderboardMaxLimit     = 20

	CoinReasonCaroDailyQuest = "caro_daily_quest"
)

// CaroDailyQuestClaim is one paid daily quest. The primary key allows one per
// account per Vietnam day.
type CaroDailyQuestClaim struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	DayVN     string    `gorm:"column:day_vn;primaryKey;size:10"`
	RewardXu  int       `gorm:"not null"`
	ClaimedAt time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}

func (CaroDailyQuestClaim) TableName() string { return "caro_daily_quest_claims" }

// CaroWeeklyStat is one account's finished matches in one Vietnam week,
// Monday to Sunday.
type CaroWeeklyStat struct {
	UserID  uuid.UUID `gorm:"type:uuid;primaryKey"`
	WeekKey string    `gorm:"primaryKey;size:10"`
	// Nickname is the Bé Da name the account last played under. It is empty
	// when they played without joining the lobby.
	Nickname      string    `gorm:"size:96;not null;default:''"`
	Wins          int       `gorm:"not null;default:0"`
	Losses        int       `gorm:"not null;default:0"`
	Draws         int       `gorm:"not null;default:0"`
	CurrentStreak int       `gorm:"not null;default:0"`
	BestStreak    int       `gorm:"not null;default:0"`
	UpdatedAt     time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}

func (CaroWeeklyStat) TableName() string { return "caro_weekly_stats" }

// CaroDailyQuest is one account's quest for a Vietnam day, as sent to the client.
type CaroDailyQuest struct {
	DayVN      string     `json:"day_vn"`
	TargetWins int        `json:"target_wins"`
	WinsToday  int        `json:"wins_today"`
	RewardXu   int        `json:"reward_xu"`
	Completed  bool       `json:"completed"`
	Claimed    bool       `json:"claimed"`
	CanClaim   bool       `json:"can_claim"`
	ClaimedAt  *time.Time `json:"claimed_at"`
}

// NewCaroDailyQuest derives the quest flags from today's wins and claim.
func NewCaroDailyQuest(day string, wins int, claimedAt *time.Time) CaroDailyQuest {
	q := CaroDailyQuest{
		DayVN: day, TargetWins: CaroDailyQuestTargetWins, WinsToday: wins, RewardXu: CaroDailyQuestRewardXu,
		Completed: wins >= CaroDailyQuestTargetWins, Claimed: claimedAt != nil, ClaimedAt: claimedAt,
	}
	q.CanClaim = q.Completed && !q.Claimed
	return q
}

// UnlockedBy reports that a match with this result, settled on settledDay, is
// the win that completed the still unclaimed quest.
func (q CaroDailyQuest) UnlockedBy(result, settledDay string) bool {
	return result == CaroResultWin && settledDay == q.DayVN && q.CanClaim && q.WinsToday == q.TargetWins
}

// CaroStanding is one account's place in a week. Rank is 0 when the account is
// not on the public board.
type CaroStanding struct {
	UserID   uuid.UUID
	Rank     int
	Nickname string
	// DisplayName is the account name. It must be masked before it is shown.
	DisplayName   string
	Wins          int
	CurrentStreak int
	BestStreak    int
}

// Badge is "top1", "top2", "top3", "streak", or empty.
func (s CaroStanding) Badge() string {
	switch {
	case s.Rank == 1:
		return "top1"
	case s.Rank == 2:
		return "top2"
	case s.Rank == CaroWeeklyPodium:
		return "top3"
	case s.CurrentStreak >= CaroStreakBadgeMin:
		return "streak"
	}
	return ""
}

// CaroBadge is what the lobby shows next to one account. A zero field is not shown.
type CaroBadge struct {
	// WeeklyRank is 1 to CaroWeeklyPodium.
	WeeklyRank int
	// WinStreak is at least CaroStreakBadgeMin.
	WinStreak int
}
