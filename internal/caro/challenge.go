package caro

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
)

const (
	// ChallengeTTL is how long a challenge can be answered.
	ChallengeTTL = 30 * time.Second
	// challengeCooldown is the gap between challenges to the same person, and
	// challengesPerMinute caps one account. Both survive a reconnect.
	challengeCooldown   = 30 * time.Second
	challengesPerMinute = 5
)

type challenge struct {
	id       string
	from, to uuid.UUID
	fromCard lobby.Person
	toCard   lobby.Person
	stake    int
	expires  time.Time
	timer    lobby.Stopper
	// hidden means the target hid the sender and was never told.
	hidden bool
	// answering is set while an accept runs without the manager lock.
	answering bool
}

type challengePair struct{ from, to uuid.UUID }

func (c *challenge) view(now time.Time) ChallengeView {
	return ChallengeView{
		ChallengeID: c.id, Stake: c.stake, From: c.fromCard, To: c.toCard,
		ExpiresInMs: max(0, c.expires.Sub(now).Milliseconds()),
	}
}

func (m *Manager) sendChallenge(to uuid.UUID, op string, c *challenge) {
	view := c.view(m.clock.Now())
	m.hall.SendToUser(to, func(channel string) []byte {
		return encodeFrame(channel, op, nil, &view)
	})
}

// Challenge asks the person behind a lobby session id to a match. Nothing is
// escrowed until they accept.
func (m *Manager) Challenge(ctx context.Context, userID uuid.UUID, targetID string, stake int) (ChallengeView, error) {
	var zero ChallengeView
	if !domain.ValidCaroStake(stake) {
		return zero, domain.NewCaroError(domain.CaroCodeInvalidStake)
	}
	target, err := m.hall.CaroTargetFor(userID, targetID)
	switch {
	case errors.Is(err, lobby.ErrCaroNotJoined):
		return zero, domain.NewCaroError(domain.CaroCodeNotInLobby)
	case errors.Is(err, lobby.ErrCaroBotTarget):
		return zero, domain.NewCaroError(domain.CaroCodeCannotChallengeBot)
	case err != nil:
		return zero, domain.NewCaroError(domain.CaroCodeUnknownTarget)
	}
	if id, busy := m.activeOf(userID); busy {
		return zero, &domain.CaroError{Code: domain.CaroCodeAlreadyInMatch, UserID: userID, MatchID: id}
	}
	if _, busy := m.activeOf(target.ToUserID); busy {
		return zero, domain.NewCaroError(domain.CaroCodeOpponentBusy)
	}
	now := m.clock.Now()
	if err := m.store.Precheck(ctx, userID, stake, domain.CaroUserOpponentKey(target.ToUserID), now); err != nil {
		return zero, err
	}

	m.mu.Lock()
	if err := m.challengeLimitLocked(userID, target.ToUserID, now); err != nil {
		m.mu.Unlock()
		return zero, err
	}
	id := strings.ReplaceAll(uuid.NewString(), "-", "")
	c := &challenge{
		id: id, from: userID, to: target.ToUserID, fromCard: target.From, toCard: target.To,
		stake: stake, expires: now.Add(ChallengeTTL), hidden: target.Hidden,
	}
	c.timer = m.clock.AfterFunc(ChallengeTTL, func() { m.expireChallenge(id) })
	m.challenges[id] = c
	m.cooldown[challengePair{userID, target.ToUserID}] = now.Add(challengeCooldown)
	m.sent[userID] = append(m.sent[userID], now)
	view := c.view(now)
	m.mu.Unlock()

	if !c.hidden {
		m.sendChallenge(c.to, lobby.OpCaroChallenge, c)
	}
	return view, nil
}

func (m *Manager) challengeLimitLocked(from, to uuid.UUID, now time.Time) error {
	for _, c := range m.challenges {
		if c.from == from {
			return domain.NewCaroError(domain.CaroCodeChallengePending)
		}
	}
	if wait := m.cooldown[challengePair{from, to}].Sub(now); wait > 0 {
		return &domain.CaroError{Code: domain.CaroCodeChallengeCooldown, RetryAfterMs: wait.Milliseconds()}
	}
	recent := recentSends(m.sent[from], now)
	m.sent[from] = recent
	if len(recent) >= challengesPerMinute {
		return &domain.CaroError{Code: domain.CaroCodeChallengeRateLimited, RetryAfterMs: recent[0].Add(time.Minute).Sub(now).Milliseconds()}
	}
	return nil
}

