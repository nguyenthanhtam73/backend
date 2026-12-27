package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CaroRepository stores Caro matches and moves stake xu. Every write that
// touches a wallet locks the account rows first, in id order, so two matches
// cannot both spend the same balance or both fit under the same daily cap.
type CaroRepository struct{ db *gorm.DB }

func NewCaroRepository(db *gorm.DB) *CaroRepository { return &CaroRepository{db: db} }

func (r *CaroRepository) ready(ctx context.Context) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db.WithContext(ctx), nil
}

func caroDay(t time.Time) string { return streaktime.DateOf(t).Format("2006-01-02") }

// Precheck reports why userID could not open a match at stake against
// opponentKey. Stake 0 is always allowed. Start repeats the check under lock.
func (r *CaroRepository) Precheck(ctx context.Context, userID uuid.UUID, stake int, opponentKey string, now time.Time) error {
	db, err := r.ready(ctx)
	if err != nil {
		return err
	}
	if stake == 0 {
		return nil
	}
	if err := caroCapsLeft(db, userID, opponentKey, now); err != nil {
		return err
	}
	balance, err := coinBalance(db, userID)
	if err != nil {
		return err
	}
	if balance < int64(stake) {
		return &domain.CaroError{Code: domain.CaroCodeInsufficientXu, UserID: userID, RequiredXu: stake, BalanceXu: balance}
	}
	return nil
}

func caroCapsLeft(tx *gorm.DB, userID uuid.UUID, opponentKey string, now time.Time) error {
	var paid int64
	if err := tx.Model(&domain.CaroEntry{}).
		Where("user_id = ? AND day = ? AND opponent_key = ? AND stake > 0 AND result <> ?",
			userID, caroDay(now), opponentKey, domain.CaroResultVoid).
		Count(&paid).Error; err != nil {
		return err
	}
	if paid >= domain.CaroOpponentDailyPaidLimit {
		return &domain.CaroError{Code: domain.CaroCodeOpponentDailyLimit, UserID: userID}
	}
	net, err := caroNet(tx, userID, caroDay(now))
	if err != nil {
		return err
	}
	if net >= domain.CaroDailyWinCap {
		return &domain.CaroError{Code: domain.CaroCodeDailyWinCap, UserID: userID, DailyWinXu: net}
	}
	return nil
}

func caroNet(tx *gorm.DB, userID uuid.UUID, day string) (int, error) {
	var net int
	err := tx.Model(&domain.CaroEntry{}).
		Where("user_id = ? AND settled_day = ?", userID, day).
		Select("COALESCE(SUM(net), 0)").Scan(&net).Error
	return net, err
}

// Start records a match and escrows the stake of every human seat in one
// transaction. Either all seats pay or none does.
func (r *CaroRepository) Start(ctx context.Context, match domain.CaroMatch, seats []domain.CaroEntry, now time.Time) error {
	db, err := r.ready(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return startCaroMatch(tx, match, seats, now)
	})
}

