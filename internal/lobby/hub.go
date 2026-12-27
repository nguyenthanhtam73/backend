package lobby

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"math"
	mrand "math/rand/v2"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"log/slog"

	"github.com/dadiary/backend/internal/domain"
	"github.com/google/uuid"
)

// Peer is one socket. Send must not block the hub. Close ends the socket.
type Peer interface {
	Send(b []byte) bool
	Close()
}

// Config tunes a Hub. Zero values use the package defaults.
type Config struct {
	Cap            int
	MaxHalls       int
	Grace          time.Duration
	FlushEvery     time.Duration
	MessagesPerSec int
	Clock          Clock
	// Companions turns on the AI residents of Hall 1.
	Companions bool
}

// Outcome is what Handle wants the socket loop to do after it releases no locks.
// Self is written to the caller. Kick, when set, is the previous socket for this
// account: write KickBody, then Close it. Notify, when set, is one other socket
// that gets NotifyBody and stays open.
type Outcome struct {
	Self       [][]byte
	Kick       Peer
	KickBody   []byte
	Notify     Peer
	NotifyBody []byte
	// Left is set when the client's leave removed its seat.
	Left bool
}

// Counters are process-local traffic totals since the hub was created.
type Counters struct {
	In          uint64
	Out         uint64
	InBytes     uint64
	OutBytes    uint64
	RateLimited uint64
}

// Stats is the once-a-minute line. Every field is a number. Nicknames, session
// ids, account ids, and emails are not included.
type Stats struct {
	Lobbies       int
	Connections   int
	Present       int
	Rooms         int
	RoomPresent   int
	MsgsInPerSec  float64
	MsgsOutPerSec float64
	MemAllocBytes uint64
	MemHeapBytes  uint64
}

// Hub is the in-memory lobby. It is safe for concurrent Handle, Flush, and Disconnect.
type Hub struct {
	cap        int
	maxHalls   int
	grace      time.Duration
	flushEvery time.Duration
	perSec     int
	clock      Clock

	mu         sync.Mutex
	byPeer     map[Peer]*connState
	byID       map[string]*session
	byUser     map[uuid.UUID]*session
	halls      map[int]*hall
	rooms      map[string]*hall
	gate       RoomGate
	mates      MateLookup
	mateCache  map[uuid.UUID]mateCacheEntry
	saveNick   func(context.Context, uuid.UUID, string, string) error
	careFn     func(context.Context, []uuid.UUID) map[uuid.UUID]int
	gestures   map[uuid.UUID]*gestureBudget
	lastCounts []Count
	// crowns holds each Caro crown's expiry.
	crowns map[uuid.UUID]time.Time
	// caroBadges is the last weekly Caro snapshot, valid before caroBadgesUntil.
	caroBadges      map[uuid.UUID]domain.CaroBadge
	caroBadgesUntil time.Time

	invites        map[string]*invite
	inviteCooldown map[invitePair]time.Time
	inviteSent     map[uuid.UUID][]time.Time

	companions bool
	residents  []*companion
	actions    []companionAction
	greeted    map[uuid.UUID]time.Time
	lineTurn   int
	rng        *mrand.Rand
	// parkAwake is false while Hall 1 has nobody to watch the residents.
	parkAwake bool
	nextMeet  time.Time
	metAt     map[[2]string]time.Time

	gifts    CompanionGiftGate
	giftDay  string
	giftSeen map[uuid.UUID]struct{}

	friends    CompanionFriendGate
	friendDay  string
	friendSeen map[friendGreet]struct{}

	buddyLookup  RoomBuddyLookup
	buddyGen     uint64
	buddyAnswers map[string]buddyAnswer

	in       atomic.Uint64
	out      atomic.Uint64
	inBytes  atomic.Uint64
	outBytes atomic.Uint64
	limited  atomic.Uint64

	statsAt  time.Time
	statsIn  uint64
	statsOut uint64

	stop      chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
}

type connState struct {
	peer        Peer
	userID      uuid.UUID
	session     *session
	limit       limiter
	closetAdmin bool
}

type session struct {
	id         string
	userID     uuid.UUID
	conn       *connState
	lobby      int
	roomCode   string
	person       Person
	careStreak   int
	hide         map[string]struct{}
	drop         Stopper
	lastSwitchAt time.Time
	lastCounts   []Count
}

type hall struct {
	members map[string]*session
	upserts map[string]struct{}
	left    []string
	events  []Event
	// buddy is a live room's AI companion. It is not a member.
	buddy *companion
}

type mateCacheEntry struct {
	mates map[uuid.UUID]struct{}
	until time.Time
}

type limiter struct {
	at []time.Time
}

func (l *limiter) allow(now time.Time, max int) bool {
	if max <= 0 {
		max = MessagesPerSec
	}
	cutoff := now.Add(-time.Second)
	n := 0
	for _, ts := range l.at {
		if ts.After(cutoff) {
			l.at[n] = ts
			n++
		}
	}
	l.at = l.at[:n]
	if len(l.at) >= max {
		return false
	}
	l.at = append(l.at, now)
	return true
}

// NewHub builds a hub. Call Start to broadcast and log. Tests can Flush instead.
func NewHub(cfg Config) *Hub {
	if cfg.Cap <= 0 {
		cfg.Cap = LobbyCap
	}
	if cfg.MaxHalls <= 0 {
		cfg.MaxHalls = MaxHalls
	}
	if cfg.Grace <= 0 {
		cfg.Grace = Grace
	}
	if cfg.FlushEvery <= 0 {
		cfg.FlushEvery = FlushEvery
	}
	if cfg.MessagesPerSec <= 0 {
		cfg.MessagesPerSec = MessagesPerSec
	}
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	return &Hub{
		cap:        cfg.Cap,
		maxHalls:   cfg.MaxHalls,
		grace:      cfg.Grace,
		flushEvery: cfg.FlushEvery,
		perSec:     cfg.MessagesPerSec,
		clock:      cfg.Clock,
		byPeer:     map[Peer]*connState{},
		byID:       map[string]*session{},
		byUser:     map[uuid.UUID]*session{},
		halls:      map[int]*hall{},
		rooms:      map[string]*hall{},
		mateCache:  map[uuid.UUID]mateCacheEntry{},
		gestures:   map[uuid.UUID]*gestureBudget{},
		crowns:     map[uuid.UUID]time.Time{},

		invites:        map[string]*invite{},
		inviteCooldown: map[invitePair]time.Time{},
		inviteSent:     map[uuid.UUID][]time.Time{},

		companions:   cfg.Companions,
		greeted:      map[uuid.UUID]time.Time{},
		rng:          mrand.New(mrand.NewPCG(mrand.Uint64(), mrand.Uint64())),
		metAt:        map[[2]string]time.Time{},
		giftSeen:     map[uuid.UUID]struct{}{},
		friendSeen:   map[friendGreet]struct{}{},
		buddyAnswers: map[string]buddyAnswer{},
	}
}