func recentSends(at []time.Time, now time.Time) []time.Time {
	cutoff := now.Add(-time.Minute)
	return slices.DeleteFunc(at, func(t time.Time) bool { return !t.After(cutoff) })
}

func (m *Manager) pruneChallengeLimitsLocked() {
	now := m.clock.Now()
	for pair, until := range m.cooldown {
		if !now.Before(until) {
			delete(m.cooldown, pair)
		}
	}
	for id, at := range m.sent {
		if recent := recentSends(at, now); len(recent) == 0 {
			delete(m.sent, id)
		} else {
			m.sent[id] = recent
		}
	}
}

func (m *Manager) removeChallengeLocked(c *challenge) {
	if c.timer != nil {
		c.timer.Stop()
	}
	delete(m.challenges, c.id)
}

// takeChallenge removes an answerable challenge that match accepts.
func (m *Manager) takeChallenge(id string, match func(*challenge) bool) (*challenge, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.challenges[id]
	if c == nil || c.answering || !match(c) || !m.clock.Now().Before(c.expires) {
		return nil, domain.NewCaroError(domain.CaroCodeChallengeNotFound)
	}
	m.removeChallengeLocked(c)
	return c, nil
}

// Accept escrows both stakes and starts the match. X moves first: a coin flip
// for a pair's first match, then whoever was O last time.
func (m *Manager) Accept(ctx context.Context, userID uuid.UUID, challengeID string) (MatchView, error) {
	var zero MatchView
	m.mu.Lock()
	c := m.challenges[challengeID]
	if c == nil || c.to != userID || c.hidden || c.answering || !m.clock.Now().Before(c.expires) {
		m.mu.Unlock()
		return zero, domain.NewCaroError(domain.CaroCodeChallengeNotFound)
	}
	c.answering = true
	m.mu.Unlock()

	// release keeps the challenge answerable after a refusal that is about the
	// person accepting; otherwise it is over and the challenger is told.
	release := func(keep bool) {
		m.mu.Lock()
		if m.challenges[c.id] == c {
			if keep && m.clock.Now().Before(c.expires) {
				c.answering = false
				m.mu.Unlock()
				return
			}
			m.removeChallengeLocked(c)
		}
		m.mu.Unlock()
		m.sendChallenge(c.from, lobby.OpCaroChallengeCancelled, c)
	}
	if id, busy := m.activeOf(userID); busy {
		release(true)
		return zero, &domain.CaroError{Code: domain.CaroCodeAlreadyInMatch, UserID: userID, MatchID: id}
	}
	if _, busy := m.activeOf(c.from); busy {
		release(false)
		return zero, domain.NewCaroError(domain.CaroCodeOpponentBusy)
	}
	// A challenger who closed the app would only time out and lose the stake.
	if !m.hall.Present(c.from) {
		release(false)
		return zero, domain.NewCaroError(domain.CaroCodeChallengeNotFound)
	}

	challengerFirst, err := m.challengerMovesFirst(ctx, c.from, c.to)
	if err != nil {
		release(true)
		return zero, err
	}
	x, o := c.from, c.to
	xCard, oCard := c.fromCard, c.toCard
	if !challengerFirst {
		x, o, xCard, oCard = o, x, oCard, xCard
	}
	mt := &match{id: uuid.New(), mode: domain.CaroModePvP, stake: c.stake, turn: stoneX, status: domain.CaroStatusActive}
	mt.seats[stoneX] = seat{userID: x, nickname: xCard.Nickname}
	mt.seats[stoneO] = seat{userID: o, nickname: oCard.Nickname}
	record := domain.CaroMatch{ID: mt.id, Mode: mt.mode, PlayerX: x, PlayerO: o, Stake: c.stake}
	seats := []domain.CaroEntry{
		{UserID: x, Seat: domain.CaroSeatX, OpponentKey: domain.CaroUserOpponentKey(o)},
		{UserID: o, Seat: domain.CaroSeatO, OpponentKey: domain.CaroUserOpponentKey(x)},
	}
	if err := m.store.Start(ctx, record, seats, m.clock.Now()); err != nil {
		var refused *domain.CaroError
		if !errors.As(err, &refused) {
			release(true)
			return zero, err
		}
		if refused.Code == domain.CaroCodeOpponentDailyLimit {
			release(false)
			return zero, err
		}
		if refused.UserID != c.from {
			release(true)
			return zero, err
		}
		release(false)
		// The other player's balance and match id are not the caller's to see.
		code := refused.Code
		switch code {
		case domain.CaroCodeInsufficientXu:
			code = domain.CaroCodeOpponentNoXu
		case domain.CaroCodeDailyWinCap:
			code = domain.CaroCodeOpponentWinCap
		case domain.CaroCodeAlreadyInMatch:
			code = domain.CaroCodeOpponentBusy
		}
		return zero, domain.NewCaroError(code)
	}
	m.mu.Lock()
	m.removeChallengeLocked(c)
	// An accepted challenge was welcome, so it does not delay a rematch.
	delete(m.cooldown, challengePair{c.from, c.to})
	delete(m.cooldown, challengePair{c.to, c.from})
	m.mu.Unlock()
	me := stoneX
	if o == userID {
		me = stoneO
	}
	return m.open(mt, me), nil
}

