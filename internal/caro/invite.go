package caro

import (
	"context"
	"crypto/rand"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/lobby"
	"github.com/google/uuid"
)

// Friend invites. A link is one 0 xu match against whoever opens it first: the
// inviter if they are in the lobby and accept, otherwise an AI companion. The
// guest has no account, so their seat carries uuid.Nil and every rule about
// them lives here. Nothing is held in memory until the board is dealt.

const (
	// guestBotTier is the strength a guest meets: it blocks, and can be beaten.
	guestBotTier = TierQuenTay
	// unnamedInviter is shown when an inviter has no name that is safe to show.
	unnamedInviter = "Bạn DaDiary"
	inviteAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
)

// InviteMascot is the inviter's Bé Da as closet ids.
type InviteMascot struct {
	Outfit    string `json:"outfit"`
	Hair      string `json:"hair"`
	Accessory string `json:"accessory"`
	Gender    string `json:"gender,omitempty"`
}

// InvitePreview is what anyone holding the code may see. It carries no
// account, match, or guest identity.
type InvitePreview struct {
	Code          string        `json:"code"`
	Status        string        `json:"status"`
	InviterName   string        `json:"inviter_name"`
	InviterOnline bool          `json:"inviter_online"`
	InviterMascot *InviteMascot `json:"inviter_mascot,omitempty"`
	ExpiresAt     time.Time     `json:"expires_at"`
	// MatchMode is null until a guest joins.
	MatchMode *string `json:"match_mode"`
}

// InviteOwner is the inviter's own account.
type InviteOwner struct {
	ID          uuid.UUID     `json:"id"`
	DisplayName string        `json:"display_name"`
	Mascot      *InviteMascot `json:"mascot,omitempty"`
}

// InviteView is a link as its inviter sees it.
type InviteView struct {
	InvitePreview
	SharePath string      `json:"share_path"`
	Inviter   InviteOwner `json:"inviter"`
	MatchID   *uuid.UUID  `json:"match_id"`
	GuestName string      `json:"guest_name,omitempty"`
	// WaitingForInviter is true while accept can still start the match.
	WaitingForInviter bool `json:"waiting_for_inviter"`
}

// GuestView is the guest's match.
type GuestView struct {
	MatchView
	Code              string `json:"code"`
	InviteStatus      string `json:"invite_status"`
	WaitingForInviter bool   `json:"waiting_for_inviter"`
	// IsBotFallback is true when the guest plays an AI companion instead of
	// the inviter.
	IsBotFallback bool   `json:"is_bot_fallback"`
	InviterName   string `json:"inviter_name"`
	GuestName     string `json:"guest_name"`
}

// GuestPass is who a guest token speaks for.
type GuestPass struct {
	Code    string
	MatchID uuid.UUID
	GuestID uuid.UUID
}

// JoinRequest is one visit to a link.
type JoinRequest struct {
	Code      string
	GuestName string
	// Mode is "", CaroJoinAuto, or CaroModeBot.
	Mode string
	// UserID is set when the visitor is signed in. They still play as a guest.
	UserID uuid.UUID
	// Pass is the visitor's earlier guest token, to resume.
	Pass *GuestPass
}

// InviteNotice is the invite part of a lobby frame to the inviter.
type InviteNotice struct {
	Code        string    `json:"code"`
	MatchID     uuid.UUID `json:"match_id"`
	GuestName   string    `json:"guest_name"`
	ExpiresInMs int64     `json:"expires_in_ms"`
}

// CreateInvite makes a new link for userID.
func (m *Manager) CreateInvite(ctx context.Context, userID uuid.UUID) (InviteView, error) {
	code, err := newInviteCode()
	if err != nil {
		return InviteView{}, err
	}
	name, err := m.safeName(ctx, userID)
	if err != nil {
		return InviteView{}, err
	}
	now := m.clock.Now().UTC().Truncate(time.Microsecond)
	invite := domain.CaroInvite{
		Code: code, InviterID: userID, InviterName: name, Status: domain.CaroInviteWaiting,
		CreatedAt: now, ExpiresAt: now.Add(domain.CaroInviteTTL),
	}
	if card, ok := m.hall.PersonFor(userID); ok {
		invite.InviterOutfit, invite.InviterHair = card.Outfit, card.Hair
		invite.InviterAccessory, invite.InviterGender = card.Accessory, card.Gender
	}
	if err := m.store.CreateInvite(ctx, invite, domain.CaroInviteMaxOpen, now); err != nil {
		return InviteView{}, err
	}
	return m.ownerView(invite), nil
}

