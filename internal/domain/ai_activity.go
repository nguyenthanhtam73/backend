package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"time"

	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

// Deep AI Companion activities: a daily quiz, a daily lost item, a 60 second
// face wash, friendship levels, and a buddy visiting the private room. All
// text is fixed; there is no model call. Every "day" is the
// Asia/Ho_Chi_Minh calendar date.

// Xu amounts. A client cannot send a price.
const (
	AIQuizCorrectCoins int64 = 10
	AIQuizWrongCoins   int64 = 3
	AILostItemCoins    int64 = 5
	AIWashTimerCoins   int64 = 5
)

// user_coin_ledger reasons. The activity ids are one per account and day;
// the friendship id is one per account, persona, and level.
const (
	CoinReasonAIQuizDaily      = "ai_quiz_daily"
	CoinReasonAILostItemDaily  = "ai_lost_item_daily"
	CoinReasonAIWashTimerDaily = "ai_wash_timer_daily"
	CoinReasonAIFriendshipLvl  = "ai_friendship_level"
)

// Friendship points per interaction, and the per-persona daily cap.
const (
	AIFriendXPQuiz       = 10
	AIFriendXPLostItem   = 10
	AIFriendXPWash       = 10
	AIFriendXPRoomVisit  = 5
	AIFriendXPLobbyGreet = 5
	AIFriendDailyXPCap   = 30
)

// Face wash timer. MinSeconds allows for a little client clock drift. A
// session that is not completed within AIWashSessionTTL is dead, so a start
// left open cannot be cashed later without washing.
const (
	AIWashTargetSeconds = 60
	AIWashMinSeconds    = 55
	AIWashSessionTTL    = 15 * time.Minute
)

// AIFriendshipLevel is one step of the friendship ladder.
type AIFriendshipLevel struct {
	Level  int
	Points int
	// Coins is paid once when the level is first reached.
	Coins int64
}

var aiFriendshipLevels = [...]AIFriendshipLevel{
	{Level: 1, Points: 0},
	{Level: 2, Points: 30, Coins: 10},
	{Level: 3, Points: 80, Coins: 15},
	{Level: 4, Points: 160, Coins: 20},
	{Level: 5, Points: 280, Coins: 30},
}

// AIFriendshipMaxLevel is the top of the ladder.
const AIFriendshipMaxLevel = 5

// AIFriendshipLevels returns the ladder, lowest first.
func AIFriendshipLevels() []AIFriendshipLevel {
	out := make([]AIFriendshipLevel, len(aiFriendshipLevels))
	copy(out, aiFriendshipLevels[:])
	return out
}

// AIFriendshipLevelFor returns the level earned by a point total.
func AIFriendshipLevelFor(points int) int {
	level := 1
	for _, l := range aiFriendshipLevels {
		if points >= l.Points {
			level = l.Level
		}
	}
	return level
}

// AIFriendshipNextPoints is the total that reaches the level after level.
// ok is false at the top.
func AIFriendshipNextPoints(level int) (points int, ok bool) {
	for _, l := range aiFriendshipLevels {
		if l.Level == level+1 {
			return l.Points, true
		}
	}
	return 0, false
}

// AIActivityDay is the Vietnam calendar date of now, "2006-01-02".
func AIActivityDay(now time.Time) string {
	return streaktime.DateOf(now).Format("2006-01-02")
}

// aiDayNumber counts Vietnam calendar days, so consecutive days differ by 1.
func aiDayNumber(now time.Time) int {
	return int(streaktime.DateOf(now).Unix() / 86400)
}

// aiHash mixes an account, a day, and a purpose into a stable number.
func aiHash(userID uuid.UUID, day, salt string) uint64 {
	sum := sha256.Sum256([]byte(salt + "|" + userID.String() + "|" + day))
	return binary.BigEndian.Uint64(sum[:8])
}

// AIDailyQuiz is today's question and the persona hosting it. The bank is
// walked in order, so no question repeats until all of them have been asked.
func AIDailyQuiz(now time.Time) (AIQuizQuestion, AICompanion) {
	n := aiDayNumber(now)
	return aiQuizBank[n%len(aiQuizBank)], aiCompanions[n%len(aiCompanions)]
}

// AIQuizByID finds a question, so an answered day keeps showing the question
// that was answered even if the bank changes.
func AIQuizByID(id string) (AIQuizQuestion, bool) {
	for _, q := range aiQuizBank {
		if q.ID == id {
			return q, true
		}
	}
	return AIQuizQuestion{}, false
}

// AIDailyLostItem picks this account's item, its owner, and one of spots
// park positions for now's day.
func AIDailyLostItem(userID uuid.UUID, now time.Time, spots int) (item AILostItem, owner AICompanion, spot int) {
	day := AIActivityDay(now)
	owner = aiCompanions[aiHash(userID, day, "lost-owner")%uint64(len(aiCompanions))]
	items := aiLostItemsFor(owner)
	item = items[aiHash(userID, day, "lost-item")%uint64(len(items))]
	if spots > 0 {
		spot = int(aiHash(userID, day, "lost-spot") % uint64(spots))
	}
	return item, owner, spot
}

// aiLostItemsFor is the part of the list owner could have dropped.
func aiLostItemsFor(owner AICompanion) []AILostItem {
	if owner.Gender != MascotGenderMale {
		return aiLostItems
	}
	out := make([]AILostItem, 0, len(aiLostItems))
	for _, it := range aiLostItems {
		if !it.femaleOnly {
			out = append(out, it)
		}
	}
	return out
}

