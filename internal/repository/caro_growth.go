package repository

import (
	"context"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func caroWeek(t time.Time) string { return streaktime.WeekStart(t).Format("2006-01-02") }

// DailyQuest reads userID's quest for the Vietnam day of now.
func (r *CaroRepository) DailyQuest(ctx context.Context, userID uuid.UUID, now time.Time) (domain.CaroDailyQuest, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return domain.CaroDailyQuest{}, err
	}
	return caroDailyQuest(db, userID, caroDay(now))
}

func caroDailyQuest(tx *gorm.DB, userID uuid.UUID, day string) (domain.CaroDailyQuest, error) {
	var zero domain.CaroDailyQuest
	var wins int64
	if err := tx.Model(&domain.CaroEntry{}).
		Where("user_id = ? AND settled_day = ? AND result = ? AND unranked = ?", userID, day, domain.CaroResultWin, false).
		Count(&wins).Error; err != nil {
		return zero, err
	}
	var claims []domain.CaroDailyQuestClaim
	if err := tx.Where("user_id = ? AND day_vn = ?", userID, day).Limit(1).Find(&claims).Error; err != nil {
		return zero, err
	}
	var claimedAt *time.Time
	if len(claims) > 0 {
		at := claims[0].ClaimedAt.UTC()
		claimedAt = &at
	}
	return domain.NewCaroDailyQuest(day, int(wins), claimedAt), nil
}

// ClaimDailyQuest pays today's quest once and returns the new balance. The
// account row lock serializes claims, the (user_id, day_vn) key allows one
// claim, and the ledger id allows one credit.
func (r *CaroRepository) ClaimDailyQuest(ctx context.Context, userID uuid.UUID, now time.Time) (domain.CaroDailyQuest, int64, error) {
	var quest domain.CaroDailyQuest
	var balance int64
	db, err := r.ready(ctx)
	if err != nil {
		return quest, 0, err
	}
	day := caroDay(now)
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockDailyQuestUser(tx, userID); err != nil {
			return err
		}
		state, err := caroDailyQuest(tx, userID, day)
		if err != nil {
			return err
		}
		if state.Claimed {
			return domain.NewCaroError(domain.CaroCodeQuestClaimed)
		}
		if !state.Completed {
			return domain.NewCaroError(domain.CaroCodeQuestNotReady)
		}
		// Postgres keeps microseconds, so later reads return this same value.
		at := now.UTC().Truncate(time.Microsecond)
		res := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "day_vn"}},
			DoNothing: true,
		}).Omit(clause.Associations).Create(&domain.CaroDailyQuestClaim{
			UserID: userID, DayVN: day, RewardXu: domain.CaroDailyQuestRewardXu, ClaimedAt: at,
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domain.NewCaroError(domain.CaroCodeQuestClaimed)
		}
		got, paid, err := creditCoinsOnce(tx, userID, domain.CaroDailyQuestRewardXu,
			"caro:quest:"+userID.String()+":"+day, domain.CoinReasonCaroDailyQuest, now)
		if err != nil {
			return err
		}
		if !paid {
			return domain.NewCaroError(domain.CaroCodeQuestClaimed)
		}
		balance = got
		quest = domain.NewCaroDailyQuest(day, state.WinsToday, &at)
		return nil
	})
	if err != nil {
		return domain.CaroDailyQuest{}, 0, err
	}
	return quest, balance, nil
}

// recordCaroWeekly counts one settled seat in the week of now. Settle calls it
// only after claiming the live match, inside that transaction, so a match is
// counted once however often its settlement is retried. A void counts nothing.
func recordCaroWeekly(tx *gorm.DB, userID uuid.UUID, result, nickname string, now time.Time) error {
	row := domain.CaroWeeklyStat{UserID: userID, WeekKey: caroWeek(now), Nickname: nickname, UpdatedAt: now.UTC()}
	set := map[string]any{"updated_at": now.UTC()}
	switch result {
	case domain.CaroResultWin:
		row.Wins, row.CurrentStreak, row.BestStreak = 1, 1, 1
		set["wins"] = gorm.Expr("caro_weekly_stats.wins + 1")
		set["current_streak"] = gorm.Expr("caro_weekly_stats.current_streak + 1")
		set["best_streak"] = gorm.Expr("CASE WHEN caro_weekly_stats.current_streak + 1 > caro_weekly_stats.best_streak " +
			"THEN caro_weekly_stats.current_streak + 1 ELSE caro_weekly_stats.best_streak END")
	case domain.CaroResultLoss:
		row.Losses = 1
		set["losses"] = gorm.Expr("caro_weekly_stats.losses + 1")
		set["current_streak"] = 0
	case domain.CaroResultDraw:
		row.Draws = 1
		set["draws"] = gorm.Expr("caro_weekly_stats.draws + 1")
	default:
		return nil
	}
	if nickname != "" {
		set["nickname"] = nickname
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "week_key"}},
		DoUpdates: clause.Assignments(set),
	}).Omit(clause.Associations).Create(&row).Error
}

