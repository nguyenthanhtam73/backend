package lobby

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (g *memberGate) roomOf(userID uuid.UUID) string {
	for code, members := range g.members {
		if _, ok := members[userID]; ok {
			return code
		}
	}
	return ""
}

func (g *memberGate) InviteRoom(inviter, target uuid.UUID) (string, error) {
	if g.onInvite != nil {
		g.onInvite()
	}
	if g.fail != nil {
		return "", g.fail
	}
	code := g.roomOf(inviter)
	switch {
	case code == "":
		return "", ErrNoActiveRoom
	case g.ended[code]:
		return "", ErrRoomEnded
	case len(g.members[code]) >= RoomCap:
		return "", ErrRoomFull
	}
	switch g.roomOf(target) {
	case "":
		return code, nil
	case code:
		return "", ErrTargetInSameRoom
	default:
		return "", ErrTargetInRoom
	}
}

func (g *memberGate) AcceptInvite(inviter, target uuid.UUID, code string) error {
	if g.onAccept != nil {
		g.onAccept()
	}
	if g.fail != nil {
		return g.fail
	}
	if _, ok := g.members[code][inviter]; !ok {
		return ErrNotRoomMember
	}
	if g.ended[code] {
		return ErrRoomEnded
	}
	if other := g.roomOf(target); other != "" && other != code {
		return ErrAlreadyInRoom
	}
	if _, ok := g.members[code][target]; !ok && len(g.members[code]) >= RoomCap {
		return ErrRoomFull
	}
	g.allow(code, target)
	return nil
}

const inviteCode = "AB23CD"

type player struct {
	user uuid.UUID
	peer *memPeer
	sid  string
}

type inviteRig struct {
	t     *testing.T
	h     *Hub
	clock *fakeClock
	gate  *memberGate
	wire  []string
	users []uuid.UUID
}

func newInviteRig(t *testing.T) *inviteRig {
	t.Helper()
	clock := newFakeClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	h := NewHub(Config{Clock: clock, MessagesPerSec: 1000})
	gate := &memberGate{}
	h.SetRoomGate(gate)
	return &inviteRig{t: t, h: h, clock: clock, gate: gate}
}

func (r *inviteRig) join(user uuid.UUID, lobby *int) *player {
	r.t.Helper()
	p := &player{user: user, peer: &memPeer{}}
	out := r.h.Handle(p.peer, user, joinRaw("Ban", lobby))
	p.sid = decodeHello(r.t, out.Self[len(out.Self)-1]).SessionID
	r.users = append(r.users, user)
	return p
}

func (r *inviteRig) enter() *player { return r.join(uuid.New(), nil) }

func (r *inviteRig) owner() *player {
	p := r.enter()
	r.gate.allow(inviteCode, p.user)
	return p
}

// send applies one frame and delivers Notify the way the socket loop does.
// It returns the caller's reply and keeps every frame for the privacy check.
func (r *inviteRig) send(p *player, fields map[string]any) (inviteFrame, *inviteFrame) {
	r.t.Helper()
	msg := map[string]any{"v": 1, "channel": "lobby"}
	for k, v := range fields {
		msg[k] = v
	}
	out := r.h.Handle(p.peer, p.user, mustRaw(msg))
	var self inviteFrame
	if len(out.Self) > 0 {
		self = r.decode(out.Self[0])
	}
	if out.Notify == nil {
		return self, nil
	}
	out.Notify.Send(out.NotifyBody)
	notice := r.decode(out.NotifyBody)
	return self, &notice
}

func (r *inviteRig) decode(raw []byte) inviteFrame {
	r.t.Helper()
	r.wire = append(r.wire, string(raw))
	var f inviteFrame
	if err := json.Unmarshal(raw, &f); err != nil {
		r.t.Fatal(err)
	}
	return f
}

func (r *inviteRig) invite(from, to *player) (inviteFrame, *inviteFrame) {
	r.t.Helper()
	return r.send(from, map[string]any{"op": "invite", "target": to.sid})
}

