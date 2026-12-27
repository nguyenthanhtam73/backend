package caro

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

const (
	// staleAfter is how long a stored live match may go without a turn before
	// it is voided and refunded. Turns beat at least every turn timer.
	staleAfter    = 90 * time.Second
	sweepEvery    = 30 * time.Second
	settleRetry   = 5 * time.Second
	storeDeadline = 5 * time.Second
	// stepUpStreak wins in a row against one companion raise it to cao_thu.
	stepUpStreak = 2
)

// Store keeps matches and moves xu. repository.CaroRepository implements it.
type Store interface {
	Precheck(ctx context.Context, userID uuid.UUID, stake int, opponentKey string, now time.Time) error
	Start(ctx context.Context, match domain.CaroMatch, seats []domain.CaroEntry, now time.Time) error
	Touch(ctx context.Context, matchID uuid.UUID, moves string, now time.Time) (bool, error)
	Settle(ctx context.Context, outcome domain.CaroOutcome, now time.Time) (domain.CaroSettlement, error)
	VoidStale(ctx context.Context, cutoff time.Time, keep []uuid.UUID, now time.Time) (int, error)
	Match(ctx context.Context, id uuid.UUID) (domain.CaroMatch, []domain.CaroEntry, error)
	Day(ctx context.Context, userID uuid.UUID, now time.Time) (domain.CaroDay, error)
	BossWonOn(ctx context.Context, userID uuid.UUID, now time.Time) (bool, error)
	WinStreak(ctx context.Context, userID uuid.UUID, opponentKey string, limit int) (int, error)
	LastPvPFirst(ctx context.Context, a, b uuid.UUID) (uuid.UUID, bool, error)
	DailyQuest(ctx context.Context, userID uuid.UUID, now time.Time) (domain.CaroDailyQuest, error)
	ClaimDailyQuest(ctx context.Context, userID uuid.UUID, now time.Time) (domain.CaroDailyQuest, int64, error)
	WeekBoard(ctx context.Context, userID uuid.UUID, limit int, now time.Time) ([]domain.CaroStanding, domain.CaroStanding, error)
	WeekBadges(ctx context.Context, now time.Time) (map[uuid.UUID]domain.CaroBadge, error)

	DisplayName(ctx context.Context, userID uuid.UUID) (string, error)
	CreateInvite(ctx context.Context, invite domain.CaroInvite, maxOpen int, now time.Time) error
	Invite(ctx context.Context, code string) (domain.CaroInvite, error)
	CancelInvite(ctx context.Context, code string, inviterID uuid.UUID, now time.Time) (bool, error)
	ClaimInvite(ctx context.Context, claim domain.CaroInviteClaim, match *domain.CaroMatch, now time.Time) (bool, error)
	StartInviteMatch(ctx context.Context, code string, match domain.CaroMatch, seats []domain.CaroEntry, now time.Time) (bool, error)
	CloseInvite(ctx context.Context, code string) (bool, error)
}

// Lobby is the part of *lobby.Hub the tables use. None of these may be called
// by the hub while it holds its own lock.
type Lobby interface {
	CaroTargetFor(userID uuid.UUID, targetID string) (lobby.CaroTarget, error)
	PersonFor(userID uuid.UUID) (lobby.Person, bool)
	Present(userID uuid.UUID) bool
	SendToUser(userID uuid.UUID, build func(channel string) []byte) bool
	SetCrown(userID uuid.UUID, until time.Time)
	SetCaroBadges(badges map[uuid.UUID]domain.CaroBadge, until time.Time)
	ResidentPersonas() []string
}

// Config tunes a Manager. Zero values use the production behaviour.
type Config struct {
	Clock lobby.Clock
	// ThinkDelay is the AI's pause before a move. Zero or less moves at once,
	// inside the call that gave it the turn.
	ThinkDelay func(Tier) time.Duration
	Rand       *rand.Rand
}

