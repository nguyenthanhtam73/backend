package lobby

import (
	"errors"
	"maps"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

// Cờ Caro events. They use the channel of the receiver's session, "lobby" or
// "room", and are delivered at once rather than on the next tick.
const (
	OpCaroChallenge          = "caro_challenge"
	OpCaroChallengeDeclined  = "caro_challenge_declined"
	OpCaroChallengeCancelled = "caro_challenge_cancelled"
	OpCaroChallengeExpired   = "caro_challenge_expired"
	OpCaroMatchStart         = "caro_match_start"
	OpCaroMove               = "caro_move"
	OpCaroMatchEnd           = "caro_match_end"
	// OpCaroInviteJoin tells an inviter that a guest is waiting on their link.
	// OpCaroInviteClosed tells them the guest stopped waiting.
	OpCaroInviteJoin   = "caro_invite_join"
	OpCaroInviteClosed = "caro_invite_closed"
)

// Reasons a session id cannot be challenged.
var (
	ErrCaroNotJoined     = errors.New("join the lobby first")
	ErrCaroUnknownTarget = errors.New("target is not here")
	ErrCaroBotTarget     = errors.New("target is an AI companion")
)

// CaroTarget is the other person of a challenge. ToUserID stays server side.
type CaroTarget struct {
	From, To Person
	ToUserID uuid.UUID
	// Hidden means the target hid the sender. The sender is not told.
	Hidden bool
}

// CaroTargetFor resolves targetID, a session id in the same hall or room as
// userID.
func (h *Hub) CaroTargetFor(userID uuid.UUID, targetID string) (CaroTarget, error) {
	var out CaroTarget
	if h == nil {
		return out, ErrCaroNotJoined
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.byUser[userID]
	if !connected(s) {
		return out, ErrCaroNotJoined
	}
	if !validSessionID(targetID) {
		return out, ErrCaroUnknownTarget
	}
	if h.companionNearLocked(s, targetID) != nil {
		return out, ErrCaroBotTarget
	}
	other := h.byID[targetID]
	if other == nil || other.userID == userID || !samePlace(s, other) || !connected(other) {
		return out, ErrCaroUnknownTarget
	}
	_, hidden := other.hide[s.id]
	return CaroTarget{From: s.person, To: other.person, ToUserID: other.userID, Hidden: hidden}, nil
}

// PersonFor is the public card of an account that is in a hall or room.
func (h *Hub) PersonFor(userID uuid.UUID) (Person, bool) {
	if h == nil {
		return Person{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.byUser[userID]; s != nil {
		return s.person, true
	}
	return Person{}, false
}

// Present reports an open socket that has joined a hall or room.
func (h *Hub) Present(userID uuid.UUID) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return connected(h.byUser[userID])
}

// SendToUser writes one frame to the account's open socket, if it has joined.
// build receives the session's wire channel. It reports whether a socket took
// the frame.
func (h *Hub) SendToUser(userID uuid.UUID, build func(channel string) []byte) bool {
	if h == nil || build == nil {
		return false
	}
	h.mu.Lock()
	s := h.byUser[userID]
	if !connected(s) {
		h.mu.Unlock()
		return false
	}
	peer, channel := s.conn.peer, s.wireChannel()
	h.mu.Unlock()
	return peer.Send(h.track(build(channel)))
}

// ResidentPersonas are the AI companions standing in Hall 1 right now, or nil
// while nobody is in the hall.
func (h *Hub) ResidentPersonas() []string {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if hall := h.halls[companionHall]; hall == nil || len(hall.members) == 0 {
		return nil
	}
	out := make([]string, 0, len(h.residents))
	for _, r := range h.residents {
		out = append(out, r.persona.ID)
	}
	return out
}

// SetCrown shows the Caro crown on the account until until. It applies to the
// live seat now and to any seat opened before then.
func (h *Hub) SetCrown(userID uuid.UUID, until time.Time) {
	if h == nil || userID == uuid.Nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.clock.Now().Before(until) {
		return
	}
	h.crowns[userID] = until
	h.showCrownLocked(userID, true)
}

func (h *Hub) crownedLocked(userID uuid.UUID) bool {
	until, ok := h.crowns[userID]
	return ok && h.clock.Now().Before(until)
}

func (h *Hub) showCrownLocked(userID uuid.UUID, on bool) {
	s := h.byUser[userID]
	if s == nil || s.person.HasCaroCrown == on {
		return
	}
	s.person.HasCaroCrown = on
	if place := h.placeOf(s); place != nil {
		place.upserts[s.id] = struct{}{}
	}
}

// SetCaroBadges replaces the weekly Caro badges with badges, which hold until
// until, the end of that week. Seats whose badge changed go out on the next
// tick; seats opened later get theirs from this copy.
func (h *Hub) SetCaroBadges(badges map[uuid.UUID]domain.CaroBadge, until time.Time) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.clock.Now().Before(until) {
		badges = nil
	}
	h.caroBadges, h.caroBadgesUntil = maps.Clone(badges), until
	for _, s := range h.byUser {
		h.showCaroBadgeLocked(s)
	}
}

func (h *Hub) dressCaroBadgeLocked(s *session) {
	var badge domain.CaroBadge
	if h.clock.Now().Before(h.caroBadgesUntil) {
		badge = h.caroBadges[s.userID]
	}
	s.person.CaroWeeklyRank, s.person.CaroWinStreak = badge.WeeklyRank, badge.WinStreak
}

func (h *Hub) showCaroBadgeLocked(s *session) {
	rank, streak := s.person.CaroWeeklyRank, s.person.CaroWinStreak
	h.dressCaroBadgeLocked(s)
	if s.person.CaroWeeklyRank == rank && s.person.CaroWinStreak == streak {
		return
	}
	if place := h.placeOf(s); place != nil {
		place.upserts[s.id] = struct{}{}
	}
}

func (h *Hub) expireCaroBadgesLocked(now time.Time) {
	if len(h.caroBadges) == 0 || now.Before(h.caroBadgesUntil) {
		return
	}
	h.caroBadges = nil
	for _, s := range h.byUser {
		h.showCaroBadgeLocked(s)
	}
}

func (h *Hub) expireCrownsLocked(now time.Time) {
	for userID, until := range h.crowns {
		if !now.Before(until) {
			delete(h.crowns, userID)
			h.showCrownLocked(userID, false)
		}
	}
}