func (r *inviteRig) reply(p *player, id, decision string) (inviteFrame, *inviteFrame) {
	r.t.Helper()
	return r.send(p, map[string]any{"op": "invite-reply", "invite_id": id, "decision": decision})
}

func (r *inviteRig) mustInvite(from, to *player) string {
	r.t.Helper()
	sent, popup := r.invite(from, to)
	if sent.Op != OpInviteSent || popup == nil || popup.InviteID != sent.InviteID {
		r.t.Fatalf("invite %+v popup %+v", sent, popup)
	}
	return sent.InviteID
}

func (r *inviteRig) pending() int {
	r.h.mu.Lock()
	defer r.h.mu.Unlock()
	return len(r.h.invites)
}

func (r *inviteRig) assertPrivate() {
	r.t.Helper()
	for _, frame := range r.wire {
		for _, forbidden := range []string{"user_id", "email", "@"} {
			if strings.Contains(frame, forbidden) {
				r.t.Fatalf("leaked %q in %s", forbidden, frame)
			}
		}
		for _, id := range r.users {
			if strings.Contains(frame, id.String()) {
				r.t.Fatalf("leaked an account id in %s", frame)
			}
		}
		if strings.Contains(frame, inviteCode) && !strings.Contains(frame, `"op":"invite_joined"`) {
			r.t.Fatalf("leaked the room code in %s", frame)
		}
	}
}

func TestInviteContract(t *testing.T) {
	if InviteTTL != 60*time.Second || InviteCooldown != 60*time.Second || InvitesPerMinute != 5 {
		t.Fatalf("ttl %s cooldown %s rate %d", InviteTTL, InviteCooldown, InvitesPerMinute)
	}
}

func TestInviteAccept(t *testing.T) {
	r := newInviteRig(t)
	a, b := r.owner(), r.enter()

	sent, popup := r.invite(a, b)
	if sent.Op != OpInviteSent || sent.Target != b.sid || sent.ExpiresInMs != 60000 || len(sent.InviteID) != SessionIDLen {
		t.Fatalf("sent %+v", sent)
	}
	if popup == nil || popup.Op != OpInviteReceived || popup.Channel != ChannelLobby || popup.InviteID != sent.InviteID ||
		popup.From != a.sid || popup.Person == nil || popup.Person.ID != a.sid || popup.Person.Nickname != "Ban" || popup.ExpiresInMs != 60000 {
		t.Fatalf("popup %+v", popup)
	}
	if !strings.Contains(string(b.peer.last()), `"op":"invite_received"`) {
		t.Fatalf("target got %s", b.peer.last())
	}

	joined, notice := r.reply(b, sent.InviteID, "accept")
	if joined.Op != OpInviteJoined || joined.RoomCode != inviteCode || joined.InviteID != sent.InviteID {
		t.Fatalf("joined %+v", joined)
	}
	if notice == nil || notice.Op != OpInviteAccepted || notice.From != b.sid || notice.Person == nil || notice.Person.ID != b.sid {
		t.Fatalf("notice %+v", notice)
	}
	if !strings.Contains(string(a.peer.last()), `"op":"invite_accepted"`) {
		t.Fatalf("inviter got %s", a.peer.last())
	}
	if r.gate.roomOf(b.user) != inviteCode || r.pending() != 0 {
		t.Fatalf("membership %q pending %d", r.gate.roomOf(b.user), r.pending())
	}
	again, _ := r.reply(b, sent.InviteID, "accept")
	if again.Code != CodeInviteExpired {
		t.Fatalf("replay %+v", again)
	}
	room := r.h.Handle(b.peer, b.user, roomJoinRaw("Ban", inviteCode))
	if decodeHello(t, only(t, room)).Channel != ChannelRoom {
		t.Fatal("room join after accept")
	}
	r.assertPrivate()
}