// AILostItemByID finds an item of the curated list.
func AILostItemByID(id string) (AILostItem, bool) {
	for _, it := range aiLostItems {
		if it.ID == id {
			return it, true
		}
	}
	return AILostItem{}, false
}

// AIRoomVisitorFor picks today's visitor: the persona with the most points,
// with ties broken by account and day. points must be the totals as of the
// start of the day, so the visitor does not change after an interaction.
func AIRoomVisitorFor(userID uuid.UUID, now time.Time, points map[string]int) AICompanion {
	var tied []AICompanion
	best := -1
	for _, c := range aiCompanions {
		switch p := points[c.ID]; {
		case p > best:
			best, tied = p, []AICompanion{c}
		case p == best:
			tied = append(tied, c)
		}
	}
	return tied[aiHash(userID, AIActivityDay(now), "room-visitor")%uint64(len(tied))]
}

// UserAIFriendship is one account's friendship with one persona. DailyPoints
// counts toward AIFriendDailyXPCap on DailyPointsDay only. The primary key is
// (user_id, persona). The tags mirror migrations/051.
type UserAIFriendship struct {
	UserID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	Persona           string    `gorm:"primaryKey;size:16"`
	Points            int       `gorm:"not null;default:0;check:user_ai_friendships_points_check,points >= 0"`
	Level             int       `gorm:"not null;default:1;check:user_ai_friendships_level_check,level BETWEEN 1 AND 5"`
	DailyPointsDay    string    `gorm:"size:10;not null;default:''"`
	DailyPoints       int       `gorm:"not null;default:0;check:user_ai_friendships_daily_points_check,daily_points >= 0"`
	LastInteractionAt time.Time `gorm:"not null"`
	UpdatedAt         time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;references:ID;constraint:user_ai_friendships_user_id_fkey,OnDelete:CASCADE" json:"-"`
}

func (UserAIFriendship) TableName() string { return "user_ai_friendships" }

// DailyPointsOn is how many points were earned on day.
func (f UserAIFriendship) DailyPointsOn(day string) int {
	if f.DailyPointsDay != day {
		return 0
	}
	return f.DailyPoints
}

// AIQuizAnswer is one account's answer for one day.
type AIQuizAnswer struct {
	UserID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	Day           string    `gorm:"primaryKey;size:10"`
	QuestionID    string    `gorm:"size:64;not null"`
	HostPersona   string    `gorm:"size:16;not null"`
	SelectedIndex int       `gorm:"not null"`
	Correct       bool      `gorm:"not null"`
	Coins         int64     `gorm:"not null"`
	CreatedAt     time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;references:ID;constraint:ai_quiz_answers_user_id_fkey,OnDelete:CASCADE" json:"-"`
}

func (AIQuizAnswer) TableName() string { return "ai_quiz_answers" }

// AILostItemClaim is one returned item. One per account and day.
type AILostItemClaim struct {
	UserID       uuid.UUID `gorm:"type:uuid;primaryKey"`
	Day          string    `gorm:"primaryKey;size:10"`
	ItemID       string    `gorm:"size:32;not null"`
	OwnerPersona string    `gorm:"size:16;not null"`
	CreatedAt    time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;references:ID;constraint:ai_lost_item_claims_user_id_fkey,OnDelete:CASCADE" json:"-"`
}

func (AILostItemClaim) TableName() string { return "ai_lost_item_claims" }

// AIWashSession is one face wash timer. An account has at most one open
// session (completed_at NULL); starting again replaces it.
type AIWashSession struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID        uuid.UUID `gorm:"type:uuid;not null;index:idx_ai_wash_sessions_user_started,priority:1;uniqueIndex:ux_ai_wash_sessions_open,where:completed_at IS NULL"`
	Persona       string    `gorm:"size:16;not null"`
	StartedAt     time.Time `gorm:"not null;index:idx_ai_wash_sessions_user_started,priority:2"`
	TargetSeconds int       `gorm:"not null"`
	MinSeconds    int       `gorm:"not null"`
	CompletedAt   *time.Time

	User User `gorm:"foreignKey:UserID;references:ID;constraint:ai_wash_sessions_user_id_fkey,OnDelete:CASCADE" json:"-"`
}

func (AIWashSession) TableName() string { return "ai_wash_sessions" }

// AIRoomVisit marks that today's visitor was greeted. One per account and day.
type AIRoomVisit struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Day       string    `gorm:"primaryKey;size:10"`
	Persona   string    `gorm:"size:16;not null"`
	CreatedAt time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;references:ID;constraint:ai_room_visits_user_id_fkey,OnDelete:CASCADE" json:"-"`
}

func (AIRoomVisit) TableName() string { return "ai_room_visits" }

// AILobbyGreet marks a lobby greeting that already counted for friendship.
// One per account, day, and persona.
type AILobbyGreet struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Day       string    `gorm:"primaryKey;size:10"`
	Persona   string    `gorm:"primaryKey;size:16"`
	CreatedAt time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;references:ID;constraint:ai_lobby_greets_user_id_fkey,OnDelete:CASCADE" json:"-"`
}

func (AILobbyGreet) TableName() string { return "ai_lobby_greets" }
