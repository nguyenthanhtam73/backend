package domain

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// Cờ Caro Bé Da: free caro (five or more in a row) with in-app xu wagers.
// There is no cash-out.
const (
	CaroBoardSize = 10
	CaroWinLength = 5
	CaroTurnTime  = 20 * time.Second
	// CaroMaxTimeouts consecutive timeouts by one player forfeit the match.
	CaroMaxTimeouts = 2
	// CaroDailyWinCap bounds one account's net Caro xu per Vietnam day.
	CaroDailyWinCap = 60
	// CaroOpponentDailyPaidLimit bounds paid matches per Vietnam day against
	// one opponent, human or AI. Stake 0 is not counted.
	CaroOpponentDailyPaidLimit = 3
	// CaroBossFirstWinBonus is paid for the first Boss win of a Vietnam day.
	// It is not counted against CaroDailyWinCap.
	CaroBossFirstWinBonus = 5
)

var caroStakes = [...]int{0, 5, 10, 20}

// CaroStakes are the stake tiers in xu. 0 is the casual table.
func CaroStakes() []int { return slices.Clone(caroStakes[:]) }

// ValidCaroStake reports whether stake is one of CaroStakes.
func ValidCaroStake(stake int) bool { return slices.Contains(caroStakes[:], stake) }

// user_coin_ledger reasons written by Caro.
const (
	CoinReasonCaroStake  = "caro_stake"
	CoinReasonCaroPayout = "caro_payout"
	CoinReasonCaroRefund = "caro_refund"
	CoinReasonCaroBoss   = "caro_boss_first_win"
)

// Match modes, statuses, seats, and results.
const (
	CaroModeBot = "bot"
	CaroModePvP = "pvp"

	CaroStatusActive   = "active"
	CaroStatusFinished = "finished"
	CaroStatusVoid     = "void"

	CaroSeatX = "x"
	CaroSeatO = "o"
	CaroDraw  = "draw"

	CaroResultWin  = "win"
	CaroResultLoss = "loss"
	CaroResultDraw = "draw"
	CaroResultVoid = "void"

	CaroEndFiveInRow = "five_in_row"
	CaroEndDraw      = "draw"
	CaroEndTimeout   = "timeout"
	CaroEndForfeit   = "forfeit"
	CaroEndLeft      = "left"
	CaroEndVoid      = "void"
)

// CaroBotOpponentKey and CaroUserOpponentKey name the other side of a match
// for the per-opponent daily limit.
func CaroBotOpponentKey(persona string) string { return "bot:" + persona }

func CaroUserOpponentKey(id uuid.UUID) string { return "user:" + id.String() }

// CaroDeletedOpponentKey replaces an opponent whose account was deleted.
const CaroDeletedOpponentKey = "user:deleted"

// CaroMatch is one board. BotTier and IsBoss are server-side only; IsBoss is
// shown to the player of that match and never in lobby presence.
type CaroMatch struct {
	ID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	Mode string    `gorm:"size:8;not null"`
	// PlayerX and PlayerO are account ids. The AI seat is uuid.Nil.
	PlayerX    uuid.UUID `gorm:"type:uuid;not null;index"`
	PlayerO    uuid.UUID `gorm:"type:uuid;not null;index"`
	BotPersona string    `gorm:"size:16;not null;default:''"`
	BotTier    string    `gorm:"size:16;not null;default:''"`
	IsBoss     bool      `gorm:"not null;default:false"`
	Stake      int       `gorm:"not null;default:0"`
	Status     string    `gorm:"size:16;not null;index:idx_caro_matches_status_heartbeat,priority:1"`
	// GuestSeat is set on a friend-invite match to the seat of the player
	// without an account. That player's id column is uuid.Nil.
	GuestSeat string `gorm:"size:1;not null;default:''"`
	GuestName string `gorm:"size:96;not null;default:''"`
	Winner    string `gorm:"size:4;not null;default:''"`
	EndReason string `gorm:"size:16;not null;default:''"`
	// Moves is the cell indexes (row*10+col) in play order, comma separated.
	Moves      string    `gorm:"size:400;not null;default:''"`
	WinnerExpr string    `gorm:"size:32;not null;default:''"`
	LoserExpr  string    `gorm:"size:32;not null;default:''"`
	CreatedAt  time.Time `gorm:"not null"`
	// HeartbeatAt moves with every turn. A live match that stops beating is
	// voided and refunded.
	HeartbeatAt time.Time `gorm:"not null;index:idx_caro_matches_status_heartbeat,priority:2"`
	EndedAt     *time.Time
}

