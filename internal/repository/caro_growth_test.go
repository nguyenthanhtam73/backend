package repository

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func caroQuest(t *testing.T, repo *CaroRepository, user uuid.UUID, now time.Time) domain.CaroDailyQuest {
	t.Helper()
	got, err := repo.DailyQuest(context.Background(), user, now)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func caroWeekRow(t *testing.T, db *gorm.DB, user uuid.UUID, week string) domain.CaroWeeklyStat {
	t.Helper()
	var rows []domain.CaroWeeklyStat
	if err := db.Where("user_id = ? AND week_key = ?", user, week).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("%d weekly rows for %s", len(rows), week)
	}
	return rows[0]
}

// freeWin and freeLoss play a 0 xu bot match, which has no daily limits.
func freeWin(t *testing.T, repo *CaroRepository, user uuid.UUID, now time.Time) domain.CaroPlayerResult {
	t.Helper()
	return playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroSeatX, now)
}

func freeLoss(t *testing.T, repo *CaroRepository, user uuid.UUID, now time.Time) domain.CaroPlayerResult {
	t.Helper()
	return playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroSeatO, now)
}

func TestCaroDailyQuestUnlockAndClaim(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	ctx := context.Background()
	user := caroUser(t, db, 5)

	_, _, err := repo.ClaimDailyQuest(ctx, user, caroNow)
	caroRefusal(t, err, domain.CaroCodeQuestNotReady)

	// Losses, draws, and voids do not count.
	freeLoss(t, repo, user, caroNow)
	playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroDraw, caroNow)
	voided, err := startCaroBot(repo, user, domain.AICompanionMay, 0, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	settleCaro(t, repo, voided, "", domain.CaroEndVoid, caroNow)
	if q := caroQuest(t, repo, user, caroNow); q.WinsToday != 0 || q.Completed || q.CanClaim || q.Claimed || q.ClaimedAt != nil {
		t.Fatalf("%+v", q)
	}
	_, _, err = repo.ClaimDailyQuest(ctx, user, caroNow)
	caroRefusal(t, err, domain.CaroCodeQuestNotReady)

	first := freeWin(t, repo, user, caroNow)
	if !first.DailyQuestReady {
		t.Fatalf("first win did not unlock: %+v", first)
	}
	if second := freeWin(t, repo, user, caroNow); second.DailyQuestReady {
		t.Fatal("the second win unlocked it again")
	}
	q := caroQuest(t, repo, user, caroNow)
	want := domain.CaroDailyQuest{DayVN: "2026-12-27", TargetWins: 1, WinsToday: 2, RewardXu: 10, Completed: true, CanClaim: true}
	if q != want {
		t.Fatalf("%+v", q)
	}

	quest, balance, err := repo.ClaimDailyQuest(ctx, user, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	if balance != 15 || !quest.Claimed || quest.CanClaim || quest.ClaimedAt == nil || !quest.ClaimedAt.Equal(caroNow) {
		t.Fatalf("%d %+v", balance, quest)
	}
	var ledger []domain.UserCoinLedger
	db.Where("user_id = ? AND reason = ?", user, domain.CoinReasonCaroDailyQuest).Find(&ledger)
	if len(ledger) != 1 || ledger[0].Amount != 10 || ledger[0].Bucket != domain.CoinBucketEarned {
		t.Fatalf("ledger %+v", ledger)
	}

	_, _, err = repo.ClaimDailyQuest(ctx, user, caroNow.Add(time.Hour))
	caroRefusal(t, err, domain.CaroCodeQuestClaimed)
	if got := caroBalance(t, db, user); got != 15 {
		t.Fatalf("balance %d", got)
	}
	if q := caroQuest(t, repo, user, caroNow); !q.Claimed || q.CanClaim {
		t.Fatalf("%+v", q)
	}

	// A PvP win counts for the seat that won, not for the loser.
	a, b := caroUser(t, db, 0), caroUser(t, db, 0)
	id, err := startCaroPvP(repo, a, b, 0, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	got := settleCaro(t, repo, id, domain.CaroSeatO, domain.CaroEndForfeit, caroNow)
	if !got.Players[b].DailyQuestReady || got.Players[a].DailyQuestReady {
		t.Fatalf("%+v", got.Players)
	}
	if caroQuest(t, repo, a, caroNow).CanClaim || !caroQuest(t, repo, b, caroNow).CanClaim {
		t.Fatal("wrong seat counted")
	}
}

func TestCaroDailyQuestResetsAtVietnamMidnight(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	ctx := context.Background()
	user := caroUser(t, db, 0)
	// 23:59 and 00:00 Vietnam are both 17:xx UTC on the same UTC date.
	late := time.Date(2026, 12, 27, 16, 59, 0, 0, time.UTC)
	midnight := time.Date(2026, 12, 27, 17, 0, 0, 0, time.UTC)

	freeWin(t, repo, user, late)
	if q := caroQuest(t, repo, user, late); q.DayVN != "2026-12-27" || !q.CanClaim {
		t.Fatalf("%+v", q)
	}
	// An unclaimed quest does not carry over.
	if q := caroQuest(t, repo, user, midnight); q.DayVN != "2026-12-28" || q.WinsToday != 0 || q.CanClaim {
		t.Fatalf("%+v", q)
	}
	_, _, err := repo.ClaimDailyQuest(ctx, user, midnight)
	caroRefusal(t, err, domain.CaroCodeQuestNotReady)

	if _, _, err := repo.ClaimDailyQuest(ctx, user, late); err != nil {
		t.Fatal(err)
	}
	freeWin(t, repo, user, midnight)
	if _, balance, err := repo.ClaimDailyQuest(ctx, user, midnight); err != nil || balance != 20 {
		t.Fatalf("next day %d %v", balance, err)
	}
}

func TestCaroDailyQuestIsOutsideTheWagerCap(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 100)
	for _, persona := range []string{domain.AICompanionMay, domain.AICompanionGio, domain.AICompanionCam} {
		playCaroBot(t, repo, user, persona, 20, domain.CaroSeatX, caroNow)
	}
	_, err := startCaroBot(repo, user, domain.AICompanionMay, 5, false, caroNow)
	caroRefusal(t, err, domain.CaroCodeDailyWinCap)

	_, balance, err := repo.ClaimDailyQuest(context.Background(), user, caroNow)
	if err != nil || balance != 170 {
		t.Fatalf("%d %v", balance, err)
	}
	day, err := repo.Day(context.Background(), user, caroNow)
	if err != nil || day.DailyWinXu != domain.CaroDailyWinCap {
		t.Fatalf("the quest counted against the cap: %+v %v", day, err)
	}
}

func TestCaroDailyQuestConcurrentClaimsPayOnce(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 0)
	freeWin(t, repo, user, caroNow)

	const clicks = 8
	errs := make([]error, clicks)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range clicks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, errs[i] = repo.ClaimDailyQuest(context.Background(), user, caroNow)
		}()
	}
	close(start)
	wg.Wait()

	paid := 0
	for _, err := range errs {
		if err == nil {
			paid++
			continue
		}
		caroRefusal(t, err, domain.CaroCodeQuestClaimed)
	}
	if paid != 1 || caroBalance(t, db, user) != 10 {
		t.Fatalf("%d claims paid, balance %d", paid, caroBalance(t, db, user))
	}
}