// caroBoardSQL ranks the public board of one week and returns the first ranks
// plus one account's own row. @example.com test accounts are not ranked.
const caroBoardSQL = `SELECT place AS "rank", user_id, nickname, display_name, wins, current_streak, best_streak
FROM (
    SELECT s.user_id, s.nickname, u.display_name, s.wins, s.current_streak, s.best_streak,
        ROW_NUMBER() OVER (
            ORDER BY s.wins DESC, s.best_streak DESC, s.current_streak DESC, s.updated_at ASC, s.user_id ASC
        ) AS place
    FROM caro_weekly_stats s
    JOIN users u ON u.id = s.user_id
    WHERE s.week_key = ? AND s.wins > 0 AND u.deleted_at IS NULL AND LOWER(u.email) NOT LIKE '%@example.com'
) ranked
WHERE place <= ? OR user_id = ?
ORDER BY place`

func caroBoard(db *gorm.DB, week string, limit int, userID uuid.UUID) ([]domain.CaroStanding, error) {
	var rows []domain.CaroStanding
	err := db.Raw(caroBoardSQL, week, limit, userID).Scan(&rows).Error
	return rows, err
}

// WeekBoard is the first limit places of the week of now, and userID's own
// standing whether or not it is among them.
func (r *CaroRepository) WeekBoard(ctx context.Context, userID uuid.UUID, limit int, now time.Time) ([]domain.CaroStanding, domain.CaroStanding, error) {
	me := domain.CaroStanding{UserID: userID}
	db, err := r.ready(ctx)
	if err != nil {
		return nil, me, err
	}
	week := caroWeek(now)
	rows, err := caroBoard(db, week, limit, userID)
	if err != nil {
		return nil, me, err
	}
	top := make([]domain.CaroStanding, 0, len(rows))
	ranked := false
	for _, row := range rows {
		if row.Rank <= limit {
			top = append(top, row)
		}
		if row.UserID == userID {
			me, ranked = row, true
		}
	}
	if ranked {
		return top, me, nil
	}
	var own []domain.CaroWeeklyStat
	if err := db.Where("user_id = ? AND week_key = ?", userID, week).Limit(1).Find(&own).Error; err != nil {
		return nil, me, err
	}
	if len(own) > 0 {
		me.Nickname, me.Wins = own[0].Nickname, own[0].Wins
		me.CurrentStreak, me.BestStreak = own[0].CurrentStreak, own[0].BestStreak
	}
	return top, me, nil
}

// WeekBadges is every account the lobby marks in the week of now, in two
// queries however many people are online.
func (r *CaroRepository) WeekBadges(ctx context.Context, now time.Time) (map[uuid.UUID]domain.CaroBadge, error) {
	db, err := r.ready(ctx)
	if err != nil {
		return nil, err
	}
	week := caroWeek(now)
	podium, err := caroBoard(db, week, domain.CaroWeeklyPodium, uuid.Nil)
	if err != nil {
		return nil, err
	}
	var streaks []domain.CaroWeeklyStat
	if err := db.Select("user_id", "current_streak").
		Where("week_key = ? AND current_streak >= ?", week, domain.CaroStreakBadgeMin).
		Find(&streaks).Error; err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]domain.CaroBadge, len(podium)+len(streaks))
	for _, row := range podium {
		out[row.UserID] = domain.CaroBadge{WeeklyRank: row.Rank}
	}
	for _, row := range streaks {
		badge := out[row.UserID]
		badge.WinStreak = row.CurrentStreak
		out[row.UserID] = badge
	}
	return out, nil
}