// LookupInvite returns an InviteView to the inviter and an InvitePreview to
// everyone else.
func (m *Manager) LookupInvite(ctx context.Context, viewer uuid.UUID, code string) (any, error) {
	invite, err := m.invite(ctx, code)
	if err != nil {
		return nil, err
	}
	if viewer == invite.InviterID {
		return m.ownerView(invite), nil
	}
	return m.preview(invite), nil
}

// CancelInvite withdraws a link nobody has joined.
func (m *Manager) CancelInvite(ctx context.Context, userID uuid.UUID, code string) (InviteView, error) {
	var zero InviteView
	invite, err := m.ownInvite(ctx, userID, code)
	if err != nil {
		return zero, err
	}
	switch invite.PublicStatus(m.clock.Now()) {
	case domain.CaroInviteCanceled:
		return m.ownerView(invite), nil
	case domain.CaroInviteExpired:
		return zero, domain.NewCaroError(domain.CaroCodeInviteExpired)
	case domain.CaroInviteWaiting:
	default:
		return zero, domain.NewCaroError(domain.CaroCodeInviteUsed)
	}
	ok, err := m.store.CancelInvite(ctx, invite.Code, userID, m.clock.Now())
	if err != nil {
		return zero, err
	}
	if !ok {
		return zero, domain.NewCaroError(domain.CaroCodeInviteUsed)
	}
	invite.Status = domain.CaroInviteCanceled
	return m.ownerView(invite), nil
}

// JoinInvite gives a link to its first visitor, or resumes that visitor. The
// guest moves first, as X. They play an AI companion at once when they ask to,
// or when the inviter is not in the lobby or is already in a match.
func (m *Manager) JoinInvite(ctx context.Context, req JoinRequest) (GuestView, GuestPass, error) {
	var zero GuestView
	var none GuestPass
	invite, err := m.invite(ctx, req.Code)
	if err != nil {
		return zero, none, err
	}
	if p := req.Pass; p != nil && p.Code == invite.Code && p.GuestID == invite.GuestID && p.MatchID == invite.MatchID {
		view, err := m.guestView(ctx, invite)
		return view, *p, err
	}
	if err := joinable(invite, m.clock.Now()); err != nil {
		return zero, none, err
	}
	if req.UserID == invite.InviterID {
		return zero, none, domain.NewCaroError(domain.CaroCodeInviteOwn)
	}
	switch req.Mode {
	case "", domain.CaroJoinAuto, domain.CaroModeBot:
	default:
		return zero, none, domain.NewCaroError(domain.CaroCodeInvalidJoinMode)
	}
	name := cleanGuestName(req.GuestName)
	if name == "" && req.UserID != uuid.Nil {
		if name, err = m.safeName(ctx, req.UserID); err != nil {
			return zero, none, err
		}
	}
	if name == "" {
		name = domain.CaroGuestDefaultName
	}

	_, busy := m.activeOf(invite.InviterID)
	pvp := req.Mode != domain.CaroModeBot && !busy && m.hall.Present(invite.InviterID)
	claim := domain.CaroInviteClaim{
		Code: invite.Code, GuestID: uuid.New(), GuestName: name,
		MatchID: uuid.New(), MatchMode: domain.CaroModePvP,
	}
	var mt *match
	var record *domain.CaroMatch
	if !pvp {
		claim.MatchMode = domain.CaroModeBot
		mt, record = m.guestBotMatch(claim.MatchID, name)
	}
	ok, err := m.store.ClaimInvite(ctx, claim, record, m.clock.Now())
	if err != nil {
		return zero, none, err
	}
	if !ok {
		if invite, err = m.invite(ctx, req.Code); err != nil {
			return zero, none, err
		}
		if err := joinable(invite, m.clock.Now()); err != nil {
			return zero, none, err
		}
		return zero, none, domain.NewCaroError(domain.CaroCodeInviteUsed)
	}
	if mt != nil {
		m.open(mt, mt.guest)
	}
	if invite, err = m.invite(ctx, req.Code); err != nil {
		return zero, none, err
	}
	// An inviter who cannot be told would leave the guest waiting for nothing.
	if pvp && !m.notifyInviter(invite, lobby.OpCaroInviteJoin, domain.CaroInviteWaitTimeout) {
		if invite, err = m.dealGuestBot(ctx, invite); err != nil {
			return zero, none, err
		}
	}
	view, err := m.guestView(ctx, invite)
	return view, GuestPass{Code: invite.Code, MatchID: claim.MatchID, GuestID: claim.GuestID}, err
}