func TestCaroWeeklyStreak(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 0)
	const week = "2026-12-21"
	check := func(step string, wins, losses, draws, current, best int) {
		t.Helper()
		got := caroWeekRow(t, db, user, week)
		if got.Wins != wins || got.Losses != losses || got.Draws != draws || got.CurrentStreak != current || got.BestStreak != best {
			t.Fatalf("%s: %+v", step, got)
		}
	}
	freeWin(t, repo, user, caroNow)
	check("first win", 1, 0, 0, 1, 1)
	freeWin(t, repo, user, caroNow)
	freeWin(t, repo, user, caroNow)
	check("three wins", 3, 0, 0, 3, 3)
	playCaroBot(t, repo, user, domain.AICompanionMay, 0, domain.CaroDraw, caroNow)
	check("draw keeps the streak", 3, 0, 1, 3, 3)
	freeLoss(t, repo, user, caroNow)
	check("loss resets", 3, 1, 1, 0, 3)
	freeWin(t, repo, user, caroNow)
	check("best is the high water mark", 4, 1, 1, 1, 3)
	for _, reason := range []string{domain.CaroEndForfeit, domain.CaroEndTimeout, domain.CaroEndLeft} {
		freeWin(t, repo, user, caroNow)
		id, err := startCaroBot(repo, user, domain.AICompanionMay, 0, false, caroNow)
		if err != nil {
			t.Fatal(err)
		}
		settleCaro(t, repo, id, domain.CaroSeatO, reason, caroNow)
		if got := caroWeekRow(t, db, user, week); got.CurrentStreak != 0 {
			t.Fatalf("%s kept the streak: %+v", reason, got)
		}
	}
	check("after concessions", 7, 4, 1, 0, 3)

	id, err := startCaroBot(repo, user, domain.AICompanionMay, 0, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	settleCaro(t, repo, id, "", domain.CaroEndVoid, caroNow)
	check("void changes nothing", 7, 4, 1, 0, 3)

	// Retrying a settlement, even with another outcome, counts nothing more.
	id, err = startCaroBot(repo, user, domain.AICompanionMay, 0, false, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, winner := range []string{domain.CaroSeatX, domain.CaroSeatX, domain.CaroSeatO} {
		settleCaro(t, repo, id, winner, domain.CaroEndFiveInRow, caroNow)
	}
	check("retried settlement", 8, 4, 1, 1, 3)
}

func TestCaroWeekRollsOverMondayVietnam(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	user := caroUser(t, db, 0)
	sunday := time.Date(2026, 12, 27, 23, 59, 59, 0, streaktime.Location)
	monday := time.Date(2026, 12, 28, 0, 0, 0, 0, streaktime.Location)

	freeWin(t, repo, user, sunday)
	freeWin(t, repo, user, sunday)
	// Still Sunday in UTC, already Monday in Vietnam.
	freeWin(t, repo, user, monday.UTC())
	if got := caroWeekRow(t, db, user, "2026-12-21"); got.Wins != 2 || got.CurrentStreak != 2 {
		t.Fatalf("old week %+v", got)
	}
	if got := caroWeekRow(t, db, user, "2026-12-28"); got.Wins != 1 || got.CurrentStreak != 1 {
		t.Fatalf("new week %+v", got)
	}
	_, me, err := repo.WeekBoard(context.Background(), user, 10, monday)
	if err != nil || me.Wins != 1 || me.Rank != 1 {
		t.Fatalf("%+v %v", me, err)
	}
}

func TestCaroWeekBoardRanksAndBadges(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	ctx := context.Background()
	at := func(minute int) time.Time { return caroNow.Add(time.Duration(minute) * time.Minute) }
	// play records "w", "l", or "d" matches, all finishing at minute.
	play := func(results string, minute int) uuid.UUID {
		user := caroUser(t, db, 0)
		for _, r := range results {
			winner := map[rune]string{'w': domain.CaroSeatX, 'l': domain.CaroSeatO, 'd': domain.CaroDraw}[r]
			playCaroBot(t, repo, user, domain.AICompanionMay, 0, winner, at(minute))
		}
		return user
	}
	mostWins := play("wlwlwlw", 9)    // 4 wins, best 1
	bestStreak := play("wwwl", 8)     // 3 wins, best 3, current 0
	liveStreak := play("wlww", 7)     // 3 wins, best 2, current 2
	deadStreak := play("wwlw", 1)     // 3 wins, best 2, current 1
	earlier := play("wwl", 2)         // 2 wins, best 2, current 0
	later := play("wwl", 3)           // the same, one minute later
	onlyLost := play("l", 1)          // no win, not listed
	tester := play("wwwwwwwwww", 1)   // test account, never listed
	deleted := play("wwwwwwwwwww", 1) // soft-deleted account
	if err := db.Model(&domain.User{}).Where("id = ?", tester).Update("email", "QA+"+tester.String()+"@Example.com").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&domain.User{}, "id = ?", deleted).Error; err != nil {
		t.Fatal(err)
	}

	order := []uuid.UUID{mostWins, bestStreak, liveStreak, deadStreak, earlier, later}
	ids := func(rows []domain.CaroStanding) []uuid.UUID {
		out := []uuid.UUID{}
		for i, row := range rows {
			if row.Rank != i+1 {
				t.Fatalf("row %d has rank %d", i, row.Rank)
			}
			out = append(out, row.UserID)
		}
		return out
	}
	top, me, err := repo.WeekBoard(ctx, later, 10, caroNow)
	if err != nil || !slices.Equal(ids(top), order) || me.Rank != 6 || me.Wins != 2 {
		t.Fatalf("%+v %+v %v", top, me, err)
	}
	badges := []string{}
	for _, row := range top {
		badges = append(badges, row.Badge())
	}
	if !slices.Equal(badges, []string{"top1", "top2", "top3", "", "", ""}) {
		t.Fatalf("badges %v", badges)
	}

	// me is found outside the returned places.
	top, me, err = repo.WeekBoard(ctx, later, 2, caroNow)
	if err != nil || !slices.Equal(ids(top), order[:2]) || me.Rank != 6 || me.UserID != later {
		t.Fatalf("%+v %+v %v", top, me, err)
	}
	for user, wins := range map[uuid.UUID]int{onlyLost: 0, tester: 10, uuid.New(): 0} {
		if _, me, err = repo.WeekBoard(ctx, user, 10, caroNow); err != nil || me.Rank != 0 || me.Wins != wins {
			t.Fatalf("unranked %+v %v", me, err)
		}
	}

	got, err := repo.WeekBadges(ctx, caroNow)
	if err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]domain.CaroBadge{
		mostWins:   {WeeklyRank: 1},
		bestStreak: {WeeklyRank: 2},
		liveStreak: {WeeklyRank: 3},
		// Streaks are personal, so test accounts keep theirs in the lobby.
		tester:  {WinStreak: 10},
		deleted: {WinStreak: 11},
	}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for user, badge := range want {
		if got[user] != badge {
			t.Fatalf("%+v, want %+v", got[user], badge)
		}
	}
	if next, err := repo.WeekBadges(ctx, caroNow.AddDate(0, 0, 1)); err != nil || len(next) != 0 {
		t.Fatalf("new week kept %+v %v", next, err)
	}
}

