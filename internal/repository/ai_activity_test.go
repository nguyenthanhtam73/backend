package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openAIActivitySQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:ai_repo_"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.UserCoinWallet{}, &domain.UserCoinLedger{}); err != nil {
		t.Fatal(err)
	}
	if err := applyAIActivities(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func aiUser(t *testing.T, db *gorm.DB) uuid.UUID {
	t.Helper()
	return dailyQuestUser(t, db).ID
}

func aiLedger(t *testing.T, db *gorm.DB, userID uuid.UUID, reason string) (count, sum int64) {
	t.Helper()
	var rows []domain.UserCoinLedger
	if err := db.Where("user_id = ? AND reason = ?", userID, reason).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		sum += r.Amount
	}
	return int64(len(rows)), sum
}

func TestAIFriendshipCapAndLevels(t *testing.T) {
	db := openAIActivitySQLite(t)
	repo := NewAIActivityRepository(db)
	ctx := context.Background()
	user := aiUser(t, db)
	persona := domain.AICompanionTra
	award := func(xp int, at time.Time) AIFriendshipChange {
		t.Helper()
		var got AIFriendshipChange
		err := repo.locked(ctx, user, func(tx *gorm.DB) error {
			var err error
			got, err = awardAIFriendship(tx, user, persona, xp, at)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	day := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	for i, want := range []int{10, 10, 10, 0, 0} {
		got := award(10, day)
		if got.PointsAdded != want {
			t.Fatalf("award %d added %d, want %d", i, got.PointsAdded, want)
		}
	}
	// 30 points today reached level 2.
	if n, sum := aiLedger(t, db, user, domain.CoinReasonAIFriendshipLvl); n != 1 || sum != 10 {
		t.Fatalf("level 2 ledger %d %d", n, sum)
	}
	// 23:59 is still the same Vietnam day; 00:00 is a new one.
	if got := award(5, time.Date(2026, 3, 4, 23, 59, 0, 0, streaktime.Location)); got.PointsAdded != 0 {
		t.Fatalf("same day added %d", got.PointsAdded)
	}
	if got := award(5, time.Date(2026, 3, 5, 0, 0, 0, 0, streaktime.Location)); got.PointsAdded != 5 || got.DailyPoints != 5 || got.Points != 35 {
		t.Fatalf("next day %+v", got)
	}

	levels := map[int]int{}
	var paid int64 = 10
	for d := 1; d <= 12; d++ {
		at := day.AddDate(0, 0, d)
		for i := 0; i < 4; i++ {
			got := award(10, at)
			paid += got.MilestoneCoins
			if got.DailyPoints > domain.AIFriendDailyXPCap {
				t.Fatalf("daily %d", got.DailyPoints)
			}
			if got.LeveledUp {
				levels[got.Level]++
			} else if got.MilestoneCoins != 0 {
				t.Fatalf("paid without a level up %+v", got)
			}
		}
	}
	if levels[3] != 1 || levels[4] != 1 || levels[5] != 1 || paid != 10+15+20+30 {
		t.Fatalf("levels %v paid %d", levels, paid)
	}
	if n, sum := aiLedger(t, db, user, domain.CoinReasonAIFriendshipLvl); n != 4 || sum != 75 {
		t.Fatalf("milestone ledger %d %d", n, sum)
	}

	// Even if the stored level were lost, the fixed ledger ids pay only once.
	if err := db.Model(&domain.UserAIFriendship{}).Where("user_id = ?", user).Update("level", 1).Error; err != nil {
		t.Fatal(err)
	}
	got := award(10, day.AddDate(0, 0, 40))
	if got.Level != 5 || got.MilestoneCoins != 0 {
		t.Fatalf("replayed milestones %+v", got)
	}
	if _, sum := aiLedger(t, db, user, domain.CoinReasonAIFriendshipLvl); sum != 75 {
		t.Fatalf("double pay %d", sum)
	}
}

func TestAIFriendshipOneInteractionCanCrossALevel(t *testing.T) {
	db := openAIActivitySQLite(t)
	repo := NewAIActivityRepository(db)
	user := aiUser(t, db)
	now := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	_, host := domain.AIDailyQuiz(now)
	if err := db.Create(&domain.UserAIFriendship{
		UserID: user, Persona: host.ID, Points: 75, Level: 2, LastInteractionAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	q, _ := domain.AIDailyQuiz(now)
	got, err := repo.AnswerQuiz(context.Background(), user, q.Correct, now)
	if err != nil {
		t.Fatal(err)
	}
	f := got.Friendship
	if !f.LeveledUp || f.Level != 3 || f.MilestoneCoins != 15 || got.Coins != 10 || got.Balance != 25 {
		t.Fatalf("%+v", got)
	}
}

func TestAIRoomVisitorKeepsStartOfDayChoice(t *testing.T) {
	db := openAIActivitySQLite(t)
	repo := NewAIActivityRepository(db)
	ctx := context.Background()
	user := aiUser(t, db)
	now := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	if err := db.Create(&domain.UserAIFriendship{
		UserID: user, Persona: domain.AICompanionCam, Points: 20, Level: 1, LastInteractionAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	visitor := func(at time.Time) string {
		state, err := repo.State(ctx, user, at)
		if err != nil {
			t.Fatal(err)
		}
		return AIRoomVisitor(user, at, state.Friendships, state.RoomVisit).ID
	}
	if got := visitor(now); got != domain.AICompanionCam {
		t.Fatalf("visitor %s", got)
	}
	// Washing with May twice passes Cam today, but the visitor stays put.
	for i := 0; i < 3; i++ {
		s, _, err := repo.StartWash(ctx, user, domain.AICompanionMay, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.CompleteWash(ctx, user, s.ID, now.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if got := visitor(now.Add(time.Hour)); got != domain.AICompanionCam {
		t.Fatalf("visitor changed mid-day to %s", got)
	}
	if got := visitor(now.AddDate(0, 0, 1)); got != domain.AICompanionMay {
		t.Fatalf("next day visitor %s", got)
	}
}

func TestAILobbyGreetCountsOncePerPersonaPerDay(t *testing.T) {
	db := openAIActivitySQLite(t)
	repo := NewAIActivityRepository(db)
	ctx := context.Background()
	user := aiUser(t, db)
	now := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	greet := func(persona string, at time.Time) AILobbyGreetResult {
		got, err := repo.GreetInLobby(ctx, user, persona, at)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := greet(domain.AICompanionMay, now); !got.Counted || got.Friendship.PointsAdded != 5 {
		t.Fatalf("first %+v", got)
	}
	if got := greet(domain.AICompanionMay, now.Add(time.Hour)); got.Counted {
		t.Fatalf("again %+v", got)
	}
	if got := greet(domain.AICompanionCam, now); !got.Counted {
		t.Fatalf("other persona %+v", got)
	}
	if got := greet(domain.AICompanionMay, now.AddDate(0, 0, 1)); !got.Counted || got.Friendship.Points != 10 {
		t.Fatalf("next day %+v", got)
	}
	if _, err := repo.GreetInLobby(ctx, user, "be_na", now); err == nil {
		t.Fatal("unknown persona")
	}
}

func TestAIActivitiesAreDeletedWithTheAccount(t *testing.T) {
	db := openAIActivitySQLite(t)
	user, other := aiUser(t, db), aiUser(t, db)
	aiFillAccount(t, db, user)
	aiFillAccount(t, db, other)
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteUserRoomSharedRows(tx, user) }); err != nil {
		t.Fatal(err)
	}
	aiAssertRows(t, db, user, false)
	aiAssertRows(t, db, other, true)
}

// aiFillAccount leaves at least one row in every activity table.
func aiFillAccount(t *testing.T, db *gorm.DB, userID uuid.UUID) {
	t.Helper()
	repo := NewAIActivityRepository(db)
	ctx := context.Background()
	now := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	if _, err := repo.AnswerQuiz(ctx, userID, 0, now); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ClaimLostItem(ctx, userID, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.StartWash(ctx, userID, domain.AICompanionMay, now); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GreetRoomVisitor(ctx, userID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GreetInLobby(ctx, userID, domain.AICompanionCam, now); err != nil {
		t.Fatal(err)
	}
}

func aiAssertRows(t *testing.T, db *gorm.DB, userID uuid.UUID, present bool) {
	t.Helper()
	for _, model := range aiActivityModels() {
		var n int64
		if err := db.Model(model).Where("user_id = ?", userID).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		if (n > 0) != present {
			t.Fatalf("%T has %d rows, want present=%v", model, n, present)
		}
	}
}

func TestAIActivityMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/051_ai_companion_activities.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(up) != aiActivitySQL {
		t.Fatal("migrations/051 and the boot step differ")
	}
}

func TestAIWashErrors(t *testing.T) {
	db := openAIActivitySQLite(t)
	repo := NewAIActivityRepository(db)
	ctx := context.Background()
	user := aiUser(t, db)
	now := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	s, rewarded, err := repo.StartWash(ctx, user, domain.AICompanionSuong, now)
	if err != nil || rewarded || s.TargetSeconds != 60 || s.MinSeconds != 55 {
		t.Fatalf("start %+v %v %v", s, rewarded, err)
	}
	var early *AIWashTooEarlyError
	if _, err := repo.CompleteWash(ctx, user, s.ID, now); !errors.As(err, &early) || early.RemainingSeconds != 55 {
		t.Fatalf("instant %v", err)
	}
	// A clock that moved backwards never asks for more than the minimum.
	if _, err := repo.CompleteWash(ctx, user, s.ID, now.Add(-time.Minute)); !errors.As(err, &early) || early.RemainingSeconds != 55 {
		t.Fatalf("backwards %v", err)
	}
	if _, err := repo.CompleteWash(ctx, user, s.ID, now.Add(domain.AIWashSessionTTL+time.Second)); !errors.Is(err, ErrAIWashExpired) {
		t.Fatalf("expired %v", err)
	}
	got, err := repo.CompleteWash(ctx, user, s.ID, now.Add(55*time.Second))
	if err != nil || got.Coins != 5 || got.Persona != domain.AICompanionSuong {
		t.Fatalf("complete %+v %v", got, err)
	}
}