// Manager runs the live tables. It is safe for concurrent use.
//
// mu guards the maps below. Each match has its own lock; mu may be taken while
// a match lock is held, never the other way round.
type Manager struct {
	store Store
	hall  Lobby
	clock lobby.Clock
	think func(Tier) time.Duration
	tiers *roster

	rmu sync.Mutex
	rng *rand.Rand

	// badgeMu orders the lobby badge refreshes.
	badgeMu sync.Mutex

	mu         sync.Mutex
	live       map[uuid.UUID]*match
	byUser     map[uuid.UUID]uuid.UUID
	challenges map[string]*challenge
	cooldown   map[challengePair]time.Time
	sent       map[uuid.UUID][]time.Time
	sweeper    lobby.Stopper
	stopped    bool
}

type seat struct {
	userID   uuid.UUID
	nickname string
	// persona is set on the AI seat only.
	persona string
	// guest is the seat of a friend-invite player without an account.
	guest    bool
	timeouts int
}

type match struct {
	mu    sync.Mutex
	id    uuid.UUID
	mode  string
	stake int
	// seats is indexed by stone.
	seats [3]seat
	// guest is the guest's stone on a friend-invite match, or empty.
	guest uint8
	tier  Tier
	boss  bool
	gen   uint64

	board board
	moves []int
	turn  uint8
	// seq numbers turns so a late timer does nothing.
	seq      uint64
	deadline time.Time
	timer    lobby.Stopper
	botTimer lobby.Stopper

	status    string
	winner    string
	endReason string
	winning   []Cell
	auto      bool

	winnerExpr, loserExpr string
	results               map[uuid.UUID]domain.CaroPlayerResult
	crowned               map[uuid.UUID]bool
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) AfterFunc(d time.Duration, fn func()) lobby.Stopper { return time.AfterFunc(d, fn) }

// NewManager builds the tables. Call Start to refund matches a stopped process
// left behind.
func NewManager(store Store, hall Lobby, cfg Config) *Manager {
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	m := &Manager{
		store: store, hall: hall, clock: cfg.Clock, think: cfg.ThinkDelay, rng: cfg.Rand,
		live:       map[uuid.UUID]*match{},
		byUser:     map[uuid.UUID]uuid.UUID{},
		challenges: map[string]*challenge{},
		cooldown:   map[challengePair]time.Time{},
		sent:       map[uuid.UUID][]time.Time{},
	}
	m.tiers = newRoster(cfg.Clock.Now, m.newRand(), hall.ResidentPersonas)
	if m.think == nil {
		m.think = m.naturalDelay
	}
	return m
}

func (m *Manager) naturalDelay(tier Tier) time.Duration {
	r, ok := thinkRange[tier]
	if !ok {
		return 0
	}
	return r[0] + time.Duration(m.randN(int(r[1]-r[0])+1))
}

func (m *Manager) randN(n int) int {
	m.rmu.Lock()
	defer m.rmu.Unlock()
	return m.rng.IntN(n)
}

// newRand is a private generator, so AI search does not hold rmu.
func (m *Manager) newRand() *rand.Rand {
	m.rmu.Lock()
	defer m.rmu.Unlock()
	return rand.New(rand.NewPCG(m.rng.Uint64(), m.rng.Uint64()))
}

func storeContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), storeDeadline)
}

// ---- lifecycle ----

// Start sweeps stale matches now and then periodically until Stop.
func (m *Manager) Start() { m.sweep() }

// Stop ends the sweeper.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	if m.sweeper != nil {
		m.sweeper.Stop()
	}
}

// Shutdown stops the sweeper and voids every live match, refunding stakes,
// because the boards do not survive the process.
func (m *Manager) Shutdown() {
	m.Stop()
	m.mu.Lock()
	open := make([]*match, 0, len(m.live))
	for _, mt := range m.live {
		open = append(open, mt)
	}
	m.mu.Unlock()
	for _, mt := range open {
		mt.mu.Lock()
		if mt.status == domain.CaroStatusActive {
			m.finishLocked(mt, "", domain.CaroEndVoid)
		}
		mt.mu.Unlock()
	}
}