func TestCaroGrowthRowsAreDeletedWithTheAccount(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	gone, stays := caroUser(t, db, 0), caroUser(t, db, 0)
	for _, user := range []uuid.UUID{gone, stays} {
		freeWin(t, repo, user, caroNow)
		if _, _, err := repo.ClaimDailyQuest(context.Background(), user, caroNow); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return deleteUserCaroRows(tx, gone) }); err != nil {
		t.Fatal(err)
	}
	for _, model := range []any{&domain.CaroDailyQuestClaim{}, &domain.CaroWeeklyStat{}} {
		var mine, theirs int64
		db.Model(model).Where("user_id = ?", gone).Count(&mine)
		db.Model(model).Where("user_id = ?", stays).Count(&theirs)
		if mine != 0 || theirs != 1 {
			t.Fatalf("%T: %d left, %d kept", model, mine, theirs)
		}
	}
}

func TestCaroGrowthMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/053_caro_growth.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(up) != caroGrowthSQL {
		t.Fatal("migrations/053 and the boot step differ")
	}
	down, err := os.ReadFile("../../migrations/053_caro_growth.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"caro_daily_quest_claims", "caro_weekly_stats"} {
		if !strings.Contains(string(down), "DROP TABLE IF EXISTS "+table) {
			t.Fatalf("down migration keeps %s", table)
		}
	}
}
