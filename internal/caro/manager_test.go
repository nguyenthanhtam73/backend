package caro

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/repository"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type testClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*testTimer
}

type testTimer struct {
	clock *testClock
	when  time.Time
	fn    func()
	done  bool
}

func (t *testTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := t.done
	t.done = true
	return !was
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) AfterFunc(d time.Duration, fn func()) lobby.Stopper {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &testTimer{clock: c, when: c.now.Add(d), fn: fn}
	c.timers = append(c.timers, t)
	return t
}

// advance moves time forward, running due timers in order.
func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	end := c.now.Add(d)
	for {
		var next *testTimer
		for _, t := range c.timers {
			if !t.done && !t.when.After(end) && (next == nil || t.when.Before(next.when)) {
				next = t
			}
		}
		if next == nil {
			break
		}
		next.done = true
		c.now = next.when
		c.mu.Unlock()
		next.fn()
		c.mu.Lock()
	}
	c.now = end
	c.mu.Unlock()
}

type sentFrame struct {
	Op        string         `json:"op"`
	Channel   string         `json:"channel"`
	V         int            `json:"v"`
	Match     *MatchView     `json:"match"`
	Challenge *ChallengeView `json:"challenge"`
	Invite    *InviteNotice  `json:"invite"`
	raw       string
}

type testHall struct {
	mu     sync.Mutex
	people map[uuid.UUID]lobby.Person
	frames map[uuid.UUID][]sentFrame
	crowns map[uuid.UUID]time.Time
	hidden map[uuid.UUID]bool
	// away holds accounts whose socket is closed.
	away map[uuid.UUID]bool
	// deaf holds accounts whose socket is open but takes no frames.
	deaf map[uuid.UUID]bool

	badges      map[uuid.UUID]domain.CaroBadge
	badgesUntil time.Time
}

func (h *testHall) Present(userID uuid.UUID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.people[userID]
	return ok && !h.away[userID]
}

func (h *testHall) CaroTargetFor(userID uuid.UUID, targetID string) (lobby.CaroTarget, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	from, ok := h.people[userID]
	if !ok {
		return lobby.CaroTarget{}, lobby.ErrCaroNotJoined
	}
	if targetID == "bot" {
		return lobby.CaroTarget{}, lobby.ErrCaroBotTarget
	}
	for id, p := range h.people {
		if p.ID == targetID && id != userID {
			return lobby.CaroTarget{From: from, To: p, ToUserID: id, Hidden: h.hidden[id]}, nil
		}
	}
	return lobby.CaroTarget{}, lobby.ErrCaroUnknownTarget
}

func (h *testHall) PersonFor(userID uuid.UUID) (lobby.Person, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.people[userID]
	return p, ok
}

func (h *testHall) SendToUser(userID uuid.UUID, build func(string) []byte) bool {
	raw := build("lobby")
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.people[userID]; !ok || h.deaf[userID] {
		return false
	}
	var f sentFrame
	if err := json.Unmarshal(raw, &f); err != nil {
		panic(err)
	}
	f.raw = string(raw)
	h.frames[userID] = append(h.frames[userID], f)
	return true
}

func (h *testHall) SetCrown(userID uuid.UUID, until time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.crowns[userID] = until
}

func (h *testHall) SetCaroBadges(badges map[uuid.UUID]domain.CaroBadge, until time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.badges, h.badgesUntil = badges, until
}

func (h *testHall) ResidentPersonas() []string { return companionIDs() }

func (h *testHall) take(userID uuid.UUID) []sentFrame {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.frames[userID]
	delete(h.frames, userID)
	return out
}

func ops(frames []sentFrame) []string {
	out := make([]string, len(frames))
	for i, f := range frames {
		out[i] = f.Op
	}
	return out
}

type rig struct {
	t     *testing.T
	db    *gorm.DB
	repo  *repository.CaroRepository
	hall  *testHall
	clock *testClock
	m     *Manager
}

func newRig(t *testing.T) *rig { return newRigThink(t, 0) }

func newRigThink(t *testing.T, think time.Duration) *rig {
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
	if err := db.AutoMigrate(&domain.User{}, &domain.UserCoinWallet{}, &domain.UserCoinLedger{},
		&domain.CaroMatch{}, &domain.CaroEntry{}, &domain.CaroBossWin{},
		&domain.CaroDailyQuestClaim{}, &domain.CaroWeeklyStat{}, &domain.CaroInvite{}); err != nil {
		t.Fatal(err)
	}
	r := &rig{
		t: t, db: db, repo: repository.NewCaroRepository(db),
		hall: &testHall{
			people: map[uuid.UUID]lobby.Person{}, frames: map[uuid.UUID][]sentFrame{},
			crowns: map[uuid.UUID]time.Time{}, hidden: map[uuid.UUID]bool{}, away: map[uuid.UUID]bool{},
			deaf: map[uuid.UUID]bool{},
		},
		clock: &testClock{now: time.Date(2026, 12, 27, 10, 0, 0, 0, streaktime.Location)},
	}
	r.m = NewManager(r.repo, r.hall, Config{
		Clock: r.clock, Rand: testRand(1),
		ThinkDelay: func(Tier) time.Duration { return think },
	})
	return r
}