func (m *Manager) sweep() {
	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	keep := make([]uuid.UUID, 0, len(m.live))
	for id := range m.live {
		keep = append(keep, id)
	}
	m.pruneChallengeLimitsLocked()
	m.mu.Unlock()

	ctx, cancel := storeContext()
	now := m.clock.Now()
	n, err := m.store.VoidStale(ctx, now.Add(-staleAfter), keep, now)
	cancel()
	if err != nil {
		slog.Warn("caro: stale match sweep failed", "error", err)
	}
	if n > 0 {
		slog.Info("caro: refunded stale matches", "count", n)
	}
	m.refreshBadges()

	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.stopped {
		m.sweeper = m.clock.AfterFunc(sweepEvery, m.sweep)
	}
}

// ---- starting a match ----

// StartBot opens a match against an AI companion. The player is always X and
// moves first, the companion is always O, at every tier.
func (m *Manager) StartBot(ctx context.Context, userID uuid.UUID, persona string, stake int) (MatchView, error) {
	var zero MatchView
	if !domain.ValidCaroStake(stake) {
		return zero, domain.NewCaroError(domain.CaroCodeInvalidStake)
	}
	bot, ok := domain.AICompanionByID(persona)
	if !ok {
		return zero, domain.NewCaroError(domain.CaroCodeUnknownPersona)
	}
	if id, busy := m.activeOf(userID); busy {
		return zero, &domain.CaroError{Code: domain.CaroCodeAlreadyInMatch, UserID: userID, MatchID: id}
	}
	key := domain.CaroBotOpponentKey(persona)
	tier, gen := m.tiers.Assign(persona)
	if tier != TierTrum {
		streak, err := m.store.WinStreak(ctx, userID, key, stepUpStreak)
		if err != nil {
			return zero, err
		}
		// Never to trum: the hall has exactly one Boss.
		if streak >= stepUpStreak {
			tier = TierCaoThu
		}
	}
	mt := &match{
		id: uuid.New(), mode: domain.CaroModeBot, stake: stake,
		tier: tier, boss: tier == TierTrum, gen: gen,
		turn: stoneX, status: domain.CaroStatusActive,
	}
	mt.seats[stoneX] = seat{userID: userID, nickname: m.nicknameOf(userID)}
	mt.seats[stoneO] = seat{nickname: bot.Name, persona: bot.ID}
	record := domain.CaroMatch{
		ID: mt.id, Mode: mt.mode, PlayerX: userID, PlayerO: uuid.Nil,
		BotPersona: persona, BotTier: string(tier), IsBoss: mt.boss, Stake: stake,
	}
	seats := []domain.CaroEntry{{UserID: userID, Seat: domain.CaroSeatX, OpponentKey: key}}
	if err := m.store.Start(ctx, record, seats, m.clock.Now()); err != nil {
		return zero, err
	}
	return m.open(mt, stoneX), nil
}

func (m *Manager) nicknameOf(userID uuid.UUID) string {
	card, _ := m.hall.PersonFor(userID)
	return card.Nickname
}

// open registers a stored match, starts X's turn, and tells both players.
func (m *Manager) open(mt *match, viewer uint8) MatchView {
	mt.mu.Lock()
	m.mu.Lock()
	m.live[mt.id] = mt
	for _, s := range mt.seats {
		if s.userID != uuid.Nil {
			m.byUser[s.userID] = mt.id
		}
	}
	m.mu.Unlock()
	m.beginTurnLocked(mt)
	m.emitLocked(mt, lobby.OpCaroMatchStart)
	m.botLocked(mt)
	view := m.viewLocked(mt, viewer)
	players := []uuid.UUID{mt.seats[stoneX].userID, mt.seats[stoneO].userID}
	mt.mu.Unlock()
	for _, id := range players {
		m.dropChallenges(id)
	}
	return view
}

func (m *Manager) unregister(mt *match) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.live, mt.id)
	for _, s := range mt.seats {
		if m.byUser[s.userID] == mt.id {
			delete(m.byUser, s.userID)
		}
	}
}