func TestInviteDecline(t *testing.T) {
	r := newInviteRig(t)
	a, b := r.owner(), r.enter()
	id := r.mustInvite(a, b)

	self, notice := r.reply(b, id, "decline")
	if self.Op != "" {
		t.Fatalf("decline replied %+v", self)
	}
	if notice == nil || notice.Op != OpInviteDeclined || notice.InviteID != id || notice.From != b.sid || notice.Person == nil {
		t.Fatalf("notice %+v", notice)
	}
	if r.gate.roomOf(b.user) != "" || r.pending() != 0 {
		t.Fatal("decline changed membership or kept the invite")
	}
	if after, _ := r.reply(b, id, "accept"); after.Code != CodeInviteExpired {
		t.Fatalf("accept after decline %+v", after)
	}
	r.assertPrivate()
}

func TestInviteRefusals(t *testing.T) {
	cases := []struct {
		name  string
		setup func(r *inviteRig, a, b *player)
		code  string
	}{
		{"no active room", func(r *inviteRig, a, b *player) { delete(r.gate.members[inviteCode], a.user) }, CodeNoActiveRoom},
		{"room ended", func(r *inviteRig, a, b *player) { r.gate.ended = map[string]bool{inviteCode: true} }, CodeRoomEnded},
		{"room full", func(r *inviteRig, a, b *player) {
			for i := 1; i < RoomCap; i++ {
				r.gate.allow(inviteCode, uuid.New())
			}
		}, CodeRoomFull},
		{"target in another room", func(r *inviteRig, a, b *player) { r.gate.allow("ZZ23ZZ", b.user) }, CodeTargetInRoom},
		{"target in same room", func(r *inviteRig, a, b *player) { r.gate.allow(inviteCode, b.user) }, CodeAlreadyInSameRoom},
		{"gate down", func(r *inviteRig, a, b *player) { r.gate.fail = errors.New("database " + b.user.String()) }, CodeUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newInviteRig(t)
			a, b := r.owner(), r.enter()
			tc.setup(r, a, b)
			b.peer.drain()
			got, popup := r.invite(a, b)
			if got.Op != OpError || got.Code != tc.code || got.Target != b.sid {
				t.Fatalf("got %+v want %s", got, tc.code)
			}
			if popup != nil || len(b.peer.inbox) != 0 || r.pending() != 0 {
				t.Fatalf("target was disturbed %+v %s", popup, b.peer.last())
			}
			r.assertPrivate()
		})
	}
}

func TestInviteTargetMustBeOthersInSameHall(t *testing.T) {
	r := newInviteRig(t)
	a := r.owner()
	far := r.enter()
	r.h.mu.Lock()
	r.h.detachHallLocked(r.h.byID[far.sid])
	r.h.addToHallLocked(r.h.byID[far.sid], 2, true)
	r.h.mu.Unlock()
	offline := r.enter()
	r.h.Disconnect(offline.peer)

	for name, target := range map[string]string{
		"self":         a.sid,
		"other hall":   far.sid,
		"disconnected": offline.sid,
		"nobody":       "abcdefghjkmn",
		"account id":   uuid.NewString(),
		"empty":        "",
	} {
		got, popup := r.send(a, map[string]any{"op": "invite", "target": target})
		if got.Code != CodeUnknownTarget || popup != nil {
			t.Fatalf("%s: %+v %+v", name, got, popup)
		}
	}
	r.assertPrivate()
}