func (r *rig) user(xu int64) uuid.UUID {
	r.t.Helper()
	id := uuid.New()
	u := &domain.User{ID: id, Email: id.String() + "@caro.test", Username: "caro-" + id.String(), IsActive: true}
	if err := r.db.Create(u).Error; err != nil {
		r.t.Fatal(err)
	}
	if err := r.db.Create(&domain.UserCoinWallet{UserID: id, Balance: xu, EarnedBalance: xu, UpdatedAt: r.clock.Now()}).Error; err != nil {
		r.t.Fatal(err)
	}
	r.hall.people[id] = lobby.Person{ID: strings.ReplaceAll(uuid.NewString(), "-", ""), Nickname: "Bạn " + id.String()[:4]}
	return id
}

func (r *rig) target(id uuid.UUID) string { return r.hall.people[id].ID }

func (r *rig) balance(id uuid.UUID) int64 {
	r.t.Helper()
	day, err := r.repo.Day(context.Background(), id, r.clock.Now())
	if err != nil {
		r.t.Fatal(err)
	}
	return day.BalanceXu
}

// force pins the hidden tier a companion has for the next match.
func (r *rig) force(persona string, tier Tier) {
	now := r.clock.Now()
	ros := r.m.tiers
	ros.mu.Lock()
	defer ros.mu.Unlock()
	if tier == TierTrum {
		ros.boss = assignment{persona: persona, tier: TierTrum, since: now}
		delete(ros.slots, persona)
		return
	}
	if ros.boss.persona == persona || ros.boss.persona == "" {
		other := domain.AICompanionMay
		if persona == other {
			other = domain.AICompanionGio
		}
		ros.boss = assignment{persona: other, tier: TierTrum, since: now}
	}
	ros.slots[persona] = &assignment{persona: persona, tier: tier, since: now}
}