func (m *Manager) activeOf(userID uuid.UUID) (uuid.UUID, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.byUser[userID]
	return id, ok
}

func (m *Manager) liveMatch(id uuid.UUID) *match {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.live[id]
}

// seatOf is userID's stone, or empty.
func (mt *match) seatOf(userID uuid.UUID) uint8 {
	for _, p := range []uint8{stoneX, stoneO} {
		if userID != uuid.Nil && mt.seats[p].userID == userID {
			return p
		}
	}
	return empty
}

// ---- turns ----

func (mt *match) stopTimers() {
	for _, t := range []lobby.Stopper{mt.timer, mt.botTimer} {
		if t != nil {
			t.Stop()
		}
	}
	mt.timer, mt.botTimer = nil, nil
}

// beginTurnLocked starts the clock for mt.turn. The AI has no timeout.
func (m *Manager) beginTurnLocked(mt *match) {
	mt.stopTimers()
	mt.seq++
	mt.deadline = time.Time{}
	if mt.seats[mt.turn].persona != "" {
		return
	}
	mt.deadline = m.clock.Now().Add(domain.CaroTurnTime)
	id, seq := mt.id, mt.seq
	mt.timer = m.clock.AfterFunc(domain.CaroTurnTime, func() { m.onTurnTimer(id, seq) })
}

// botLocked plays or schedules the AI's move when it holds the turn.
func (m *Manager) botLocked(mt *match) {
	if mt.status != domain.CaroStatusActive || mt.seats[mt.turn].persona == "" {
		return
	}
	delay := m.think(mt.tier)
	if delay <= 0 {
		m.playBotLocked(mt)
		return
	}
	id, seq := mt.id, mt.seq
	mt.botTimer = m.clock.AfterFunc(delay, func() {
		mt := m.liveMatch(id)
		if mt == nil {
			return
		}
		mt.mu.Lock()
		defer mt.mu.Unlock()
		if mt.status == domain.CaroStatusActive && mt.seq == seq {
			m.playBotLocked(mt)
		}
	})
}

func (m *Manager) playBotLocked(mt *match) {
	m.applyLocked(mt, chooseMove(&mt.board, mt.turn, mt.tier, m.newRand()), false)
}

// applyLocked places a stone for mt.turn and moves the match on.
func (m *Manager) applyLocked(mt *match, cell int, auto bool) {
	mover := mt.turn
	mt.board[cell] = mover
	mt.moves = append(mt.moves, cell)
	mt.auto = auto
	if line := winningLine(&mt.board, cell); line != nil {
		mt.winning = line
		m.finishLocked(mt, seatName(mover), domain.CaroEndFiveInRow)
		return
	}
	if mt.board.full() {
		m.finishLocked(mt, domain.CaroDraw, domain.CaroEndDraw)
		return
	}
	mt.turn = other(mover)
	m.beginTurnLocked(mt)
	ctx, cancel := storeContext()
	alive, err := m.store.Touch(ctx, mt.id, encodeMoves(mt.moves), m.clock.Now())
	cancel()
	switch {
	case err != nil:
		slog.Warn("caro: could not save a move", "match_id", mt.id, "error", err)
	case !alive:
		m.finishLocked(mt, "", domain.CaroEndVoid)
		return
	}
	m.emitLocked(mt, lobby.OpCaroMove)
	m.botLocked(mt)
}

func (m *Manager) onTurnTimer(id uuid.UUID, seq uint64) {
	mt := m.liveMatch(id)
	if mt == nil {
		return
	}
	mt.mu.Lock()
	defer mt.mu.Unlock()
	if mt.status == domain.CaroStatusActive && mt.seq == seq {
		m.timeoutLocked(mt)
	}
}

