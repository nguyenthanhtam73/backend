package caro

import (
	"encoding/json"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
)

// Expression codes shown on a decided match.
var (
	winnerExpressions = []string{"smug_eyebrow", "yawn_bored", "dismiss_sunglasses"}
	loserExpressions  = []string{"pouty", "shocked", "fiery_rematch"}
)

const (
	playerHuman = "human"
	playerAI    = "ai"
)

// MatchView is a match as one player sees it. It carries no account id and,
// apart from is_boss_match, nothing about an AI companion's hidden tier.
type MatchView struct {
	MatchID     uuid.UUID             `json:"match_id"`
	Mode        string                `json:"mode"`
	Status      string                `json:"status"`
	Size        int                   `json:"size"`
	WinLength   int                   `json:"win_length"`
	Board       [][]string            `json:"board"`
	You         string                `json:"you"`
	Turn        string                `json:"turn"`
	Players     map[string]PlayerView `json:"players"`
	Stake       int                   `json:"stake"`
	Pot         int                   `json:"pot"`
	IsBossMatch bool                  `json:"is_boss_match"`

	TurnSeconds     int        `json:"turn_seconds"`
	TurnDeadline    *time.Time `json:"turn_deadline"`
	TurnRemainingMs int64      `json:"turn_remaining_ms"`

	MoveCount    int    `json:"move_count"`
	LastMove     *Cell  `json:"last_move"`
	WinningCells []Cell `json:"winning_cells"`
	// AutoMove means the server placed last_move after a timeout.
	AutoMove            bool   `json:"auto_move"`
	TimeoutWarning      bool   `json:"timeout_warning"`
	TimeoutPlayer       string `json:"timeout_player"`
	ConsecutiveTimeouts int    `json:"consecutive_timeouts"`

	Winner      string       `json:"winner"`
	EndReason   string       `json:"end_reason"`
	Expressions *Expressions `json:"expressions"`
	Result      *ResultView  `json:"result"`
}

// PlayerView is one seat.
type PlayerView struct {
	Seat     string `json:"seat"`
	Kind     string `json:"kind"`
	You      bool   `json:"you"`
	Nickname string `json:"nickname"`
	Persona  string `json:"persona,omitempty"`
	// IsGuest marks a friend-invite player without an account.
	IsGuest bool `json:"is_guest,omitempty"`
	// ID is a human player's lobby id, the target of a rematch challenge. It
	// is empty once they have left.
	ID string `json:"id,omitempty"`

	ConsecutiveTimeouts int `json:"consecutive_timeouts"`
}

// Expressions are the faces both sides show when a match has a winner.
type Expressions struct {
	Winner string `json:"winner"`
	Loser  string `json:"loser"`
}

// ResultView is the viewer's own settlement.
type ResultView struct {
	Outcome           string `json:"outcome"`
	PayoutXu          int    `json:"payout_xu"`
	NetXu             int    `json:"net_xu"`
	BossFirstWinBonus int    `json:"boss_first_win_bonus"`
	BalanceXu         int64  `json:"balance_xu"`
	DailyWinXu        int    `json:"daily_win_xu"`
	DailyWinCap       int    `json:"daily_win_cap"`
	Capped            bool   `json:"capped"`
	HasCaroCrown      bool   `json:"has_caro_crown"`
	// DailyQuestReady is true when this win unlocked an unclaimed daily quest.
	DailyQuestReady bool `json:"daily_quest_ready,omitempty"`
}

// ChallengeView is a pending challenge. From and To are public lobby cards.
type ChallengeView struct {
	ChallengeID string       `json:"challenge_id"`
	Stake       int          `json:"stake"`
	From        lobby.Person `json:"from"`
	To          lobby.Person `json:"to"`
	ExpiresInMs int64        `json:"expires_in_ms"`
}

