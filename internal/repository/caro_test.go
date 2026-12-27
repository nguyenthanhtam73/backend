package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var caroNow = time.Date(2026, 12, 27, 10, 0, 0, 0, streaktime.Location)

// openCaroDB is SQLite unless TestCaroOnPostgres swaps it.
var openCaroDB = openCaroSQLite

func openCaroPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	db := openAccountDeletePostgres(t)
	if err := AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(4)
	return db
}

// TestCaroOnPostgres runs the money rules on the production database, where
// the row locks, check constraints, and migrations/052 apply. CI sets
// DADIARY_DATABASE_URL; without it the test skips.
func TestCaroOnPostgres(t *testing.T) {
	if os.Getenv("DADIARY_DATABASE_URL") == "" && os.Getenv("DATABASE_URL") == "" {
		t.Skip("set DADIARY_DATABASE_URL")
	}
	openCaroDB = openCaroPostgres
	t.Cleanup(func() { openCaroDB = openCaroSQLite })
	for name, run := range map[string]func(*testing.T){
		"escrow":   TestCaroEscrowAndPayout,
		"poor":     TestCaroInsufficientXuAndFreeTable,
		"pvp":      TestCaroPvPNeedsBothStakes,
		"cap":      TestCaroDailyWinCap,
		"opponent": TestCaroThreePaidMatchesPerOpponent,
		"boss":     TestCaroBossBonusOncePerDay,
		"race":     TestCaroOneLiveMatchAndNoDoubleSpend,
		"rematch":  TestCaroLastPvPFirst,
		"stale":    TestCaroTouchAndVoidStale,
		"streak":   TestCaroWinStreak,
		"delete":   TestCaroRowsAreDeletedWithTheAccount,

		"quest":          TestCaroDailyQuestUnlockAndClaim,
		"quest-midnight": TestCaroDailyQuestResetsAtVietnamMidnight,
		"quest-cap":      TestCaroDailyQuestIsOutsideTheWagerCap,
		"quest-race":     TestCaroDailyQuestConcurrentClaimsPayOnce,
		"weekly-streak":  TestCaroWeeklyStreak,
		"weekly-monday":  TestCaroWeekRollsOverMondayVietnam,
		"weekly-board":   TestCaroWeekBoardRanksAndBadges,
		"growth-delete":  TestCaroGrowthRowsAreDeletedWithTheAccount,

		"invite":        TestCaroInviteClaimAndStartOnce,
		"invite-race":   TestCaroInviteHasOneClaimUnderConcurrency,
		"invite-delete": TestCaroInvitesAreDeletedWithTheAccount,
	} {
		t.Run(name, run)
	}
}