// timeoutLocked places a stone for a player who ran out of time, or forfeits
// on the second timeout in a row.
func (m *Manager) timeoutLocked(mt *match) {
	late := &mt.seats[mt.turn]
	late.timeouts++
	if late.timeouts >= domain.CaroMaxTimeouts {
		mt.auto = false
		m.finishLocked(mt, seatName(other(mt.turn)), domain.CaroEndTimeout)
		return
	}
	from := centerCell
	if n := len(mt.moves); n > 0 {
		from = mt.moves[n-1]
	}
	cell, ok := nearestEmpty(&mt.board, from)
	if !ok {
		m.finishLocked(mt, domain.CaroDraw, domain.CaroEndDraw)
		return
	}
	m.applyLocked(mt, cell, true)
}

// ---- ending ----

func (m *Manager) finishLocked(mt *match, winner, reason string) {
	mt.stopTimers()
	mt.status = domain.CaroStatusFinished
	if reason == domain.CaroEndVoid {
		mt.status = domain.CaroStatusVoid
	}
	mt.winner, mt.endReason, mt.turn = winner, reason, empty
	if winner == domain.CaroSeatX || winner == domain.CaroSeatO {
		mt.winnerExpr = winnerExpressions[m.randN(len(winnerExpressions))]
		mt.loserExpr = loserExpressions[m.randN(len(loserExpressions))]
	}
	m.settleLocked(mt)
}

// settleLocked pays a finished match. A store failure is retried; the match
// stays registered, so its players cannot open another and the sweeper leaves
// it alone.
func (m *Manager) settleLocked(mt *match) {
	ctx, cancel := storeContext()
	now := m.clock.Now()
	names := map[uuid.UUID]string{}
	for _, s := range mt.seats {
		if s.userID != uuid.Nil {
			names[s.userID] = s.nickname
		}
	}
	got, err := m.store.Settle(ctx, domain.CaroOutcome{
		MatchID: mt.id, Winner: mt.winner, EndReason: mt.endReason, Moves: encodeMoves(mt.moves),
		WinnerExpr: mt.winnerExpr, LoserExpr: mt.loserExpr, Nicknames: names,
	}, now)
	cancel()
	if err != nil {
		slog.Error("caro: settlement failed, retrying", "match_id", mt.id, "error", err)
		m.clock.AfterFunc(settleRetry, func() {
			mt.mu.Lock()
			defer mt.mu.Unlock()
			if mt.results == nil {
				m.settleLocked(mt)
			}
		})
		return
	}
	mt.results = got.Players
	// Another process may have voided the match first. Show what was paid.
	for _, res := range got.Players {
		if got.Already && res.Result == domain.CaroResultVoid {
			mt.status, mt.winner, mt.endReason = domain.CaroStatusVoid, "", domain.CaroEndVoid
			mt.winning, mt.winnerExpr, mt.loserExpr = nil, "", ""
		}
	}
	mt.crowned = map[uuid.UUID]bool{}
	for userID, res := range got.Players {
		if res.BossBonus > 0 {
			m.hall.SetCrown(userID, endOfDay(now))
			mt.crowned[userID] = true
		} else if won, err := m.wonBossToday(userID); err == nil {
			mt.crowned[userID] = won
		}
	}
	// Guest matches do not move the hidden tiers of the hall.
	if bot := mt.seats[stoneO].persona; bot != "" && mt.guest == empty && mt.status == domain.CaroStatusFinished {
		m.tiers.Completed(bot, mt.gen)
	}
	m.unregister(mt)
	m.emitLocked(mt, lobby.OpCaroMatchEnd)
	if mt.status == domain.CaroStatusFinished {
		m.refreshBadges()
	}
}

func (m *Manager) wonBossToday(userID uuid.UUID) (bool, error) {
	ctx, cancel := storeContext()
	defer cancel()
	return m.store.BossWonOn(ctx, userID, m.clock.Now())
}

// endOfDay is the next Vietnam midnight.
func endOfDay(now time.Time) time.Time {
	local := now.In(streaktime.Location)
	return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, streaktime.Location)
}

