package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// ErrAIQuizAnswered means today's question already has an answer.
	ErrAIQuizAnswered = errors.New("quiz already answered today")
	// ErrAIQuizBadOption means the index is not one of today's options.
	ErrAIQuizBadOption = errors.New("quiz option out of range")
	// ErrAIWashNotFound covers an unknown, replaced, or another account's session.
	ErrAIWashNotFound = errors.New("wash session not found")
	// ErrAIWashCompleted means the session was already finished.
	ErrAIWashCompleted = errors.New("wash session already completed")
	// ErrAIWashExpired means the session was left open past its lifetime.
	ErrAIWashExpired = errors.New("wash session expired")
)

// AIWashTooEarlyError is a completion before MinSeconds have passed.
type AIWashTooEarlyError struct{ RemainingSeconds int }

func (e *AIWashTooEarlyError) Error() string {
	return fmt.Sprintf("wash session needs %d more seconds", e.RemainingSeconds)
}

// AIActivityRepository stores the AI Companion activities. Every write locks
// the account row first, so two requests cannot both read the same daily cap,
// and every xu credit goes through a fixed user_coin_ledger id.
type AIActivityRepository struct{ db *gorm.DB }

func NewAIActivityRepository(db *gorm.DB) *AIActivityRepository {
	return &AIActivityRepository{db: db}
}

// AIFriendshipChange is a friendship after one interaction.
type AIFriendshipChange struct {
	Persona string
	Points  int
	Level   int
	// PointsAdded is 0 when the daily cap is reached and on a replay.
	PointsAdded int
	DailyPoints int
	LeveledUp   bool
	// MilestoneCoins is the xu paid by levels reached in this call.
	MilestoneCoins int64
}

// AIActivityState is what one account has done today.
type AIActivityState struct {
	Friendships map[string]domain.UserAIFriendship
	QuizAnswer  *domain.AIQuizAnswer
	LostClaim   *domain.AILostItemClaim
	RoomVisit   *domain.AIRoomVisit
	// WashRewarded is true when today's face wash xu has been paid.
	WashRewarded bool
	CoinBalance  int64
}

// State reads today's progress. It writes nothing.
func (r *AIActivityRepository) State(ctx context.Context, userID uuid.UUID, now time.Time) (AIActivityState, error) {
	var out AIActivityState
	if r == nil || r.db == nil {
		return out, fmt.Errorf("database not configured")
	}
	db := r.db.WithContext(ctx)
	day := domain.AIActivityDay(now)
	friendships, err := aiFriendships(db, userID)
	if err != nil {
		return out, err
	}
	out.Friendships = friendships
	if out.QuizAnswer, err = aiDayRow[domain.AIQuizAnswer](db, userID, day); err != nil {
		return out, err
	}
	if out.LostClaim, err = aiDayRow[domain.AILostItemClaim](db, userID, day); err != nil {
		return out, err
	}
	if out.RoomVisit, err = aiDayRow[domain.AIRoomVisit](db, userID, day); err != nil {
		return out, err
	}
	var paid int64
	if err := db.Model(&domain.UserCoinLedger{}).
		Where("id = ?", aiWashCoinKey(userID, day)).Count(&paid).Error; err != nil {
		return out, err
	}
	out.WashRewarded = paid > 0
	out.CoinBalance, err = coinBalance(db, userID)
	return out, err
}

// AIQuizResult is an accepted answer.
type AIQuizResult struct {
	Question   domain.AIQuizQuestion
	Answer     domain.AIQuizAnswer
	Coins      int64
	Balance    int64
	Friendship AIFriendshipChange
}

// AnswerQuiz records today's answer, pays it, and credits the host persona.
func (r *AIActivityRepository) AnswerQuiz(ctx context.Context, userID uuid.UUID, option int, now time.Time) (AIQuizResult, error) {
	question, host := domain.AIDailyQuiz(now)
	out := AIQuizResult{Question: question}
	if option < 0 || option >= len(question.Options) {
		return out, ErrAIQuizBadOption
	}
	day := domain.AIActivityDay(now)
	err := r.locked(ctx, userID, func(tx *gorm.DB) error {
		correct := option == question.Correct
		amount := domain.AIQuizWrongCoins
		if correct {
			amount = domain.AIQuizCorrectCoins
		}
		out.Answer = domain.AIQuizAnswer{
			UserID: userID, Day: day, QuestionID: question.ID, HostPersona: host.ID,
			SelectedIndex: option, Correct: correct, Coins: amount, CreatedAt: now.UTC(),
		}
		inserted, err := aiInsertOnce(tx, &out.Answer)
		if err != nil {
			return err
		}
		if !inserted {
			return ErrAIQuizAnswered
		}
		balance, paid, err := creditCoinsOnce(tx, userID, amount,
			"ai_quiz_daily:"+userID.String()+":"+day, domain.CoinReasonAIQuizDaily, now)
		if err != nil {
			return err
		}
		if paid {
			out.Coins = amount
		}
		out.Balance = balance
		out.Friendship, err = awardAIFriendship(tx, userID, host.ID, domain.AIFriendXPQuiz, now)
		if err != nil {
			return err
		}
		return aiRebalance(tx, userID, out.Friendship, &out.Balance)
	})
	return out, err
}