func TestInviteHiddenSenderLooksTheSame(t *testing.T) {
	r := newInviteRig(t)
	a, b, c := r.owner(), r.enter(), r.enter()
	r.send(b, map[string]any{"op": "hide", "hide": []string{a.sid}})
	b.peer.drain()

	hidden, popup := r.invite(a, b)
	if popup != nil || len(b.peer.inbox) != 0 || r.pending() != 0 {
		t.Fatalf("hidden target got a popup %s", b.peer.last())
	}
	shown, _ := r.invite(a, c)
	if hidden.Op != shown.Op || hidden.ExpiresInMs != shown.ExpiresInMs || len(hidden.InviteID) != len(shown.InviteID) || hidden.Code != shown.Code {
		t.Fatalf("hidden %+v shown %+v", hidden, shown)
	}
	if again, _ := r.invite(a, b); again.Code != CodeInviteCooldown {
		t.Fatalf("hidden cooldown %+v", again)
	}
	if got, _ := r.reply(b, hidden.InviteID, "accept"); got.Code != CodeInviteExpired {
		t.Fatalf("hidden id answerable %+v", got)
	}

	r.gate.allow("ZZ23ZZ", b.user)
	r.clock.Advance(InviteCooldown)
	if got, _ := r.invite(a, b); got.Code != CodeTargetInRoom {
		t.Fatalf("hidden in-room target %+v", got)
	}
	r.assertPrivate()
}

func TestInviteCooldownPerPair(t *testing.T) {
	r := newInviteRig(t)
	a, b, c := r.owner(), r.enter(), r.enter()
	r.mustInvite(a, b)

	r.clock.Advance(20 * time.Second)
	got, popup := r.invite(a, b)
	if got.Code != CodeInviteCooldown || got.RetryAfterMs != 40000 || got.Target != b.sid || popup != nil {
		t.Fatalf("cooldown %+v", got)
	}
	r.mustInvite(a, c)

	// A new session id for the same account does not reset the pair.
	a2 := r.join(a.user, nil)
	if got, _ := r.invite(a2, b); got.Code != CodeInviteCooldown {
		t.Fatalf("reconnect reset the cooldown %+v", got)
	}
	r.clock.Advance(39999 * time.Millisecond)
	if got, _ := r.invite(a2, b); got.Code != CodeInviteCooldown || got.RetryAfterMs != 1 {
		t.Fatalf("edge %+v", got)
	}
	r.clock.Advance(time.Millisecond)
	r.mustInvite(a2, b)
}

func TestInvitePerMinuteLimit(t *testing.T) {
	r := newInviteRig(t)
	a := r.owner()
	targets := make([]*player, InvitesPerMinute+1)
	for i := range targets {
		targets[i] = r.enter()
	}
	r.gate.allow("ZZ23ZZ", targets[0].user)
	if got, _ := r.invite(a, targets[0]); got.Code != CodeTargetInRoom {
		t.Fatalf("probe %+v", got)
	}
	r.clock.Advance(10 * time.Second)
	for _, target := range targets[1:InvitesPerMinute] {
		r.mustInvite(a, target)
	}
	last := targets[InvitesPerMinute]
	got, popup := r.invite(a, last)
	if got.Code != CodeInviteRateLimited || got.RetryAfterMs != 50000 || popup != nil {
		t.Fatalf("sixth %+v", got)
	}

	other := r.enter()
	r.gate.allow("CD23EF", other.user)
	r.mustInvite(other, last)

	r.clock.Advance(50 * time.Second)
	r.mustInvite(a, last)
}

func TestInviteExpiresOnTheClock(t *testing.T) {
	r := newInviteRig(t)
	a, b, c := r.owner(), r.enter(), r.enter()
	first := r.mustInvite(a, b)
	second := r.mustInvite(a, c)

	r.clock.Advance(InviteTTL - time.Millisecond)
	if got, _ := r.reply(b, first, "accept"); got.Op != OpInviteJoined {
		t.Fatalf("just before expiry %+v", got)
	}
	r.clock.Advance(time.Millisecond)
	if r.pending() != 0 {
		t.Fatalf("pending %d", r.pending())
	}
	got, notice := r.reply(c, second, "accept")
	if got.Code != CodeInviteExpired || got.InviteID != second || notice != nil || r.gate.roomOf(c.user) != "" {
		t.Fatalf("expired %+v", got)
	}

	r.h.Flush()
	r.h.mu.Lock()
	defer r.h.mu.Unlock()
	if len(r.h.inviteCooldown) != 0 || len(r.h.inviteSent) != 0 {
		t.Fatalf("limits kept cooldown=%d sent=%d", len(r.h.inviteCooldown), len(r.h.inviteSent))
	}
}