func startCaroMatch(tx *gorm.DB, match domain.CaroMatch, seats []domain.CaroEntry, now time.Time) error {
	if !domain.ValidCaroStake(match.Stake) || (match.GuestSeat != "" && match.Stake != 0) {
		return domain.NewCaroError(domain.CaroCodeInvalidStake)
	}
	match.Status = domain.CaroStatusActive
	match.CreatedAt, match.HeartbeatAt = now.UTC(), now.UTC()
	if err := lockCaroUsers(tx, seats); err != nil {
		return err
	}
	for _, seat := range seats {
		var live []domain.CaroEntry
		if err := tx.Where("user_id = ? AND result = ''", seat.UserID).Limit(1).Find(&live).Error; err != nil {
			return err
		}
		if len(live) > 0 {
			return &domain.CaroError{Code: domain.CaroCodeAlreadyInMatch, UserID: seat.UserID, MatchID: live[0].MatchID}
		}
		if match.Stake == 0 {
			continue
		}
		if err := caroCapsLeft(tx, seat.UserID, seat.OpponentKey, now); err != nil {
			return err
		}
	}
	if err := tx.Create(&match).Error; err != nil {
		return err
	}
	for _, seat := range seats {
		seat.MatchID, seat.Stake, seat.Day, seat.CreatedAt = match.ID, match.Stake, caroDay(now), now.UTC()
		if err := tx.Omit(clause.Associations).Create(&seat).Error; err != nil {
			return err
		}
		if match.Stake == 0 {
			continue
		}
		// debitCoins spends earned xu only, the rule for anything random.
		_, _, err := debitCoins(tx, seat.UserID, int64(match.Stake),
			"caro:stake:"+match.ID.String()+":"+seat.Seat, domain.CoinReasonCaroStake, now)
		if errors.Is(err, ErrNotEnoughCoins) {
			balance, _ := coinBalance(tx, seat.UserID)
			return &domain.CaroError{Code: domain.CaroCodeInsufficientXu, UserID: seat.UserID, RequiredXu: match.Stake, BalanceXu: balance}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func lockCaroUsers(tx *gorm.DB, seats []domain.CaroEntry) error {
	ids := make([]uuid.UUID, 0, len(seats))
	for _, seat := range seats {
		ids = append(ids, seat.UserID)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	for _, id := range ids {
		if err := lockDailyQuestUser(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// Touch saves the moves of a live match and moves its heartbeat. alive is
// false when the match is no longer active.
func (r *CaroRepository) Touch(ctx context.Context, matchID uuid.UUID, moves string, now time.Time) (bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&domain.CaroMatch{}).
		Where("id = ? AND status = ?", matchID, domain.CaroStatusActive).
		Updates(map[string]any{"moves": moves, "heartbeat_at": now.UTC()})
	return res.RowsAffected > 0, res.Error
}

// Settle ends a live match and pays it, once. The winner receives the stake
// back plus up to one stake of profit inside the daily cap; a draw or a void
// refunds; the loser receives nothing.
func (r *CaroRepository) Settle(ctx context.Context, outcome domain.CaroOutcome, now time.Time) (domain.CaroSettlement, error) {
	var out domain.CaroSettlement
	db, err := r.ready(ctx)
	if err != nil {
		return out, err
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		out = domain.CaroSettlement{Players: map[uuid.UUID]domain.CaroPlayerResult{}}
		var entries []domain.CaroEntry
		if err := tx.Where("match_id = ?", outcome.MatchID).Find(&entries).Error; err != nil {
			return err
		}
		if err := lockCaroUsers(tx, entries); err != nil {
			return err
		}
		status := domain.CaroStatusFinished
		if outcome.EndReason == domain.CaroEndVoid {
			status = domain.CaroStatusVoid
		}
		at := now.UTC()
		claim := map[string]any{
			"status": status, "winner": outcome.Winner, "end_reason": outcome.EndReason,
			"winner_expr": outcome.WinnerExpr, "loser_expr": outcome.LoserExpr,
			"ended_at": at, "heartbeat_at": at,
		}
		if outcome.Moves != "" {
			claim["moves"] = outcome.Moves
		}
		res := tx.Model(&domain.CaroMatch{}).
			Where("id = ? AND status = ?", outcome.MatchID, domain.CaroStatusActive).Updates(claim)
		if res.Error != nil {
			return res.Error
		}
		var match domain.CaroMatch
		if err := tx.Where("id = ?", outcome.MatchID).Take(&match).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			// Deleting the only player's account removed it. Nothing to pay.
			out.Already = true
			return nil
		} else if err != nil {
			return err
		}
		// Re-read after the locks: another settle may have finished first.
		if err := tx.Where("match_id = ?", outcome.MatchID).Find(&entries).Error; err != nil {
			return err
		}
		if res.RowsAffected == 0 {
			out.Already = true
			for _, e := range entries {
				got, err := caroResultOf(tx, e, now)
				if err != nil {
					return err
				}
				out.Players[e.UserID] = got
			}
			return nil
		}
		for _, e := range entries {
			// Anyone can open their own link and give up as the guest, so only
			// five in a row against a guest ranks.
			e.Unranked = match.GuestSeat != "" && match.Winner == e.Seat && match.EndReason != domain.CaroEndFiveInRow
			got, err := settleCaroEntry(tx, match, e, now)
			if err != nil {
				return err
			}
			if !e.Unranked {
				if err := recordCaroWeekly(tx, e.UserID, got.Result, outcome.Nicknames[e.UserID], now); err != nil {
					return err
				}
			}
			out.Players[e.UserID] = got
		}
		if match.GuestSeat == "" {
			return nil
		}
		return tx.Model(&domain.CaroInvite{}).
			Where("match_id = ? AND status = ?", match.ID, domain.CaroInviteActive).
			Update("status", domain.CaroInviteCompleted).Error
	})
	return out, err
}

func settleCaroEntry(tx *gorm.DB, match domain.CaroMatch, e domain.CaroEntry, now time.Time) (domain.CaroPlayerResult, error) {
	var zero domain.CaroPlayerResult
	day := caroDay(now)
	capped := false
	key := "caro:pay:" + match.ID.String() + ":" + e.Seat
	reason := domain.CoinReasonCaroPayout
	switch {
	case match.Status == domain.CaroStatusVoid:
		e.Result, e.Payout, reason = domain.CaroResultVoid, e.Stake, domain.CoinReasonCaroRefund
	case match.Winner == domain.CaroDraw:
		e.Result, e.Payout, reason = domain.CaroResultDraw, e.Stake, domain.CoinReasonCaroRefund
	case match.Winner == e.Seat:
		e.Result = domain.CaroResultWin
		if e.Stake > 0 {
			net, err := caroNet(tx, e.UserID, day)
			if err != nil {
				return zero, err
			}
			e.Net = max(0, min(e.Stake, domain.CaroDailyWinCap-net))
			e.Payout = e.Stake + e.Net
			capped = e.Net < e.Stake
		}
	default:
		e.Result, e.Net = domain.CaroResultLoss, -e.Stake
	}
	if e.Payout > 0 {
		if _, _, err := creditCoinsOnce(tx, e.UserID, int64(e.Payout), key, reason, now); err != nil {
			return zero, err
		}
	}
	if match.Mode == domain.CaroModeBot && match.IsBoss && e.Result == domain.CaroResultWin {
		first, err := aiInsertOnce(tx, &domain.CaroBossWin{UserID: e.UserID, Day: day, MatchID: match.ID, CreatedAt: now.UTC()})
		if err != nil {
			return zero, err
		}
		if first {
			e.BossBonus = domain.CaroBossFirstWinBonus
			if _, _, err := creditCoinsOnce(tx, e.UserID, int64(e.BossBonus),
				"caro:boss:"+e.UserID.String()+":"+day, domain.CoinReasonCaroBoss, now); err != nil {
				return zero, err
			}
		}
	}
	if err := tx.Model(&domain.CaroEntry{}).
		Where("match_id = ? AND user_id = ?", e.MatchID, e.UserID).
		Updates(map[string]any{
			"result": e.Result, "net": e.Net, "payout": e.Payout, "boss_bonus": e.BossBonus,
			"settled_day": day, "settled_at": now.UTC(), "unranked": e.Unranked,
		}).Error; err != nil {
		return zero, err
	}
	e.SettledDay = day
	out, err := caroResultOf(tx, e, now)
	out.Capped = capped
	return out, err
}

func caroResultOf(tx *gorm.DB, e domain.CaroEntry, now time.Time) (domain.CaroPlayerResult, error) {
	out := domain.CaroPlayerResult{
		Result: e.Result, PayoutXu: e.Payout, NetXu: e.Net, BossBonus: e.BossBonus,
		Capped: e.Result == domain.CaroResultWin && e.Net < e.Stake,
	}
	net, err := caroNet(tx, e.UserID, caroDay(now))
	if err != nil {
		return out, err
	}
	out.DailyWinXu = max(0, net)
	if e.Result == domain.CaroResultWin && !e.Unranked {
		quest, err := caroDailyQuest(tx, e.UserID, caroDay(now))
		if err != nil {
			return out, err
		}
		out.DailyQuestReady = quest.UnlockedBy(e.Result, e.SettledDay)
	}
	out.BalanceXu, err = coinBalance(tx, e.UserID)
	return out, err
}

// VoidStale refunds live matches whose heartbeat is older than cutoff, such
// as matches a stopped process was holding. keep lists matches this process
// still runs.
func (r *CaroRepository) VoidStale(ctx context.Context, cutoff time.Time, keep []uuid.UUID, now time.Time) (int, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return 0, err
	}
	q := db.Model(&domain.CaroMatch{}).
		Where("status = ? AND heartbeat_at < ?", domain.CaroStatusActive, cutoff.UTC())
	if len(keep) > 0 {
		q = q.Where("id NOT IN ?", keep)
	}
	var ids []string
	if err := q.Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	voided := 0
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			return voided, err
		}
		got, err := r.Settle(ctx, domain.CaroOutcome{MatchID: id, EndReason: domain.CaroEndVoid}, now)
		if err != nil {
			return voided, err
		}
		if !got.Already {
			voided++
		}
	}
	return voided, nil
}

// Match loads a match and its human seats.
func (r *CaroRepository) Match(ctx context.Context, id uuid.UUID) (domain.CaroMatch, []domain.CaroEntry, error) {
	var match domain.CaroMatch
	db, err := r.ready(ctx)
	if err != nil {
		return match, nil, err
	}
	err = db.Where("id = ?", id).Take(&match).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return match, nil, domain.NewCaroError(domain.CaroCodeMatchNotFound)
	}
	if err != nil {
		return match, nil, err
	}
	var entries []domain.CaroEntry
	err = db.Where("match_id = ?", id).Find(&entries).Error
	return match, entries, err
}

