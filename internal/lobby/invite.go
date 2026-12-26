package lobby

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// invite is one unanswered popup. The account ids stay in memory and are only
// passed to RoomGate.
type invite struct {
	id         string
	inviterSID string
	inviter    uuid.UUID
	targetSID  string
	target     uuid.UUID
	code       string
	expires    time.Time
	timer      Stopper
	// answering is set while an accept runs without the hub lock.
	answering bool
}

type invitePair struct {
	inviter uuid.UUID
	target  uuid.UUID
}

type inviteFrame struct {
	V            int     `json:"v"`
	Channel      string  `json:"channel"`
	Op           string  `json:"op"`
	Code         string  `json:"code,omitempty"`
	InviteID     string  `json:"invite_id,omitempty"`
	Target       string  `json:"target,omitempty"`
	From         string  `json:"from,omitempty"`
	Person       *Person `json:"person,omitempty"`
	RoomCode     string  `json:"room_code,omitempty"`
	ExpiresInMs  int64   `json:"expires_in_ms,omitempty"`
	RetryAfterMs int64   `json:"retry_after_ms,omitempty"`
}

func (h *Hub) inviteBody(f inviteFrame) []byte {
	f.V = ProtocolVersion
	f.Channel = ChannelLobby
	return h.track(mustJSON(f))
}

func (h *Hub) inviteReply(f inviteFrame) Outcome {
	return Outcome{Self: [][]byte{h.inviteBody(f)}}
}

// inviteErr is an error frame that also says which invite it answers.
func (h *Hub) inviteErr(code, target, inviteID string) Outcome {
	return h.inviteReply(inviteFrame{Op: OpError, Code: code, Target: target, InviteID: inviteID})
}

// invitee returns the session from may invite: someone else in the same hall
// with an open socket.
func (h *Hub) invitee(from *session, id string) *session {
	other := h.byID[id]
	if other == nil || other == from || other.userID == from.userID || !samePlace(from, other) || !connected(other) {
		return nil
	}
	return other
}

func connected(s *session) bool {
	return s != nil && s.conn != nil && s.conn.peer != nil
}

// inviteLimitLocked reports the cooldown or per-minute refusal for this pair.
func (h *Hub) inviteLimitLocked(pair invitePair, targetSID string) (Outcome, bool) {
	now := h.clock.Now()
	if wait := h.inviteCooldown[pair].Sub(now); wait > 0 {
		return h.inviteReply(inviteFrame{Op: OpError, Code: CodeInviteCooldown, Target: targetSID, RetryAfterMs: ceilMs(wait)}), true
	}
	recent := recentInvites(h.inviteSent[pair.inviter], now)
	if len(recent) >= InvitesPerMinute {
		wait := recent[0].Add(time.Minute).Sub(now)
		return h.inviteReply(inviteFrame{Op: OpError, Code: CodeInviteRateLimited, Target: targetSID, RetryAfterMs: ceilMs(wait)}), true
	}
	return Outcome{}, false
}

func (h *Hub) spendInviteLocked(inviter uuid.UUID) {
	now := h.clock.Now()
	h.inviteSent[inviter] = append(recentInvites(h.inviteSent[inviter], now), now)
}

func recentInvites(at []time.Time, now time.Time) []time.Time {
	cutoff := now.Add(-time.Minute)
	for len(at) > 0 && !at[0].After(cutoff) {
		at = at[1:]
	}
	return at
}

func ceilMs(d time.Duration) int64 {
	return int64((d + time.Millisecond - 1) / time.Millisecond)
}

// inviteLocked handles OpInvite. It unlocks around RoomGate.InviteRoom.
//
// A target who has hidden the sender gets nothing, and the sender gets the
// same answers as for anyone else. The room checks run before the hide check
// so that target_in_room does not differ either.
func (h *Hub) inviteLocked(c *connState, peer Peer, msg clientMsg) Outcome {
	gate := h.gate
	if gate == nil {
		return h.err(ChannelLobby, CodeNotAvailable)
	}
	s := c.session
	if s == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	if !validSessionID(msg.Target) {
		return h.err(ChannelLobby, CodeUnknownTarget)
	}
	if h.companionNearLocked(s, msg.Target) != nil {
		return h.inviteErr(CodeCannotInviteBot, msg.Target, "")
	}
	target := h.invitee(s, msg.Target)
	if target == nil {
		return h.inviteErr(CodeUnknownTarget, msg.Target, "")
	}
	pair := invitePair{inviter: s.userID, target: target.userID}
	if out, limited := h.inviteLimitLocked(pair, msg.Target); limited {
		return out
	}

	h.mu.Unlock()
	code, gateErr := gate.InviteRoom(pair.inviter, pair.target)
	h.mu.Lock()

	c = h.byPeer[peer]
	if c == nil || c.session != s {
		return Outcome{}
	}
	if h.invitee(s, msg.Target) != target {
		return h.inviteErr(CodeUnknownTarget, msg.Target, "")
	}
	if out, limited := h.inviteLimitLocked(pair, msg.Target); limited {
		return out
	}
	switch {
	case gateErr == nil:
	case errors.Is(gateErr, ErrTargetInRoom):
		h.spendInviteLocked(pair.inviter)
		return h.inviteErr(CodeTargetInRoom, msg.Target, "")
	case errors.Is(gateErr, ErrTargetInSameRoom):
		h.spendInviteLocked(pair.inviter)
		return h.inviteErr(CodeAlreadyInSameRoom, msg.Target, "")
	default:
		return h.inviteErr(inviteGateCode(gateErr), msg.Target, "")
	}

	id, err := h.newInviteIDLocked()
	if err != nil {
		return h.inviteErr(CodeUnavailable, msg.Target, "")
	}
	h.spendInviteLocked(pair.inviter)
	h.inviteCooldown[pair] = h.clock.Now().Add(InviteCooldown)

	out := h.inviteReply(inviteFrame{Op: OpInviteSent, InviteID: id, Target: target.id, ExpiresInMs: InviteTTL.Milliseconds()})
	if _, hidden := target.hide[s.id]; hidden {
		return out
	}
	inv := &invite{
		id: id, inviterSID: s.id, inviter: pair.inviter,
		targetSID: target.id, target: pair.target,
		code: code, expires: h.clock.Now().Add(InviteTTL),
	}
	inv.timer = h.clock.AfterFunc(InviteTTL, func() { h.expireInvite(id) })
	h.invites[id] = inv
	from := s.person
	out.Notify = target.conn.peer
	out.NotifyBody = h.inviteBody(inviteFrame{Op: OpInviteReceived, InviteID: id, From: s.id, Person: &from, ExpiresInMs: InviteTTL.Milliseconds()})
	return out
}