// SetMateLookup enables has_friend on hall counts. The lookup runs without
// the hub lock. Nil leaves has_friend false.
func (h *Hub) SetMateLookup(fn MateLookup) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.mates = fn
	h.mu.Unlock()
}

// SetRoomGate enables channel "room". Without a gate those frames stay
// not_available. The gate is called without the hub lock.
func (h *Hub) SetRoomGate(g RoomGate) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.gate = g
	h.mu.Unlock()
}

// SetRoomCare stores the room persona and supplies care streaks.
// Both run without the hub lock, once per room join. Presence frames read
// the int kept on the session. Nil leaves care_streak at 0.
func (h *Hub) SetRoomCare(
	save func(context.Context, uuid.UUID, string, string) error,
	streaks func(context.Context, []uuid.UUID) map[uuid.UUID]int,
) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.saveNick = save
	h.careFn = streaks
	h.mu.Unlock()
}

// Start runs the 4 Hz broadcast loop and the once-a-minute stats log until Stop.
func (h *Hub) Start() {
	if h == nil {
		return
	}
	h.startOnce.Do(func() {
		h.mu.Lock()
		h.statsAt = time.Now()
		h.stop = make(chan struct{})
		h.mu.Unlock()
		go h.loopFlush()
		go h.loopStats()
	})
}

// Stop ends the background loops. It is safe to call more than once.
func (h *Hub) Stop() {
	if h == nil {
		return
	}
	h.stopOnce.Do(func() {
		h.Start()
		close(h.stop)
	})
}

func (h *Hub) loopFlush() {
	t := time.NewTicker(h.flushEvery)
	defer t.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-t.C:
			h.Flush()
		}
	}
}

func (h *Hub) loopStats() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.stop:
			return
		case now := <-t.C:
			h.WriteStats(slog.Default(), now)
		}
	}
}

// Attach records a socket before its first frame so it counts as a connection.
func (h *Hub) Attach(peer Peer, userID uuid.UUID) {
	if h == nil || peer == nil || userID == uuid.Nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.byPeer[peer]; ok {
		return
	}
	h.byPeer[peer] = &connState{peer: peer, userID: userID}
}

