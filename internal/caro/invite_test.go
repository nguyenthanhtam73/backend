package caro

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

func (r *rig) invite(user uuid.UUID) InviteView {
	r.t.Helper()
	view, err := r.m.CreateInvite(context.Background(), user)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

func (r *rig) join(code, mode string) (GuestView, GuestPass) {
	r.t.Helper()
	view, pass, err := r.m.JoinInvite(context.Background(), JoinRequest{Code: code, Mode: mode})
	if err != nil {
		r.t.Fatal(err)
	}
	return view, pass
}

func (r *rig) guestMatch(pass GuestPass) GuestView {
	r.t.Helper()
	view, err := r.m.GuestMatch(context.Background(), pass)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

// guestLine sets up the guest (X) with four in a row, one move from winning.
func (r *rig) guestLine(match uuid.UUID) {
	mt := r.m.liveMatch(match)
	mt.mu.Lock()
	defer mt.mu.Unlock()
	mt.board, mt.moves = decodeMoves(encodeMoves([]int{at(9, 0), at(0, 0), at(9, 1), at(0, 2), at(9, 2), at(0, 4), at(9, 3), at(0, 6)}))
}

func (r *rig) untouched(user uuid.UUID, xu int64) {
	r.t.Helper()
	var ledger int64
	if err := r.db.Model(&domain.UserCoinLedger{}).Count(&ledger).Error; err != nil {
		r.t.Fatal(err)
	}
	if got := r.balance(user); got != xu || ledger != 0 {
		r.t.Fatalf("balance %d ledger %d, want %d and 0", got, ledger, xu)
	}
}

func TestGuestBotMatchToAWinAndADraw(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	inviter := r.user(40)
	r.hall.away[inviter] = true

	link := r.invite(inviter)
	view, pass := r.join(link.Code, "")
	if !view.IsBotFallback || view.WaitingForInviter || view.Status != domain.CaroStatusActive ||
		view.Mode != domain.CaroModeBot || view.You != "x" || view.Turn != "x" || view.Stake != 0 ||
		view.Players["o"].Persona == "" || !view.Players["x"].IsGuest {
		t.Fatalf("%+v", view)
	}
	moved, err := r.m.GuestMove(ctx, pass, 4, 4)
	if err != nil || moved.MoveCount != 2 || count(moved.MatchView, "o") != 1 {
		t.Fatalf("no AI reply: %+v %v", moved, err)
	}
	r.guestLine(view.MatchID)
	done, err := r.m.GuestMove(ctx, pass, 9, 4)
	if err != nil || done.Winner != "x" || done.InviteStatus != domain.CaroInviteCompleted ||
		done.Result == nil || done.Result.Outcome != domain.CaroResultWin || done.Result.PayoutXu != 0 ||
		done.Result.DailyQuestReady {
		t.Fatalf("%+v %v", done, err)
	}
	// The finished board is still readable, from the database.
	again := r.guestMatch(pass)
	if again.Winner != "x" || len(again.WinningCells) != 5 || again.Result.Outcome != domain.CaroResultWin {
		t.Fatalf("%+v", again)
	}
	_, err = r.m.GuestMove(ctx, pass, 5, 5)
	r.refusal(err, domain.CaroCodeMatchOver)

	view, pass = r.join(r.invite(inviter).Code, domain.CaroModeBot)
	mt := r.m.liveMatch(view.MatchID)
	mt.mu.Lock()
	// A full board but for (9,9), with no five anywhere.
	for i := range mt.board {
		mt.board[i] = stoneX
		if (i/10/2+i%10)%2 == 1 {
			mt.board[i] = stoneO
		}
	}
	mt.board[at(9, 9)] = empty
	mt.mu.Unlock()
	done, err = r.m.GuestMove(ctx, pass, 9, 9)
	if err != nil || done.Winner != domain.CaroDraw || done.Result.Outcome != domain.CaroResultDraw {
		t.Fatalf("%+v %v", done, err)
	}
	r.untouched(inviter, 40)
}

func TestGuestTimesOutLikeAnyPlayer(t *testing.T) {
	r := newRig(t)
	inviter := r.user(0)
	r.hall.away[inviter] = true
	_, pass := r.join(r.invite(inviter).Code, "")
	for range domain.CaroMaxTimeouts {
		r.clock.advance(domain.CaroTurnTime)
	}
	if got := r.guestMatch(pass); got.Status != domain.CaroStatusFinished || got.EndReason != domain.CaroEndTimeout || got.Winner != "o" {
		t.Fatalf("%+v", got)
	}
}

func TestInviteAcceptAndWaitTimeout(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	inviter := r.user(10)

	link := r.invite(inviter)
	view, pass := r.join(link.Code, "")
	if view.Status != domain.CaroStatusWaiting || !view.WaitingForInviter || view.IsBotFallback || view.Turn != "" {
		t.Fatalf("%+v", view)
	}
	sent := r.hall.take(inviter)
	if len(sent) != 1 || sent[0].Invite == nil || sent[0].Invite.Code != link.Code || sent[0].Invite.MatchID != view.MatchID ||
		sent[0].Invite.ExpiresInMs != domain.CaroInviteWaitTimeout.Milliseconds() {
		t.Fatalf("%v", ops(sent))
	}
	_, err := r.m.GuestMove(ctx, pass, 0, 0)
	r.refusal(err, domain.CaroCodeWaitingForInviter)

	r.clock.advance(domain.CaroInviteWaitTimeout - time.Second)
	if got := r.guestMatch(pass); !got.WaitingForInviter {
		t.Fatalf("%+v", got)
	}
	accepted, err := r.m.AcceptInvite(ctx, inviter, link.Code)
	if err != nil || accepted.You != "o" || accepted.Turn != "x" || accepted.MatchID != view.MatchID || accepted.Players["x"].ID != "" {
		t.Fatalf("%+v %v", accepted, err)
	}
	if got := r.guestMatch(pass); got.Status != domain.CaroStatusActive || got.IsBotFallback || got.Players["o"].ID != "" {
		t.Fatalf("%+v", got)
	}
	// Leaving the lobby forfeits, as in any match.
	r.m.Leave(inviter)
	if got := r.guestMatch(pass); got.EndReason != domain.CaroEndLeft || got.Result.Outcome != domain.CaroResultWin {
		t.Fatalf("%+v", got)
	}

	// Nobody accepts: the next read starts the bot, and accept is too late.
	link = r.invite(inviter)
	view, pass = r.join(link.Code, "")
	r.hall.take(inviter)
	r.clock.advance(domain.CaroInviteWaitTimeout)
	_, err = r.m.AcceptInvite(ctx, inviter, link.Code)
	r.refusal(err, domain.CaroCodeInviteGuestGone)
	got := r.guestMatch(pass)
	if !got.IsBotFallback || got.Status != domain.CaroStatusActive || got.MatchID != view.MatchID || got.Turn != "x" {
		t.Fatalf("%+v", got)
	}
	if sent := r.hall.take(inviter); len(sent) != 1 || sent[0].Invite == nil || sent[0].Op != "caro_invite_closed" {
		t.Fatalf("%v", ops(sent))
	}
	_, err = r.m.AcceptInvite(ctx, inviter, link.Code)
	r.refusal(err, domain.CaroCodeInviteGuestGone)
}

func TestInviteStartsABotWhenTheInviterCannotPlay(t *testing.T) {
	r := newRig(t)
	busy := r.user(10)
	r.startBot(busy, domain.AICompanionMay, 0)
	if view, _ := r.join(r.invite(busy).Code, ""); !view.IsBotFallback {
		t.Fatalf("busy inviter: %+v", view)
	}
	deaf := r.user(10)
	r.hall.deaf[deaf] = true
	if view, _ := r.join(r.invite(deaf).Code, ""); !view.IsBotFallback || view.Status != domain.CaroStatusActive {
		t.Fatalf("unreachable inviter: %+v", view)
	}

	// Accept while already playing is refused and the guest keeps waiting.
	inviter := r.user(10)
	link := r.invite(inviter)
	_, pass := r.join(link.Code, "")
	r.startBot(inviter, domain.AICompanionMay, 0)
	_, err := r.m.AcceptInvite(context.Background(), inviter, link.Code)
	r.refusal(err, domain.CaroCodeAlreadyInMatch)
	if got := r.guestMatch(pass); !got.WaitingForInviter {
		t.Fatalf("%+v", got)
	}
}

func TestInviteHasOneGuest(t *testing.T) {
	r := newRig(t)
	inviter := r.user(0)
	r.hall.away[inviter] = true
	link := r.invite(inviter)

	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = r.m.JoinInvite(context.Background(), JoinRequest{Code: link.Code})
		}()
	}
	wg.Wait()
	joined := 0
	for _, err := range errs {
		if err == nil {
			joined++
			continue
		}
		r.refusal(err, domain.CaroCodeInviteUsed)
	}
	var matches int64
	if err := r.db.Model(&domain.CaroMatch{}).Count(&matches).Error; err != nil {
		t.Fatal(err)
	}
	if joined != 1 || matches != 1 {
		t.Fatalf("%d joined, %d matches", joined, matches)
	}
}