// AcceptInvite deals the board against the waiting guest. Accepting twice
// returns the same match.
func (m *Manager) AcceptInvite(ctx context.Context, userID uuid.UUID, code string) (MatchView, error) {
	var zero MatchView
	invite, err := m.ownInvite(ctx, userID, code)
	if err != nil {
		return zero, err
	}
	now := m.clock.Now()
	switch invite.PublicStatus(now) {
	case domain.CaroInviteCanceled:
		return zero, domain.NewCaroError(domain.CaroCodeInviteCanceled)
	case domain.CaroInviteExpired:
		return zero, domain.NewCaroError(domain.CaroCodeInviteExpired)
	case domain.CaroInviteWaiting:
		return zero, domain.NewCaroError(domain.CaroCodeInviteNotJoined)
	}
	if invite.StartedAt != nil {
		return m.acceptedView(ctx, userID, invite)
	}
	if !waitingForInviter(invite, now) {
		return zero, domain.NewCaroError(domain.CaroCodeInviteGuestGone)
	}
	if id, busy := m.activeOf(userID); busy {
		return zero, &domain.CaroError{Code: domain.CaroCodeAlreadyInMatch, UserID: userID, MatchID: id}
	}
	mt := &match{id: invite.MatchID, mode: domain.CaroModePvP, turn: stoneX, status: domain.CaroStatusActive, guest: stoneX}
	mt.seats[stoneX] = seat{nickname: invite.GuestName, guest: true}
	mt.seats[stoneO] = seat{userID: userID, nickname: m.nicknameOf(userID)}
	record := domain.CaroMatch{
		ID: mt.id, Mode: mt.mode, PlayerO: userID,
		GuestSeat: domain.CaroSeatX, GuestName: invite.GuestName,
	}
	seats := []domain.CaroEntry{{UserID: userID, Seat: domain.CaroSeatO, OpponentKey: domain.CaroGuestOpponentKey}}
	ok, err := m.store.StartInviteMatch(ctx, invite.Code, record, seats, now)
	if err != nil {
		return zero, err
	}
	if !ok {
		if invite, err = m.invite(ctx, code); err != nil {
			return zero, err
		}
		if invite.StartedAt == nil {
			return zero, domain.NewCaroError(domain.CaroCodeInviteGuestGone)
		}
		return m.acceptedView(ctx, userID, invite)
	}
	return m.open(mt, stoneO), nil
}

func (m *Manager) acceptedView(ctx context.Context, userID uuid.UUID, invite domain.CaroInvite) (MatchView, error) {
	if invite.MatchMode != domain.CaroModePvP {
		return MatchView{}, domain.NewCaroError(domain.CaroCodeInviteGuestGone)
	}
	return m.Get(ctx, userID, invite.MatchID)
}

// GuestMatch is the guest's board. A guest who has waited the whole
// CaroInviteWaitTimeout gets an AI companion here.
func (m *Manager) GuestMatch(ctx context.Context, pass GuestPass) (GuestView, error) {
	invite, err := m.passInvite(ctx, pass)
	if err != nil {
		return GuestView{}, err
	}
	return m.guestView(ctx, invite)
}