// CrownUntil is when userID's crown ends, or zero without one.
func (m *Manager) CrownUntil(ctx context.Context, userID uuid.UUID) time.Time {
	now := m.clock.Now()
	won, err := m.store.BossWonOn(ctx, userID, now)
	if err != nil {
		slog.Warn("caro: could not read the crown", "error", err)
		return time.Time{}
	}
	if !won {
		return time.Time{}
	}
	return endOfDay(now)
}

// viewLocked is mt as viewer sees it, with each player's current lobby id.
// A guest gets no lobby ids: they cannot challenge anyone.
func (m *Manager) viewLocked(mt *match, viewer uint8) MatchView {
	v := mt.view(viewer, m.clock.Now())
	for _, p := range []uint8{stoneX, stoneO} {
		if userID := mt.seats[p].userID; userID != uuid.Nil && viewer != mt.guest {
			card, _ := m.hall.PersonFor(userID)
			player := v.Players[seatName(p)]
			player.ID = card.ID
			v.Players[seatName(p)] = player
		}
	}
	return v
}

// emitLocked sends each human seat its own view.
func (m *Manager) emitLocked(mt *match, op string) {
	for _, p := range []uint8{stoneX, stoneO} {
		if userID := mt.seats[p].userID; userID != uuid.Nil {
			view := m.viewLocked(mt, p)
			m.hall.SendToUser(userID, func(channel string) []byte {
				return encodeFrame(channel, op, &view, nil)
			})
		}
	}
}

// ---- playing ----

// Move places userID's stone. With no AI delay the returned view already
// includes the reply.
func (m *Manager) Move(ctx context.Context, userID, matchID uuid.UUID, row, col int) (MatchView, error) {
	var zero MatchView
	mt := m.liveMatch(matchID)
	if mt == nil {
		return zero, m.gone(ctx, userID, matchID)
	}
	mt.mu.Lock()
	defer mt.mu.Unlock()
	me := mt.seatOf(userID)
	if me == empty {
		return zero, domain.NewCaroError(domain.CaroCodeMatchNotFound)
	}
	return m.moveLocked(mt, me, row, col)
}

// moveLocked places a stone for the player holding stone me.
func (m *Manager) moveLocked(mt *match, me uint8, row, col int) (MatchView, error) {
	var zero MatchView
	switch {
	case mt.status != domain.CaroStatusActive:
		return zero, domain.NewCaroError(domain.CaroCodeMatchOver)
	case mt.turn == me && !m.clock.Now().Before(mt.deadline):
		// The move lost the race with the timer.
		m.timeoutLocked(mt)
		return zero, domain.NewCaroError(domain.CaroCodeTurnExpired)
	case mt.turn != me:
		return zero, domain.NewCaroError(domain.CaroCodeNotYourTurn)
	}
	cell, ok := indexOf(row, col)
	if !ok {
		return zero, domain.NewCaroError(domain.CaroCodeOutOfBounds)
	}
	if mt.board[cell] != empty {
		return zero, domain.NewCaroError(domain.CaroCodeCellTaken)
	}
	mt.seats[me].timeouts = 0
	m.applyLocked(mt, cell, false)
	return m.viewLocked(mt, me), nil
}

// gone explains why matchID is not live for userID.
func (m *Manager) gone(ctx context.Context, userID, matchID uuid.UUID) error {
	_, entries, err := m.store.Match(ctx, matchID)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.UserID == userID {
			return domain.NewCaroError(domain.CaroCodeMatchOver)
		}
	}
	return domain.NewCaroError(domain.CaroCodeMatchNotFound)
}

// Forfeit gives the match to the opponent.
func (m *Manager) Forfeit(ctx context.Context, userID, matchID uuid.UUID) (MatchView, error) {
	return m.concede(ctx, userID, matchID, domain.CaroEndForfeit)
}

func (m *Manager) concede(ctx context.Context, userID, matchID uuid.UUID, reason string) (MatchView, error) {
	var zero MatchView
	mt := m.liveMatch(matchID)
	if mt == nil {
		return zero, m.gone(ctx, userID, matchID)
	}
	mt.mu.Lock()
	defer mt.mu.Unlock()
	me := mt.seatOf(userID)
	if me == empty {
		return zero, domain.NewCaroError(domain.CaroCodeMatchNotFound)
	}
	return m.concedeLocked(mt, me, reason)
}