// inviteReplyLocked handles OpInviteReply. It unlocks around
// RoomGate.AcceptInvite. An unknown, expired, answered, or someone else's
// invite id is invite_expired.
func (h *Hub) inviteReplyLocked(c *connState, peer Peer, msg clientMsg) Outcome {
	gate := h.gate
	if gate == nil {
		return h.err(ChannelLobby, CodeNotAvailable)
	}
	s := c.session
	if s == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	if !validSessionID(msg.InviteID) || (msg.Decision != DecisionAccept && msg.Decision != DecisionDecline) {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	inv := h.invites[msg.InviteID]
	if inv == nil || inv.targetSID != s.id || inv.target != c.userID || inv.answering || !h.clock.Now().Before(inv.expires) {
		return h.inviteErr(CodeInviteExpired, "", msg.InviteID)
	}
	me := s.person
	if msg.Decision == DecisionDecline {
		h.removeInviteLocked(inv)
		var out Outcome
		h.notifyInviterLocked(&out, inv, OpInviteDeclined, me)
		return out
	}

	inv.answering = true
	h.mu.Unlock()
	gateErr := gate.AcceptInvite(inv.inviter, inv.target, inv.code)
	if gateErr == nil {
		// The join may have made the AI buddy step aside.
		h.RefreshRoomBuddy(inv.code)
	}
	h.mu.Lock()

	var code string
	if gateErr != nil {
		code = inviteGateCode(gateErr)
	}
	// A temporary failure leaves the invite answerable until it expires.
	if code == CodeUnavailable {
		inv.answering = false
	} else if h.invites[inv.id] == inv {
		h.removeInviteLocked(inv)
	}
	var out Outcome
	if gateErr == nil {
		h.notifyInviterLocked(&out, inv, OpInviteAccepted, me)
	}
	if h.byPeer[peer] == nil {
		return out
	}
	if gateErr != nil {
		return h.inviteErr(code, "", inv.id)
	}
	out.Self = h.inviteReply(inviteFrame{Op: OpInviteJoined, InviteID: inv.id, RoomCode: inv.code}).Self
	return out
}

// notifyInviterLocked addresses the inviter if that session is still in the
// lobby with an open socket.
func (h *Hub) notifyInviterLocked(out *Outcome, inv *invite, op string, target Person) {
	from := h.byID[inv.inviterSID]
	if !connected(from) || from.roomCode != "" {
		return
	}
	out.Notify = from.conn.peer
	out.NotifyBody = h.inviteBody(inviteFrame{Op: op, InviteID: inv.id, From: inv.targetSID, Person: &target})
}

func inviteGateCode(err error) string {
	switch {
	case errors.Is(err, ErrNoActiveRoom):
		return CodeNoActiveRoom
	case errors.Is(err, ErrRoomEnded):
		return CodeRoomEnded
	case errors.Is(err, ErrRoomFull):
		return CodeRoomFull
	case errors.Is(err, ErrRoomNotFound):
		return CodeRoomNotFound
	case errors.Is(err, ErrAlreadyInRoom):
		return CodeAlreadyInRoom
	case errors.Is(err, ErrNotRoomMember):
		return CodeInviteExpired
	default:
		return CodeUnavailable
	}
}

func (h *Hub) newInviteIDLocked() (string, error) {
	for i := 0; i < 5; i++ {
		id, err := randomID()
		if err != nil {
			return "", err
		}
		if _, ok := h.invites[id]; !ok {
			return id, nil
		}
	}
	return "", errString("invite id")
}

func (h *Hub) expireInvite(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if inv := h.invites[id]; inv != nil && !h.clock.Now().Before(inv.expires) {
		h.removeInviteLocked(inv)
	}
}

func (h *Hub) removeInviteLocked(inv *invite) {
	if inv.timer != nil {
		inv.timer.Stop()
	}
	delete(h.invites, inv.id)
}

// dropInvitesLocked forgets invites to or from a session that disconnected,
// left, or changed halls.
func (h *Hub) dropInvitesLocked(sessionID string) {
	for _, inv := range h.invites {
		if inv.inviterSID == sessionID || inv.targetSID == sessionID {
			h.removeInviteLocked(inv)
		}
	}
}

func (h *Hub) pruneInviteLimitsLocked(now time.Time) {
	for pair, until := range h.inviteCooldown {
		if !now.Before(until) {
			delete(h.inviteCooldown, pair)
		}
	}
	for id, at := range h.inviteSent {
		if len(recentInvites(at, now)) == 0 {
			delete(h.inviteSent, id)
		}
	}
}