// GuestMove places the guest's stone.
func (m *Manager) GuestMove(ctx context.Context, pass GuestPass, row, col int) (GuestView, error) {
	var zero GuestView
	invite, err := m.passInvite(ctx, pass)
	if err != nil {
		return zero, err
	}
	if invite.StartedAt == nil && invite.Status == domain.CaroInviteActive {
		return zero, domain.NewCaroError(domain.CaroCodeWaitingForInviter)
	}
	mt := m.liveMatch(invite.MatchID)
	if mt == nil {
		return zero, domain.NewCaroError(domain.CaroCodeMatchOver)
	}
	mt.mu.Lock()
	view, err := m.moveLocked(mt, mt.guest, row, col)
	mt.mu.Unlock()
	if err != nil {
		return zero, err
	}
	return guestViewOf(invite, view), nil
}

// GuestForfeit gives the match to the opponent. Before the board is dealt it
// just closes the link.
func (m *Manager) GuestForfeit(ctx context.Context, pass GuestPass) (GuestView, error) {
	var zero GuestView
	invite, err := m.passInvite(ctx, pass)
	if err != nil {
		return zero, err
	}
	if invite.StartedAt == nil {
		closed, err := m.store.CloseInvite(ctx, invite.Code)
		if err != nil {
			return zero, err
		}
		if closed {
			m.notifyInviter(invite, lobby.OpCaroInviteClosed, 0)
		}
		if invite, err = m.passInvite(ctx, pass); err != nil {
			return zero, err
		}
		if invite.StartedAt == nil {
			return m.guestView(ctx, invite)
		}
	}
	mt := m.liveMatch(invite.MatchID)
	if mt == nil {
		return zero, domain.NewCaroError(domain.CaroCodeMatchOver)
	}
	mt.mu.Lock()
	view, err := m.concedeLocked(mt, mt.guest, domain.CaroEndForfeit)
	mt.mu.Unlock()
	if err != nil {
		return zero, err
	}
	return guestViewOf(invite, view), nil
}

// GuestFallbackBot stops waiting for the inviter and starts against an AI
// companion. Once a board is dealt it returns that board.
func (m *Manager) GuestFallbackBot(ctx context.Context, pass GuestPass) (GuestView, error) {
	invite, err := m.passInvite(ctx, pass)
	if err != nil {
		return GuestView{}, err
	}
	if invite.StartedAt == nil && invite.Status == domain.CaroInviteActive {
		if invite, err = m.dealGuestBot(ctx, invite); err != nil {
			return GuestView{}, err
		}
	}
	return m.guestView(ctx, invite)
}

func (m *Manager) guestView(ctx context.Context, invite domain.CaroInvite) (GuestView, error) {
	var zero GuestView
	now := m.clock.Now()
	if invite.StartedAt == nil && invite.Status == domain.CaroInviteActive && !waitingForInviter(invite, now) {
		var err error
		if invite, err = m.dealGuestBot(ctx, invite); err != nil {
			return zero, err
		}
	}
	if invite.StartedAt == nil {
		mt := &match{id: invite.MatchID, mode: domain.CaroModePvP, status: domain.CaroStatusWaiting, guest: stoneX}
		mt.seats[stoneX] = seat{nickname: invite.GuestName, guest: true}
		mt.seats[stoneO] = seat{nickname: invite.InviterName}
		// The guest gave up before the inviter came.
		if invite.Status != domain.CaroInviteActive {
			mt.status, mt.endReason = domain.CaroStatusVoid, domain.CaroEndVoid
		}
		return guestViewOf(invite, mt.view(mt.guest, now)), nil
	}
	if mt := m.liveMatch(invite.MatchID); mt != nil {
		mt.mu.Lock()
		defer mt.mu.Unlock()
		return guestViewOf(invite, m.viewLocked(mt, mt.guest)), nil
	}
	record, _, err := m.store.Match(ctx, invite.MatchID)
	if err != nil {
		return zero, err
	}
	mt := m.restore(record)
	// A board that is dealt but not yet live still has someone to move.
	if mt.status == domain.CaroStatusActive {
		mt.turn = stoneX
		if len(mt.moves)%2 == 1 {
			mt.turn = stoneO
		}
	}
	return guestViewOf(invite, m.viewLocked(mt, mt.guest)), nil
}

