package lobby

import (
	"context"
	"log/slog"
	"math"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

// AI companions are server-side Bé Da. Lobby residents live in Hall 1 and are
// never stored in hall.members, so capacity, counts, has_friend, stats, and
// hall pruning only ever see real people. A room buddy hangs off its live room
// the same way. Everything advances from Flush on the hub clock, so there is
// no extra goroutine and no model call.

const (
	companionGreetAfter    = 1200 * time.Millisecond
	companionGreetCooldown = 10 * time.Minute
	companionPoseHold      = 2400 * time.Millisecond
	companionStrollHop     = 700 * time.Millisecond
	companionChatEvery     = time.Minute
	companionChatAnswer    = 1500 * time.Millisecond
	buddyAnswerKeep        = time.Minute

	companionHall = 1
	buddyX        = 0.7
	buddyY        = 0.73
)

// CompanionGift is the answer to one daily gift claim.
type CompanionGift struct {
	// Granted is true only for the claim that paid today's xu.
	Granted bool
	Coins   int64
	Balance int64
	// Day is the Asia/Ho_Chi_Minh date, "2006-01-02".
	Day string
}

// CompanionGiftGate pays the daily companion gift. It must be idempotent per
// account and Vietnam day, must not log the account id, and is called without
// the hub lock.
type CompanionGiftGate interface {
	ClaimCompanionGift(userID uuid.UUID, now time.Time) (CompanionGift, error)
}

// CompanionFriendship is the answer to one friendship greeting.
type CompanionFriendship struct {
	// Counted is true only for the first greeting of that persona today.
	Counted        bool
	PointsAdded    int
	Points         int
	Level          int
	LeveledUp      bool
	MilestoneCoins int64
	Balance        int64
	// Day is the Asia/Ho_Chi_Minh date, "2006-01-02".
	Day string
}

// CompanionFriendGate counts a greeting toward friendship. It must be
// idempotent per account, persona, and Vietnam day, must not log the account
// id, and is called without the hub lock.
type CompanionFriendGate interface {
	GreetCompanion(userID uuid.UUID, persona string, now time.Time) (CompanionFriendship, error)
}

type friendGreet struct {
	userID  uuid.UUID
	persona string
}

// RoomBuddyLookup returns the persona id of a room's AI buddy, or "" when the
// room has none. It is called without the hub lock.
type RoomBuddyLookup func(ctx context.Context, code string) (string, error)

type companion struct {
	persona  domain.AICompanion
	person   Person
	spot     int
	step     int
	hops     []point
	hopAt    time.Time
	strollAt time.Time
	idleAt   time.Time
}

type companionActionKind int

const (
	actGreet companionActionKind = iota
	actReply
	actChatReply
)

type companionAction struct {
	due  time.Time
	kind companionActionKind
	// room is "" for the lobby.
	room string
	// to is the session being greeted or answered, or the other resident.
	to    string
	botID string
	op    string
}

type buddyAnswer struct {
	gen     uint64
	persona string
	at      time.Time
}

type point struct{ x, y float64 }

// companionSpots is a ring of walkable points around the fountain plaza.
// Neighbours are close enough that a straight stroll stays off the basin.
var companionSpots = [...]point{
	{0.620, 0.505}, {0.596, 0.580}, {0.540, 0.620}, {0.460, 0.620}, {0.404, 0.580},
	{0.385, 0.505}, {0.404, 0.425}, {0.470, 0.385}, {0.540, 0.385}, {0.596, 0.425},
}

// residentsWanted is how many residents Hall 1 keeps beside `real` people.
// They are gone well before the hall is full, and never take a real seat.
func residentsWanted(real, cap int) int {
	n := 0
	switch {
	case real <= 2:
		n = 4
	case real <= 4:
		n = 3
	case real == 5:
		n = 2
	case real == 6:
		n = 1
	}
	if free := cap - 1 - real; n > free {
		n = free
	}
	if n < 0 {
		return 0
	}
	return n
}

// SetCompanionGifts enables the daily xu gift. Nil keeps replies without xu.
func (h *Hub) SetCompanionGifts(g CompanionGiftGate) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.gifts = g
	h.mu.Unlock()
}