func TestInviteDroppedWhenEitherSideMoves(t *testing.T) {
	moves := map[string]func(r *inviteRig, p *player){
		"disconnect": func(r *inviteRig, p *player) { r.h.Disconnect(p.peer) },
		"leave":      func(r *inviteRig, p *player) { r.send(p, map[string]any{"op": "leave"}) },
		"switch hall": func(r *inviteRig, p *player) {
			r.send(p, map[string]any{"op": "switch", "lobby": 2})
			if got, _ := r.h.sessionLobby(p.peer); got != 2 {
				r.t.Fatalf("hall %d", got)
			}
		},
		"join other hall": func(r *inviteRig, p *player) {
			two := 2
			r.h.Handle(p.peer, p.user, joinRaw("Ban", &two))
		},
		"replaced": func(r *inviteRig, p *player) { r.join(p.user, nil) },
		"enters a room": func(r *inviteRig, p *player) {
			r.gate.allow("ZZ23ZZ", p.user)
			r.h.Handle(p.peer, p.user, roomJoinRaw("Ban", "ZZ23ZZ"))
		},
	}
	for name, move := range moves {
		for _, side := range []string{"inviter", "target"} {
			t.Run(side+" "+name, func(t *testing.T) {
				r := newInviteRig(t)
				r.h.cap = 3
				r.enter()
				a, b := r.owner(), r.enter()
				r.enter()
				r.mustInvite(a, b)

				mover := a
				if side == "target" {
					mover = b
				}
				move(r, mover)
				if r.pending() != 0 {
					t.Fatalf("pending %d", r.pending())
				}
			})
		}
	}
}

func TestInviteReplyOnlyFromTheTarget(t *testing.T) {
	r := newInviteRig(t)
	a, b, c := r.owner(), r.enter(), r.enter()
	id := r.mustInvite(a, b)
	for _, p := range []*player{a, c} {
		got, notice := r.reply(p, id, "accept")
		if got.Code != CodeInviteExpired || notice != nil {
			t.Fatalf("stranger %+v", got)
		}
	}
	for _, bad := range []map[string]any{
		{"op": "invite-reply", "invite_id": id},
		{"op": "invite-reply", "invite_id": id, "decision": "maybe"},
		{"op": "invite-reply", "decision": "accept"},
	} {
		if got, _ := r.send(b, bad); got.Code != CodeBadMessage {
			t.Fatalf("%v: %+v", bad, got)
		}
	}
	if got, _ := r.reply(b, id, "accept"); got.Op != OpInviteJoined {
		t.Fatalf("target %+v", got)
	}
}

func TestInviteAcceptRefusedAfterRoomChanges(t *testing.T) {
	cases := []struct {
		name   string
		change func(r *inviteRig, a, b *player)
		code   string
	}{
		{"filled", func(r *inviteRig, a, b *player) {
			for i := 1; i < RoomCap; i++ {
				r.gate.allow(inviteCode, uuid.New())
			}
		}, CodeRoomFull},
		{"ended", func(r *inviteRig, a, b *player) { r.gate.ended = map[string]bool{inviteCode: true} }, CodeRoomEnded},
		{"target joined elsewhere", func(r *inviteRig, a, b *player) { r.gate.allow("ZZ23ZZ", b.user) }, CodeAlreadyInRoom},
		{"inviter left the room", func(r *inviteRig, a, b *player) { delete(r.gate.members[inviteCode], a.user) }, CodeInviteExpired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newInviteRig(t)
			a, b := r.owner(), r.enter()
			id := r.mustInvite(a, b)
			tc.change(r, a, b)
			got, notice := r.reply(b, id, "accept")
			if got.Op != OpError || got.Code != tc.code || got.InviteID != id || notice != nil {
				t.Fatalf("got %+v notice %+v", got, notice)
			}
			if r.pending() != 0 {
				t.Fatal("refused invite kept")
			}
			r.assertPrivate()
		})
	}
}