// NoteClosetAdmin marks this socket as an admin closet.
// A trial account stays false, so the test shirt is not broadcast.
// Call it after Attach and before the first client frame.
func (h *Hub) NoteClosetAdmin(peer Peer, admin bool) {
	if h == nil || peer == nil || !admin {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.byPeer[peer]; c != nil {
		c.closetAdmin = true
	}
}

// Disconnect starts the 30s grace when a joined socket drops.
// An explicit leave has already cleared the session, so this only forgets the socket.
// A second call for the same socket does nothing.
func (h *Hub) Disconnect(peer Peer) {
	if h == nil || peer == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.byPeer[peer]
	if c == nil {
		return
	}
	delete(h.byPeer, peer)
	c.peer = nil
	if c.session == nil || c.session.conn != c {
		return
	}
	id := c.session.id
	h.dropInvitesLocked(id)
	c.session.drop = h.clock.AfterFunc(h.grace, func() { h.expire(id) })
}

// Handle applies one client text frame. The caller sends Outcome after Handle returns.
func (h *Hub) Handle(peer Peer, userID uuid.UUID, raw []byte) Outcome {
	if h == nil || peer == nil {
		return Outcome{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	c := h.byPeer[peer]
	if c == nil {
		if userID == uuid.Nil {
			return Outcome{}
		}
		c = &connState{peer: peer, userID: userID}
		h.byPeer[peer] = c
	}
	h.in.Add(1)
	h.inBytes.Add(uint64(len(raw)))

	if len(raw) > MaxMessageBytes {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	msg, err := parseClient(raw)
	if err != nil {
		if !c.limit.allow(h.clock.Now(), h.perSec) {
			h.limited.Add(1)
			return h.err(ChannelLobby, CodeRateLimited)
		}
		return h.err(ChannelLobby, CodeBadMessage)
	}
	wire := ChannelLobby
	if msg.Channel == ChannelRoom {
		wire = ChannelRoom
	}
	if msg.Channel == ChannelRoom && h.gate == nil {
		return h.roomUnavailable()
	}
	if msg.Channel != "" && msg.Channel != ChannelLobby && msg.Channel != ChannelRoom {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	if msg.V > ProtocolVersion {
		return h.err(wire, CodeUnsupportedVersion)
	}
	if msg.Op != OpLeave && !c.limit.allow(h.clock.Now(), h.perSec) {
		h.limited.Add(1)
		return h.err(wire, CodeRateLimited)
	}
	if c.session != nil && msg.Op != OpJoin && msg.ChannelOrLobby() != c.session.wireChannel() {
		return h.err(msg.ChannelOrLobby(), CodeNotJoined)
	}
	if msg.Channel == ChannelRoom {
		return h.dispatchRoomLocked(c, peer, userID, msg)
	}
	switch msg.Op {
	case OpJoin:
		return h.joinLocked(c, msg)
	case OpMoveTo:
		return h.moveLocked(c, msg)
	case OpWave, OpHeart, OpCompliment:
		return h.lobbyGestureLocked(c, msg)
	case OpCheer, OpPoke:
		// The lobby takes these only when they are aimed at a resident.
		if h.companions && c.session != nil && validSessionID(msg.Target) && h.byID[msg.Target] == nil {
			return h.lobbyGestureLocked(c, msg)
		}
		return h.err(ChannelLobby, CodeBadMessage)
	case OpSwitch:
		return h.switchLocked(c, msg)
	case OpHide:
		return h.hideLocked(c, msg)
	case OpLeave:
		return h.leaveLocked(c)
	case OpInvite:
		return h.inviteLocked(c, peer, msg)
	case OpInviteReply:
		return h.inviteReplyLocked(c, peer, msg)
	default:
		return h.err(ChannelLobby, CodeBadMessage)
	}
}

// Flush sends at most one tick to each joined socket. Idle halls produce nothing.
func (h *Hub) Flush() {
	if h == nil {
		return
	}
	jobs := h.collect()
	for _, j := range jobs {
		j.peer.Send(j.body)
	}
}

// Sizes reports hall count, open sockets, and people still in a hall
// (including the disconnect grace).
func (h *Hub) Sizes() (lobbies, connections, present int) {
	if h == nil {
		return 0, 0, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.halls), len(h.byPeer), h.presentLocked()
}

// Counters returns traffic totals.
func (h *Hub) Counters() Counters {
	if h == nil {
		return Counters{}
	}
	return Counters{
		In:          h.in.Load(),
		Out:         h.out.Load(),
		InBytes:     h.inBytes.Load(),
		OutBytes:    h.outBytes.Load(),
		RateLimited: h.limited.Load(),
	}
}

// WriteStats logs one lobby_stats line. The record has counts and byte sizes only.
func (h *Hub) WriteStats(log *slog.Logger, now time.Time) {
	if h == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	st := h.snapshot(now)
	log.Info("lobby_stats",
		"lobbies", st.Lobbies,
		"connections", st.Connections,
		"present", st.Present,
		"rooms", st.Rooms,
		"room_present", st.RoomPresent,
		"msgs_in_per_sec", st.MsgsInPerSec,
		"msgs_out_per_sec", st.MsgsOutPerSec,
		"mem_alloc_bytes", st.MemAllocBytes,
		"mem_heap_bytes", st.MemHeapBytes,
	)
}

func (h *Hub) snapshot(now time.Time) Stats {
	h.mu.Lock()
	if h.statsAt.IsZero() {
		h.statsAt = now.Add(-time.Minute)
	}
	dt := now.Sub(h.statsAt).Seconds()
	if dt <= 0 {
		dt = 1
	}
	in := h.in.Load()
	out := h.out.Load()
	roomN, roomPresent := h.roomCountsLocked()
	st := Stats{
		Lobbies:       len(h.halls),
		Connections:   len(h.byPeer),
		Present:       h.presentLocked(),
		Rooms:         roomN,
		RoomPresent:   roomPresent,
		MsgsInPerSec:  float64(in-h.statsIn) / dt,
		MsgsOutPerSec: float64(out-h.statsOut) / dt,
	}
	h.statsAt = now
	h.statsIn = in
	h.statsOut = out
	h.mu.Unlock()

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	st.MemAllocBytes = ms.Alloc
	st.MemHeapBytes = ms.HeapAlloc
	return st
}

func (h *Hub) presentLocked() int {
	n := 0
	for _, hall := range h.halls {
		n += len(hall.members)
	}
	return n
}

func (h *Hub) expire(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.byID[id]
	if s == nil {
		return
	}
	if s.conn != nil && s.conn.peer != nil {
		return
	}
	h.removeLocked(s, true, true)
}

type clientMsg struct {
	V         int       `json:"v"`
	Channel   string    `json:"channel"`
	Op        string    `json:"op"`
	Nickname  string    `json:"nickname"`
	Outfit    string    `json:"outfit"`
	Hair      string    `json:"hair"`
	Accessory string    `json:"accessory"`
	Bubble    string    `json:"bubble"`
	Gender    string    `json:"gender"`
	X         *float64  `json:"x"`
	Y         *float64  `json:"y"`
	Facing    string    `json:"facing"`
	Action    string    `json:"action"`
	Lobby     *int      `json:"lobby"`
	Mode      string    `json:"mode"`
	Target    string    `json:"target"`
	Hide      *[]string `json:"hide"`
	Code      string    `json:"code"`
	InviteID  string    `json:"invite_id"`
	Decision  string    `json:"decision"`
}

func parseClient(raw []byte) (clientMsg, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var msg clientMsg
	if err := dec.Decode(&msg); err != nil {
		return clientMsg{}, err
	}
	if dec.More() {
		return clientMsg{}, errTrailing
	}
	msg.Channel = trim(msg.Channel)
	msg.Op = trim(msg.Op)
	msg.Mode = trim(msg.Mode)
	msg.Target = trim(msg.Target)
	msg.Facing = trim(msg.Facing)
	msg.Action = trim(msg.Action)
	msg.Bubble = trim(msg.Bubble)
	msg.InviteID = trim(msg.InviteID)
	msg.Decision = trim(msg.Decision)
	return msg, nil
}

var errTrailing = errString("trailing")

type errString string

func (e errString) Error() string { return string(e) }

func trim(s string) string {
	i := 0
	j := len(s)
	for i < j && (s[i] == ' ' || s[i] == '\n' || s[i] == '\t' || s[i] == '\r') {
		i++
	}
	for j > i && (s[j-1] == ' ' || s[j-1] == '\n' || s[j-1] == '\t' || s[j-1] == '\r') {
		j--
	}
	return s[i:j]
}

func (h *Hub) joinLocked(c *connState, msg clientMsg) Outcome {
	nick, ok := CleanNickname(msg.Nickname)
	if !ok {
		return h.err(ChannelLobby, CodeNicknameRejected)
	}
	if !validItem(msg.Outfit, true) || !validItem(msg.Hair, true) || !validItem(msg.Accessory, false) {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	x, y, posOK := h.position(msg, c.session)
	if !posOK {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	facing, fOK := facingOr(msg.Facing, c.session, "right")
	if !fOK {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	action, aOK := actionOr(msg.Action, c.session, "idle")
	if !aOK {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	var hide map[string]struct{}
	if msg.Hide != nil {
		parsed, err := parseHide(*msg.Hide)
		if err != nil {
			return h.err(ChannelLobby, CodeBadMessage)
		}
		hide = parsed
	}

	req := requestedLobby(msg.Lobby)
	if req != 0 {
		if _, _, invalid := h.lobbyAdmissionLocked(req); invalid {
			return h.err(ChannelLobby, CodeInvalidLobby)
		}
	}
	// A lobby join leaves an invite room first, then takes a new session id.
	if c.session != nil && c.session.roomCode != "" {
		h.removeLocked(c.session, true, false)
	}

	var out Outcome
	if c.session == nil {
		if prev := h.byUser[c.userID]; prev != nil && prev.conn != c {
			out.Kick, out.KickBody = h.kickLocked(prev)
		}
		id, err := h.newIDLocked()
		if err != nil {
			return h.err(ChannelLobby, CodeBadMessage)
		}
		s := &session{
			id: id, userID: c.userID, conn: c,
			person: Person{ID: id, Nickname: nick, Outfit: publicOutfit(c, msg.Outfit), Hair: msg.Hair, Accessory: msg.Accessory, Gender: PublicGender(msg.Gender), X: x, Y: y, Facing: facing, Action: action},
			hide:   map[string]struct{}{},
		}
		s.person.HasCaroCrown = h.crownedLocked(c.userID)
		h.dressCaroBadgeLocked(s)
		if hide != nil {
			s.hide = hide
		}
		c.session = s
		n, full, placed := h.placeNewLocked(s, req)
		if !placed {
			c.session = nil
			if full != nil {
				out.Self = [][]byte{full}
				return out
			}
			out.Self = h.err(ChannelLobby, CodeInvalidLobby).Self
			return out
		}
		s.lobby = n
		self := [][]byte{}
		if full != nil {
			self = append(self, full)
		}
		self = append(self, h.helloLocked(s))
		out.Self = self
		return out
	}

	s := c.session
	s.person.Nickname = nick
	s.person.Outfit = publicOutfit(c, msg.Outfit)
	s.person.Hair = msg.Hair
	s.person.Accessory = msg.Accessory
	s.person.Gender = PublicGender(msg.Gender)
	s.person.X = x
	s.person.Y = y
	s.person.Facing = facing
	s.person.Action = action
	if hide != nil {
		s.hide = hide
	}
	want := s.lobby
	if msg.Lobby != nil && *msg.Lobby != 0 {
		want = *msg.Lobby
	}
	if want != s.lobby {
		return h.moveToLocked(s, want, false)
	}
	if hall := h.hallAt(s.lobby); hall != nil {
		hall.upserts[s.id] = struct{}{}
	}
	return Outcome{Self: [][]byte{h.helloLocked(s)}}
}

func (h *Hub) lobbyIndexOK(n int) bool {
	return n >= 1 && n <= h.maxHalls
}

func requestedLobby(n *int) int {
	if n == nil || *n == 0 {
		return 0
	}
	return *n
}

// placeNewLocked puts a brand-new session into a hall.
// requested 0 auto-picks the lowest open hall. A full explicit request
// auto-picks as well and returns a lobby_full frame for the hall that was full.
func (h *Hub) placeNewLocked(s *session, requested int) (int, []byte, bool) {
	var full []byte
	if requested == 0 {
		if hall := h.hallAt(1); hall != nil && len(hall.members) >= h.cap {
			full = h.fullLocked(1)
		}
		n := h.lowestOpenLocked()
		if n == 0 {
			return 0, full, false
		}
		h.addToHallLocked(s, n, true)
		return n, full, true
	}
	if !h.lobbyIndexOK(requested) {
		return 0, nil, false
	}
	admit, fullHall, invalid := h.lobbyAdmissionLocked(requested)
	if !admit {
		if invalid {
			return 0, nil, false
		}
	}
	if fullHall {
		full = h.fullLocked(requested)
		n := h.lowestOpenLocked()
		if n == 0 {
			return 0, full, false
		}
		h.addToHallLocked(s, n, true)
		return n, full, true
	}
	h.addToHallLocked(s, requested, true)
	return requested, full, true
}

func (h *Hub) addToHallLocked(s *session, n int, asJoin bool) {
	hall := h.ensureHallLocked(n)
	s.lobby = n
	hall.members[s.id] = s
	h.byID[s.id] = s
	h.byUser[s.userID] = s
	hall.upserts[s.id] = struct{}{}
	if asJoin {
		h.pushEvent(hall, Event{Op: OpJoin, ID: s.id})
		h.queueGreetingLocked(s)
	}
}

func (h *Hub) moveLocked(c *connState, msg clientMsg) Outcome {
	if c.session == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	ch := c.session.wireChannel()
	if msg.X == nil || msg.Y == nil || !validPos(*msg.X, *msg.Y) {
		return h.err(ch, CodeBadMessage)
	}
	if msg.Facing != "" && msg.Facing != "left" && msg.Facing != "right" {
		return h.err(ch, CodeBadMessage)
	}
	if msg.Action != "" && !validAction(msg.Action) {
		return h.err(ch, CodeBadMessage)
	}
	s := c.session
	s.person.X = roundUnit(*msg.X)
	s.person.Y = roundUnit(*msg.Y)
	if msg.Facing != "" {
		s.person.Facing = msg.Facing
	}
	if msg.Action != "" {
		s.person.Action = msg.Action
	} else {
		s.person.Action = "walk"
	}
	if place := h.placeOf(s); place != nil {
		place.upserts[s.id] = struct{}{}
	}
	return Outcome{}
}

func (h *Hub) emoteLocked(c *connState, msg clientMsg) Outcome {
	if c.session == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	s := c.session
	ch := s.wireChannel()
	target := msg.Target
	if msg.Op == OpCompliment && target == "" {
		return h.err(ch, CodeBadMessage)
	}
	if target != "" {
		if !validSessionID(target) {
			return h.err(ch, CodeUnknownTarget)
		}
		other := h.byID[target]
		if h.companionNearLocked(s, target) == nil &&
			(other == nil || !samePlace(other, s) || (other.id == s.id && msg.Op == OpCompliment)) {
			return h.err(ch, CodeUnknownTarget)
		}
	}
	switch msg.Op {
	case OpWave:
		s.person.Action = "wave"
	case OpHeart:
		s.person.Action = "heart"
	case OpCheer:
		s.person.Action = "cheer"
	case OpPoke:
		s.person.Action = "poke"
	default:
		s.person.Action = "compliment"
	}
	if place := h.placeOf(s); place != nil {
		place.upserts[s.id] = struct{}{}
		ev := Event{Op: msg.Op, From: s.id}
		if target != "" {
			ev.Target = target
		}
		h.pushEvent(place, ev)
	}
	if bot := h.companionNearLocked(s, target); bot != nil {
		h.queueReplyLocked(s, bot, msg.Op)
	}
	return Outcome{}
}

func (h *Hub) switchLocked(c *connState, msg clientMsg) Outcome {
	if c.session == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	mode := strings.TrimSpace(msg.Mode)
	if mode == "least_full" {
		s := c.session
		target, openNew := h.leastFullTargetLocked(s.lobby)
		if target == 0 && !openNew {
			return Outcome{Self: [][]byte{h.helloLocked(s)}}
		}
		now := h.clock.Now()
		if ms, blocked := switchCooldownRemainingMs(now, s); blocked {
			return h.switchCooldownErr(ms)
		}
		if openNew {
			target = h.lowestOpenLocked()
			if target == 0 {
				return h.err(ChannelLobby, CodeInvalidLobby)
			}
		}
		if target == s.lobby {
			return Outcome{Self: [][]byte{h.helloLocked(s)}}
		}
		if _, _, invalid := h.lobbyAdmissionLocked(target); invalid {
			return h.err(ChannelLobby, CodeInvalidLobby)
		}
		return h.relocateHallLocked(s, target, now)
	}
	if mode != "" {
		return h.err(ChannelLobby, CodeBadMessage)
	}
	if msg.Lobby == nil || *msg.Lobby <= 0 {
		return h.err(ChannelLobby, CodeInvalidLobby)
	}
	return h.switchToLocked(c.session, *msg.Lobby)
}

func (h *Hub) switchToLocked(s *session, n int) Outcome {
	if n == s.lobby {
		return Outcome{Self: [][]byte{h.helloLocked(s)}}
	}
	_, full, invalid := h.lobbyAdmissionLocked(n)
	if invalid {
		return h.err(ChannelLobby, CodeInvalidLobby)
	}
	if full {
		return Outcome{Self: [][]byte{h.fullLocked(n)}}
	}
	now := h.clock.Now()
	if ms, blocked := switchCooldownRemainingMs(now, s); blocked {
		return h.switchCooldownErr(ms)
	}
	return h.relocateHallLocked(s, n, now)
}

func (h *Hub) relocateHallLocked(s *session, n int, now time.Time) Outcome {
	h.detachHallLocked(s)
	h.pruneLocked()
	h.addToHallLocked(s, n, true)
	s.lastSwitchAt = now
	h.pruneLocked()
	return Outcome{Self: [][]byte{h.helloLocked(s)}}
}

// moveToLocked relocates an existing session. strict is false on join when a
// requested hall is full: auto-pick the lowest open hall instead of staying.
func (h *Hub) moveToLocked(s *session, n int, strict bool) Outcome {
	if n == s.lobby {
		return Outcome{Self: [][]byte{h.helloLocked(s)}}
	}
	_, full, invalid := h.lobbyAdmissionLocked(n)
	if invalid {
		return h.err(ChannelLobby, CodeInvalidLobby)
	}
	if full {
		if strict {
			return Outcome{Self: [][]byte{h.fullLocked(n)}}
		}
		fullMsg := h.fullLocked(n)
		next := h.lowestOpenLocked()
		if next == 0 || next == s.lobby {
			return Outcome{Self: [][]byte{fullMsg}}
		}
		h.detachHallLocked(s)
		h.pruneLocked()
		h.addToHallLocked(s, next, true)
		h.pruneLocked()
		return Outcome{Self: [][]byte{fullMsg, h.helloLocked(s)}}
	}
	h.detachHallLocked(s)
	h.pruneLocked()
	h.addToHallLocked(s, n, true)
	h.pruneLocked()
	return Outcome{Self: [][]byte{h.helloLocked(s)}}
}

func (h *Hub) detachHallLocked(s *session) {
	hall := h.hallAt(s.lobby)
	if hall == nil {
		return
	}
	h.dropInvitesLocked(s.id)
	delete(hall.members, s.id)
	delete(hall.upserts, s.id)
	hall.left = appendCapped(hall.left, s.id)
	h.pushEvent(hall, Event{Op: OpLeave, ID: s.id})
}

func (h *Hub) hideLocked(c *connState, msg clientMsg) Outcome {
	if c.session == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	if msg.Hide == nil {
		return h.err(c.session.wireChannel(), CodeBadMessage)
	}
	hide, err := parseHide(*msg.Hide)
	if err != nil {
		return h.err(c.session.wireChannel(), CodeBadMessage)
	}
	c.session.hide = hide
	return Outcome{}
}

func (h *Hub) leaveLocked(c *connState) Outcome {
	if c.session == nil {
		return h.err(ChannelLobby, CodeNotJoined)
	}
	ch := c.session.wireChannel()
	h.removeLocked(c.session, true, false)
	return Outcome{Self: [][]byte{h.track(byeBody(ch))}, Left: true}
}

func (h *Hub) kickLocked(old *session) (Peer, []byte) {
	var peer Peer
	if old.conn != nil {
		peer = old.conn.peer
	}
	ch := ChannelLobby
	if old != nil {
		ch = old.wireChannel()
	}
	h.removeLocked(old, true, true)
	if peer == nil {
		return nil, nil
	}
	return peer, h.track(replacedBody(ch))
}

func (h *Hub) removeLocked(s *session, queueLeave, dropPeer bool) {
	if s.drop != nil {
		s.drop.Stop()
		s.drop = nil
	}
	h.dropInvitesLocked(s.id)
	if place := h.placeOf(s); place != nil {
		delete(place.members, s.id)
		delete(place.upserts, s.id)
		if queueLeave {
			place.left = appendCapped(place.left, s.id)
			h.pushEvent(place, Event{Op: OpLeave, ID: s.id})
		}
		if s.roomCode != "" && len(place.members) == 0 {
			delete(h.rooms, s.roomCode)
		}
	}
	delete(h.byID, s.id)
	if h.byUser[s.userID] == s {
		delete(h.byUser, s.userID)
	}
	if s.conn != nil {
		if dropPeer && s.conn.peer != nil {
			delete(h.byPeer, s.conn.peer)
			s.conn.peer = nil
		}
		s.conn.session = nil
	}
	if s.roomCode == "" {
		h.pruneLocked()
	}
	h.evictMateCacheLocked(s.userID)
}

func (h *Hub) lowestOpenLocked() int {
	for n := 1; n <= h.maxHalls; n++ {
		hall := h.halls[n]
		if hall == nil {
			h.halls[n] = newHall()
			return n
		}
		if len(hall.members) < h.cap {
			return n
		}
	}
	return 0
}

// leastFullTargetLocked picks a strictly less-crowded open hall, or flags
// opening a new one when the current hall is full. Zero target means stay.
func (h *Hub) leastFullTargetLocked(current int) (target int, openNew bool) {
	curCount := h.cap
	if hall := h.hallAt(current); hall != nil {
		curCount = len(hall.members)
	}
	best := 0
	bestCount := curCount
	for n := 1; n <= h.maxHalls; n++ {
		if n == current {
			continue
		}
		hall := h.halls[n]
		if hall == nil {
			continue
		}
		count := len(hall.members)
		if count >= h.cap || count >= bestCount {
			continue
		}
		if count < bestCount || (count == bestCount && (best == 0 || n < best)) {
			best = n
			bestCount = count
		}
	}
	if best != 0 {
		return best, false
	}
	if curCount >= h.cap {
		return 0, true
	}
	return 0, false
}

// lobbyAdmissionLocked reports whether n may be entered. invalid is true when
// the client skips to an unopened hall while another open hall still has space.
func (h *Hub) lobbyAdmissionLocked(n int) (admit, full, invalid bool) {
	if !h.lobbyIndexOK(n) {
		return false, false, true
	}
	hall := h.halls[n]
	if hall != nil {
		if len(hall.members) >= h.cap {
			return true, true, false
		}
		return true, false, false
	}
	if h.anyOpenHallWithSpaceLocked() {
		return false, false, true
	}
	if n == h.lowestUnusedHallNumberLocked() {
		return true, false, false
	}
	return false, false, true
}

func (h *Hub) anyOpenHallWithSpaceLocked() bool {
	for n := 1; n <= h.maxHalls; n++ {
		if hall := h.halls[n]; hall != nil && len(hall.members) < h.cap {
			return true
		}
	}
	return false
}

func (h *Hub) lowestUnusedHallNumberLocked() int {
	for n := 1; n <= h.maxHalls; n++ {
		if h.halls[n] == nil {
			return n
		}
	}
	return 0
}

func switchCooldownRemainingMs(now time.Time, s *session) (int, bool) {
	if s == nil || s.lastSwitchAt.IsZero() {
		return 0, false
	}
	rem := SwitchCooldown - now.Sub(s.lastSwitchAt)
	if rem <= 0 {
		return 0, false
	}
	ms := int((rem + time.Millisecond - 1) / time.Millisecond)
	if ms < 1 {
		ms = 1
	}
	maxMs := int(SwitchCooldown / time.Millisecond)
	if ms > maxMs {
		ms = maxMs
	}
	return ms, true
}

func (h *Hub) hallAt(n int) *hall {
	if !h.lobbyIndexOK(n) {
		return nil
	}
	return h.halls[n]
}

func (h *Hub) ensureHallLocked(n int) *hall {
	if hall := h.halls[n]; hall != nil {
		return hall
	}
	hall := newHall()
	h.halls[n] = hall
	return hall
}

func (h *Hub) openHallNumbersLocked() []int {
	if len(h.halls) == 0 {
		return nil
	}
	out := make([]int, 0, len(h.halls))
	for n := range h.halls {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

func (h *Hub) pruneLocked() {
	for n, hall := range h.halls {
		if len(hall.members) == 0 {
			hall.left = nil
			hall.events = nil
			hall.upserts = map[string]struct{}{}
			delete(h.halls, n)
		}
	}
}

func (h *Hub) countsLocked() []Count {
	nums := h.openHallNumbersLocked()
	if len(nums) == 0 {
		return []Count{}
	}
	out := make([]Count, 0, len(nums))
	for _, n := range nums {
		hall := h.halls[n]
		c := len(hall.members)
		out = append(out, Count{Lobby: n, Count: c, Cap: h.cap, Label: LobbyLabel(n, c, h.cap)})
	}
	return out
}

func (h *Hub) countsLockedFor(viewer uuid.UUID, mates map[uuid.UUID]struct{}) []Count {
	nums := h.openHallNumbersLocked()
	if len(nums) == 0 {
		return []Count{}
	}
	out := make([]Count, 0, len(nums))
	for _, n := range nums {
		hall := h.halls[n]
		c := len(hall.members)
		out = append(out, Count{
			Lobby: n, Count: c, Cap: h.cap, Label: LobbyLabel(n, c, h.cap),
			HasFriend: h.hallHasMate(hall, viewer, mates),
		})
	}
	return out
}

func (h *Hub) hallHasMate(hall *hall, viewer uuid.UUID, mates map[uuid.UUID]struct{}) bool {
	if hall == nil || len(mates) == 0 {
		return false
	}
	for _, m := range hall.members {
		if m.userID == viewer {
			continue
		}
		if _, ok := mates[m.userID]; ok {
			return true
		}
	}
	return false
}

// OpenHalls returns open Sảnh lines for viewer, including has_friend.
func (h *Hub) OpenHalls(ctx context.Context, viewer uuid.UUID) []Count {
	if h == nil || viewer == uuid.Nil {
		return []Count{}
	}
	mates := h.matesCached(ctx, viewer)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.pruneLocked()
	return h.countsLockedFor(viewer, mates)
}

func (h *Hub) matesCached(ctx context.Context, userID uuid.UUID) map[uuid.UUID]struct{} {
	if userID == uuid.Nil {
		return nil
	}
	h.mu.Lock()
	fn := h.mates
	if fn == nil {
		h.mu.Unlock()
		return nil
	}
	now := h.clock.Now()
	if e, ok := h.mateCache[userID]; ok && now.Before(e.until) {
		mates := e.mates
		h.mu.Unlock()
		return mates
	}
	h.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	mates := fn(ctx, userID)
	h.mu.Lock()
	h.storeMateCacheLocked(userID, mates)
	h.mu.Unlock()
	return mates
}

// matesForSessionLocked must run with the hub lock held.
func (h *Hub) matesForSessionLocked(userID uuid.UUID) map[uuid.UUID]struct{} {
	fn := h.mates
	if fn == nil || userID == uuid.Nil {
		return nil
	}
	now := h.clock.Now()
	if e, ok := h.mateCache[userID]; ok && now.Before(e.until) {
		return e.mates
	}
	h.mu.Unlock()
	mates := fn(context.Background(), userID)
	h.mu.Lock()
	h.storeMateCacheLocked(userID, mates)
	return mates
}

func (h *Hub) storeMateCacheLocked(userID uuid.UUID, mates map[uuid.UUID]struct{}) {
	if h.mateCache == nil {
		h.mateCache = map[uuid.UUID]mateCacheEntry{}
	}
	h.mateCache[userID] = mateCacheEntry{mates: mates, until: h.clock.Now().Add(MateCacheTTL)}
}

func (h *Hub) evictMateCacheLocked(userID uuid.UUID) {
	if h.mateCache != nil && userID != uuid.Nil {
		delete(h.mateCache, userID)
	}
}

func (h *Hub) pruneExpiredMateCacheLocked(now time.Time) {
	for id, e := range h.mateCache {
		if !now.Before(e.until) {
			delete(h.mateCache, id)
		}
	}
}

func (h *Hub) switchCooldownErr(retryAfterMs int) Outcome {
	return Outcome{Self: [][]byte{h.track(mustJSON(struct {
		V            int    `json:"v"`
		Channel      string `json:"channel"`
		Op           string `json:"op"`
		Code         string `json:"code"`
		RetryAfterMs int    `json:"retry_after_ms"`
	}{ProtocolVersion, ChannelLobby, OpError, CodeSwitchCooldown, retryAfterMs}))}}
}

func (h *Hub) fullLocked(n int) []byte {
	count := 0
	if hall := h.hallAt(n); hall != nil {
		count = len(hall.members)
	}
	label := ""
	if n >= 1 {
		label = LobbyLabel(n, count, h.cap)
	}
	return h.track(mustJSON(struct {
		V       int    `json:"v"`
		Channel string `json:"channel"`
		Op      string `json:"op"`
		Lobby   int    `json:"lobby"`
		Count   int    `json:"count"`
		Cap     int    `json:"cap"`
		Label   string `json:"label,omitempty"`
	}{ProtocolVersion, ChannelLobby, OpLobbyFull, n, count, h.cap, label}))
}

func (h *Hub) helloLocked(s *session) []byte {
	if s.lobby == companionHall {
		now := h.clock.Now()
		h.syncResidentsLocked(now)
		h.dressCompanionsLocked(now)
	}
	people := []Person{}
	if hall := h.hallAt(s.lobby); hall != nil {
		people = make([]Person, 0, len(hall.members)+len(h.residents))
		for _, m := range hall.members {
			people = append(people, m.person)
		}
		if s.lobby == companionHall {
			for _, r := range h.residents {
				people = append(people, r.person)
			}
		}
		sort.Slice(people, func(i, j int) bool { return people[i].ID < people[j].ID })
	}
	mates := h.matesForSessionLocked(s.userID)
	return h.track(mustJSON(struct {
		V         int      `json:"v"`
		Channel   string   `json:"channel"`
		Op        string   `json:"op"`
		SessionID string   `json:"session_id"`
		Lobby     int      `json:"lobby"`
		Cap       int      `json:"cap"`
		Counts    []Count  `json:"counts"`
		People    []Person `json:"people"`
		Rooms     Rooms    `json:"rooms"`
	}{ProtocolVersion, ChannelLobby, OpHello, s.id, s.lobby, h.cap, h.countsLockedFor(s.userID, mates), people, h.roomsFieldLocked()}))
}

func (h *Hub) err(channel, code string) Outcome {
	body := struct {
		V       int    `json:"v"`
		Channel string `json:"channel"`
		Op      string `json:"op"`
		Code    string `json:"code"`
		Rooms   *Rooms `json:"rooms,omitempty"`
	}{V: ProtocolVersion, Channel: channel, Op: OpError, Code: code}
	if code == CodeNotAvailable {
		info := roomInfo()
		body.Rooms = &info
	}
	return Outcome{Self: [][]byte{h.track(mustJSON(body))}}
}

func (h *Hub) roomUnavailable() Outcome {
	return h.err(ChannelRoom, CodeNotAvailable)
}

func byeBody(channel string) []byte {
	if channel == "" {
		channel = ChannelLobby
	}
	return mustJSON(struct {
		V       int    `json:"v"`
		Channel string `json:"channel"`
		Op      string `json:"op"`
	}{ProtocolVersion, channel, OpBye})
}

func replacedBody(channel string) []byte {
	if channel == "" {
		channel = ChannelLobby
	}
	return mustJSON(struct {
		V       int    `json:"v"`
		Channel string `json:"channel"`
		Op      string `json:"op"`
	}{ProtocolVersion, channel, OpReplaced})
}

func (h *Hub) track(b []byte) []byte {
	h.out.Add(1)
	h.outBytes.Add(uint64(len(b)))
	return b
}

type delivery struct {
	peer Peer
	body []byte
}

func (h *Hub) collect() []delivery {
	h.mu.Lock()
	defer h.mu.Unlock()
	// Drop events on empty halls (nobody there still needs them) and remove
	// trailing empty halls so counts in this tick match what clients should show.
	h.pruneLocked()
	h.pruneExpiredMateCacheLocked(h.clock.Now())
	h.expireCrownsLocked(h.clock.Now())
	h.expireCaroBadgesLocked(h.clock.Now())
	h.pruneInviteLimitsLocked(h.clock.Now())
	h.stepCompanionsLocked(h.clock.Now())

	type delta struct {
		upserts []Person
		left    []string
		events  []Event
		active  bool
	}
	deltas := make(map[int]delta)
	any := false
	for n, hall := range h.halls {
		if len(hall.upserts) == 0 && len(hall.left) == 0 && len(hall.events) == 0 {
			continue
		}
		any = true
		d := delta{active: true, left: append([]string(nil), hall.left...), events: append([]Event(nil), hall.events...)}
		if d.left == nil {
			d.left = []string{}
		}
		if d.events == nil {
			d.events = []Event{}
		}
		d.upserts = make([]Person, 0, len(hall.upserts))
		for id := range hall.upserts {
			if m := hall.members[id]; m != nil {
				d.upserts = append(d.upserts, m.person)
			} else if bot := h.companionByIDLocked("", id); bot != nil && n == companionHall {
				d.upserts = append(d.upserts, bot.person)
			}
		}
		sort.Slice(d.upserts, func(a, b int) bool { return d.upserts[a].ID < d.upserts[b].ID })
		hall.upserts = map[string]struct{}{}
		hall.left = nil
		hall.events = nil
		deltas[n] = d
	}
	counts := h.countsLocked()
	countsChanged := !sameCountsBase(h.lastCounts, counts)
	if countsChanged {
		h.lastCounts = append([]Count(nil), counts...)
	}

	jobs := make([]delivery, 0, len(h.byPeer))
	lobbyJobs := false
	for _, c := range h.byPeer {
		if c.peer == nil || c.session == nil || c.session.roomCode != "" {
			continue
		}
		d, ok := deltas[c.session.lobby]
		if !ok {
			d = delta{}
		}
		ev := filterEvents(d.events, c.session.id, c.session.hide)
		mates := h.matesForSessionLocked(c.userID)
		peerCounts := h.countsLockedFor(c.userID, mates)
		peerCountsChanged := countsChanged || !sameCounts(c.session.lastCounts, peerCounts)
		if !d.active && !peerCountsChanged {
			continue
		}
		if len(d.upserts) == 0 && len(d.left) == 0 && len(ev) == 0 && !peerCountsChanged {
			continue
		}
		upserts := d.upserts
		if upserts == nil {
			upserts = []Person{}
		}
		left := d.left
		if left == nil {
			left = []string{}
		}
		if ev == nil {
			ev = []Event{}
		}
		c.session.lastCounts = append([]Count(nil), peerCounts...)
		body := h.track(mustJSON(struct {
			V       int      `json:"v"`
			Channel string   `json:"channel"`
			Op      string   `json:"op"`
			Lobby   int      `json:"lobby"`
			Counts  []Count  `json:"counts"`
			Upserts []Person `json:"upserts"`
			Left    []string `json:"left"`
			Events  []Event  `json:"events"`
		}{ProtocolVersion, ChannelLobby, OpTick, c.session.lobby, peerCounts, upserts, left, ev}))
		jobs = append(jobs, delivery{peer: c.peer, body: body})
		lobbyJobs = true
	}
	if !lobbyJobs && !any && !countsChanged {
		return h.collectRoomsLocked()
	}
	return append(jobs, h.collectRoomsLocked()...)
}

func filterEvents(ev []Event, self string, hide map[string]struct{}) []Event {
	if len(hide) == 0 || len(ev) == 0 {
		if ev == nil {
			return []Event{}
		}
		return ev
	}
	out := make([]Event, 0, len(ev))
	for _, e := range ev {
		if _, hidden := hide[e.From]; hidden && aimedAt(e, self) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func aimedAt(e Event, self string) bool {
	switch e.Op {
	case OpWave, OpHeart, OpCheer, OpPoke, OpNudge:
		return e.Target == "" || e.Target == self
	case OpCompliment:
		return e.Target == self
	default:
		return false
	}
}

func sameCounts(a, b []Count) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func sameCountsBase(a, b []Count) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Lobby != b[i].Lobby || a[i].Count != b[i].Count || a[i].Cap != b[i].Cap || a[i].Label != b[i].Label {
			return false
		}
	}
	return true
}

func (h *Hub) position(msg clientMsg, s *session) (float64, float64, bool) {
	if msg.X == nil && msg.Y == nil {
		if s != nil {
			return s.person.X, s.person.Y, true
		}
		return 0.5, 0.7, true
	}
	if msg.X == nil || msg.Y == nil || !validPos(*msg.X, *msg.Y) {
		return 0, 0, false
	}
	return roundUnit(*msg.X), roundUnit(*msg.Y), true
}

func facingOr(v string, s *session, def string) (string, bool) {
	if v == "" {
		if s != nil && s.person.Facing != "" {
			return s.person.Facing, true
		}
		return def, true
	}
	if v != "left" && v != "right" {
		return "", false
	}
	return v, true
}

func actionOr(v string, s *session, def string) (string, bool) {
	if v == "" {
		if s != nil && s.person.Action != "" {
			return s.person.Action, true
		}
		return def, true
	}
	if !validAction(v) {
		return "", false
	}
	return v, true
}

func validAction(s string) bool {
	switch s {
	case "idle", "walk", "wave", "heart", "compliment":
		return true
	default:
		return false
	}
}

func validPos(x, y float64) bool {
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
		return false
	}
	return x >= 0 && x <= 1 && y >= 0 && y <= 1
}

func roundUnit(v float64) float64 {
	return math.Round(v*10000) / 10000
}

var itemIDRe = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func validItem(id string, required bool) bool {
	if id == "" {
		return !required
	}
	return itemIDRe.MatchString(id)
}

func publicOutfit(c *connState, outfit string) string {
	admin := c != nil && c.closetAdmin
	return domain.PublicOutfit(outfit, admin)
}

var sessionIDRe = regexp.MustCompile(`^[abcdefghjkmnpqrstuvwxyz23456789]{12}$`)

func validSessionID(id string) bool {
	return sessionIDRe.MatchString(id)
}

func parseHide(ids []string) (map[string]struct{}, error) {
	if len(ids) > MaxHide {
		return nil, errTrailing
	}
	out := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !validSessionID(id) {
			return nil, errTrailing
		}
		out[id] = struct{}{}
	}
	return out, nil
}

const sessionAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func (h *Hub) newIDLocked() (string, error) {
	for i := 0; i < 5; i++ {
		id, err := randomID()
		if err != nil {
			return "", err
		}
		if _, ok := h.byID[id]; !ok && h.companionByIDLocked("", id) == nil {
			return id, nil
		}
	}
	return "", errTrailing
}

func randomID() (string, error) {
	raw := make([]byte, SessionIDLen)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	out := make([]byte, SessionIDLen)
	for i, b := range raw {
		out[i] = sessionAlphabet[int(b)%len(sessionAlphabet)]
	}
	return string(out), nil
}

func newHall() *hall {
	return &hall{members: map[string]*session{}, upserts: map[string]struct{}{}}
}

func (h *Hub) pushEvent(hall *hall, e Event) {
	if hall == nil {
		return
	}
	hall.events = append(hall.events, e)
	if len(hall.events) > 128 {
		hall.events = append([]Event(nil), hall.events[len(hall.events)-128:]...)
	}
}

func appendCapped(dst []string, id string) []string {
	dst = append(dst, id)
	if len(dst) > 128 {
		dst = append([]string(nil), dst[len(dst)-128:]...)
	}
	return dst
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"v":1,"channel":"lobby","op":"error","code":"bad_message"}`)
	}
	return b
}

// sessionLobby reports the hall number for tests in this package.
func (h *Hub) sessionLobby(peer Peer) (int, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.byPeer[peer]
	if c == nil || c.session == nil {
		return 0, false
	}
	return c.session.lobby, true
}