// Day reads one account's Caro numbers for the Vietnam day of now.
func (r *CaroRepository) Day(ctx context.Context, userID uuid.UUID, now time.Time) (domain.CaroDay, error) {
	out := domain.CaroDay{PaidByOpponent: map[string]int{}}
	db, err := r.ready(ctx)
	if err != nil {
		return out, err
	}
	if out.BalanceXu, err = coinBalance(db, userID); err != nil {
		return out, err
	}
	day := caroDay(now)
	net, err := caroNet(db, userID, day)
	if err != nil {
		return out, err
	}
	out.DailyWinXu = max(0, net)
	var paid []domain.CaroEntry
	if err := db.Select("opponent_key").
		Where("user_id = ? AND day = ? AND stake > 0 AND result <> ?", userID, day, domain.CaroResultVoid).
		Find(&paid).Error; err != nil {
		return out, err
	}
	for _, e := range paid {
		out.PaidByOpponent[e.OpponentKey]++
	}
	out.BossBonusClaimed, err = r.BossWonOn(ctx, userID, now)
	return out, err
}

// BossWonOn reports a Boss win on the Vietnam day of now.
func (r *CaroRepository) BossWonOn(ctx context.Context, userID uuid.UUID, now time.Time) (bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return false, err
	}
	var n int64
	err = db.Model(&domain.CaroBossWin{}).Where("user_id = ? AND day = ?", userID, caroDay(now)).Count(&n).Error
	return n > 0, err
}