func TestAcceptAndFallbackDealOneBoard(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	inviter := r.user(0)
	for range 5 {
		link := r.invite(inviter)
		_, pass := r.join(link.Code, "")
		var wg sync.WaitGroup
		var acceptErr, fallbackErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, acceptErr = r.m.AcceptInvite(ctx, inviter, link.Code)
		}()
		go func() {
			defer wg.Done()
			_, fallbackErr = r.m.GuestFallbackBot(ctx, pass)
		}()
		wg.Wait()
		if fallbackErr != nil {
			t.Fatal(fallbackErr)
		}
		got := r.guestMatch(pass)
		if acceptErr != nil {
			r.refusal(acceptErr, domain.CaroCodeInviteGuestGone)
		}
		if got.IsBotFallback != (acceptErr != nil) {
			t.Fatalf("bot %v after accept %v", got.IsBotFallback, acceptErr)
		}
		if _, err := r.m.GuestForfeit(ctx, pass); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGuestMatchSurvivesARestart(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	inviter := r.user(0)
	r.hall.away[inviter] = true
	link := r.invite(inviter)
	_, pass := r.join(link.Code, "")
	if _, err := r.m.GuestMove(ctx, pass, 4, 4); err != nil {
		t.Fatal(err)
	}

	// A new process has none of the old one's timers.
	clock := &testClock{now: r.clock.Now()}
	next := NewManager(r.repo, r.hall, Config{Clock: clock, Rand: testRand(2), ThinkDelay: func(Tier) time.Duration { return 0 }})
	got, err := next.GuestMatch(ctx, pass)
	if err != nil || got.Status != domain.CaroStatusActive || got.Turn != "x" || got.MoveCount != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	clock.advance(time.Hour)
	next.Start()
	defer next.Stop()
	got, err = next.GuestMatch(ctx, pass)
	if err != nil || got.Status != domain.CaroStatusVoid || got.InviteStatus != domain.CaroInviteCompleted || got.Result.Outcome != domain.CaroResultVoid {
		t.Fatalf("%+v %v", got, err)
	}
	preview, err := next.LookupInvite(ctx, uuid.Nil, link.Code)
	if err != nil || preview.(InvitePreview).Status != domain.CaroInviteCompleted {
		t.Fatalf("%+v %v", preview, err)
	}
}

func TestInviteCodesAreRandomBase62(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		code, err := newInviteCode()
		if err != nil || !validInviteCode(code) || seen[code] {
			t.Fatalf("%q %v", code, err)
		}
		seen[code] = true
	}
	for _, bad := range []string{"", "short", "abcdefghijk-", "abcdefghijklm", "abcdefghij/."} {
		if validInviteCode(bad) {
			t.Fatalf("%q accepted", bad)
		}
	}
}