func (m *Manager) challengerMovesFirst(ctx context.Context, from, to uuid.UUID) (bool, error) {
	last, played, err := m.store.LastPvPFirst(ctx, from, to)
	if err != nil {
		return false, err
	}
	if played {
		return last != from, nil
	}
	return m.randN(2) == 0, nil
}

// Decline refuses a challenge addressed to userID.
func (m *Manager) Decline(userID uuid.UUID, challengeID string) error {
	c, err := m.takeChallenge(challengeID, func(c *challenge) bool { return c.to == userID && !c.hidden })
	if err != nil {
		return err
	}
	m.sendChallenge(c.from, lobby.OpCaroChallengeDeclined, c)
	return nil
}

// Cancel withdraws a challenge userID sent.
func (m *Manager) Cancel(userID uuid.UUID, challengeID string) error {
	c, err := m.takeChallenge(challengeID, func(c *challenge) bool { return c.from == userID })
	if err != nil {
		return err
	}
	if !c.hidden {
		m.sendChallenge(c.to, lobby.OpCaroChallengeCancelled, c)
	}
	return nil
}

func (m *Manager) expireChallenge(id string) {
	m.mu.Lock()
	c := m.challenges[id]
	if c == nil || c.answering || m.clock.Now().Before(c.expires) {
		m.mu.Unlock()
		return
	}
	m.removeChallengeLocked(c)
	m.mu.Unlock()
	m.sendChallenge(c.from, lobby.OpCaroChallengeExpired, c)
	if !c.hidden {
		m.sendChallenge(c.to, lobby.OpCaroChallengeExpired, c)
	}
}

// dropChallenges removes challenges to or from userID and tells the other
// side.
func (m *Manager) dropChallenges(userID uuid.UUID) {
	if userID == uuid.Nil {
		return
	}
	m.mu.Lock()
	var dropped []*challenge
	for _, c := range m.challenges {
		if !c.answering && (c.from == userID || c.to == userID) {
			m.removeChallengeLocked(c)
			dropped = append(dropped, c)
		}
	}
	m.mu.Unlock()
	for _, c := range dropped {
		if c.hidden {
			if c.from != userID {
				m.sendChallenge(c.from, lobby.OpCaroChallengeCancelled, c)
			}
			continue
		}
		other := c.from
		if other == userID {
			other = c.to
		}
		m.sendChallenge(other, lobby.OpCaroChallengeCancelled, c)
	}
}

func (m *Manager) pendingFor(userID uuid.UUID) (incoming, outgoing []ChallengeView) {
	incoming, outgoing = []ChallengeView{}, []ChallengeView{}
	now := m.clock.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.challenges {
		switch {
		case !now.Before(c.expires):
		case c.to == userID && !c.hidden:
			incoming = append(incoming, c.view(now))
		case c.from == userID:
			outgoing = append(outgoing, c.view(now))
		}
	}
	return incoming, outgoing
}