type frame struct {
	V         int            `json:"v"`
	Channel   string         `json:"channel"`
	Op        string         `json:"op"`
	Match     *MatchView     `json:"match,omitempty"`
	Challenge *ChallengeView `json:"challenge,omitempty"`
	Invite    *InviteNotice  `json:"invite,omitempty"`
}

func encodeFrame(channel, op string, match *MatchView, ch *ChallengeView) []byte {
	return marshalFrame(frame{Channel: channel, Op: op, Match: match, Challenge: ch})
}

func marshalFrame(f frame) []byte {
	f.V = lobby.ProtocolVersion
	body, err := json.Marshal(f)
	if err != nil {
		return nil
	}
	return body
}

// view renders the match for stone viewer. The caller holds mt.mu.
func (mt *match) view(viewer uint8, now time.Time) MatchView {
	v := MatchView{
		MatchID: mt.id, Mode: mt.mode, Status: mt.status,
		Size: size, WinLength: run, Board: mt.board.rows(),
		You: seatName(viewer), Turn: seatName(mt.turn),
		Players: map[string]PlayerView{},
		Stake:   mt.stake, Pot: 2 * mt.stake, IsBossMatch: mt.boss,
		TurnSeconds:  int(domain.CaroTurnTime / time.Second),
		MoveCount:    len(mt.moves),
		WinningCells: append([]Cell{}, mt.winning...),
		AutoMove:     mt.auto,
		Winner:       mt.winner, EndReason: mt.endReason,
	}
	for _, p := range []uint8{stoneX, stoneO} {
		s := mt.seats[p]
		kind := playerHuman
		if s.persona != "" {
			kind = playerAI
		}
		v.Players[seatName(p)] = PlayerView{
			Seat: seatName(p), Kind: kind, You: p == viewer,
			Nickname: s.nickname, Persona: s.persona, IsGuest: s.guest, ConsecutiveTimeouts: s.timeouts,
		}
	}
	if n := len(mt.moves); n > 0 {
		last := cellOf(mt.moves[n-1])
		v.LastMove = &last
	}
	if mt.status == domain.CaroStatusActive && !mt.deadline.IsZero() {
		deadline := mt.deadline.UTC()
		v.TurnDeadline = &deadline
		v.TurnRemainingMs = max(0, deadline.Sub(now).Milliseconds())
	}
	// The viewer's own count comes first, then the opponent's.
	for _, p := range []uint8{viewer, other(viewer)} {
		if n := mt.seats[p].timeouts; n > 0 {
			v.TimeoutPlayer, v.ConsecutiveTimeouts = seatName(p), n
			v.TimeoutWarning = mt.status == domain.CaroStatusActive
			break
		}
	}
	if mt.winnerExpr != "" {
		v.Expressions = &Expressions{Winner: mt.winnerExpr, Loser: mt.loserExpr}
	}
	if res, ok := mt.results[mt.seats[viewer].userID]; ok {
		v.Result = &ResultView{
			Outcome: res.Result, PayoutXu: res.PayoutXu, NetXu: res.NetXu,
			BossFirstWinBonus: res.BossBonus, BalanceXu: res.BalanceXu,
			DailyWinXu: res.DailyWinXu, DailyWinCap: domain.CaroDailyWinCap,
			Capped: res.Capped, HasCaroCrown: mt.crowned[mt.seats[viewer].userID],
			DailyQuestReady: res.DailyQuestReady,
		}
	}
	// A guest has no wallet, so their result is the outcome alone.
	if viewer == mt.guest && viewer != empty && (mt.status == domain.CaroStatusFinished || mt.status == domain.CaroStatusVoid) {
		v.Result = &ResultView{Outcome: outcomeFor(mt.status, mt.winner, viewer)}
	}
	return v
}

func outcomeFor(status, winner string, viewer uint8) string {
	switch {
	case status == domain.CaroStatusVoid:
		return domain.CaroResultVoid
	case winner == domain.CaroDraw:
		return domain.CaroResultDraw
	case winner == seatName(viewer):
		return domain.CaroResultWin
	default:
		return domain.CaroResultLoss
	}
}