// AILostItemResult is a claim of today's item.
type AILostItemResult struct {
	Claim          domain.AILostItemClaim
	AlreadyClaimed bool
	Coins          int64
	Balance        int64
	Friendship     AIFriendshipChange
}

// ClaimLostItem returns today's item to its owner. A second claim pays nothing.
func (r *AIActivityRepository) ClaimLostItem(ctx context.Context, userID uuid.UUID, now time.Time) (AILostItemResult, error) {
	var out AILostItemResult
	day := domain.AIActivityDay(now)
	item, owner, _ := domain.AIDailyLostItem(userID, now, 0)
	err := r.locked(ctx, userID, func(tx *gorm.DB) error {
		row := domain.AILostItemClaim{
			UserID: userID, Day: day, ItemID: item.ID, OwnerPersona: owner.ID, CreatedAt: now.UTC(),
		}
		inserted, err := aiInsertOnce(tx, &row)
		if err != nil {
			return err
		}
		if !inserted {
			stored, err := aiDayRow[domain.AILostItemClaim](tx, userID, day)
			if err != nil {
				return err
			}
			if stored == nil {
				return fmt.Errorf("lost item claim vanished")
			}
			out.Claim, out.AlreadyClaimed = *stored, true
			if out.Friendship, err = readAIFriendship(tx, userID, stored.OwnerPersona, day); err != nil {
				return err
			}
			out.Balance, err = coinBalance(tx, userID)
			return err
		}
		out.Claim = row
		balance, paid, err := creditCoinsOnce(tx, userID, domain.AILostItemCoins,
			"ai_lost_item_daily:"+userID.String()+":"+day, domain.CoinReasonAILostItemDaily, now)
		if err != nil {
			return err
		}
		if paid {
			out.Coins = domain.AILostItemCoins
		}
		out.Balance = balance
		out.Friendship, err = awardAIFriendship(tx, userID, owner.ID, domain.AIFriendXPLostItem, now)
		if err != nil {
			return err
		}
		return aiRebalance(tx, userID, out.Friendship, &out.Balance)
	})
	return out, err
}

// StartWash opens a face wash session, replacing any unfinished one.
// rewarded reports whether today's xu is already paid.
func (r *AIActivityRepository) StartWash(ctx context.Context, userID uuid.UUID, persona string, now time.Time) (session domain.AIWashSession, rewarded bool, err error) {
	err = r.locked(ctx, userID, func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ? AND completed_at IS NULL", userID).
			Delete(&domain.AIWashSession{}).Error; err != nil {
			return err
		}
		session = domain.AIWashSession{
			ID: uuid.New(), UserID: userID, Persona: persona,
			// Postgres keeps microseconds; store what the response will show.
			StartedAt:     now.UTC().Truncate(time.Millisecond),
			TargetSeconds: domain.AIWashTargetSeconds,
			MinSeconds:    domain.AIWashMinSeconds,
		}
		if err := tx.Omit(clause.Associations).Create(&session).Error; err != nil {
			return err
		}
		var paid int64
		if err := tx.Model(&domain.UserCoinLedger{}).
			Where("id = ?", aiWashCoinKey(userID, domain.AIActivityDay(now))).Count(&paid).Error; err != nil {
			return err
		}
		rewarded = paid > 0
		return nil
	})
	return session, rewarded, err
}

// AIWashResult is a finished face wash.
type AIWashResult struct {
	Persona    string
	Coins      int64
	Balance    int64
	Friendship AIFriendshipChange
}