func (CaroMatch) TableName() string { return "caro_matches" }

// CaroEntry is one human seat of a match. The daily caps read only this
// table, so deleting an opponent's account does not reset them.
// Result is empty while the match is live; the partial unique index allows
// one live match per account.
type CaroEntry struct {
	MatchID     uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID      uuid.UUID `gorm:"type:uuid;primaryKey;index:idx_caro_entries_user_day,priority:1;index:idx_caro_entries_user_settled,priority:1;uniqueIndex:ux_caro_entries_live,where:result = ''"`
	Seat        string    `gorm:"size:1;not null"`
	OpponentKey string    `gorm:"size:48;not null"`
	Stake       int       `gorm:"not null;default:0"`
	Result      string    `gorm:"size:8;not null;default:''"`
	// Net is the xu won (positive) or lost (negative), without the boss bonus.
	Net       int `gorm:"not null;default:0"`
	Payout    int `gorm:"not null;default:0"`
	BossBonus int `gorm:"not null;default:0"`
	// Unranked wins do not count for the daily quest or the weekly board.
	Unranked bool `gorm:"not null;default:false"`
	// Day is the Vietnam date the match started. SettledDay is when it ended.
	Day        string    `gorm:"size:10;not null;index:idx_caro_entries_user_day,priority:2"`
	SettledDay string    `gorm:"size:10;not null;default:'';index:idx_caro_entries_user_settled,priority:2"`
	CreatedAt  time.Time `gorm:"not null"`
	SettledAt  *time.Time

	User User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}

func (CaroEntry) TableName() string { return "caro_entries" }