func (r *rig) startBot(user uuid.UUID, persona string, stake int) MatchView {
	r.t.Helper()
	view, err := r.m.StartBot(context.Background(), user, persona, stake)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

func (r *rig) move(user, match uuid.UUID, row, col int) MatchView {
	r.t.Helper()
	view, err := r.m.Move(context.Background(), user, match, row, col)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

func (r *rig) get(user, match uuid.UUID) MatchView {
	r.t.Helper()
	view, err := r.m.Get(context.Background(), user, match)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

// place overwrites the live board so a test can set up a position.
func (r *rig) place(match uuid.UUID, stone uint8, cells [][2]int) {
	mt := r.m.liveMatch(match)
	mt.mu.Lock()
	defer mt.mu.Unlock()
	for _, c := range cells {
		mt.board[at(c[0], c[1])] = stone
	}
}

// winNow gives the player (X) four in a row and plays the fifth.
func (r *rig) winNow(user uuid.UUID, view MatchView) MatchView {
	r.t.Helper()
	if view.You != "x" {
		r.t.Fatalf("winNow plays X, got %q", view.You)
	}
	mt := r.m.liveMatch(view.MatchID)
	mt.mu.Lock()
	mt.board, mt.moves = decodeMoves(encodeMoves([]int{at(9, 0), at(0, 0), at(9, 1), at(0, 2), at(9, 2), at(0, 4), at(9, 3), at(0, 6)}))
	mt.mu.Unlock()
	return r.move(user, view.MatchID, 9, 4)
}

func (r *rig) refusal(err error, code string) *domain.CaroError {
	r.t.Helper()
	var refused *domain.CaroError
	if !errors.As(err, &refused) || refused.Code != code {
		r.t.Fatalf("got %v, want %s", err, code)
	}
	return refused
}

func count(v MatchView, stone string) int {
	n := 0
	for _, row := range v.Board {
		for _, c := range row {
			if c == stone {
				n++
			}
		}
	}
	return n
}

func TestHumanIsAlwaysXAgainstEveryBotTier(t *testing.T) {
	for _, tier := range []Tier{TierTapSu, TierQuenTay, TierCaoThu, TierTrum} {
		r := newRig(t)
		user := r.user(100)
		for i, bot := range domain.AICompanions() {
			persona := bot.ID
			if tier == TierTrum && !slices.Contains(companionIDs(), persona) {
				continue
			}
			r.force(persona, tier)
			view := r.startBot(user, persona, 0)
			if view.You != "x" || view.Turn != "x" || view.MoveCount != 0 || count(view, "o") != 0 {
				t.Fatalf("%s %s (#%d): %+v", tier, persona, i, view)
			}
			x, o := view.Players["x"], view.Players["o"]
			if x.Kind != playerHuman || !x.You || o.Kind != playerAI || o.Persona != persona {
				t.Fatalf("%s seats %+v", tier, view.Players)
			}
			if view.IsBossMatch != (tier == TierTrum) {
				t.Fatalf("%s is_boss_match %v", tier, view.IsBossMatch)
			}
			stored, _, err := r.repo.Match(context.Background(), view.MatchID)
			if err != nil || stored.PlayerX != user || stored.PlayerO != uuid.Nil || stored.BotTier != string(tier) {
				t.Fatalf("stored %+v %v", stored, err)
			}
			after := r.move(user, view.MatchID, 4, 4)
			if after.Board[4][4] != "x" || count(after, "x") != 1 || count(after, "o") != 1 || after.Turn != "x" {
				t.Fatalf("%s reply %+v", tier, after)
			}
			if _, err := r.m.Forfeit(context.Background(), user, view.MatchID); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestMatchViewHidesTheTier(t *testing.T) {
	r := newRig(t)
	user := r.user(100)
	for _, tier := range []Tier{TierTapSu, TierQuenTay, TierCaoThu} {
		r.force(domain.AICompanionCam, tier)
		view := r.startBot(user, domain.AICompanionCam, 0)
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{string(tier), "tier", user.String()} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("view leaks %q: %s", secret, raw)
			}
		}
		if _, err := r.m.Forfeit(context.Background(), user, view.MatchID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWinPaysAndShowsTheLine(t *testing.T) {
	r := newRig(t)
	user := r.user(100)
	r.force(domain.AICompanionCam, TierCaoThu)
	view := r.startBot(user, domain.AICompanionCam, 20)
	if r.balance(user) != 80 || view.Stake != 20 || view.Pot != 40 || view.Result != nil || view.Expressions != nil {
		t.Fatalf("start %+v", view)
	}
	r.hall.take(user)
	done := r.winNow(user, view)
	if done.Status != domain.CaroStatusFinished || done.Winner != "x" || done.EndReason != domain.CaroEndFiveInRow || done.Turn != "" {
		t.Fatalf("%+v", done)
	}
	if done.LastMove == nil || *done.LastMove != (Cell{Row: 9, Col: 4}) || len(done.WinningCells) != 5 || done.TurnDeadline != nil {
		t.Fatalf("last %v cells %v", done.LastMove, done.WinningCells)
	}
	if !slices.Contains(winnerExpressions, done.Expressions.Winner) || !slices.Contains(loserExpressions, done.Expressions.Loser) {
		t.Fatalf("expressions %+v", done.Expressions)
	}
	res := done.Result
	if res == nil || res.Outcome != "win" || res.PayoutXu != 40 || res.NetXu != 20 || res.BalanceXu != 120 || res.DailyWinXu != 20 || res.DailyWinCap != 60 || res.BossFirstWinBonus != 0 || res.HasCaroCrown {
		t.Fatalf("result %+v", res)
	}
	frames := r.hall.take(user)
	last := frames[len(frames)-1]
	if last.Op != lobby.OpCaroMatchEnd || last.Channel != "lobby" || last.V != 1 || last.Match.Result.PayoutXu != 40 {
		t.Fatalf("%v %s", ops(frames), last.raw)
	}
	// The finished match reads back the same way.
	again := r.get(user, view.MatchID)
	if again.Winner != "x" || len(again.WinningCells) != 5 || *again.LastMove != *done.LastMove || again.Expressions.Loser != done.Expressions.Loser || again.Result.PayoutXu != 40 {
		t.Fatalf("replay %+v", again)
	}
	_, err := r.m.Move(context.Background(), user, view.MatchID, 0, 0)
	r.refusal(err, domain.CaroCodeMatchOver)
	_, err = r.m.Get(context.Background(), r.user(0), view.MatchID)
	r.refusal(err, domain.CaroCodeMatchNotFound)
}

func TestLosingToTheBot(t *testing.T) {
	r := newRig(t)
	user := r.user(20)
	r.force(domain.AICompanionCam, TierCaoThu)
	view := r.startBot(user, domain.AICompanionCam, 10)
	r.place(view.MatchID, stoneO, line(0, 0, 0, 1, 4))
	done := r.move(user, view.MatchID, 9, 9)
	if done.Winner != "o" || done.Result.Outcome != "loss" || done.Result.NetXu != -10 || done.Result.BalanceXu != 10 || len(done.WinningCells) != 5 {
		t.Fatalf("%+v %+v", done, done.Result)
	}
}

func TestDrawRefunds(t *testing.T) {
	r := newRig(t)
	user := r.user(20)
	view := r.startBot(user, domain.AICompanionCam, 10)
	mt := r.m.liveMatch(view.MatchID)
	mt.mu.Lock()
	for i := range mt.board {
		mt.board[i] = drawnStone(i)
	}
	last := -1
	for i := range mt.board {
		if mt.board[i] == stoneX {
			last = i
		}
	}
	mt.board[last] = empty
	mt.mu.Unlock()
	done := r.move(user, view.MatchID, cellOf(last).Row, cellOf(last).Col)
	if done.Winner != domain.CaroDraw || done.EndReason != domain.CaroEndDraw || done.Result.PayoutXu != 10 || done.Result.BalanceXu != 20 || done.Expressions != nil || len(done.WinningCells) != 0 {
		t.Fatalf("%+v %+v", done, done.Result)
	}
}

func TestInsufficientXu(t *testing.T) {
	r := newRig(t)
	user := r.user(3)
	_, err := r.m.StartBot(context.Background(), user, domain.AICompanionMay, 5)
	got := r.refusal(err, domain.CaroCodeInsufficientXu)
	if got.RequiredXu != 5 || got.BalanceXu != 3 || got.Message() == "" {
		t.Fatalf("%+v", got)
	}
	r.startBot(user, domain.AICompanionMay, 0)
	_, err = r.m.StartBot(context.Background(), user, domain.AICompanionGio, 0)
	r.refusal(err, domain.CaroCodeAlreadyInMatch)
	_, err = r.m.StartBot(context.Background(), user, "nobody", 0)
	r.refusal(err, domain.CaroCodeUnknownPersona)
	_, err = r.m.StartBot(context.Background(), user, domain.AICompanionMay, 15)
	r.refusal(err, domain.CaroCodeInvalidStake)
}

func TestMoveValidation(t *testing.T) {
	r := newRigThink(t, time.Second)
	user := r.user(0)
	view := r.startBot(user, domain.AICompanionMay, 0)
	ctx := context.Background()
	_, err := r.m.Move(ctx, user, view.MatchID, 10, 0)
	r.refusal(err, domain.CaroCodeOutOfBounds)
	_, err = r.m.Move(ctx, r.user(0), view.MatchID, 0, 0)
	r.refusal(err, domain.CaroCodeMatchNotFound)
	_, err = r.m.Move(ctx, user, uuid.New(), 0, 0)
	r.refusal(err, domain.CaroCodeMatchNotFound)

	// The bot thinks, so it is not the player's turn until it moves.
	after := r.move(user, view.MatchID, 4, 4)
	if after.Turn != "o" || after.TurnDeadline != nil || count(after, "o") != 0 {
		t.Fatalf("%+v", after)
	}
	_, err = r.m.Move(ctx, user, view.MatchID, 0, 0)
	r.refusal(err, domain.CaroCodeNotYourTurn)
	r.hall.take(user)
	r.clock.advance(time.Second)
	frames := r.hall.take(user)
	if len(frames) != 1 || frames[0].Op != lobby.OpCaroMove || frames[0].Match.Turn != "x" || frames[0].Match.TurnRemainingMs != 20000 {
		t.Fatalf("%v", ops(frames))
	}
	_, err = r.m.Move(ctx, user, view.MatchID, 4, 4)
	r.refusal(err, domain.CaroCodeCellTaken)
}

func TestTimeoutWarnsThenForfeits(t *testing.T) {
	r := newRig(t)
	user := r.user(50)
	r.force(domain.AICompanionCam, TierTapSu)
	view := r.startBot(user, domain.AICompanionCam, 10)
	if view.TurnSeconds != 20 || view.TurnRemainingMs != 20000 || view.TimeoutWarning {
		t.Fatalf("%+v", view)
	}
	r.hall.take(user)

	r.clock.advance(20*time.Second - time.Millisecond)
	if got := r.get(user, view.MatchID); got.MoveCount != 0 {
		t.Fatal("timed out early")
	}
	r.clock.advance(time.Millisecond)
	warned := r.get(user, view.MatchID)
	if !warned.TimeoutWarning || warned.ConsecutiveTimeouts != 1 || warned.TimeoutPlayer != "x" || warned.Board[4][4] != "x" || warned.MoveCount != 2 {
		t.Fatalf("first timeout with an empty board plays the center: %+v", warned)
	}
	frames := r.hall.take(user)
	if len(frames) != 2 || !frames[0].Match.AutoMove || !frames[0].Match.TimeoutWarning || *frames[0].Match.LastMove != (Cell{Row: 4, Col: 4}) {
		t.Fatalf("%v", frames)
	}

	// A normal move clears the count.
	cell, _ := nearestEmpty(&r.m.liveMatch(view.MatchID).board, at(0, 0))
	moved := r.move(user, view.MatchID, cellOf(cell).Row, cellOf(cell).Col)
	if moved.TimeoutWarning || moved.ConsecutiveTimeouts != 0 || moved.AutoMove {
		t.Fatalf("%+v", moved)
	}

	last := *moved.LastMove
	r.clock.advance(20 * time.Second)
	auto := r.hall.take(user)
	var placed Cell
	for _, f := range auto {
		if f.Match.AutoMove {
			placed = *f.Match.LastMove
		}
	}
	if abs(placed.Row-last.Row) > 1 || abs(placed.Col-last.Col) > 1 {
		t.Fatalf("auto move %v is not next to %v", placed, last)
	}

	r.clock.advance(20 * time.Second)
	done := r.get(user, view.MatchID)
	if done.Status != domain.CaroStatusFinished || done.Winner != "o" || done.EndReason != domain.CaroEndTimeout || done.TimeoutWarning || done.ConsecutiveTimeouts != 2 {
		t.Fatalf("second timeout: %+v", done)
	}
	if done.Result.BalanceXu != 40 || done.Result.Outcome != "loss" {
		t.Fatalf("%+v", done.Result)
	}
}

func TestLateMoveCountsAsTimeout(t *testing.T) {
	r := newRig(t)
	user := r.user(0)
	view := r.startBot(user, domain.AICompanionCam, 0)
	mt := r.m.liveMatch(view.MatchID)
	mt.deadline = r.clock.Now()
	_, err := r.m.Move(context.Background(), user, view.MatchID, 0, 0)
	r.refusal(err, domain.CaroCodeTurnExpired)
	got := r.get(user, view.MatchID)
	if got.ConsecutiveTimeouts != 1 || got.Board[4][4] != "x" || got.Board[0][0] != "" {
		t.Fatalf("%+v", got)
	}
}

func TestForfeitAndLeaveLoseTheStake(t *testing.T) {
	r := newRig(t)
	user := r.user(50)
	view := r.startBot(user, domain.AICompanionCam, 10)
	done, err := r.m.Forfeit(context.Background(), user, view.MatchID)
	if err != nil || done.Winner != "o" || done.EndReason != domain.CaroEndForfeit || done.Result.BalanceXu != 40 {
		t.Fatalf("%+v %v", done, err)
	}
	_, err = r.m.Forfeit(context.Background(), user, view.MatchID)
	r.refusal(err, domain.CaroCodeMatchOver)

	view = r.startBot(user, domain.AICompanionCam, 10)
	r.m.Leave(user)
	got := r.get(user, view.MatchID)
	if got.EndReason != domain.CaroEndLeft || got.Winner != "o" || r.balance(user) != 30 {
		t.Fatalf("%+v", got)
	}
}

func TestPaidLimitPerBot(t *testing.T) {
	r := newRig(t)
	user := r.user(100)
	ctx := context.Background()
	for range 3 {
		view := r.startBot(user, domain.AICompanionCam, 5)
		if _, err := r.m.Forfeit(ctx, user, view.MatchID); err != nil {
			t.Fatal(err)
		}
	}
	_, err := r.m.StartBot(ctx, user, domain.AICompanionCam, 5)
	r.refusal(err, domain.CaroCodeOpponentDailyLimit)
	r.startBot(user, domain.AICompanionCam, 0)
	status, err := r.m.Status(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if status.PaidMatchesToday[domain.AICompanionCam] != 3 || status.OpponentDailyLimit != 3 || status.ActiveMatch == nil || status.BalanceXu != 85 || status.DailyWinXu != 0 || status.DailyWinCap != 60 {
		t.Fatalf("%+v", status)
	}
}

func TestBossFirstWinPaysAndCrowns(t *testing.T) {
	r := newRig(t)
	user := r.user(100)
	ctx := context.Background()

	r.force(domain.AICompanionCam, TierTrum)
	view := r.startBot(user, domain.AICompanionCam, 10)
	if !view.IsBossMatch {
		t.Fatal("not a boss match")
	}
	done := r.winNow(user, view)
	res := done.Result
	if res.BossFirstWinBonus != 5 || res.PayoutXu != 20 || res.BalanceXu != 115 || !res.HasCaroCrown || res.DailyWinXu != 10 {
		t.Fatalf("%+v", res)
	}
	midnight := time.Date(2026, 12, 28, 0, 0, 0, 0, streaktime.Location)
	if !r.hall.crowns[user].Equal(midnight) || !r.m.CrownUntil(ctx, user).Equal(midnight) {
		t.Fatalf("crown until %v", r.hall.crowns[user])
	}
	status, err := r.m.Status(ctx, user)
	if err != nil || !status.HasCaroCrown || !status.BossBonusClaimedToday || status.CrownExpiresAt == nil || !status.CrownExpiresAt.Equal(midnight) {
		t.Fatalf("%+v %v", status, err)
	}

	r.force(domain.AICompanionMay, TierTrum)
	done = r.winNow(user, r.startBot(user, domain.AICompanionMay, 0))
	if done.Result.BossFirstWinBonus != 0 || !done.Result.HasCaroCrown || done.Result.BalanceXu != 115 {
		t.Fatalf("%+v", done.Result)
	}

	r.clock.advance(15 * time.Hour)
	if !r.m.CrownUntil(ctx, user).IsZero() {
		t.Fatal("crown outlived the day")
	}
	status, err = r.m.Status(ctx, user)
	if err != nil || status.HasCaroCrown || status.CrownExpiresAt != nil || status.DailyWinXu != 0 {
		t.Fatalf("%+v %v", status, err)
	}
}

func TestTwoWinsStepTheBotUp(t *testing.T) {
	r := newRig(t)
	user := r.user(0)
	ctx := context.Background()
	tierOf := func(view MatchView) Tier {
		stored, _, err := r.repo.Match(ctx, view.MatchID)
		if err != nil {
			t.Fatal(err)
		}
		return Tier(stored.BotTier)
	}
	play := func(win bool) Tier {
		r.force(domain.AICompanionCam, TierTapSu)
		view := r.startBot(user, domain.AICompanionCam, 0)
		tier := tierOf(view)
		if win {
			r.winNow(user, view)
		} else if _, err := r.m.Forfeit(ctx, user, view.MatchID); err != nil {
			t.Fatal(err)
		}
		r.clock.advance(time.Minute)
		return tier
	}
	for i, step := range []struct {
		win  bool
		want Tier
	}{{true, TierTapSu}, {true, TierTapSu}, {true, TierCaoThu}, {false, TierCaoThu}, {true, TierTapSu}, {false, TierTapSu}} {
		if got := play(step.win); got != step.want {
			t.Fatalf("match %d: %s, want %s", i+1, got, step.want)
		}
	}
	// A stepped-up bot never becomes a second Boss, and another player is unaffected.
	play(true)
	play(true)
	r.force(domain.AICompanionCam, TierTapSu)
	view := r.startBot(user, domain.AICompanionCam, 0)
	if view.IsBossMatch || tierOf(view) != TierCaoThu {
		t.Fatalf("%+v", view)
	}
	other := r.user(0)
	if got := tierOf(r.startBot(other, domain.AICompanionCam, 0)); got != TierTapSu {
		t.Fatalf("another player got %s", got)
	}
}

func TestFinishedMatchesRotateTheBoss(t *testing.T) {
	r := newRig(t)
	user := r.user(0)
	first := ""
	for _, p := range companionIDs() {
		if tier, _ := r.m.tiers.Assign(p); tier == TierTrum {
			first = p
		}
	}
	for range rotateMatches {
		view := r.startBot(user, first, 0)
		if !view.IsBossMatch {
			t.Fatal("boss rotated early")
		}
		if _, err := r.m.Forfeit(context.Background(), user, view.MatchID); err != nil {
			t.Fatal(err)
		}
	}
	if view := r.startBot(user, first, 0); view.IsBossMatch {
		t.Fatal("the same companion is still the boss after four matches")
	}
}

func (r *rig) challenge(from, to uuid.UUID, stake int) ChallengeView {
	r.t.Helper()
	c, err := r.m.Challenge(context.Background(), from, r.target(to), stake)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *rig) accept(to uuid.UUID, c ChallengeView) MatchView {
	r.t.Helper()
	view, err := r.m.Accept(context.Background(), to, c.ChallengeID)
	if err != nil {
		r.t.Fatal(err)
	}
	return view
}

// holderOfX is which of the two moves first in the match b accepted.
func holderOfX(view MatchView, a, b uuid.UUID) uuid.UUID {
	if view.You == "x" {
		return b
	}
	return a
}

func TestPvPMatchFlow(t *testing.T) {
	r := newRig(t)
	a, b := r.user(50), r.user(50)
	ctx := context.Background()

	c := r.challenge(a, b, 10)
	if r.balance(a) != 50 || c.Stake != 10 || c.ExpiresInMs != 30000 || c.To.ID != r.target(b) {
		t.Fatalf("%+v", c)
	}
	if got := r.hall.take(b); len(got) != 1 || got[0].Op != lobby.OpCaroChallenge || got[0].Challenge.ChallengeID != c.ChallengeID || strings.Contains(got[0].raw, a.String()) {
		t.Fatalf("%v", got)
	}
	status, err := r.m.Status(ctx, b)
	if err != nil || len(status.IncomingChallenges) != 1 || len(status.OutgoingChallenges) != 0 {
		t.Fatalf("%+v %v", status, err)
	}
	_, err = r.m.Accept(ctx, a, c.ChallengeID)
	r.refusal(err, domain.CaroCodeChallengeNotFound)

	view := r.accept(b, c)
	if view.Mode != domain.CaroModePvP || view.IsBossMatch || r.balance(a) != 40 || r.balance(b) != 40 {
		t.Fatalf("%+v", view)
	}
	x := holderOfX(view, a, b)
	o := a
	if x == a {
		o = b
	}
	for _, id := range []uuid.UUID{a, b} {
		got := r.hall.take(id)
		if len(got) != 1 || got[0].Op != lobby.OpCaroMatchStart || got[0].Match.Turn != "x" || strings.Contains(got[0].raw, a.String()) || strings.Contains(got[0].raw, b.String()) {
			t.Fatalf("%v", got)
		}
	}
	_, err = r.m.Move(ctx, o, view.MatchID, 0, 0)
	r.refusal(err, domain.CaroCodeNotYourTurn)
	r.move(x, view.MatchID, 4, 4)
	if got := r.hall.take(o); len(got) != 1 || got[0].Op != lobby.OpCaroMove || got[0].Match.You != "o" || got[0].Match.Turn != "o" || *got[0].Match.LastMove != (Cell{Row: 4, Col: 4}) {
		t.Fatalf("%v", got)
	}

	// O times out once, then X does: each has their own count.
	r.clock.advance(20 * time.Second)
	mid := r.get(x, view.MatchID)
	if mid.TimeoutPlayer != "o" || mid.ConsecutiveTimeouts != 1 || !mid.TimeoutWarning {
		t.Fatalf("%+v", mid)
	}
	r.clock.advance(20 * time.Second)
	r.clock.advance(20 * time.Second)
	done := r.get(x, view.MatchID)
	if done.Winner != "x" || done.EndReason != domain.CaroEndTimeout || done.Result.BalanceXu != 60 {
		t.Fatalf("%+v %+v", done, done.Result)
	}
	if lost := r.get(o, view.MatchID); lost.Result.Outcome != "loss" || lost.Result.BalanceXu != 40 || *lost.Expressions != *done.Expressions {
		t.Fatalf("%+v", lost.Result)
	}
}

func TestPvPRematchesAlternateWhoMovesFirst(t *testing.T) {
	r := newRig(t)
	a, b := r.user(200), r.user(200)
	ctx := context.Background()

	var previous uuid.UUID
	for i := range 7 {
		// Either side may ask for the rematch.
		from, to := a, b
		if i%3 == 1 {
			from, to = b, a
		}
		stake := 0
		if i%2 == 0 && i < 6 {
			stake = 5
		}
		view := r.accept(to, r.challenge(from, to, stake))
		x := holderOfX(view, from, to)
		if i > 0 && x == previous {
			t.Fatalf("rematch %d: the same player moves first again", i)
		}
		if view.Turn != "x" {
			t.Fatalf("turn %q", view.Turn)
		}
		previous = x
		if _, err := r.m.Forfeit(ctx, from, view.MatchID); err != nil {
			t.Fatal(err)
		}
		r.clock.advance(time.Minute)
	}

	// A third player does not disturb the pair's order, and nor does a restart.
	c := r.user(50)
	side := r.accept(c, r.challenge(a, c, 0))
	if _, err := r.m.Forfeit(ctx, a, side.MatchID); err != nil {
		t.Fatal(err)
	}
	r.clock.advance(time.Minute)
	r.m = NewManager(r.repo, r.hall, Config{Clock: r.clock, Rand: testRand(99), ThinkDelay: func(Tier) time.Duration { return 0 }})
	view := r.accept(b, r.challenge(a, b, 0))
	if holderOfX(view, a, b) == previous {
		t.Fatal("the order was lost")
	}
}

func TestPvPFirstMatchIsACoinFlip(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	challengerFirst := 0
	const n = 200
	for range n {
		a, b := r.user(0), r.user(0)
		view := r.accept(b, r.challenge(a, b, 0))
		if holderOfX(view, a, b) == a {
			challengerFirst++
		}
		if _, err := r.m.Forfeit(ctx, a, view.MatchID); err != nil {
			t.Fatal(err)
		}
	}
	between(t, "challenger moves first", float64(challengerFirst)/n, 0.4, 0.6)
}

func TestRematchNeedsNoCooldownAfterAnAcceptedChallenge(t *testing.T) {
	r := newRig(t)
	a, b := r.user(0), r.user(0)
	view := r.accept(b, r.challenge(a, b, 0))
	if _, err := r.m.Forfeit(context.Background(), a, view.MatchID); err != nil {
		t.Fatal(err)
	}
	r.challenge(a, b, 0)
}

func TestChallengeRefusals(t *testing.T) {
	r := newRig(t)
	a, b := r.user(50), r.user(2)
	ctx := context.Background()
	try := func(from uuid.UUID, target string, stake int, code string) *domain.CaroError {
		t.Helper()
		_, err := r.m.Challenge(ctx, from, target, stake)
		return r.refusal(err, code)
	}
	try(a, r.target(b), 7, domain.CaroCodeInvalidStake)
	try(uuid.New(), r.target(b), 0, domain.CaroCodeNotInLobby)
	try(a, "bot", 0, domain.CaroCodeCannotChallengeBot)
	try(a, "nobody", 0, domain.CaroCodeUnknownTarget)
	try(b, r.target(a), 5, domain.CaroCodeInsufficientXu)

	// The challenger hears only that the other side cannot cover the stake.
	c := r.challenge(a, b, 5)
	r.hall.take(a)
	_, err := r.m.Accept(ctx, b, c.ChallengeID)
	if got := r.refusal(err, domain.CaroCodeInsufficientXu); got.BalanceXu != 2 {
		t.Fatalf("%+v", got)
	}
	if r.balance(a) != 50 {
		t.Fatal("challenger paid for a refused accept")
	}
	// The accepter can still answer after earning the xu.
	try(a, r.target(b), 0, domain.CaroCodeChallengePending)
	if err := r.m.Decline(b, c.ChallengeID); err != nil {
		t.Fatal(err)
	}
	if got := r.hall.take(a); len(got) != 1 || got[0].Op != lobby.OpCaroChallengeDeclined {
		t.Fatalf("%v", got)
	}
	if got := try(a, r.target(b), 0, domain.CaroCodeChallengeCooldown); got.RetryAfterMs <= 0 {
		t.Fatalf("%+v", got)
	}

	// The challenger running short is reported without their balance.
	poor, rich := r.user(5), r.user(50)
	c = r.challenge(poor, rich, 5)
	r.db.Model(&domain.UserCoinWallet{}).Where("user_id = ?", poor).Updates(map[string]any{"balance": 0, "earned_balance": 0})
	_, err = r.m.Accept(ctx, rich, c.ChallengeID)
	if got := r.refusal(err, domain.CaroCodeOpponentNoXu); got.BalanceXu != 0 || got.RequiredXu != 0 {
		t.Fatalf("%+v", got)
	}
	if got := r.hall.take(poor); len(got) != 1 || got[0].Op != lobby.OpCaroChallengeCancelled {
		t.Fatalf("%v", got)
	}

	// Five a minute.
	spammer := r.user(0)
	for i := range challengesPerMinute {
		c := r.challenge(spammer, r.user(0), 0)
		if err := r.m.Cancel(spammer, c.ChallengeID); err != nil {
			t.Fatal(i, err)
		}
	}
	try(spammer, r.target(r.user(0)), 0, domain.CaroCodeChallengeRateLimited)
	r.clock.advance(time.Minute)
	r.challenge(spammer, r.user(0), 0)
}

func TestAcceptNeedsTheChallengerStillThere(t *testing.T) {
	r := newRig(t)
	a, b := r.user(20), r.user(20)
	c := r.challenge(a, b, 10)
	r.hall.away[a] = true
	_, err := r.m.Accept(context.Background(), b, c.ChallengeID)
	r.refusal(err, domain.CaroCodeChallengeNotFound)
	if r.balance(a) != 20 || r.balance(b) != 20 {
		t.Fatal("a stake moved for a challenger who had gone")
	}
}

func TestPvPViewNamesTheOpponentForARematch(t *testing.T) {
	r := newRig(t)
	a, b := r.user(0), r.user(0)
	view := r.accept(b, r.challenge(a, b, 0))
	seen := map[string]bool{}
	for _, p := range view.Players {
		seen[p.ID] = true
	}
	if !seen[r.target(a)] || !seen[r.target(b)] {
		t.Fatalf("%+v", view.Players)
	}
}

func TestMatchVoidedElsewhereShowsAsVoid(t *testing.T) {
	r := newRig(t)
	user := r.user(20)
	view := r.startBot(user, domain.AICompanionCam, 10)
	if _, err := r.repo.Settle(context.Background(), domain.CaroOutcome{MatchID: view.MatchID, EndReason: domain.CaroEndVoid}, r.clock.Now()); err != nil {
		t.Fatal(err)
	}
	done, err := r.m.Forfeit(context.Background(), user, view.MatchID)
	if err != nil || done.Status != domain.CaroStatusVoid || done.Winner != "" || done.Expressions != nil || done.Result.BalanceXu != 20 {
		t.Fatalf("%+v %v", done, err)
	}
}

func TestChallengeExpiresHidesAndDrops(t *testing.T) {
	r := newRig(t)
	a, b := r.user(0), r.user(0)
	ctx := context.Background()
	c := r.challenge(a, b, 0)
	r.hall.take(a)
	r.hall.take(b)
	r.clock.advance(ChallengeTTL)
	for _, id := range []uuid.UUID{a, b} {
		if got := r.hall.take(id); len(got) != 1 || got[0].Op != lobby.OpCaroChallengeExpired {
			t.Fatalf("%v", got)
		}
	}
	_, err := r.m.Accept(ctx, b, c.ChallengeID)
	r.refusal(err, domain.CaroCodeChallengeNotFound)

	// A player who hid the challenger never hears from them.
	d := r.user(0)
	r.hall.hidden[d] = true
	c = r.challenge(a, d, 0)
	if got := r.hall.take(d); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	_, err = r.m.Accept(ctx, d, c.ChallengeID)
	r.refusal(err, domain.CaroCodeChallengeNotFound)
	if status, _ := r.m.Status(ctx, d); len(status.IncomingChallenges) != 0 {
		t.Fatalf("%+v", status.IncomingChallenges)
	}
	r.m.Leave(a)

	// Leaving withdraws challenges in both directions.
	e, f := r.user(0), r.user(0)
	c = r.challenge(e, f, 0)
	r.hall.take(f)
	r.m.Leave(e)
	if got := r.hall.take(f); len(got) != 1 || got[0].Op != lobby.OpCaroChallengeCancelled {
		t.Fatalf("%v", got)
	}

	// A busy player cannot be challenged.
	g, h := r.user(0), r.user(0)
	r.startBot(h, domain.AICompanionMay, 0)
	_, err = r.m.Challenge(ctx, g, r.target(h), 0)
	r.refusal(err, domain.CaroCodeOpponentBusy)
}

func TestShutdownRefunds(t *testing.T) {
	r := newRig(t)
	user := r.user(20)
	view := r.startBot(user, domain.AICompanionMay, 20)
	r.m.Shutdown()
	got := r.get(user, view.MatchID)
	if got.Status != domain.CaroStatusVoid || got.EndReason != domain.CaroEndVoid || got.Result.BalanceXu != 20 || got.Result.Outcome != domain.CaroResultVoid || got.Expressions != nil {
		t.Fatalf("%+v %+v", got, got.Result)
	}
}

func TestSweeperRefundsAbandonedMatches(t *testing.T) {
	r := newRig(t)
	user := r.user(20)
	view := r.startBot(user, domain.AICompanionMay, 20)
	// A new process over the same database does not hold the board.
	next := NewManager(r.repo, r.hall, Config{Clock: &testClock{now: r.clock.Now()}, Rand: testRand(2)})
	next.Start()
	defer next.Stop()
	if r.balance(user) != 0 {
		t.Fatal("refunded a match that may still be running elsewhere")
	}
	next.clock.(*testClock).advance(staleAfter + sweepEvery)
	if r.balance(user) != 20 {
		t.Fatalf("balance %d", r.balance(user))
	}
	// The old process learns the match is gone at its next move.
	got := r.move(user, view.MatchID, 4, 4)
	if got.Status != domain.CaroStatusVoid {
		t.Fatalf("%+v", got)
	}
}

type flakyStore struct {
	*repository.CaroRepository
	fail int
}

func (s *flakyStore) Settle(ctx context.Context, o domain.CaroOutcome, now time.Time) (domain.CaroSettlement, error) {
	if s.fail > 0 {
		s.fail--
		return domain.CaroSettlement{}, errors.New("database down")
	}
	return s.CaroRepository.Settle(ctx, o, now)
}

func TestFailedSettlementIsRetried(t *testing.T) {
	r := newRig(t)
	store := &flakyStore{CaroRepository: r.repo, fail: 2}
	r.m = NewManager(store, r.hall, Config{Clock: r.clock, Rand: testRand(1), ThinkDelay: func(Tier) time.Duration { return 0 }})
	user := r.user(20)
	view := r.startBot(user, domain.AICompanionMay, 10)
	done := r.winNow(user, view)
	if done.Status != domain.CaroStatusFinished || done.Result != nil {
		t.Fatalf("%+v", done)
	}
	_, err := r.m.StartBot(context.Background(), user, domain.AICompanionGio, 0)
	r.refusal(err, domain.CaroCodeAlreadyInMatch)
	r.clock.advance(2 * settleRetry)
	if got := r.get(user, view.MatchID); got.Result == nil || got.Result.BalanceXu != 30 {
		t.Fatalf("%+v", got)
	}
}

func TestNaturalThinkDelays(t *testing.T) {
	r := newRig(t)
	m := NewManager(r.repo, r.hall, Config{Clock: r.clock})
	for tier, want := range map[Tier][2]time.Duration{
		TierTapSu:   {800 * time.Millisecond, 1500 * time.Millisecond},
		TierQuenTay: {1000 * time.Millisecond, 1800 * time.Millisecond},
		TierCaoThu:  {1400 * time.Millisecond, 2200 * time.Millisecond},
		TierTrum:    {1800 * time.Millisecond, 2500 * time.Millisecond},
	} {
		for range 200 {
			if got := m.think(tier); got < want[0] || got > want[1] {
				t.Fatalf("%s thinks for %v", tier, got)
			}
		}
	}
}