// CompleteWash finishes a session once at least MinSeconds have passed. The
// first completion of the Vietnam day pays; later ones still succeed.
func (r *AIActivityRepository) CompleteWash(ctx context.Context, userID, sessionID uuid.UUID, now time.Time) (AIWashResult, error) {
	var out AIWashResult
	day := domain.AIActivityDay(now)
	err := r.locked(ctx, userID, func(tx *gorm.DB) error {
		var s domain.AIWashSession
		err := tx.Where("id = ? AND user_id = ?", sessionID, userID).Take(&s).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAIWashNotFound
		}
		if err != nil {
			return err
		}
		if s.CompletedAt != nil {
			return ErrAIWashCompleted
		}
		elapsed := now.Sub(s.StartedAt)
		if wait := time.Duration(s.MinSeconds)*time.Second - elapsed; wait > 0 {
			remaining := int(math.Ceil(wait.Seconds()))
			return &AIWashTooEarlyError{RemainingSeconds: min(remaining, s.MinSeconds)}
		}
		if elapsed > domain.AIWashSessionTTL {
			return ErrAIWashExpired
		}
		done := now.UTC()
		res := tx.Model(&domain.AIWashSession{}).
			Where("id = ? AND completed_at IS NULL", s.ID).Update("completed_at", done)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrAIWashCompleted
		}
		out.Persona = s.Persona
		balance, paid, err := creditCoinsOnce(tx, userID, domain.AIWashTimerCoins,
			aiWashCoinKey(userID, day), domain.CoinReasonAIWashTimerDaily, now)
		if err != nil {
			return err
		}
		if paid {
			out.Coins = domain.AIWashTimerCoins
		}
		out.Balance = balance
		out.Friendship, err = awardAIFriendship(tx, userID, s.Persona, domain.AIFriendXPWash, now)
		if err != nil {
			return err
		}
		return aiRebalance(tx, userID, out.Friendship, &out.Balance)
	})
	return out, err
}

// AIRoomGreetResult is a greeting of today's room visitor.
type AIRoomGreetResult struct {
	Persona        string
	AlreadyGreeted bool
	Balance        int64
	Friendship     AIFriendshipChange
}

// AIRoomVisitor is today's visitor for this account: the greeted persona once
// greeted, otherwise the best friend as of the start of the day.
func AIRoomVisitor(userID uuid.UUID, now time.Time, friendships map[string]domain.UserAIFriendship, visit *domain.AIRoomVisit) domain.AICompanion {
	if visit != nil {
		if c, ok := domain.AICompanionByID(visit.Persona); ok {
			return c
		}
	}
	day := domain.AIActivityDay(now)
	points := make(map[string]int, len(friendships))
	for persona, f := range friendships {
		points[persona] = f.Points - f.DailyPointsOn(day)
	}
	return domain.AIRoomVisitorFor(userID, now, points)
}

// GreetRoomVisitor greets today's visitor once per Vietnam day.
func (r *AIActivityRepository) GreetRoomVisitor(ctx context.Context, userID uuid.UUID, now time.Time) (AIRoomGreetResult, error) {
	var out AIRoomGreetResult
	day := domain.AIActivityDay(now)
	err := r.locked(ctx, userID, func(tx *gorm.DB) error {
		visit, err := aiDayRow[domain.AIRoomVisit](tx, userID, day)
		if err != nil {
			return err
		}
		friendships, err := aiFriendships(tx, userID)
		if err != nil {
			return err
		}
		visitor := AIRoomVisitor(userID, now, friendships, visit)
		out.Persona = visitor.ID
		inserted := false
		if visit == nil {
			inserted, err = aiInsertOnce(tx, &domain.AIRoomVisit{
				UserID: userID, Day: day, Persona: visitor.ID, CreatedAt: now.UTC(),
			})
			if err != nil {
				return err
			}
		}
		if inserted {
			out.Friendship, err = awardAIFriendship(tx, userID, visitor.ID, domain.AIFriendXPRoomVisit, now)
		} else {
			out.AlreadyGreeted = true
			out.Friendship, err = readAIFriendship(tx, userID, visitor.ID, day)
		}
		if err != nil {
			return err
		}
		out.Balance, err = coinBalance(tx, userID)
		return err
	})
	return out, err
}

// AILobbyGreetResult is a lobby greeting of a persona.
type AILobbyGreetResult struct {
	// Counted is true only for the first greeting of that persona today.
	Counted    bool
	Balance    int64
	Friendship AIFriendshipChange
}

// GreetInLobby credits one lobby greeting per persona and Vietnam day.
func (r *AIActivityRepository) GreetInLobby(ctx context.Context, userID uuid.UUID, persona string, now time.Time) (AILobbyGreetResult, error) {
	var out AILobbyGreetResult
	if _, ok := domain.AICompanionByID(persona); !ok {
		return out, fmt.Errorf("unknown companion %q", persona)
	}
	day := domain.AIActivityDay(now)
	err := r.locked(ctx, userID, func(tx *gorm.DB) error {
		inserted, err := aiInsertOnce(tx, &domain.AILobbyGreet{
			UserID: userID, Day: day, Persona: persona, CreatedAt: now.UTC(),
		})
		if err != nil || !inserted {
			return err
		}
		out.Counted = true
		out.Friendship, err = awardAIFriendship(tx, userID, persona, domain.AIFriendXPLobbyGreet, now)
		if err != nil {
			return err
		}
		out.Balance, err = coinBalance(tx, userID)
		return err
	})
	return out, err
}