// CaroBossWin is the first Boss win of one Vietnam day. It pays the bonus
// once and holds the lobby crown until that day ends.
type CaroBossWin struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Day       string    `gorm:"primaryKey;size:10"`
	MatchID   uuid.UUID `gorm:"type:uuid;not null"`
	CreatedAt time.Time `gorm:"not null"`

	User User `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}

func (CaroBossWin) TableName() string { return "caro_boss_wins" }

// CaroOutcome is how a live match ended.
type CaroOutcome struct {
	MatchID uuid.UUID
	// Winner is CaroSeatX, CaroSeatO, or CaroDraw. It is empty for a void.
	Winner     string
	EndReason  string
	Moves      string
	WinnerExpr string
	LoserExpr  string
	// Nicknames are the players' Bé Da names, for the weekly board.
	Nicknames map[uuid.UUID]string
}

// CaroPlayerResult is one account's settlement.
type CaroPlayerResult struct {
	Result    string
	PayoutXu  int
	NetXu     int
	BossBonus int
	BalanceXu int64
	// DailyWinXu is today's net Caro winnings, never below 0.
	DailyWinXu int
	// Capped is true when the daily cap reduced the payout.
	Capped bool
	// DailyQuestReady is true when this win unlocked an unclaimed daily quest.
	DailyQuestReady bool
}

// CaroSettlement is the outcome of settling a match. Already is true when the
// match had been settled before; nothing moved in that call.
type CaroSettlement struct {
	Already bool
	Players map[uuid.UUID]CaroPlayerResult
}

// CaroDay is one account's Caro numbers for a Vietnam day.
type CaroDay struct {
	BalanceXu  int64
	DailyWinXu int
	// PaidByOpponent counts today's paid matches per opponent key.
	PaidByOpponent   map[string]int
	BossBonusClaimed bool
}

// Caro refusal codes. They are part of the wire contract.
const (
	CaroCodeInvalidStake         = "invalid_stake"
	CaroCodeInsufficientXu       = "insufficient_xu"
	CaroCodeOpponentNoXu         = "opponent_insufficient_xu"
	CaroCodeDailyWinCap          = "daily_win_cap"
	CaroCodeOpponentWinCap       = "opponent_daily_win_cap"
	CaroCodeOpponentDailyLimit   = "opponent_daily_limit"
	CaroCodeAlreadyInMatch       = "already_in_match"
	CaroCodeOpponentBusy         = "opponent_busy"
	CaroCodeUnknownPersona       = "unknown_persona"
	CaroCodeUnknownTarget        = "unknown_target"
	CaroCodeCannotChallengeBot   = "cannot_challenge_bot"
	CaroCodeNotInLobby           = "not_in_lobby"
	CaroCodeMatchNotFound        = "match_not_found"
	CaroCodeMatchOver            = "match_over"
	CaroCodeNotYourTurn          = "not_your_turn"
	CaroCodeTurnExpired          = "turn_expired"
	CaroCodeOutOfBounds          = "out_of_bounds"
	CaroCodeCellTaken            = "cell_taken"
	CaroCodeChallengeNotFound    = "challenge_not_found"
	CaroCodeChallengePending     = "challenge_pending"
	CaroCodeChallengeCooldown    = "challenge_cooldown"
	CaroCodeChallengeRateLimited = "challenge_rate_limited"
	CaroCodeQuestNotReady        = "daily_quest_not_ready"
	CaroCodeQuestClaimed         = "daily_quest_already_claimed"
)

var caroMessages = map[string]string{
	CaroCodeInvalidStake:         "Mức cược chỉ có 0, 5, 10 hoặc 20 xu.",
	CaroCodeInsufficientXu:       "Chưa đủ xu. Soi da hoặc tick chu trình hôm nay để nhận thêm nhé.",
	CaroCodeOpponentNoXu:         "Bạn kia chưa đủ xu cho mức cược này.",
	CaroCodeDailyWinCap:          "Hôm nay bạn đã thắng đủ xu rồi. Chơi bàn 0 xu vẫn được nhé.",
	CaroCodeOpponentWinCap:       "Bạn kia hôm nay đã thắng đủ xu rồi. Chơi bàn 0 xu vẫn được nhé.",
	CaroCodeOpponentDailyLimit:   "Hôm nay hai bạn đã cược đủ 3 ván. Chơi bàn 0 xu vẫn được nhé.",
	CaroCodeAlreadyInMatch:       "Bạn đang có một ván chưa xong.",
	CaroCodeOpponentBusy:         "Bạn kia đang trong một ván khác.",
	CaroCodeUnknownPersona:       "Không có Bé Da này.",
	CaroCodeUnknownTarget:        "Không thấy bạn này trong sảnh.",
	CaroCodeCannotChallengeBot:   "Bé Da này là trợ lý. Bạn bấm chơi ngay nhé.",
	CaroCodeNotInLobby:           "Bạn vào sảnh trước đã nhé.",
	CaroCodeMatchNotFound:        "Không tìm thấy ván này.",
	CaroCodeMatchOver:            "Ván này đã kết thúc.",
	CaroCodeNotYourTurn:          "Chưa tới lượt bạn.",
	CaroCodeTurnExpired:          "Hết giờ lượt này rồi.",
	CaroCodeOutOfBounds:          "Ô này nằm ngoài bàn.",
	CaroCodeCellTaken:            "Ô này đã có quân.",
	CaroCodeChallengeNotFound:    "Lời thách đấu đã hết hạn.",
	CaroCodeChallengePending:     "Bạn đang chờ trả lời một lời thách đấu khác.",
	CaroCodeChallengeCooldown:    "Bạn vừa thách bạn này. Đợi một chút nhé.",
	CaroCodeChallengeRateLimited: "Bạn thách đấu hơi nhanh. Đợi một chút nhé.",
	CaroCodeQuestNotReady:        "Thắng 1 ván caro hôm nay để nhận xu nhé.",
	CaroCodeQuestClaimed:         "Bạn đã nhận xu nhiệm vụ caro hôm nay rồi.",
}

// CaroError is a refusal the client can act on.
type CaroError struct {
	Code string
	// UserID is the account the refusal is about, when a rule names one.
	UserID     uuid.UUID
	RequiredXu int
	BalanceXu  int64
	DailyWinXu int
	// MatchID is the unfinished match behind already_in_match.
	MatchID      uuid.UUID
	RetryAfterMs int64
}

// NewCaroError builds a refusal with only its code set.
func NewCaroError(code string) *CaroError { return &CaroError{Code: code} }

func (e *CaroError) Error() string { return "caro: " + e.Code }

// Message is the Vietnamese sentence for the client.
func (e *CaroError) Message() string { return caroMessages[e.Code] }