func guestViewOf(invite domain.CaroInvite, view MatchView) GuestView {
	out := GuestView{
		MatchView: view, Code: invite.Code, InviteStatus: domain.CaroInviteActive,
		WaitingForInviter: view.Status == domain.CaroStatusWaiting,
		IsBotFallback:     invite.MatchMode == domain.CaroModeBot,
		InviterName:       invite.InviterName, GuestName: invite.GuestName,
	}
	if view.Status == domain.CaroStatusFinished || view.Status == domain.CaroStatusVoid {
		out.InviteStatus = domain.CaroInviteCompleted
	}
	// An inviter who is not in the lobby has no nickname there.
	for name, player := range out.Players {
		if player.Nickname == "" {
			player.Nickname = invite.InviterName
			out.Players[name] = player
		}
	}
	return out
}

// guestBotMatch builds a guest's board against a random AI companion.
func (m *Manager) guestBotMatch(id uuid.UUID, guestName string) (*match, *domain.CaroMatch) {
	companions := domain.AICompanions()
	bot := companions[m.randN(len(companions))]
	mt := &match{
		id: id, mode: domain.CaroModeBot, tier: guestBotTier,
		turn: stoneX, status: domain.CaroStatusActive, guest: stoneX,
	}
	mt.seats[stoneX] = seat{nickname: guestName, guest: true}
	mt.seats[stoneO] = seat{nickname: bot.Name, persona: bot.ID}
	return mt, &domain.CaroMatch{
		ID: id, Mode: mt.mode, BotPersona: bot.ID, BotTier: string(mt.tier),
		GuestSeat: domain.CaroSeatX, GuestName: guestName,
	}
}

// dealGuestBot turns a waiting link into a match against an AI companion,
// unless the inviter accepted first. It returns the link as stored after.
func (m *Manager) dealGuestBot(ctx context.Context, invite domain.CaroInvite) (domain.CaroInvite, error) {
	mt, record := m.guestBotMatch(invite.MatchID, invite.GuestName)
	ok, err := m.store.StartInviteMatch(ctx, invite.Code, *record, nil, m.clock.Now())
	if err != nil {
		return invite, err
	}
	if ok {
		m.open(mt, mt.guest)
		if invite.MatchMode == domain.CaroModePvP {
			m.notifyInviter(invite, lobby.OpCaroInviteClosed, 0)
		}
	}
	return m.invite(ctx, invite.Code)
}

func (m *Manager) notifyInviter(invite domain.CaroInvite, op string, ttl time.Duration) bool {
	notice := InviteNotice{Code: invite.Code, MatchID: invite.MatchID, GuestName: invite.GuestName, ExpiresInMs: ttl.Milliseconds()}
	return m.hall.SendToUser(invite.InviterID, func(channel string) []byte {
		return marshalFrame(frame{Channel: channel, Op: op, Invite: &notice})
	})
}

func (m *Manager) invite(ctx context.Context, code string) (domain.CaroInvite, error) {
	if !validInviteCode(code) {
		return domain.CaroInvite{}, domain.NewCaroError(domain.CaroCodeInviteNotFound)
	}
	return m.store.Invite(ctx, code)
}

// ownInvite hides other people's links behind the same 404 as unknown codes.
func (m *Manager) ownInvite(ctx context.Context, userID uuid.UUID, code string) (domain.CaroInvite, error) {
	invite, err := m.invite(ctx, code)
	if err == nil && invite.InviterID != userID {
		err = domain.NewCaroError(domain.CaroCodeInviteNotFound)
	}
	return invite, err
}

func (m *Manager) passInvite(ctx context.Context, pass GuestPass) (domain.CaroInvite, error) {
	invite, err := m.invite(ctx, pass.Code)
	if err == nil && (invite.GuestID != pass.GuestID || invite.MatchID != pass.MatchID) {
		err = domain.NewCaroError(domain.CaroCodeGuestTokenMismatch)
	}
	return invite, err
}