// SetCompanionFriends lets a greeting to a companion grow friendship.
func (h *Hub) SetCompanionFriends(g CompanionFriendGate) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.friends = g
	h.mu.Unlock()
}

// SetRoomBuddyLookup shows a room's AI buddy in its live presence.
func (h *Hub) SetRoomBuddyLookup(fn RoomBuddyLookup) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.buddyLookup = fn
	h.mu.Unlock()
}

// RefreshRoomBuddy rereads a room's AI buddy after its membership changed and
// queues the join or leave for the next tick.
func (h *Hub) RefreshRoomBuddy(code string) {
	if h == nil {
		return
	}
	code, ok := NormalizeRoomCode(code)
	if !ok {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if gen, persona, ok := h.lookupBuddyUnlocking(code); ok {
		h.applyBuddyLocked(code, gen, persona)
	}
}

// lookupBuddyUnlocking releases the hub lock around the lookup. The generation
// is taken first, so an older answer can never replace a newer one.
func (h *Hub) lookupBuddyUnlocking(code string) (uint64, string, bool) {
	fn := h.buddyLookup
	if fn == nil {
		return 0, "", false
	}
	h.buddyGen++
	gen := h.buddyGen
	h.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	persona, err := fn(ctx, code)
	h.mu.Lock()
	if err != nil {
		return 0, "", false
	}
	return gen, persona, true
}

// applyBuddyLocked records the newest answer for a room and shows it.
func (h *Hub) applyBuddyLocked(code string, gen uint64, persona string) {
	if prev, ok := h.buddyAnswers[code]; ok && prev.gen > gen {
		return
	}
	h.buddyAnswers[code] = buddyAnswer{gen: gen, persona: persona, at: h.clock.Now()}
	h.reconcileBuddyLocked(code)
}

// reconcileBuddyLocked makes a live room show the recorded buddy.
func (h *Hub) reconcileBuddyLocked(code string) {
	room := h.rooms[code]
	answer, known := h.buddyAnswers[code]
	if room == nil || !known {
		return
	}
	persona := answer.persona
	if room.buddy != nil && room.buddy.persona.ID == persona {
		return
	}
	now := h.clock.Now()
	if room.buddy != nil {
		h.retireLocked(room, room.buddy.person.ID)
		room.buddy = nil
	}
	def, ok := domain.AICompanionByID(persona)
	if !ok {
		return
	}
	bot := h.newCompanionLocked(def, point{buddyX, buddyY}, now)
	if bot == nil {
		return
	}
	bot.person.Facing = "left"
	room.buddy = bot
	room.upserts[bot.person.ID] = struct{}{}
	h.pushEvent(room, Event{Op: OpJoin, ID: bot.person.ID})
}

func (h *Hub) newCompanionLocked(def domain.AICompanion, at point, now time.Time) *companion {
	id, err := h.newIDLocked()
	if err != nil {
		return nil
	}
	look := def.LookAt(now)
	return &companion{
		persona: def,
		step:    1,
		person: Person{
			ID: id, Nickname: def.Name, Outfit: look.Outfit, Hair: look.Hair, Accessory: look.Accessory,
			X: at.x, Y: at.y, Facing: "right", Action: "idle",
			IsBot: true, Kind: domain.RoomMemberAI, Persona: def.ID,
		},
	}
}

func (h *Hub) retireLocked(place *hall, id string) {
	if place == nil {
		return
	}
	delete(place.upserts, id)
	place.left = appendCapped(place.left, id)
	h.pushEvent(place, Event{Op: OpLeave, ID: id})
}

// syncResidentsLocked adds or removes lobby residents for the current number
// of real people in Hall 1. Personas join in order and leave from the end.
func (h *Hub) syncResidentsLocked(now time.Time) {
	if !h.companions {
		return
	}
	place := h.halls[companionHall]
	real := 0
	if place != nil {
		real = len(place.members)
	}
	want := residentsWanted(real, h.cap)
	for len(h.residents) > want {
		last := h.residents[len(h.residents)-1]
		h.residents = h.residents[:len(h.residents)-1]
		h.retireLocked(place, last.person.ID)
	}
	defs := domain.AICompanions()
	for len(h.residents) < want && len(h.residents) < len(defs) {
		def := defs[len(h.residents)]
		voice := companionVoices[def.ID]
		at := h.freeSpotLocked(voice.spot, nil)
		bot := h.newCompanionLocked(def, companionSpots[at], now)
		if bot == nil {
			return
		}
		bot.spot = at
		bot.strollAt = now.Add(voice.strollEvery)
		h.residents = append(h.residents, bot)
		if place != nil {
			place.upserts[bot.person.ID] = struct{}{}
			h.pushEvent(place, Event{Op: OpJoin, ID: bot.person.ID})
		}
	}
}

func (h *Hub) spotTakenLocked(at int, self *companion) bool {
	for _, r := range h.residents {
		if r != self && r.spot == at {
			return true
		}
	}
	return false
}

func (h *Hub) freeSpotLocked(from int, self *companion) int {
	for i := 0; i < len(companionSpots); i++ {
		at := (from + i) % len(companionSpots)
		if !h.spotTakenLocked(at, self) {
			return at
		}
	}
	return from % len(companionSpots)
}

func (h *Hub) companionPlaceLocked(room string) *hall {
	if room == "" {
		return h.halls[companionHall]
	}
	return h.rooms[room]
}

func (h *Hub) companionByIDLocked(room, id string) *companion {
	if room != "" {
		if place := h.rooms[room]; place != nil && place.buddy != nil && place.buddy.person.ID == id {
			return place.buddy
		}
		return nil
	}
	for _, r := range h.residents {
		if r.person.ID == id {
			return r
		}
	}
	return nil
}

// companionNearLocked is the companion with this id that s can see.
func (h *Hub) companionNearLocked(s *session, id string) *companion {
	if s == nil || (s.roomCode == "" && s.lobby != companionHall) {
		return nil
	}
	return h.companionByIDLocked(s.roomCode, id)
}

// eachCompanionLocked visits every companion with the place that shows it.
// place is nil while Hall 1 has no real people.
func (h *Hub) eachCompanionLocked(fn func(place *hall, c *companion)) {
	for _, r := range h.residents {
		fn(h.halls[companionHall], r)
	}
	for _, room := range h.rooms {
		if room.buddy != nil {
			fn(room, room.buddy)
		}
	}
}

func (h *Hub) dressCompanionsLocked(now time.Time) {
	h.eachCompanionLocked(func(place *hall, c *companion) {
		look := c.persona.LookAt(now)
		if c.person.Outfit == look.Outfit && c.person.Hair == look.Hair && c.person.Accessory == look.Accessory {
			return
		}
		c.person.Outfit, c.person.Hair, c.person.Accessory = look.Outfit, look.Hair, look.Accessory
		if place != nil {
			place.upserts[c.person.ID] = struct{}{}
		}
	})
}

// stepCompanionsLocked runs everything that is due. Flush calls it before it
// builds the ticks.
func (h *Hub) stepCompanionsLocked(now time.Time) {
	h.syncResidentsLocked(now)
	h.dressCompanionsLocked(now)
	h.runCompanionActionsLocked(now)
	h.restCompanionsLocked(now)
	if place := h.halls[companionHall]; place != nil && len(place.members) > 0 {
		h.strollResidentsLocked(place, now)
		h.chatResidentsLocked(place, now)
	} else {
		h.nextChat = time.Time{}
	}
	for id, at := range h.greeted {
		if now.Sub(at) >= companionGreetCooldown {
			delete(h.greeted, id)
		}
	}
	for code, answer := range h.buddyAnswers {
		if h.rooms[code] == nil && now.Sub(answer.at) >= buddyAnswerKeep {
			delete(h.buddyAnswers, code)
		}
	}
}

func (h *Hub) runCompanionActionsLocked(now time.Time) {
	var due []companionAction
	keep := h.actions[:0]
	for _, a := range h.actions {
		if a.due.After(now) {
			keep = append(keep, a)
			continue
		}
		due = append(due, a)
	}
	h.actions = keep
	for _, a := range due {
		h.runCompanionActionLocked(a, now)
	}
}

func (h *Hub) runCompanionActionLocked(a companionAction, now time.Time) {
	place := h.companionPlaceLocked(a.room)
	if place == nil {
		return
	}
	switch a.kind {
	case actGreet:
		s := h.byID[a.to]
		if s == nil || s.roomCode != "" || s.lobby != companionHall {
			return
		}
		bot := h.nearestResidentLocked(s.person.X, s.person.Y, nil, s.hide)
		if bot == nil {
			return
		}
		h.greeted[s.userID] = now
		line := h.nextLineLocked(companionVoices[bot.persona.ID].greetings)
		h.gestureByCompanionLocked(place, bot, OpWave, s.id, s.person.X, line, now)
	case actReply:
		bot := h.companionByIDLocked(a.room, a.botID)
		s := h.byID[a.to]
		if bot == nil || s == nil || s.roomCode != a.room || (a.room == "" && s.lobby != companionHall) {
			return
		}
		line := h.nextLineLocked(companionVoices[bot.persona.ID].replies[a.op])
		h.gestureByCompanionLocked(place, bot, companionReplyOp(a.op), s.id, s.person.X, line, now)
	case actChatReply:
		bot := h.companionByIDLocked("", a.botID)
		other := h.companionByIDLocked("", a.to)
		if bot == nil || other == nil {
			return
		}
		h.gestureByCompanionLocked(place, bot, a.op, other.person.ID, other.person.X, "", now)
	}
}

func (h *Hub) gestureByCompanionLocked(place *hall, bot *companion, op, target string, targetX float64, line string, now time.Time) {
	bot.hops = nil
	bot.person.Action = op
	if targetX < bot.person.X {
		bot.person.Facing = "left"
	} else {
		bot.person.Facing = "right"
	}
	bot.idleAt = now.Add(companionPoseHold)
	place.upserts[bot.person.ID] = struct{}{}
	h.pushEvent(place, Event{Op: op, From: bot.person.ID, Target: target, Message: line})
}

func (h *Hub) nextLineLocked(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	line := lines[h.lineTurn%len(lines)]
	h.lineTurn++
	return line
}

func (h *Hub) nearestResidentLocked(x, y float64, skip *companion, hidden map[string]struct{}) *companion {
	var best *companion
	bestDist := math.Inf(1)
	for _, r := range h.residents {
		if _, no := hidden[r.person.ID]; no || r == skip {
			continue
		}
		if d := math.Hypot(r.person.X-x, r.person.Y-y); d < bestDist {
			best, bestDist = r, d
		}
	}
	return best
}

func (h *Hub) restCompanionsLocked(now time.Time) {
	h.eachCompanionLocked(func(place *hall, c *companion) {
		if c.idleAt.IsZero() || len(c.hops) > 0 || now.Before(c.idleAt) {
			return
		}
		c.idleAt = time.Time{}
		c.person.Action = "idle"
		if place != nil {
			place.upserts[c.person.ID] = struct{}{}
		}
	})
}

func (h *Hub) companionBusyLocked(c *companion) bool {
	if !c.idleAt.IsZero() {
		return true
	}
	for _, a := range h.actions {
		if a.botID == c.person.ID {
			return true
		}
	}
	return false
}

// strollResidentsLocked walks a resident to a free neighbouring spot in two
// short hops, so clients glide instead of snapping.
func (h *Hub) strollResidentsLocked(place *hall, now time.Time) {
	n := len(companionSpots)
	for _, r := range h.residents {
		if len(r.hops) == 0 {
			if now.Before(r.strollAt) || h.companionBusyLocked(r) {
				continue
			}
			r.strollAt = now.Add(companionVoices[r.persona.ID].strollEvery)
			next := (r.spot + r.step + n) % n
			if h.spotTakenLocked(next, r) {
				r.step = -r.step
				next = (r.spot + r.step + n) % n
				if h.spotTakenLocked(next, r) {
					continue
				}
			}
			dest := companionSpots[next]
			r.spot = next
			r.hops = []point{{roundUnit((r.person.X + dest.x) / 2), roundUnit((r.person.Y + dest.y) / 2)}, dest}
			r.hopAt = now
		}
		if now.Before(r.hopAt) {
			continue
		}
		to := r.hops[0]
		r.hops = r.hops[1:]
		if to.x < r.person.X {
			r.person.Facing = "left"
		} else {
			r.person.Facing = "right"
		}
		r.person.X, r.person.Y = to.x, to.y
		r.person.Action = "walk"
		r.hopAt = now.Add(companionStrollHop)
		if len(r.hops) == 0 {
			r.idleAt = r.hopAt
		}
		place.upserts[r.person.ID] = struct{}{}
	}
}

// chatResidentsLocked has one resident wave or send a heart to its neighbour,
// who answers a moment later.
func (h *Hub) chatResidentsLocked(place *hall, now time.Time) {
	if !h.companions {
		return
	}
	if h.nextChat.IsZero() {
		h.nextChat = now.Add(companionChatEvery)
		return
	}
	if now.Before(h.nextChat) || len(h.residents) < 2 {
		return
	}
	h.nextChat = now.Add(companionChatEvery)
	a := h.residents[h.chatTurn%len(h.residents)]
	op := OpWave
	if h.chatTurn%2 == 1 {
		op = OpHeart
	}
	h.chatTurn++
	b := h.nearestResidentLocked(a.person.X, a.person.Y, a, nil)
	if b == nil || h.companionBusyLocked(a) || h.companionBusyLocked(b) {
		return
	}
	h.gestureByCompanionLocked(place, a, op, b.person.ID, b.person.X, "", now)
	h.actions = append(h.actions, companionAction{
		due: now.Add(companionChatAnswer), kind: actChatReply, to: a.person.ID, botID: b.person.ID, op: op,
	})
}

func (h *Hub) queueGreetingLocked(s *session) {
	if !h.companions || s == nil || s.roomCode != "" || s.lobby != companionHall {
		return
	}
	now := h.clock.Now()
	if at, ok := h.greeted[s.userID]; ok && now.Sub(at) < companionGreetCooldown {
		return
	}
	h.actions = append(h.actions, companionAction{due: now.Add(companionGreetAfter), kind: actGreet, to: s.id})
}

// queueReplyLocked schedules one answer. A second gesture at the same
// companion before it answers does not queue another.
func (h *Hub) queueReplyLocked(s *session, bot *companion, op string) {
	for _, a := range h.actions {
		if a.kind == actReply && a.to == s.id && a.botID == bot.person.ID {
			return
		}
	}
	h.actions = append(h.actions, companionAction{
		due:  h.clock.Now().Add(companionVoices[bot.persona.ID].replyAfter),
		kind: actReply, room: s.roomCode, to: s.id, botID: bot.person.ID, op: op,
	})
}

// lobbyGestureLocked is a lobby emote. A gesture that reaches a resident also
// claims today's gift, which unlocks the hub around the gate.
func (h *Hub) lobbyGestureLocked(c *connState, msg clientMsg) Outcome {
	out := h.emoteLocked(c, msg)
	if len(out.Self) > 0 || c.session == nil {
		return out
	}
	if bot := h.companionNearLocked(c.session, msg.Target); bot != nil {
		from, persona := bot.person.ID, bot.persona
		h.claimGiftUnlocking(c.userID, bot, &out)
		h.greetFriendUnlocking(c.userID, from, persona, &out)
	}
	return out
}

// greetFriendUnlocking asks the gate once per account and persona per Vietnam
// day. A failed call is forgotten so the next gesture tries again.
func (h *Hub) greetFriendUnlocking(userID uuid.UUID, from string, persona domain.AICompanion, out *Outcome) {
	gate := h.friends
	if gate == nil {
		return
	}
	now := h.clock.Now()
	day := streaktime.DateOf(now).Format("2006-01-02")
	if h.friendDay != day {
		h.friendDay = day
		h.friendSeen = map[friendGreet]struct{}{}
	}
	key := friendGreet{userID: userID, persona: persona.ID}
	if _, seen := h.friendSeen[key]; seen {
		return
	}
	h.friendSeen[key] = struct{}{}

	h.mu.Unlock()
	got, err := gate.GreetCompanion(userID, persona.ID, now)
	h.mu.Lock()

	if err != nil {
		if h.friendDay == day {
			delete(h.friendSeen, key)
		}
		slog.Warn("lobby: companion friendship unavailable")
		return
	}
	if !got.Counted || (got.PointsAdded == 0 && !got.LeveledUp) {
		return
	}
	out.Self = append(out.Self, h.track(mustJSON(struct {
		V              int    `json:"v"`
		Channel        string `json:"channel"`
		Op             string `json:"op"`
		From           string `json:"from"`
		Name           string `json:"name"`
		Persona        string `json:"persona"`
		PointsAdded    int    `json:"points_added"`
		Points         int    `json:"points"`
		Level          int    `json:"level"`
		LeveledUp      bool   `json:"leveled_up"`
		MilestoneCoins int64  `json:"milestone_coins_awarded"`
		Balance        int64  `json:"balance"`
		Day            string `json:"vn_date"`
	}{ProtocolVersion, ChannelLobby, OpAIFriendship, from, persona.Name, persona.ID,
		got.PointsAdded, got.Points, got.Level, got.LeveledUp, got.MilestoneCoins, got.Balance, got.Day})))
}

// claimGiftUnlocking asks the gate once per account per Vietnam day. A failed
// claim is forgotten so the next gesture tries again.
func (h *Hub) claimGiftUnlocking(userID uuid.UUID, bot *companion, out *Outcome) {
	gate := h.gifts
	if gate == nil {
		return
	}
	now := h.clock.Now()
	day := streaktime.DateOf(now).Format("2006-01-02")
	if h.giftDay != day {
		h.giftDay = day
		h.giftSeen = map[uuid.UUID]struct{}{}
	}
	if _, seen := h.giftSeen[userID]; seen {
		return
	}
	h.giftSeen[userID] = struct{}{}
	from, name, persona := bot.person.ID, bot.persona.Name, bot.persona.ID

	h.mu.Unlock()
	gift, err := gate.ClaimCompanionGift(userID, now)
	h.mu.Lock()

	if err != nil {
		if h.giftDay == day {
			delete(h.giftSeen, userID)
		}
		slog.Warn("lobby: companion gift unavailable")
		return
	}
	if !gift.Granted {
		return
	}
	out.Self = append(out.Self, h.track(mustJSON(struct {
		V       int    `json:"v"`
		Channel string `json:"channel"`
		Op      string `json:"op"`
		Coins   int64  `json:"coins"`
		Balance int64  `json:"balance"`
		From    string `json:"from"`
		Name    string `json:"name"`
		Persona string `json:"persona"`
		Day     string `json:"vn_date"`
		Message string `json:"message"`
	}{ProtocolVersion, ChannelLobby, OpAIGift, gift.Coins, gift.Balance, from, name, persona, gift.Day, companionVoices[persona].gift})))
}