func (m *Manager) concedeLocked(mt *match, me uint8, reason string) (MatchView, error) {
	var zero MatchView
	if mt.status != domain.CaroStatusActive {
		return zero, domain.NewCaroError(domain.CaroCodeMatchOver)
	}
	m.finishLocked(mt, seatName(other(me)), reason)
	return m.viewLocked(mt, me), nil
}

// Leave forfeits userID's live match and drops their challenges. The lobby
// calls it when the player leaves.
func (m *Manager) Leave(userID uuid.UUID) {
	if id, ok := m.activeOf(userID); ok {
		ctx, cancel := storeContext()
		defer cancel()
		var refused *domain.CaroError
		if _, err := m.concede(ctx, userID, id, domain.CaroEndLeft); err != nil && !errors.As(err, &refused) {
			slog.Warn("caro: could not forfeit on leave", "match_id", id, "error", err)
		}
	}
	m.dropChallenges(userID)
}

// ---- reading ----

// Get is one of userID's matches, live or finished.
func (m *Manager) Get(ctx context.Context, userID, matchID uuid.UUID) (MatchView, error) {
	var zero MatchView
	if mt := m.liveMatch(matchID); mt != nil {
		mt.mu.Lock()
		defer mt.mu.Unlock()
		if me := mt.seatOf(userID); me != empty {
			return m.viewLocked(mt, me), nil
		}
		return zero, domain.NewCaroError(domain.CaroCodeMatchNotFound)
	}
	record, entries, err := m.store.Match(ctx, matchID)
	if err != nil {
		return zero, err
	}
	for _, e := range entries {
		if e.UserID == userID {
			return m.replay(ctx, record, e)
		}
	}
	return zero, domain.NewCaroError(domain.CaroCodeMatchNotFound)
}

// restore rebuilds a stored match without anyone's settlement.
func (m *Manager) restore(record domain.CaroMatch) *match {
	mt := &match{
		id: record.ID, mode: record.Mode, stake: record.Stake, boss: record.IsBoss,
		status: record.Status, winner: record.Winner, endReason: record.EndReason,
		winnerExpr: record.WinnerExpr, loserExpr: record.LoserExpr,
	}
	mt.board, mt.moves = decodeMoves(record.Moves)
	mt.seats[stoneX] = seat{userID: record.PlayerX, nickname: m.nicknameOf(record.PlayerX)}
	if record.Mode == domain.CaroModeBot {
		bot, _ := domain.AICompanionByID(record.BotPersona)
		mt.seats[stoneO] = seat{nickname: bot.Name, persona: record.BotPersona}
	} else {
		mt.seats[stoneO] = seat{userID: record.PlayerO, nickname: m.nicknameOf(record.PlayerO)}
	}
	if record.GuestSeat != "" {
		mt.guest = stoneOf(record.GuestSeat)
		mt.seats[mt.guest] = seat{nickname: record.GuestName, guest: true}
	}
	if record.EndReason == domain.CaroEndFiveInRow && len(mt.moves) > 0 {
		mt.winning = winningLine(&mt.board, mt.moves[len(mt.moves)-1])
	}
	if record.EndReason == domain.CaroEndTimeout {
		loser := stoneX
		if record.Winner == domain.CaroSeatX {
			loser = stoneO
		}
		mt.seats[loser].timeouts = domain.CaroMaxTimeouts
	}
	return mt
}