func joinable(invite domain.CaroInvite, now time.Time) error {
	switch invite.PublicStatus(now) {
	case domain.CaroInviteWaiting:
		return nil
	case domain.CaroInviteExpired:
		return domain.NewCaroError(domain.CaroCodeInviteExpired)
	case domain.CaroInviteCanceled:
		return domain.NewCaroError(domain.CaroCodeInviteCanceled)
	default:
		return domain.NewCaroError(domain.CaroCodeInviteUsed)
	}
}

func waitingForInviter(invite domain.CaroInvite, now time.Time) bool {
	return invite.Status == domain.CaroInviteActive && invite.StartedAt == nil &&
		invite.ClaimedAt != nil && now.Before(invite.ClaimedAt.Add(domain.CaroInviteWaitTimeout))
}

func (m *Manager) preview(invite domain.CaroInvite) InvitePreview {
	mascot := InviteMascot{
		Outfit: invite.InviterOutfit, Hair: invite.InviterHair,
		Accessory: invite.InviterAccessory, Gender: invite.InviterGender,
	}
	if card, ok := m.hall.PersonFor(invite.InviterID); ok {
		mascot = InviteMascot{Outfit: card.Outfit, Hair: card.Hair, Accessory: card.Accessory, Gender: card.Gender}
	}
	out := InvitePreview{
		Code: invite.Code, Status: invite.PublicStatus(m.clock.Now()),
		InviterName: invite.InviterName, InviterOnline: m.hall.Present(invite.InviterID),
		ExpiresAt: invite.ExpiresAt.UTC(),
	}
	if mascot != (InviteMascot{}) {
		out.InviterMascot = &mascot
	}
	if invite.MatchMode != "" {
		mode := invite.MatchMode
		out.MatchMode = &mode
	}
	return out
}

func (m *Manager) ownerView(invite domain.CaroInvite) InviteView {
	preview := m.preview(invite)
	out := InviteView{
		InvitePreview:     preview,
		SharePath:         domain.CaroInviteSharePath + invite.Code,
		Inviter:           InviteOwner{ID: invite.InviterID, DisplayName: invite.InviterName, Mascot: preview.InviterMascot},
		GuestName:         invite.GuestName,
		WaitingForInviter: waitingForInviter(invite, m.clock.Now()),
	}
	if invite.MatchID != uuid.Nil {
		id := invite.MatchID
		out.MatchID = &id
	}
	return out
}

// safeName is the Bé Da nickname, else the account's given name. It is never
// an email or a full name.
func (m *Manager) safeName(ctx context.Context, userID uuid.UUID) (string, error) {
	if nick := m.nicknameOf(userID); nick != "" {
		return nick, nil
	}
	display, err := m.store.DisplayName(ctx, userID)
	if err != nil {
		return "", err
	}
	// Vietnamese names end with the given name.
	if words := strings.Fields(display); len(words) > 0 && !strings.Contains(display, "@") {
		if name, ok := lobby.CleanNickname(words[len(words)-1]); ok {
			return name, nil
		}
	}
	return unnamedInviter, nil
}

// cleanGuestName is the guest's name cut to length, or empty when the lobby's
// nickname rules refuse it.
func cleanGuestName(raw string) string {
	raw = strings.TrimSpace(raw)
	if utf8.RuneCountInString(raw) > domain.CaroGuestNameMaxRunes {
		raw = string([]rune(raw)[:domain.CaroGuestNameMaxRunes])
	}
	name, ok := lobby.CleanNickname(raw)
	if !ok {
		return ""
	}
	return name
}

// newInviteCode draws uniform base62 from crypto/rand.
func newInviteCode() (string, error) {
	const limit = 256 - 256%len(inviteAlphabet)
	code := make([]byte, 0, domain.CaroInviteCodeLen)
	buf := make([]byte, domain.CaroInviteCodeLen)
	for len(code) < domain.CaroInviteCodeLen {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) < limit && len(code) < domain.CaroInviteCodeLen {
				code = append(code, inviteAlphabet[int(b)%len(inviteAlphabet)])
			}
		}
	}
	return string(code), nil
}

func validInviteCode(code string) bool {
	return len(code) == domain.CaroInviteCodeLen && strings.Trim(code, inviteAlphabet) == ""
}
