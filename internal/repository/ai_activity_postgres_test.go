package repository

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var aiActivityTables = []string{
	"user_ai_friendships", "ai_quiz_answers", "ai_lost_item_claims",
	"ai_wash_sessions", "ai_room_visits", "ai_lobby_greets",
}

func aiMigrationFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../../migrations/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAIActivityPostgresMigration(t *testing.T) {
	db := openDailyQuestPostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	assertSchema := func() {
		t.Helper()
		for _, model := range aiActivityModels() {
			if !db.Migrator().HasTable(model) {
				t.Fatalf("missing table for %T", model)
			}
			stmt := &gorm.Statement{DB: db}
			if err := stmt.Parse(model); err != nil {
				t.Fatal(err)
			}
			for _, column := range stmt.Schema.DBNames {
				if !db.Migrator().HasColumn(model, column) {
					t.Fatalf("%T has no column %s", model, column)
				}
			}
		}
		var cascades int64
		err := db.Raw(`SELECT COUNT(*) FROM pg_constraint c
			JOIN pg_class t ON t.oid = c.conrelid
			JOIN pg_namespace n ON n.oid = t.relnamespace
			WHERE n.nspname = current_schema() AND t.relname IN ? AND c.contype = 'f' AND c.confdeltype = 'c'`,
			aiActivityTables).Scan(&cascades).Error
		if err != nil || cascades != int64(len(aiActivityTables)) {
			t.Fatalf("cascading foreign keys %d %v", cascades, err)
		}
		var open string
		err = db.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'ux_ai_wash_sessions_open'`).Scan(&open).Error
		if err != nil || !strings.Contains(open, "UNIQUE") || !strings.Contains(open, "completed_at IS NULL") {
			t.Fatalf("open session index %q %v", open, err)
		}
	}
	assertSchema()

	// Re-running the boot and the file keeps data.
	user := aiUser(t, db)
	aiFillAccount(t, db, user)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	up := aiMigrationFile(t, "051_ai_companion_activities.up.sql")
	if err := db.Exec(up).Error; err != nil {
		t.Fatal(err)
	}
	assertSchema()
	aiAssertRows(t, db, user, true)

	down := aiMigrationFile(t, "051_ai_companion_activities.down.sql")
	for i := 0; i < 2; i++ {
		if err := db.Exec(down).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, model := range aiActivityModels() {
		if db.Migrator().HasTable(model) {
			t.Fatalf("down left %T", model)
		}
	}
	if n, _ := aiLedger(t, db, user, domain.CoinReasonAIQuizDaily); n != 1 {
		t.Fatalf("down removed ledger rows: %d", n)
	}
	if err := db.Exec(up).Error; err != nil {
		t.Fatal(err)
	}
	assertSchema()
}

// aiRace runs fn from many goroutines at once.
func aiRace(fn func() error) []error {
	const n = 8
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn()
		}()
	}
	close(start)
	wg.Wait()
	return errs
}

func TestAIActivityPostgresConcurrency(t *testing.T) {
	db := openDailyQuestPostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewAIActivityRepository(db)
	ctx := context.Background()
	now := time.Date(2026, 3, 4, 8, 0, 0, 0, streaktime.Location)
	question, host := domain.AIDailyQuiz(now)

	balance := func(user uuid.UUID) int64 {
		t.Helper()
		got, err := coinBalance(db, user)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	wantOne := func(name string, errs []error, loser error) {
		t.Helper()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case !errors.Is(err, loser):
				t.Fatalf("%s: %v", name, err)
			}
		}
		if ok != 1 {
			t.Fatalf("%s: %d winners", name, ok)
		}
	}
	allOK := func(name string, errs []error) {
		t.Helper()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}

	t.Run("quiz", func(t *testing.T) {
		user := aiUser(t, db)
		wantOne("quiz", aiRace(func() error {
			_, err := repo.AnswerQuiz(ctx, user, question.Correct, now)
			return err
		}), ErrAIQuizAnswered)
		if n, sum := aiLedger(t, db, user, domain.CoinReasonAIQuizDaily); n != 1 || sum != 10 || balance(user) != 10 {
			t.Fatalf("quiz paid %d %d %d", n, sum, balance(user))
		}
		var f domain.UserAIFriendship
		if err := db.Where("user_id = ? AND persona = ?", user, host.ID).Take(&f).Error; err != nil || f.Points != 10 {
			t.Fatalf("points %+v %v", f, err)
		}
	})

	t.Run("lost item", func(t *testing.T) {
		user := aiUser(t, db)
		var mu sync.Mutex
		var paid int64
		allOK("claim", aiRace(func() error {
			got, err := repo.ClaimLostItem(ctx, user, now)
			mu.Lock()
			paid += got.Coins
			mu.Unlock()
			return err
		}))
		if n, sum := aiLedger(t, db, user, domain.CoinReasonAILostItemDaily); n != 1 || sum != 5 || paid != 5 {
			t.Fatalf("lost item paid %d %d %d", n, sum, paid)
		}
	})

	t.Run("wash", func(t *testing.T) {
		user := aiUser(t, db)
		var mu sync.Mutex
		var last uuid.UUID
		allOK("start", aiRace(func() error {
			s, _, err := repo.StartWash(ctx, user, domain.AICompanionMay, now)
			mu.Lock()
			last = s.ID
			mu.Unlock()
			return err
		}))
		var open []domain.AIWashSession
		if err := db.Where("user_id = ? AND completed_at IS NULL", user).Find(&open).Error; err != nil || len(open) != 1 {
			t.Fatalf("open sessions %d %v (last %s)", len(open), err, last)
		}
		wantOne("complete", aiRace(func() error {
			_, err := repo.CompleteWash(ctx, user, open[0].ID, now.Add(time.Minute))
			return err
		}), ErrAIWashCompleted)
		if n, sum := aiLedger(t, db, user, domain.CoinReasonAIWashTimerDaily); n != 1 || sum != 5 {
			t.Fatalf("wash paid %d %d", n, sum)
		}
		// Later the same day succeeds for 0 xu; the next day pays again.
		for _, c := range []struct {
			at    time.Time
			coins int64
		}{{now.Add(time.Hour), 0}, {now.AddDate(0, 0, 1), 5}} {
			s, _, err := repo.StartWash(ctx, user, domain.AICompanionMay, c.at)
			if err != nil {
				t.Fatal(err)
			}
			got, err := repo.CompleteWash(ctx, user, s.ID, c.at.Add(time.Minute))
			if err != nil || got.Coins != c.coins {
				t.Fatalf("at %v: %+v %v", c.at, got, err)
			}
		}
	})

	t.Run("greetings", func(t *testing.T) {
		user := aiUser(t, db)
		allOK("lobby", aiRace(func() error {
			_, err := repo.GreetInLobby(ctx, user, domain.AICompanionCam, now)
			return err
		}))
		allOK("room", aiRace(func() error {
			_, err := repo.GreetRoomVisitor(ctx, user, now)
			return err
		}))
		var rows []domain.UserAIFriendship
		if err := db.Where("user_id = ?", user).Find(&rows).Error; err != nil {
			t.Fatal(err)
		}
		total := 0
		for _, r := range rows {
			total += r.Points
		}
		if total != 10 {
			t.Fatalf("points %d in %+v", total, rows)
		}
	})

	t.Run("cap and milestone across activities", func(t *testing.T) {
		user := aiUser(t, db)
		if err := db.Create(&domain.UserAIFriendship{
			UserID: user, Persona: domain.AICompanionTra, Points: 25, Level: 1,
			LastInteractionAt: now, UpdatedAt: now,
		}).Error; err != nil {
			t.Fatal(err)
		}
		allOK("award", aiRace(func() error {
			return repo.locked(ctx, user, func(tx *gorm.DB) error {
				_, err := awardAIFriendship(tx, user, domain.AICompanionTra, 10, now)
				return err
			})
		}))
		var f domain.UserAIFriendship
		if err := db.Where("user_id = ? AND persona = ?", user, domain.AICompanionTra).Take(&f).Error; err != nil {
			t.Fatal(err)
		}
		if f.Points != 55 || f.DailyPoints != 30 || f.Level != 2 {
			t.Fatalf("cap %+v", f)
		}
		if n, sum := aiLedger(t, db, user, domain.CoinReasonAIFriendshipLvl); n != 1 || sum != 10 {
			t.Fatalf("milestone %d %d", n, sum)
		}
	})
}

func TestAIActivityPostgresAccountDeletion(t *testing.T) {
	db := openDailyQuestPostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}

	t.Run("delete account", func(t *testing.T) {
		user, other := aiUser(t, db), aiUser(t, db)
		aiFillAccount(t, db, user)
		aiFillAccount(t, db, other)
		if _, err := NewUserDataRepository(db).DeleteAccount(context.Background(), user); err != nil {
			t.Fatal(err)
		}
		aiAssertRows(t, db, user, false)
		aiAssertRows(t, db, other, true)
	})

	t.Run("foreign key cascade", func(t *testing.T) {
		user := aiUser(t, db)
		aiFillAccount(t, db, user)
		if err := db.Where("user_id = ?", user).Delete(&domain.UserCoinLedger{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Where("user_id = ?", user).Delete(&domain.UserCoinWallet{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`DELETE FROM users WHERE id = ?`, user).Error; err != nil {
			t.Fatal(err)
		}
		aiAssertRows(t, db, user, false)
	})
}