// LastPvPFirst is who held X, and so moved first, in the latest match these two
// played. A voided match was never decided and does not count.
func (r *CaroRepository) LastPvPFirst(ctx context.Context, a, b uuid.UUID) (uuid.UUID, bool, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return uuid.Nil, false, err
	}
	var rows []domain.CaroMatch
	err = db.Select("player_x").
		Where("mode = ? AND status <> ?", domain.CaroModePvP, domain.CaroStatusVoid).
		Where("(player_x = ? AND player_o = ?) OR (player_x = ? AND player_o = ?)", a, b, b, a).
		Order("created_at DESC").Limit(1).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return uuid.Nil, false, err
	}
	return rows[0].PlayerX, true, nil
}

// WinStreak counts userID's consecutive wins against opponentKey, newest
// first, up to limit.
func (r *CaroRepository) WinStreak(ctx context.Context, userID uuid.UUID, opponentKey string, limit int) (int, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return 0, err
	}
	var rows []domain.CaroEntry
	if err := db.Select("result").
		Where("user_id = ? AND opponent_key = ? AND result IN ?", userID, opponentKey,
			[]string{domain.CaroResultWin, domain.CaroResultLoss, domain.CaroResultDraw}).
		Order("settled_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return 0, err
	}
	streak := 0
	for _, row := range rows {
		if row.Result != domain.CaroResultWin {
			break
		}
		streak++
	}
	return streak, nil
}

// deleteUserCaroRows removes this account from Caro. A match shared with
// another player stays for them with this seat blanked.
func deleteUserCaroRows(tx *gorm.DB, userID uuid.UUID) error {
	if !tx.Migrator().HasTable(&domain.CaroEntry{}) {
		return nil
	}
	if tx.Migrator().HasTable(&domain.CaroInvite{}) {
		if err := tx.Where("id IN (?)", tx.Model(&domain.CaroInvite{}).Select("match_id").Where("inviter_user_id = ?", userID)).
			Delete(&domain.CaroMatch{}).Error; err != nil {
			return err
		}
		if err := tx.Where("inviter_user_id = ?", userID).Delete(&domain.CaroInvite{}).Error; err != nil {
			return err
		}
	}
	if err := tx.Model(&domain.CaroEntry{}).
		Where("opponent_key = ?", domain.CaroUserOpponentKey(userID)).
		Update("opponent_key", domain.CaroDeletedOpponentKey).Error; err != nil {
		return err
	}
	if err := tx.Where("user_id = ?", userID).Delete(&domain.CaroEntry{}).Error; err != nil {
		return err
	}
	if err := tx.Where("user_id = ?", userID).Delete(&domain.CaroBossWin{}).Error; err != nil {
		return err
	}
	for _, model := range []any{&domain.CaroDailyQuestClaim{}, &domain.CaroWeeklyStat{}} {
		if !tx.Migrator().HasTable(model) {
			continue
		}
		if err := tx.Where("user_id = ?", userID).Delete(model).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("mode = ? AND player_x = ?", domain.CaroModeBot, userID).Delete(&domain.CaroMatch{}).Error; err != nil {
		return err
	}
	for _, column := range []string{"player_x", "player_o"} {
		if err := tx.Model(&domain.CaroMatch{}).Where(column+" = ?", userID).Update(column, uuid.Nil).Error; err != nil {
			return err
		}
	}
	return nil
}