// replay rebuilds a stored match for the player who owns entry.
func (m *Manager) replay(ctx context.Context, record domain.CaroMatch, entry domain.CaroEntry) (MatchView, error) {
	mt := m.restore(record)
	me := stoneOf(entry.Seat)
	if entry.Result != "" {
		day, err := m.store.Day(ctx, entry.UserID, m.clock.Now())
		if err != nil {
			return MatchView{}, err
		}
		quest, err := m.store.DailyQuest(ctx, entry.UserID, m.clock.Now())
		if err != nil {
			return MatchView{}, err
		}
		mt.results = map[uuid.UUID]domain.CaroPlayerResult{entry.UserID: {
			Result: entry.Result, PayoutXu: entry.Payout, NetXu: entry.Net, BossBonus: entry.BossBonus,
			BalanceXu: day.BalanceXu, DailyWinXu: day.DailyWinXu,
			Capped:          entry.Result == domain.CaroResultWin && entry.Net < entry.Stake,
			DailyQuestReady: !entry.Unranked && quest.UnlockedBy(entry.Result, entry.SettledDay),
		}}
		mt.crowned = map[uuid.UUID]bool{entry.UserID: day.BossBonusClaimed}
	}
	return m.viewLocked(mt, me), nil
}

// StatusView is GET /mascot/caro/status.
type StatusView struct {
	BalanceXu          int64 `json:"balance_xu"`
	DailyWinXu         int   `json:"daily_win_xu"`
	DailyWinCap        int   `json:"daily_win_cap"`
	Stakes             []int `json:"stakes"`
	TurnSeconds        int   `json:"turn_seconds"`
	OpponentDailyLimit int   `json:"opponent_daily_limit"`
	// PaidMatchesToday counts today's paid matches per AI persona.
	PaidMatchesToday      map[string]int  `json:"paid_matches_today"`
	HasCaroCrown          bool            `json:"has_caro_crown"`
	CrownExpiresAt        *time.Time      `json:"crown_expires_at"`
	BossFirstWinBonus     int             `json:"boss_first_win_bonus"`
	BossBonusClaimedToday bool            `json:"boss_bonus_claimed_today"`
	ActiveMatch           *MatchView      `json:"active_match"`
	IncomingChallenges    []ChallengeView `json:"incoming_challenges"`
	OutgoingChallenges    []ChallengeView `json:"outgoing_challenges"`

	DailyQuest domain.CaroDailyQuest `json:"daily_quest"`
	Weekly     WeeklyView            `json:"weekly"`
}

// Status is userID's Caro numbers, live match, and pending challenges.
func (m *Manager) Status(ctx context.Context, userID uuid.UUID) (StatusView, error) {
	now := m.clock.Now()
	day, err := m.store.Day(ctx, userID, now)
	if err != nil {
		return StatusView{}, err
	}
	out := StatusView{
		BalanceXu: day.BalanceXu, DailyWinXu: day.DailyWinXu, DailyWinCap: domain.CaroDailyWinCap,
		Stakes: domain.CaroStakes(), TurnSeconds: int(domain.CaroTurnTime / time.Second),
		OpponentDailyLimit: domain.CaroOpponentDailyPaidLimit,
		PaidMatchesToday:   map[string]int{},
		BossFirstWinBonus:  domain.CaroBossFirstWinBonus, BossBonusClaimedToday: day.BossBonusClaimed,
		HasCaroCrown: day.BossBonusClaimed,
	}
	if out.DailyQuest, err = m.store.DailyQuest(ctx, userID, now); err != nil {
		return StatusView{}, err
	}
	if out.Weekly, err = m.weekly(ctx, userID, now); err != nil {
		return StatusView{}, err
	}
	for _, bot := range domain.AICompanions() {
		if n := day.PaidByOpponent[domain.CaroBotOpponentKey(bot.ID)]; n > 0 {
			out.PaidMatchesToday[bot.ID] = n
		}
	}
	if day.BossBonusClaimed {
		until := endOfDay(now).UTC()
		out.CrownExpiresAt = &until
	}
	if id, ok := m.activeOf(userID); ok {
		if mt := m.liveMatch(id); mt != nil {
			mt.mu.Lock()
			view := m.viewLocked(mt, mt.seatOf(userID))
			mt.mu.Unlock()
			out.ActiveMatch = &view
		}
	}
	out.IncomingChallenges, out.OutgoingChallenges = m.pendingFor(userID)
	return out, nil
}