func (r *AIActivityRepository) locked(ctx context.Context, userID uuid.UUID, fn func(tx *gorm.DB) error) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("database not configured")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockDailyQuestUser(tx, userID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func aiWashCoinKey(userID uuid.UUID, day string) string {
	return "ai_wash_timer_daily:" + userID.String() + ":" + day
}

// aiInsertOnce inserts row and reports false when its key already exists.
func aiInsertOnce(tx *gorm.DB, row any) (bool, error) {
	res := tx.Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(row)
	return res.RowsAffected > 0, res.Error
}

// aiDayRow loads the account's row for day, or nil.
func aiDayRow[T any](db *gorm.DB, userID uuid.UUID, day string) (*T, error) {
	var rows []T
	if err := db.Where("user_id = ? AND day = ?", userID, day).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

func aiFriendships(db *gorm.DB, userID uuid.UUID) (map[string]domain.UserAIFriendship, error) {
	var rows []domain.UserAIFriendship
	if err := db.Where("user_id = ?", userID).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]domain.UserAIFriendship, len(rows))
	for _, row := range rows {
		out[row.Persona] = row
	}
	return out, nil
}

func readAIFriendship(tx *gorm.DB, userID uuid.UUID, persona, day string) (AIFriendshipChange, error) {
	all, err := aiFriendships(tx, userID)
	if err != nil {
		return AIFriendshipChange{}, err
	}
	f := all[persona]
	return AIFriendshipChange{
		Persona: persona, Points: f.Points, Level: max(f.Level, 1), DailyPoints: f.DailyPointsOn(day),
	}, nil
}

// awardAIFriendship adds up to xp points within the daily cap and pays each
// level reached. The caller holds the account lock.
func awardAIFriendship(tx *gorm.DB, userID uuid.UUID, persona string, xp int, now time.Time) (AIFriendshipChange, error) {
	day := domain.AIActivityDay(now)
	at := now.UTC()
	if _, err := aiInsertOnce(tx, &domain.UserAIFriendship{
		UserID: userID, Persona: persona, Level: 1, LastInteractionAt: at, UpdatedAt: at,
	}); err != nil {
		return AIFriendshipChange{}, err
	}
	var f domain.UserAIFriendship
	if err := tx.Where("user_id = ? AND persona = ?", userID, persona).Take(&f).Error; err != nil {
		return AIFriendshipChange{}, err
	}
	daily := f.DailyPointsOn(day)
	added := max(0, min(xp, domain.AIFriendDailyXPCap-daily))
	out := AIFriendshipChange{
		Persona: persona, Points: f.Points + added, PointsAdded: added, DailyPoints: daily + added,
	}
	out.Level = max(f.Level, domain.AIFriendshipLevelFor(out.Points))
	out.LeveledUp = out.Level > f.Level
	for _, step := range domain.AIFriendshipLevels() {
		if step.Level <= f.Level || step.Level > out.Level || step.Coins <= 0 {
			continue
		}
		key := fmt.Sprintf("ai_friend_lvl:%s:%s:%d", userID, persona, step.Level)
		_, paid, err := creditCoinsOnce(tx, userID, step.Coins, key, domain.CoinReasonAIFriendshipLvl, now)
		if err != nil {
			return AIFriendshipChange{}, err
		}
		if paid {
			out.MilestoneCoins += step.Coins
		}
	}
	err := tx.Model(&domain.UserAIFriendship{}).
		Where("user_id = ? AND persona = ?", userID, persona).
		Updates(map[string]any{
			"points": out.Points, "level": out.Level,
			"daily_points_day": day, "daily_points": out.DailyPoints,
			"last_interaction_at": at, "updated_at": at,
		}).Error
	return out, err
}

// aiRebalance refreshes balance after a milestone paid on top of the activity.
func aiRebalance(tx *gorm.DB, userID uuid.UUID, change AIFriendshipChange, balance *int64) error {
	if change.MilestoneCoins == 0 {
		return nil
	}
	current, err := coinBalance(tx, userID)
	if err != nil {
		return err
	}
	*balance = current
	return nil
}
