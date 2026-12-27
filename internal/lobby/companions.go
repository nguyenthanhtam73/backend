package lobby

import (
	"context"
	"log/slog"
	"math"
	"math/rand/v2"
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
	companionChatAnswer    = 1500 * time.Millisecond
	buddyAnswerKeep        = time.Minute

	companionHall = 1
	buddyX        = 0.7
	buddyY        = 0.73

	// Roaming. A hop is one position update. Speeds are in world units per
	// second, a leisurely stroll; each persona has its own in companionVoices.
	// At the default speed a full hop lasts two flushes.
	companionDefaultSpeed = 0.028
	companionMaxHop       = 0.014
	// companionLateHop is how late a hop can run and still keep its rhythm.
	// A hop normally runs within one flush of its time. Later than this, such
	// as after a pose, the walk restarts from now instead of catching up.
	companionLateHop = FlushEvery + 50*time.Millisecond

	companionPauseMin = 4 * time.Second
	companionPauseMax = 18 * time.Second
	// companionStagger separates the first departures of the residents, and
	// companionStaggerJitter keeps them from being regular. Together they let
	// the sixth resident still first set off within companionPauseMax.
	companionStagger       = 2400 * time.Millisecond
	companionStaggerJitter = 1400 * time.Millisecond
	companionLookMin       = 2 * time.Second
	companionLookMax       = 5 * time.Second
	companionLookChance    = 0.6

	// companionSpacing is how far apart, in world units, residents spawn and
	// how far a chosen destination is from where the others are and are going.
	companionSpacing = 0.2
	// The first companionPlazaSlots residents spawn within companionPlazaRadius
	// of the fountain, so a phone screen opens with someone on it, and at least
	// companionArrivalClear from where people arrive.
	companionPlazaSlots   = 2
	companionPlazaRadius  = 0.24
	companionArrivalClear = 0.1
	// The others spawn beyond companionSpawnRing, and companionSpawnAxis keeps
	// them clearly inside one quarter of the park.
	companionSpawnRing = 0.25
	companionSpawnAxis = 0.1

	// A trip is a short, medium, or long stroll by straight-line distance.
	// Anything under companionTripMin is too small to look like a walk.
	companionTripMin    = 0.08
	companionTripShort  = 0.22
	companionTripMedium = 0.45

	companionMeetRange    = 0.08
	companionMeetChance   = 0.3
	companionMeetCooldown = 45 * time.Second
	companionPairCooldown = 2 * time.Minute
)

// companionArrival is where the frontend puts a person entering the park.
var companionArrival = point{0.50, 0.62}

// companionTripChances is how often a trip is short, medium, or long.
var companionTripChances = [...]float64{0.4, 0.4, 0.2}

func companionWalkSpeed(persona string) float64 {
	if v := companionVoices[persona].walkSpeed; v > 0 {
		return v
	}
	return companionDefaultSpeed
}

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
	persona domain.AICompanion
	person  Person
	// at is the last path node reached and goal the node being walked to.
	// They are equal while resting. A room buddy does not roam.
	at, goal int
	hops     []point
	hopAt    time.Time
	departAt time.Time
	lookAt   time.Time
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

