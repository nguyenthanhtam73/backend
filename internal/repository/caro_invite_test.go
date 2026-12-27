package repository

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func caroInviteFor(t *testing.T, repo *CaroRepository, inviter uuid.UUID, code string) {
	t.Helper()
	if err := repo.CreateInvite(context.Background(), domain.CaroInvite{
		Code: code, InviterID: inviter, InviterName: "Mây", Status: domain.CaroInviteWaiting,
		CreatedAt: caroNow, ExpiresAt: caroNow.Add(domain.CaroInviteTTL),
	}, domain.CaroInviteMaxOpen, caroNow); err != nil {
		t.Fatal(err)
	}
}

func caroClaim(code string) domain.CaroInviteClaim {
	return domain.CaroInviteClaim{
		Code: code, GuestID: uuid.New(), GuestName: "Bạn mới",
		MatchID: uuid.New(), MatchMode: domain.CaroModePvP,
	}
}

func guestPvP(t *testing.T, repo *CaroRepository, inviter uuid.UUID, code string) uuid.UUID {
	t.Helper()
	caroInviteFor(t, repo, inviter, code)
	claim := caroClaim(code)
	ctx := context.Background()
	if ok, err := repo.ClaimInvite(ctx, claim, nil, caroNow); err != nil || !ok {
		t.Fatal(ok, err)
	}
	match := domain.CaroMatch{ID: claim.MatchID, Mode: domain.CaroModePvP, PlayerO: inviter, GuestSeat: domain.CaroSeatX, GuestName: claim.GuestName}
	seats := []domain.CaroEntry{{UserID: inviter, Seat: domain.CaroSeatO, OpponentKey: domain.CaroGuestOpponentKey}}
	if ok, err := repo.StartInviteMatch(ctx, code, match, seats, caroNow); err != nil || !ok {
		t.Fatal(ok, err)
	}
	return claim.MatchID
}

func TestCaroInviteClaimAndStartOnce(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	ctx := context.Background()
	inviter := caroUser(t, db, 50)

	id := guestPvP(t, repo, inviter, "codeAAAAAAAA")
	if ok, err := repo.ClaimInvite(ctx, caroClaim("codeAAAAAAAA"), nil, caroNow); err != nil || ok {
		t.Fatal("claimed twice", err)
	}
	if ok, err := repo.StartInviteMatch(ctx, "codeAAAAAAAA", domain.CaroMatch{ID: id, Mode: domain.CaroModeBot, GuestSeat: domain.CaroSeatX}, nil, caroNow); err != nil || ok {
		t.Fatal("dealt twice", err)
	}
	if ok, err := repo.CancelInvite(ctx, "codeAAAAAAAA", inviter, caroNow); err != nil || ok {
		t.Fatal("canceled a claimed link", err)
	}

	// A guest match can never carry a stake.
	caroInviteFor(t, repo, inviter, "codeBBBBBBBB")
	claim := caroClaim("codeBBBBBBBB")
	if _, err := repo.ClaimInvite(ctx, claim, &domain.CaroMatch{ID: claim.MatchID, Mode: domain.CaroModeBot, GuestSeat: domain.CaroSeatX, Stake: 5}, caroNow); err == nil {
		t.Fatal("staked guest match")
	}
	if got, err := repo.Invite(ctx, "codeBBBBBBBB"); err != nil || got.Status != domain.CaroInviteWaiting {
		t.Fatalf("claim was not rolled back: %+v %v", got, err)
	}

	got := settleCaro(t, repo, id, domain.CaroSeatO, domain.CaroEndForfeit, caroNow)
	res := got.Players[inviter]
	if res.Result != domain.CaroResultWin || res.DailyQuestReady || res.BalanceXu != 50 || res.PayoutXu != 0 {
		t.Fatalf("%+v", res)
	}
	var weekly int64
	db.Model(&domain.CaroWeeklyStat{}).Where("user_id = ?", inviter).Count(&weekly)
	quest, err := repo.DailyQuest(ctx, inviter, caroNow)
	if err != nil || weekly != 0 || quest.WinsToday != 0 {
		t.Fatalf("forfeit ranked: weekly %d quest %+v %v", weekly, quest, err)
	}
	if invite, err := repo.Invite(ctx, "codeAAAAAAAA"); err != nil || invite.Status != domain.CaroInviteCompleted {
		t.Fatalf("%+v %v", invite, err)
	}
}

func TestCaroInviteHasOneClaimUnderConcurrency(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	inviter := caroUser(t, db, 0)
	caroInviteFor(t, repo, inviter, "codeCCCCCCCC")

	var wg sync.WaitGroup
	won := make([]bool, 4)
	for i := range won {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claim := caroClaim("codeCCCCCCCC")
			ok, err := repo.ClaimInvite(context.Background(), claim,
				&domain.CaroMatch{ID: claim.MatchID, Mode: domain.CaroModeBot, GuestSeat: domain.CaroSeatX}, caroNow)
			if err != nil {
				t.Error(err)
			}
			won[i] = ok
		}()
	}
	wg.Wait()
	claims := 0
	for _, ok := range won {
		if ok {
			claims++
		}
	}
	var matches int64
	db.Model(&domain.CaroMatch{}).Count(&matches)
	if claims != 1 || matches != 1 {
		t.Fatalf("%d claims, %d matches", claims, matches)
	}
}

func TestCaroInvitesAreDeletedWithTheAccount(t *testing.T) {
	db := openCaroDB(t)
	repo := NewCaroRepository(db)
	gone, stays := caroUser(t, db, 0), caroUser(t, db, 0)
	guestPvP(t, repo, gone, "codeDDDDDDDD")
	caroInviteFor(t, repo, gone, "codeEEEEEEEE")
	caroInviteFor(t, repo, stays, "codeFFFFFFFF")

	if err := db.Transaction(func(tx *gorm.DB) error { return deleteUserCaroRows(tx, gone) }); err != nil {
		t.Fatal(err)
	}
	var invites, matches, entries int64
	db.Model(&domain.CaroInvite{}).Count(&invites)
	db.Model(&domain.CaroMatch{}).Count(&matches)
	db.Model(&domain.CaroEntry{}).Count(&entries)
	if invites != 1 || matches != 0 || entries != 0 {
		t.Fatalf("invites %d matches %d entries %d", invites, matches, entries)
	}
}

func TestCaroInviteMigrationMatchesBoot(t *testing.T) {
	up, err := os.ReadFile("../../migrations/054_caro_invites.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(up) != caroInviteSQL {
		t.Fatal("migrations/054 and the boot step differ")
	}
	down, err := os.ReadFile("../../migrations/054_caro_invites.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"DROP TABLE IF EXISTS caro_invites", "guest_seat", "guest_name", "unranked"} {
		if !strings.Contains(string(down), want) {
			t.Fatalf("down migration misses %s", want)
		}
	}
}