func TestInviteAcceptRetriesAfterTemporaryFailure(t *testing.T) {
	r := newInviteRig(t)
	a, b := r.owner(), r.enter()
	id := r.mustInvite(a, b)
	r.gate.fail = errors.New("database")
	if got, _ := r.reply(b, id, "accept"); got.Code != CodeUnavailable {
		t.Fatalf("down %+v", got)
	}
	r.gate.fail = nil
	if got, _ := r.reply(b, id, "accept"); got.Op != OpInviteJoined {
		t.Fatalf("retry %+v", got)
	}
}

func TestInviteStateChangesWhileGateRuns(t *testing.T) {
	t.Run("target leaves during send", func(t *testing.T) {
		r := newInviteRig(t)
		a, b := r.owner(), r.enter()
		r.gate.onInvite = func() { r.h.Disconnect(b.peer) }
		got, popup := r.invite(a, b)
		if got.Code != CodeUnknownTarget || popup != nil || r.pending() != 0 {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("target hides during send", func(t *testing.T) {
		r := newInviteRig(t)
		a, b := r.owner(), r.enter()
		r.gate.onInvite = func() {
			r.h.Handle(b.peer, b.user, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "hide", "hide": []string{a.sid}}))
		}
		got, popup := r.invite(a, b)
		if got.Op != OpInviteSent || popup != nil {
			t.Fatalf("got %+v popup %+v", got, popup)
		}
	})
	t.Run("inviter leaves during accept", func(t *testing.T) {
		r := newInviteRig(t)
		a, b := r.owner(), r.enter()
		id := r.mustInvite(a, b)
		r.gate.onAccept = func() { r.h.Disconnect(a.peer) }
		got, notice := r.reply(b, id, "accept")
		if got.Op != OpInviteJoined || got.RoomCode != inviteCode || notice != nil || r.pending() != 0 {
			t.Fatalf("got %+v notice %+v", got, notice)
		}
	})
	t.Run("second reply during accept", func(t *testing.T) {
		r := newInviteRig(t)
		a, b := r.owner(), r.enter()
		id := r.mustInvite(a, b)
		var second inviteFrame
		r.gate.onAccept = func() {
			r.gate.onAccept = nil
			second, _ = r.reply(b, id, "decline")
		}
		got, notice := r.reply(b, id, "accept")
		if second.Code != CodeInviteExpired || got.Op != OpInviteJoined || notice == nil || notice.Op != OpInviteAccepted {
			t.Fatalf("second %+v first %+v %+v", second, got, notice)
		}
	})
}

func TestInviteNeedsGateAndLobbySeat(t *testing.T) {
	bare, _ := testHub(t)
	p := &memPeer{}
	bare.Handle(p, uuid.New(), joinRaw("Ban", nil))
	out := bare.Handle(&memPeer{}, uuid.New(), []byte(`{"v":1,"channel":"lobby","op":"invite","target":"abcdefghjkmn"}`))
	if decodeErr(t, only(t, out)).Code != CodeNotAvailable {
		t.Fatalf("no gate %s", out.Self[0])
	}

	r := newInviteRig(t)
	stranger := &player{user: uuid.New(), peer: &memPeer{}, sid: "abcdefghjkmn"}
	if got, _ := r.invite(stranger, stranger); got.Code != CodeNotJoined {
		t.Fatalf("not joined %+v", got)
	}
	a := r.owner()
	r.h.Handle(a.peer, a.user, roomJoinRaw("Ban", inviteCode))
	inRoom := r.h.Handle(a.peer, a.user, roomRaw(map[string]any{"op": "invite", "target": "abcdefghjkmn"}))
	if decodeErr(t, only(t, inRoom)).Code != CodeBadMessage {
		t.Fatalf("room channel %s", inRoom.Self[0])
	}
}