// residentsWanted is how many residents Hall 1 keeps beside `real` people.
// They are gone well before the hall is full, and never take a real seat.
func residentsWanted(real, cap int) int {
	n := 0
	switch {
	case real <= 3:
		n = 6
	case real <= 5:
		n = 5
	case real <= 7:
		n = 4
	case real <= 9:
		n = 3
	case real <= 11:
		n = 2
	case real <= 13:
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
		person: Person{
			ID: id, Nickname: def.Name, Outfit: look.Outfit, Hair: look.Hair, Accessory: look.Accessory,
			X: at.x, Y: at.y, Facing: "right", Action: "idle",
			Gender: def.Gender, IsBot: true, Kind: domain.RoomMemberAI, Persona: def.ID,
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
// of real people in Hall 1. Personas join in order and leave from the end. The
// order alternates female and male.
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
		slot := len(h.residents)
		at := h.spawnNodeLocked(slot)
		bot := h.newCompanionLocked(defs[slot], parkGraph.nodes[at], now)
		if bot == nil {
			return
		}
		bot.at, bot.goal = at, at
		h.restResidentLocked(bot, now, now.Add(h.firstDepartureLocked(slot)))
		h.residents = append(h.residents, bot)
		if place != nil {
			place.upserts[bot.person.ID] = struct{}{}
			h.pushEvent(place, Event{Op: OpJoin, ID: bot.person.ID})
		}
	}
}

// takenLocked is where every resident but self stands and is heading.
func (h *Hub) takenLocked(self *companion) []point {
	var out []point
	for _, r := range h.residents {
		if r != self {
			out = append(out, point{r.person.X, r.person.Y}, parkGraph.nodes[r.goal])
		}
	}
	return out
}

// clearance is the distance from p to the nearest of taken.
func clearance(p point, taken []point) float64 {
	best := math.Inf(1)
	for _, t := range taken {
		best = min(best, distance(p, t))
	}
	return best
}

// parkQuarter numbers the four quarters of the park: north-west, south-east,
// north-east, south-west, so the first two residents start diagonally apart.
func parkQuarter(p point) int {
	switch west, north := p.x < 0.5, p.y < 0.5; {
	case west && north:
		return 0
	case !west && !north:
		return 1
	case north:
		return 2
	default:
		return 3
	}
}

// spawnNodeLocked picks the start node of the resident in slot. The first
// companionPlazaSlots start around the fountain and the rest out in the park.
func (h *Hub) spawnNodeLocked(slot int) int {
	taken := h.takenLocked(nil)
	if slot < companionPlazaSlots {
		return h.plazaSpawnLocked(taken)
	}
	return h.parkSpawnLocked(slot-companionPlazaSlots, taken)
}

// plazaSpawnLocked picks a node near the fountain and clear of the arrival
// spot. When others crowd all of them, it takes the one with the most room.
func (h *Hub) plazaSpawnLocked(taken []point) int {
	fountain := point{FountainX, FountainY}
	var pool []int
	roomiest, room := 0, -1.0
	for n, p := range parkGraph.nodes {
		if distance(p, fountain) > companionPlazaRadius || distance(p, companionArrival) < companionArrivalClear {
			continue
		}
		space := clearance(p, taken)
		if space > room {
			roomiest, room = n, space
		}
		if space >= companionSpacing {
			pool = append(pool, n)
		}
	}
	if len(pool) == 0 {
		return roomiest
	}
	return pool[h.rng.IntN(len(pool))]
}

// parkSpawnLocked picks a node away from the fountain, in a quarter of the park
// no other resident out there is in or heading to, preferring quarter first.
func (h *Hub) parkSpawnLocked(first int, taken []point) int {
	fountain := point{FountainX, FountainY}
	used := map[int]bool{}
	for _, p := range taken {
		if distance(p, fountain) >= companionSpawnRing {
			used[parkQuarter(p)] = true
		}
	}
	for i := range 4 {
		quarter := (first + i) % 4
		if used[quarter] {
			continue
		}
		var pool []int
		for n, p := range parkGraph.nodes {
			if parkQuarter(p) == quarter && distance(p, fountain) >= companionSpawnRing &&
				math.Abs(p.x-0.5) >= companionSpawnAxis && math.Abs(p.y-0.5) >= companionSpawnAxis &&
				clearance(p, taken) >= companionSpacing {
				pool = append(pool, n)
			}
		}
		if len(pool) > 0 {
			return pool[h.rng.IntN(len(pool))]
		}
	}
	return chooseDestination(h.rng, parkGraph, 0, taken)
}

// chooseDestination picks where a resident at node from goes next. Nodes
// within companionSpacing of taken are out. Among the rest it first picks how
// long the trip is, so short and medium strolls mix with walks across the
// park, then any node at that range. With no free node it takes the one with
// the most room.
func chooseDestination(rng *rand.Rand, g *walkGraph, from int, taken []point) int {
	roomiest, room := from, -1.0
	var free []int
	var trips [len(companionTripChances)][]int
	for n, p := range g.nodes {
		if n == from {
			continue
		}
		space := clearance(p, taken)
		if space > room {
			roomiest, room = n, space
		}
		if space < companionSpacing {
			continue
		}
		free = append(free, n)
		switch d := distance(p, g.nodes[from]); {
		case d < companionTripMin:
		case d < companionTripShort:
			trips[0] = append(trips[0], n)
		case d < companionTripMedium:
			trips[1] = append(trips[1], n)
		default:
			trips[2] = append(trips[2], n)
		}
	}
	if len(free) == 0 {
		return roomiest
	}
	total := 0.0
	for i, nodes := range trips {
		if len(nodes) > 0 {
			total += companionTripChances[i]
		}
	}
	pick := rng.Float64() * total
	for i, nodes := range trips {
		if len(nodes) == 0 {
			continue
		}
		if pick -= companionTripChances[i]; pick < 0 {
			return nodes[rng.IntN(len(nodes))]
		}
	}
	return free[rng.IntN(len(free))]
}

func (h *Hub) randomBetweenLocked(lo, hi time.Duration) time.Duration {
	return lo + time.Duration(h.rng.Int64N(int64(hi-lo)+1))
}

// firstDepartureLocked is how long a resting resident waits before it first
// sets off. Each slot has its own window, so they never leave together.
func (h *Hub) firstDepartureLocked(slot int) time.Duration {
	from := companionPauseMin + time.Duration(slot)*companionStagger
	return h.randomBetweenLocked(from, from+companionStaggerJitter)
}

// restResidentLocked has a resident stay where it is until departAt.
func (h *Hub) restResidentLocked(c *companion, now, departAt time.Time) {
	c.departAt = departAt
	c.lookAt = now.Add(h.randomBetweenLocked(companionLookMin, companionLookMax))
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
		if !h.parkAwake {
			h.wakeResidentsLocked(now)
		}
		// Greetings come first, so one never lands on top of a step.
		h.meetResidentsLocked(place, now)
		h.roamResidentsLocked(place, now)
	} else {
		h.parkAwake = false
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
		if c.idleAt.IsZero() || now.Before(c.idleAt) {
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

// wakeResidentsLocked spreads out the departures again when people arrive in
// an empty hall. Without it every rest would be over at once.
func (h *Hub) wakeResidentsLocked(now time.Time) {
	h.parkAwake = true
	for slot, r := range h.residents {
		if len(r.hops) == 0 {
			h.restResidentLocked(r, now, now.Add(h.firstDepartureLocked(slot)))
		}
	}
}

// roamResidentsLocked walks residents along the park paths, one hop at a time,
// and has resting ones look around. A resident that is posing or about to
// answer stands still and walks on afterwards.
func (h *Hub) roamResidentsLocked(place *hall, now time.Time) {
	for _, r := range h.residents {
		switch {
		case h.companionBusyLocked(r):
			if r.person.Action == "walk" && r.idleAt.IsZero() {
				r.person.Action = "idle"
				place.upserts[r.person.ID] = struct{}{}
			}
		case len(r.hops) > 0:
			if !now.Before(r.hopAt) {
				h.hopResidentLocked(place, r, now)
			}
		case !now.Before(r.departAt):
			r.goal = chooseDestination(h.rng, parkGraph, r.at, h.takenLocked(r))
			r.hops = parkGraph.hopsAlong(parkGraph.shortestPath(r.at, r.goal), companionMaxHop)
			r.hopAt = now
			h.hopResidentLocked(place, r, now)
		case !now.Before(r.lookAt):
			r.lookAt = now.Add(h.randomBetweenLocked(companionLookMin, companionLookMax))
			if h.rng.Float64() < companionLookChance {
				if r.person.Facing == "left" {
					r.person.Facing = "right"
				} else {
					r.person.Facing = "left"
				}
				place.upserts[r.person.ID] = struct{}{}
			}
		}
	}
}

// hopResidentLocked moves a resident one step. The last step starts its rest.
func (h *Hub) hopResidentLocked(place *hall, r *companion, now time.Time) {
	if len(r.hops) == 0 {
		return
	}
	to := r.hops[0]
	r.hops = r.hops[1:]
	start := r.hopAt
	if now.Sub(start) > companionLateHop {
		start = now
	}
	r.hopAt = start.Add(time.Duration(distance(point{r.person.X, r.person.Y}, to) / companionWalkSpeed(r.persona.ID) * float64(time.Second)))
	switch {
	case to.x < r.person.X:
		r.person.Facing = "left"
	case to.x > r.person.X:
		r.person.Facing = "right"
	}
	r.person.X, r.person.Y = to.x, to.y
	r.person.Action = "walk"
	if len(r.hops) == 0 {
		r.at = r.goal
		r.idleAt = r.hopAt
		h.restResidentLocked(r, r.hopAt, r.hopAt.Add(h.randomBetweenLocked(companionPauseMin, companionPauseMax)))
	}
	place.upserts[r.person.ID] = struct{}{}
}

// meetResidentsLocked now and then has a walking resident greet one it passes,
// who answers a moment later.
func (h *Hub) meetResidentsLocked(place *hall, now time.Time) {
	for _, a := range h.residents {
		if len(a.hops) == 0 || h.companionBusyLocked(a) {
			continue
		}
		for _, b := range h.residents {
			if a == b || h.companionBusyLocked(b) ||
				distance(point{a.person.X, a.person.Y}, point{b.person.X, b.person.Y}) > companionMeetRange {
				continue
			}
			pair := [2]string{min(a.persona.ID, b.persona.ID), max(a.persona.ID, b.persona.ID)}
			if at, ok := h.metAt[pair]; ok && now.Sub(at) < companionPairCooldown {
				continue
			}
			// One roll per pass, whether or not it leads to a greeting.
			h.metAt[pair] = now
			if now.Before(h.nextMeet) || h.rng.Float64() >= companionMeetChance {
				continue
			}
			h.nextMeet = now.Add(companionMeetCooldown)
			op := OpWave
			if h.rng.IntN(3) == 0 {
				op = OpHeart
			}
			h.gestureByCompanionLocked(place, a, op, b.person.ID, b.person.X, "", now)
			h.actions = append(h.actions, companionAction{
				due: now.Add(companionChatAnswer), kind: actChatReply, to: a.person.ID, botID: b.person.ID, op: op,
			})
			return
		}
	}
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