func openCaroSQLite(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "caro.db") + "?_txlock=immediate&_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&domain.User{}, &domain.UserCoinWallet{}, &domain.UserCoinLedger{}); err != nil {
		t.Fatal(err)
	}
	if err := applyCaro(db); err != nil {
		t.Fatal(err)
	}
	if err := applyCaroGrowth(db); err != nil {
		t.Fatal(err)
	}
	if err := applyCaroInvites(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func caroUser(t *testing.T, db *gorm.DB, xu int64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	u := &domain.User{ID: id, Email: id.String() + "@caro.test", Username: "caro-" + id.String(), IsActive: true}
	if err := db.Create(u).Error; err != nil {
		t.Fatal(err)
	}
	if xu > 0 {
		if err := db.Transaction(func(tx *gorm.DB) error {
			_, err := creditCoins(tx, id, xu, "seed:"+id.String(), "test", caroNow)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func caroBalance(t *testing.T, db *gorm.DB, id uuid.UUID) int64 {
	t.Helper()
	got, err := coinBalance(db, id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func startCaroBot(repo *CaroRepository, user uuid.UUID, persona string, stake int, boss bool, now time.Time) (uuid.UUID, error) {
	match := domain.CaroMatch{
		ID: uuid.New(), Mode: domain.CaroModeBot, PlayerX: user, BotPersona: persona,
		BotTier: "cao_thu", IsBoss: boss, Stake: stake,
	}
	err := repo.Start(context.Background(), match, []domain.CaroEntry{
		{UserID: user, Seat: domain.CaroSeatX, OpponentKey: domain.CaroBotOpponentKey(persona)},
	}, now)
	return match.ID, err
}

func startCaroPvP(repo *CaroRepository, x, o uuid.UUID, stake int, now time.Time) (uuid.UUID, error) {
	match := domain.CaroMatch{ID: uuid.New(), Mode: domain.CaroModePvP, PlayerX: x, PlayerO: o, Stake: stake}
	err := repo.Start(context.Background(), match, []domain.CaroEntry{
		{UserID: x, Seat: domain.CaroSeatX, OpponentKey: domain.CaroUserOpponentKey(o)},
		{UserID: o, Seat: domain.CaroSeatO, OpponentKey: domain.CaroUserOpponentKey(x)},
	}, now)
	return match.ID, err
}

func settleCaro(t *testing.T, repo *CaroRepository, id uuid.UUID, winner, reason string, now time.Time) domain.CaroSettlement {
	t.Helper()
	got, err := repo.Settle(context.Background(), domain.CaroOutcome{MatchID: id, Winner: winner, EndReason: reason}, now)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func playCaroBot(t *testing.T, repo *CaroRepository, user uuid.UUID, persona string, stake int, winner string, now time.Time) domain.CaroPlayerResult {
	t.Helper()
	id, err := startCaroBot(repo, user, persona, stake, false, now)
	if err != nil {
		t.Fatal(err)
	}
	return settleCaro(t, repo, id, winner, domain.CaroEndFiveInRow, now).Players[user]
}

func caroRefusal(t *testing.T, err error, code string) *domain.CaroError {
	t.Helper()
	var refused *domain.CaroError
	if !errors.As(err, &refused) || refused.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
	return refused
}

func TestCaroEscrowAndPayout(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 100)

	id, err := startCaroBot(repo, user, domain.AICompanionMay, 20, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := caroBalance(t, db, user); got != 80 {
		t.Fatalf("escrow left %d", got)
	}
	got := settleCaro(t, repo, id, domain.CaroSeatX, domain.CaroEndFiveInRow, caroNow).Players[user]
	if got.Result != domain.CaroResultWin || got.PayoutXu != 40 || got.NetXu != 20 || got.BalanceXu != 120 || got.DailyWinXu != 20 || got.Capped {
		t.Fatalf("win %+v", got)
	}
	// Settling again moves nothing.
	again := settleCaro(t, repo, id, domain.CaroSeatO, domain.CaroEndForfeit, caroNow)
	if !again.Already || again.Players[user].PayoutXu != 40 || caroBalance(t, db, user) != 120 {
		t.Fatalf("resettle %+v balance %d", again, caroBalance(t, db, user))
	}

	if got := playCaroBot(t, repo, user, domain.AICompanionGio, 10, domain.CaroSeatO, caroNow); got.NetXu != -10 || got.BalanceXu != 110 || got.DailyWinXu != 10 {
		t.Fatalf("loss %+v", got)
	}
	if got := playCaroBot(t, repo, user, domain.AICompanionCam, 10, domain.CaroDraw, caroNow); got.Result != domain.CaroResultDraw || got.PayoutXu != 10 || got.BalanceXu != 110 {
		t.Fatalf("draw %+v", got)
	}
}

func TestCaroInsufficientXuAndFreeTable(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 7)

	_, err := startCaroBot(repo, user, domain.AICompanionMay, 10, false, caroNow)
	refused := caroRefusal(t, err, domain.CaroCodeInsufficientXu)
	if refused.RequiredXu != 10 || refused.BalanceXu != 7 {
		t.Fatalf("%+v", refused)
	}
	err = repo.Precheck(context.Background(), user, 20, domain.CaroBotOpponentKey(domain.AICompanionMay), caroNow)
	caroRefusal(t, err, domain.CaroCodeInsufficientXu)
	var matches int64
	db.Model(&domain.CaroMatch{}).Count(&matches)
	if matches != 0 || caroBalance(t, db, user) != 7 {
		t.Fatalf("refused start left matches=%d balance=%d", matches, caroBalance(t, db, user))
	}

	poor := caroUser(t, db, 0)
	if got := playCaroBot(t, repo, poor, domain.AICompanionMay, 0, domain.CaroSeatX, caroNow); got.PayoutXu != 0 || got.BalanceXu != 0 {
		t.Fatalf("free table %+v", got)
	}
	if _, err := startCaroBot(repo, user, domain.AICompanionMay, 7, false, caroNow); err == nil {
		t.Fatal("stake 7 accepted")
	}
}

func TestCaroPvPNeedsBothStakes(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	rich, poor := caroUser(t, db, 50), caroUser(t, db, 3)

	_, err := startCaroPvP(repo, rich, poor, 5, caroNow)
	if refused := caroRefusal(t, err, domain.CaroCodeInsufficientXu); refused.UserID != poor {
		t.Fatalf("%+v", refused)
	}
	if caroBalance(t, db, rich) != 50 || caroBalance(t, db, poor) != 3 {
		t.Fatal("one side paid for a match that did not start")
	}

	other := caroUser(t, db, 20)
	id, err := startCaroPvP(repo, rich, other, 20, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	got := settleCaro(t, repo, id, domain.CaroSeatO, domain.CaroEndTimeout, caroNow)
	if got.Players[other].BalanceXu != 40 || got.Players[rich].BalanceXu != 30 {
		t.Fatalf("pvp %+v", got.Players)
	}

	id, err = startCaroPvP(repo, rich, other, 10, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	got = settleCaro(t, repo, id, domain.CaroDraw, domain.CaroEndDraw, caroNow)
	if got.Players[other].BalanceXu != 40 || got.Players[rich].BalanceXu != 30 {
		t.Fatalf("draw refunds %+v", got.Players)
	}
}

func TestCaroDailyWinCap(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 100)
	personas := []string{domain.AICompanionMay, domain.AICompanionGio, domain.AICompanionCam}

	for _, p := range personas {
		playCaroBot(t, repo, user, p, 20, domain.CaroSeatX, caroNow) // net 60
	}
	_, err := startCaroBot(repo, user, domain.AICompanionMam, 5, false, caroNow)
	if refused := caroRefusal(t, err, domain.CaroCodeDailyWinCap); refused.DailyWinXu != 60 {
		t.Fatalf("%+v", refused)
	}
	if _, err := startCaroBot(repo, user, domain.AICompanionMam, 0, false, caroNow); err != nil {
		t.Fatalf("free table after the cap: %v", err)
	}

	// The next Vietnam day starts clean.
	clamp := caroUser(t, db, 200)
	for _, p := range personas[:2] {
		playCaroBot(t, repo, clamp, p, 20, domain.CaroSeatX, caroNow) // net 40
	}
	playCaroBot(t, repo, clamp, personas[2], 10, domain.CaroSeatX, caroNow) // net 50
	got := playCaroBot(t, repo, clamp, domain.AICompanionMam, 20, domain.CaroSeatX, caroNow)
	if got.NetXu != 10 || got.PayoutXu != 30 || !got.Capped || got.DailyWinXu != 60 {
		t.Fatalf("clamp %+v", got)
	}
	tomorrow := time.Date(2026, 12, 28, 0, 1, 0, 0, streaktime.Location)
	if got := playCaroBot(t, repo, clamp, personas[0], 20, domain.CaroSeatX, tomorrow); got.NetXu != 20 || got.DailyWinXu != 20 {
		t.Fatalf("next day %+v", got)
	}
}

func TestCaroThreePaidMatchesPerOpponent(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user, friend := caroUser(t, db, 100), caroUser(t, db, 100)

	for range domain.CaroOpponentDailyPaidLimit {
		playCaroBot(t, repo, user, domain.AICompanionMay, 5, domain.CaroSeatO, caroNow)
	}
	_, err := startCaroBot(repo, user, domain.AICompanionMay, 5, false, caroNow)
	caroRefusal(t, err, domain.CaroCodeOpponentDailyLimit)
	// Stake 0 is unlimited, and another opponent is its own count.
	for range 5 {
		playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroSeatO, caroNow)
	}
	playCaroBot(t, repo, user, domain.AICompanionGio, 5, domain.CaroSeatO, caroNow)
	playCaroBot(t, repo, user, domain.AICompanionMay, 5, domain.CaroSeatO, caroNow.AddDate(0, 0, 1))

	for range domain.CaroOpponentDailyPaidLimit {
		id, err := startCaroPvP(repo, user, friend, 5, caroNow)
		if err != nil {
			t.Fatal(err)
		}
		settleCaro(t, repo, id, domain.CaroDraw, domain.CaroEndDraw, caroNow)
	}
	_, err = startCaroPvP(repo, friend, user, 5, caroNow)
	caroRefusal(t, err, domain.CaroCodeOpponentDailyLimit)

	// A voided match does not use up a slot.
	other := caroUser(t, db, 100)
	for range 5 {
		id, err := startCaroBot(repo, other, domain.AICompanionCam, 10, false, caroNow)
		if err != nil {
			t.Fatal(err)
		}
		got := settleCaro(t, repo, id, "", domain.CaroEndVoid, caroNow)
		if got.Players[other].BalanceXu != 100 || got.Players[other].Result != domain.CaroResultVoid {
			t.Fatalf("void %+v", got.Players[other])
		}
	}
}

func TestCaroBossBonusOncePerDay(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 100)
	ctx := context.Background()
	win := func(persona string, stake int, now time.Time) domain.CaroPlayerResult {
		id, err := startCaroBot(repo, user, persona, stake, true, now)
		if err != nil {
			t.Fatal(err)
		}
		return settleCaro(t, repo, id, domain.CaroSeatX, domain.CaroEndFiveInRow, now).Players[user]
	}

	id, err := startCaroBot(repo, user, domain.AICompanionMay, 0, true, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := settleCaro(t, repo, id, domain.CaroSeatO, domain.CaroEndFiveInRow, caroNow).Players[user]; got.BossBonus != 0 {
		t.Fatalf("lost to the boss %+v", got)
	}
	if got := win(domain.AICompanionMay, 0, caroNow); got.BossBonus != 5 || got.BalanceXu != 105 {
		t.Fatalf("first boss win %+v", got)
	}
	if got := win(domain.AICompanionGio, 0, caroNow); got.BossBonus != 0 || got.BalanceXu != 105 {
		t.Fatalf("second boss win %+v", got)
	}
	if won, err := repo.BossWonOn(ctx, user, caroNow); err != nil || !won {
		t.Fatalf("crown %v %v", won, err)
	}
	tomorrow := caroNow.AddDate(0, 0, 1)
	if won, _ := repo.BossWonOn(ctx, user, tomorrow); won {
		t.Fatal("crown outlived its day")
	}
	if got := win(domain.AICompanionMay, 0, tomorrow); got.BossBonus != 5 {
		t.Fatalf("next day %+v", got)
	}

	// The bonus is outside the 60 xu cap.
	rich := caroUser(t, db, 100)
	user = rich
	for _, p := range []string{domain.AICompanionMay, domain.AICompanionGio} {
		playCaroBot(t, repo, rich, p, 20, domain.CaroSeatX, caroNow)
	}
	got := win(domain.AICompanionCam, 20, caroNow)
	if got.NetXu != 20 || got.BossBonus != 5 || got.DailyWinXu != 60 || got.BalanceXu != 165 {
		t.Fatalf("bonus and cap %+v", got)
	}
}

func TestCaroOneLiveMatchAndNoDoubleSpend(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 20)

	var wg sync.WaitGroup
	var mu sync.Mutex
	started := 0
	for _, p := range []string{domain.AICompanionMay, domain.AICompanionGio, domain.AICompanionCam, domain.AICompanionMam} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := startCaroBot(repo, user, p, 20, false, caroNow)
			var refused *domain.CaroError
			switch {
			case err == nil:
				mu.Lock()
				started++
				mu.Unlock()
			case !errors.As(err, &refused):
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if started != 1 || caroBalance(t, db, user) != 0 {
		t.Fatalf("started %d balance %d", started, caroBalance(t, db, user))
	}
	_, err := startCaroBot(repo, user, domain.AICompanionMay, 0, false, caroNow)
	if refused := caroRefusal(t, err, domain.CaroCodeAlreadyInMatch); refused.MatchID == uuid.Nil {
		t.Fatal("already_in_match without the match id")
	}

	var live domain.CaroEntry
	if err := db.Where("user_id = ? AND result = ''", user).Take(&live).Error; err != nil {
		t.Fatal(err)
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := repo.Settle(context.Background(), domain.CaroOutcome{MatchID: live.MatchID, Winner: domain.CaroSeatX, EndReason: domain.CaroEndFiveInRow}, caroNow); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := caroBalance(t, db, user); got != 40 {
		t.Fatalf("paid more than once: %d", got)
	}
}

func TestCaroLastPvPFirst(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	a, b, c := caroUser(t, db, 0), caroUser(t, db, 0), caroUser(t, db, 0)
	first := func(x, y uuid.UUID) (uuid.UUID, bool) {
		id, ok, err := repo.LastPvPFirst(context.Background(), x, y)
		if err != nil {
			t.Fatal(err)
		}
		return id, ok
	}
	play := func(x, o uuid.UUID, winner, reason string, minute int) {
		now := caroNow.Add(time.Duration(minute) * time.Minute)
		id, err := startCaroPvP(repo, x, o, 0, now)
		if err != nil {
			t.Fatal(err)
		}
		settleCaro(t, repo, id, winner, reason, now)
	}
	if _, ok := first(a, b); ok {
		t.Fatal("a pair that never played has a first mover")
	}
	play(a, b, domain.CaroSeatX, domain.CaroEndFiveInRow, 1)
	play(a, c, domain.CaroSeatX, domain.CaroEndFiveInRow, 2)
	for _, pair := range [][2]uuid.UUID{{a, b}, {b, a}} {
		if got, ok := first(pair[0], pair[1]); !ok || got != a {
			t.Fatalf("first mover %v %v", got, ok)
		}
	}
	play(b, a, domain.CaroDraw, domain.CaroEndDraw, 3)
	play(a, b, "", domain.CaroEndVoid, 4)
	if got, _ := first(a, b); got != b {
		t.Fatalf("a voided match changed the order: %v", got)
	}
}

func TestCaroTouchAndVoidStale(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	ctx := context.Background()
	stale, running, fresh := caroUser(t, db, 10), caroUser(t, db, 10), caroUser(t, db, 10)
	staleID, err := startCaroBot(repo, stale, domain.AICompanionMay, 10, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	runningID, err := startCaroBot(repo, running, domain.AICompanionMay, 10, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	freshID, err := startCaroBot(repo, fresh, domain.AICompanionMay, 10, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	later := caroNow.Add(5 * time.Minute)
	if alive, err := repo.Touch(ctx, freshID, "44", later); err != nil || !alive {
		t.Fatalf("touch %v %v", alive, err)
	}
	n, err := repo.VoidStale(ctx, later.Add(-time.Minute), []uuid.UUID{runningID}, later)
	if err != nil || n != 1 {
		t.Fatalf("voided %d %v", n, err)
	}
	if caroBalance(t, db, stale) != 10 || caroBalance(t, db, running) != 0 || caroBalance(t, db, fresh) != 0 {
		t.Fatal("wrong matches refunded")
	}
	if alive, err := repo.Touch(ctx, staleID, "44", later); err != nil || alive {
		t.Fatalf("voided match still alive %v %v", alive, err)
	}
	match, _, err := repo.Match(ctx, staleID)
	if err != nil || match.Status != domain.CaroStatusVoid || match.EndReason != domain.CaroEndVoid {
		t.Fatalf("%+v %v", match, err)
	}
	_, _, err = repo.Match(ctx, uuid.New())
	caroRefusal(t, err, domain.CaroCodeMatchNotFound)
}

func TestCaroWinStreak(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 0)
	key := domain.CaroBotOpponentKey(domain.AICompanionMay)
	streak := func() int {
		n, err := repo.WinStreak(context.Background(), user, key, 2)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	at := func(i int) time.Time { return caroNow.Add(time.Duration(i) * time.Minute) }
	playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroSeatX, at(1))
	if streak() != 1 {
		t.Fatalf("streak %d", streak())
	}
	playCaroBot(t, repo, user, domain.AICompanionGio, 0, domain.CaroSeatO, at(2))
	playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroSeatX, at(3))
	if streak() != 2 {
		t.Fatalf("another bot broke the streak: %d", streak())
	}
	playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroSeatO, at(4))
	if streak() != 0 {
		t.Fatalf("streak after a loss %d", streak())
	}
}

func TestCaroRowsAreDeletedWithTheAccount(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	gone, stays := caroUser(t, db, 100), caroUser(t, db, 100)

	id, err := startCaroBot(repo, gone, domain.AICompanionMay, 0, true, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	settleCaro(t, repo, id, domain.CaroSeatX, domain.CaroEndFiveInRow, caroNow)
	var shared uuid.UUID
	for range domain.CaroOpponentDailyPaidLimit {
		shared, err = startCaroPvP(repo, gone, stays, 5, caroNow)
		if err != nil {
			t.Fatal(err)
		}
		settleCaro(t, repo, shared, domain.CaroSeatO, domain.CaroEndForfeit, caroNow)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteUserCaroRows(tx, gone) }); err != nil {
		t.Fatal(err)
	}
	for _, model := range []any{&domain.CaroEntry{}, &domain.CaroBossWin{}} {
		var n int64
		db.Model(model).Where("user_id = ?", gone).Count(&n)
		if n != 0 {
			t.Fatalf("%T kept %d rows", model, n)
		}
	}
	var n int64
	db.Model(&domain.CaroMatch{}).Where("player_x = ? OR player_o = ?", gone, gone).Count(&n)
	if n != 0 {
		t.Fatalf("matches still name the account: %d", n)
	}
	match, entries, err := repo.Match(context.Background(), shared)
	if err != nil || match.PlayerO != stays || len(entries) != 1 || entries[0].OpponentKey != domain.CaroDeletedOpponentKey {
		t.Fatalf("shared match %+v %+v %v", match, entries, err)
	}
	// A live bot match removed with its player settles as a no-op.
	orphan := caroUser(t, db, 10)
	live, err := startCaroBot(repo, orphan, domain.AICompanionMay, 10, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteUserCaroRows(tx, orphan) }); err != nil {
		t.Fatal(err)
	}
	if got := settleCaro(t, repo, live, domain.CaroSeatX, domain.CaroEndFiveInRow, caroNow); !got.Already || len(got.Players) != 0 {
		t.Fatalf("orphan %+v", got)
	}

	// The other player's daily numbers are untouched.
	day, err := repo.Day(context.Background(), stays, caroNow)
	if err != nil || day.DailyWinXu != 15 {
		t.Fatalf("%+v %v", day, err)
	}
}

func TestCaroMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/052_caro_wager.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(up) != caroSQL {
		t.Fatal("migrations/052 and the boot step differ")
	}
	down, err := os.ReadFile("../../migrations/052_caro_wager.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"caro_boss_wins", "caro_entries", "caro_matches"} {
		if !strings.Contains(string(down), "DROP TABLE IF EXISTS "+table) {
			t.Fatalf("down migration keeps %s", table)
		}
	}
}
