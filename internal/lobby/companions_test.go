package lobby

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
)

// wednesdayNoon is a Vietnam weekday daytime.
var wednesdayNoon = time.Date(2026, 3, 4, 12, 0, 0, 0, streaktime.Location)

type fakeGifts struct {
	mu      sync.Mutex
	paid    map[string]bool
	balance int64
	calls   int
	fail    error
	during  func()
}

func (g *fakeGifts) ClaimCompanionGift(userID uuid.UUID, now time.Time) (CompanionGift, error) {
	if g.during != nil {
		g.during()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls++
	if g.fail != nil {
		return CompanionGift{}, g.fail
	}
	day := streaktime.DateOf(now).Format("2006-01-02")
	if g.paid == nil {
		g.paid = map[string]bool{}
	}
	key := userID.String() + day
	granted := !g.paid[key]
	if granted {
		g.paid[key] = true
		g.balance += domain.AIBuddyGiftCoins
	}
	return CompanionGift{Granted: granted, Coins: domain.AIBuddyGiftCoins, Balance: g.balance, Day: day}, nil
}

func (g *fakeGifts) callCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

type giftFrame struct {
	Op      string `json:"op"`
	Channel string `json:"channel"`
	Coins   int64  `json:"coins"`
	Balance int64  `json:"balance"`
	From    string `json:"from"`
	Name    string `json:"name"`
	Persona string `json:"persona"`
	Day     string `json:"vn_date"`
	Message string `json:"message"`
}

func companionHub(t *testing.T, at time.Time) (*Hub, *fakeClock) {
	t.Helper()
	clock := newFakeClock(at)
	return NewHub(Config{Clock: clock, MessagesPerSec: 1000, Companions: true}), clock
}

func enterHall(t *testing.T, h *Hub) (*memPeer, uuid.UUID, helloMsg) {
	t.Helper()
	peer, user := &memPeer{}, uuid.New()
	out := h.Handle(peer, user, joinRaw("Ban", nil))
	return peer, user, decodeHello(t, out.Self[len(out.Self)-1])
}

func botsIn(people []Person) []Person {
	var out []Person
	for _, p := range people {
		if p.IsBot {
			out = append(out, p)
		}
	}
	return out
}

func botByPersona(t *testing.T, people []Person, persona string) Person {
	t.Helper()
	for _, p := range people {
		if p.Persona == persona {
			return p
		}
	}
	t.Fatalf("persona %s missing in %+v", persona, people)
	return Person{}
}

// hallCount is the head count the hello reports for a hall.
func hallCount(h helloMsg, lobby int) int {
	for _, c := range h.Counts {
		if c.Lobby == lobby {
			return c.Count
		}
	}
	return 0
}

// ticks flushes and returns what this peer received, then empties its inbox.
func ticks(t *testing.T, h *Hub, p *memPeer) (upserts []Person, left []string, events []Event) {
	t.Helper()
	h.Flush()
	for _, raw := range p.inbox {
		var m tickMsg
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if m.Op != OpTick {
			continue
		}
		upserts = append(upserts, m.Upserts...)
		left = append(left, m.Left...)
		events = append(events, m.Events...)
	}
	p.drain()
	return upserts, left, events
}

func botEvents(events []Event, bots []Person) []Event {
	ids := map[string]bool{}
	for _, b := range bots {
		ids[b.ID] = true
	}
	var out []Event
	for _, e := range events {
		if ids[e.From] {
			out = append(out, e)
		}
	}
	return out
}

func emoteRaw(op, target string) []byte {
	return mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": op, "target": target})
}

func residentIDs(h *Hub) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, r := range h.residents {
		out = append(out, r.person.ID)
	}
	return out
}

func TestResidentsWanted(t *testing.T) {
	for _, c := range []struct{ real, cap, want int }{
		{0, 28, 4}, {1, 28, 4}, {2, 28, 4}, {3, 28, 3}, {4, 28, 3},
		{5, 28, 2}, {6, 28, 1}, {7, 28, 0}, {28, 28, 0},
		{1, 3, 1}, {2, 3, 0}, {3, 3, 0},
	} {
		if got := residentsWanted(c.real, c.cap); got != c.want {
			t.Fatalf("real %d cap %d: %d, want %d", c.real, c.cap, got, c.want)
		}
		if c.real < 5 && c.cap == 28 {
			if total := c.real + c.want; total < 4 || total > 7 {
				t.Fatalf("real %d total %d", c.real, total)
			}
		}
	}
}

func TestResidentsScaleAndAreNeverCounted(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	first, firstUser, hello := enterHall(t, h)
	bots := botsIn(hello.People)
	if len(bots) != 4 || hallCount(hello, 1) != 1 {
		t.Fatalf("hello bots %d count %d", len(bots), hallCount(hello, 1))
	}
	names := []string{}
	for _, b := range bots {
		if b.Kind != domain.RoomMemberAI || b.Persona == "" || !validSessionID(b.ID) {
			t.Fatalf("bot %+v", b)
		}
		names = append(names, b.Nickname)
	}
	sort.Strings(names)
	want := []string{"Bé Cam", "Bé Mây", "Bé Sương", "Bé Trà"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names %v", names)
		}
	}
	ticks(t, h, first)

	peers := []*memPeer{first}
	users := []uuid.UUID{firstUser}
	seenLeft := 0
	for real := 2; real <= 8; real++ {
		peer, user, hi := enterHall(t, h)
		peers, users = append(peers, peer), append(users, user)
		wantBots := residentsWanted(real, LobbyCap)
		if len(botsIn(hi.People)) != wantBots || hallCount(hi, 1) != real || hi.Lobby != 1 {
			t.Fatalf("real %d: bots %d count %d hall %d", real, len(botsIn(hi.People)), hallCount(hi, 1), hi.Lobby)
		}
		_, left, _ := ticks(t, h, first)
		for _, id := range left {
			for _, b := range bots {
				if b.ID == id {
					seenLeft++
				}
			}
		}
	}
	if seenLeft != 4 {
		t.Fatalf("bot leaves seen %d", seenLeft)
	}

	for i := 1; i < len(peers); i++ {
		h.Handle(peers[i], users[i], mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
	}
	upserts, _, events := ticks(t, h, first)
	back := botsIn(upserts)
	if len(back) != 4 {
		t.Fatalf("bots back %d", len(back))
	}
	joins := 0
	for _, e := range events {
		for _, b := range back {
			if e.Op == OpJoin && e.ID == b.ID {
				joins++
			}
		}
	}
	if joins != 4 {
		t.Fatalf("join events %d %+v", joins, events)
	}
}

func TestResidentsNeverBlockLobbyCap(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	for i := 1; i <= LobbyCap; i++ {
		_, _, hello := enterHall(t, h)
		if hello.Lobby != 1 || hallCount(hello, 1) != i {
			t.Fatalf("person %d: hall %d count %d", i, hello.Lobby, hallCount(hello, 1))
		}
	}
	h.Flush()
	if n := len(residentIDs(h)); n != 0 {
		t.Fatalf("full hall kept %d residents", n)
	}
	_, _, hello := enterHall(t, h)
	if hello.Lobby != 2 || len(botsIn(hello.People)) != 0 {
		t.Fatalf("overflow hall %d bots %d", hello.Lobby, len(botsIn(hello.People)))
	}
}

func TestResidentsOffByDefault(t *testing.T) {
	h, _ := testHub(t)
	_, _, hello := enterHall(t, h)
	if len(hello.People) != 1 || len(botsIn(hello.People)) != 0 {
		t.Fatalf("people %+v", hello.People)
	}
}

func TestResidentsDressByVietnamTime(t *testing.T) {
	// Friday 17:59 in Vietnam, given as UTC.
	h, clock := companionHub(t, time.Date(2026, 3, 6, 10, 59, 0, 0, time.UTC))
	peer, _, hello := enterHall(t, h)
	check := func(people []Person, at time.Time) {
		t.Helper()
		bots := botsIn(people)
		if len(bots) != 4 {
			t.Fatalf("dressed %d", len(bots))
		}
		for _, b := range bots {
			def, ok := domain.AICompanionByID(b.Persona)
			if !ok {
				t.Fatalf("persona %q", b.Persona)
			}
			want := def.LookAt(at)
			if b.Outfit != want.Outfit || b.Hair != want.Hair || b.Accessory != want.Accessory {
				t.Fatalf("%s at %s: %+v want %+v", b.Persona, at, b, want)
			}
		}
	}
	check(hello.People, clock.Now())
	day := botByPersona(t, hello.People, domain.AICompanionMay)
	if day.Outfit != domain.ClosetOutfitAoLen {
		t.Fatalf("weekday %s", day.Outfit)
	}
	h.Flush()
	peer.drain()

	clock.Advance(time.Minute)
	upserts, _, _ := ticks(t, h, peer)
	check(upserts, clock.Now())
	night := botByPersona(t, upserts, domain.AICompanionMay)
	if night.Outfit != domain.MascotDefaultTrialOutfit || night.Accessory != domain.MascotItemAccessoryPinkHeadband {
		t.Fatalf("night %+v", night)
	}

	// Saturday noon in Vietnam.
	clock.Advance(18 * time.Hour)
	upserts, _, _ = ticks(t, h, peer)
	weekend := botByPersona(t, upserts, domain.AICompanionMay)
	if weekend.Outfit != domain.ClosetOutfitVayHoa {
		t.Fatalf("weekend %+v", weekend)
	}
}

func TestResidentGreetsNewcomerAfterADelay(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	peer, _, hello := enterHall(t, h)
	bots := botsIn(hello.People)
	_, _, events := ticks(t, h, peer)
	if got := botEvents(events, bots); len(got) != 0 {
		t.Fatalf("greeted early %+v", got)
	}
	clock.Advance(companionGreetAfter)
	_, _, events = ticks(t, h, peer)
	got := botEvents(events, bots)
	if len(got) != 1 || got[0].Op != OpWave || got[0].Target != hello.SessionID || got[0].Message == "" {
		t.Fatalf("greeting %+v", got)
	}
	clock.Advance(10 * time.Second)
	_, _, events = ticks(t, h, peer)
	for _, e := range botEvents(events, bots) {
		if e.Target == hello.SessionID {
			t.Fatalf("greeted twice %+v", e)
		}
	}
}

func TestResidentRepliesToEveryGesture(t *testing.T) {
	for _, op := range []string{OpWave, OpHeart, OpCheer, OpPoke, OpCompliment} {
		t.Run(op, func(t *testing.T) {
			h, clock := companionHub(t, wednesdayNoon)
			peer, user, hello := enterHall(t, h)
			clock.Advance(companionGreetAfter)
			ticks(t, h, peer)
			bot := botByPersona(t, hello.People, domain.AICompanionTra)
			voice := companionVoices[bot.Persona]

			if out := h.Handle(peer, user, emoteRaw(op, bot.ID)); len(out.Self) != 0 {
				t.Fatalf("replies %v", ops(t, out))
			}
			// A repeat before the answer does not stack a second one.
			h.Handle(peer, user, emoteRaw(op, bot.ID))
			clock.Advance(voice.replyAfter - time.Millisecond)
			_, _, events := ticks(t, h, peer)
			if got := botEvents(events, []Person{bot}); len(got) != 0 {
				t.Fatalf("answered early %+v", got)
			}
			clock.Advance(time.Millisecond)
			_, _, events = ticks(t, h, peer)
			got := botEvents(events, []Person{bot})
			if len(got) != 1 || got[0].Op != companionReplyOp(op) || got[0].Target != hello.SessionID {
				t.Fatalf("answer %+v", got)
			}
			found := false
			for _, line := range voice.replies[op] {
				found = found || line == got[0].Message
			}
			if !found {
				t.Fatalf("bubble %q", got[0].Message)
			}
		})
	}
}

func TestCheerAndPokeStayResidentOnlyInTheLobby(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	peer, user, _ := enterHall(t, h)
	_, _, other := enterHall(t, h)
	for _, op := range []string{OpCheer, OpPoke} {
		for _, target := range []string{other.SessionID, ""} {
			got := decodeErr(t, only(t, h.Handle(peer, user, emoteRaw(op, target))))
			if got.Code != CodeBadMessage {
				t.Fatalf("%s %q: %s", op, target, got.Code)
			}
		}
	}
}

func TestInviteToResidentIsRefused(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	gate := &memberGate{}
	h.SetRoomGate(gate)
	peer, user, hello := enterHall(t, h)
	gate.allow(inviteCode, user)
	bot := botsIn(hello.People)[0]
	out := h.Handle(peer, user, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": OpInvite, "target": bot.ID}))
	got := decodeErr(t, only(t, out))
	if got.Code != CodeCannotInviteBot || out.Notify != nil {
		t.Fatalf("code %s notify %v", got.Code, out.Notify != nil)
	}
}

func giftFrames(t *testing.T, out Outcome) []giftFrame {
	t.Helper()
	var got []giftFrame
	for _, raw := range out.Self {
		var f giftFrame
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		if f.Op != OpAIGift {
			t.Fatalf("unexpected frame %s", raw)
		}
		got = append(got, f)
	}
	return got
}

func TestDailyGiftOncePerVietnamDay(t *testing.T) {
	// 23:59:00 in Vietnam.
	h, clock := companionHub(t, time.Date(2026, 3, 4, 16, 59, 0, 0, time.UTC))
	gifts := &fakeGifts{}
	h.SetCompanionGifts(gifts)
	peer, user, hello := enterHall(t, h)
	may := botByPersona(t, hello.People, domain.AICompanionMay)
	cam := botByPersona(t, hello.People, domain.AICompanionCam)

	got := giftFrames(t, h.Handle(peer, user, emoteRaw(OpWave, may.ID)))
	want := giftFrame{Op: OpAIGift, Channel: ChannelLobby, Coins: 5, Balance: 5, From: may.ID,
		Name: "Bé Mây", Persona: domain.AICompanionMay, Day: "2026-03-04", Message: "Bé Mây tặng bạn 5 xu nè!"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("gift %+v", got)
	}
	for _, op := range []string{OpHeart, OpCheer, OpPoke, OpCompliment} {
		if more := giftFrames(t, h.Handle(peer, user, emoteRaw(op, cam.ID))); len(more) != 0 {
			t.Fatalf("%s paid again %+v", op, more)
		}
	}
	if gifts.callCount() != 1 {
		t.Fatalf("gate calls %d", gifts.callCount())
	}

	clock.Advance(2 * time.Minute)
	next := giftFrames(t, h.Handle(peer, user, emoteRaw(OpWave, cam.ID)))
	if len(next) != 1 || next[0].Day != "2026-03-05" || next[0].Balance != 10 || next[0].Persona != domain.AICompanionCam {
		t.Fatalf("next day %+v", next)
	}
}

func TestDailyGiftNeedsAResidentAndRetriesAfterFailure(t *testing.T) {
	h, _ := companionHub(t, wednesdayNoon)
	gifts := &fakeGifts{fail: errors.New("down")}
	h.SetCompanionGifts(gifts)
	peer, user, hello := enterHall(t, h)
	_, _, friend := enterHall(t, h)
	h.Handle(peer, user, emoteRaw(OpWave, friend.SessionID))
	h.Handle(peer, user, emoteRaw(OpWave, ""))
	h.Handle(peer, user, emoteRaw(OpWave, "aaaaaaaaaaaa"))
	if gifts.callCount() != 0 {
		t.Fatalf("claimed without a bot: %d", gifts.callCount())
	}
	bot := botsIn(hello.People)[0]
	if got := giftFrames(t, h.Handle(peer, user, emoteRaw(OpWave, bot.ID))); len(got) != 0 {
		t.Fatalf("paid while down %+v", got)
	}
	gifts.fail = nil
	if got := giftFrames(t, h.Handle(peer, user, emoteRaw(OpWave, bot.ID))); len(got) != 1 {
		t.Fatalf("no retry %+v", got)
	}
}

func TestDailyGiftConcurrentGestures(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	// The gate runs without the hub lock, so the hub stays usable inside it.
	gifts := &fakeGifts{during: func() { h.Flush() }}
	h.SetCompanionGifts(gifts)

	const tabs = 16
	user := uuid.New()
	peers := make([]*memPeer, tabs)
	var bot Person
	for i := range peers {
		peers[i] = &memPeer{}
	}
	// One account, one seat: the latest socket owns the session.
	out := h.Handle(peers[0], user, joinRaw("Ban", nil))
	bot = botsIn(decodeHello(t, out.Self[0]).People)[0]

	var wg sync.WaitGroup
	var mu sync.Mutex
	paid := 0
	for i := 0; i < tabs; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := h.Handle(peers[0], user, emoteRaw(OpWave, bot.ID))
			mu.Lock()
			paid += len(out.Self)
			mu.Unlock()
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		clock.Advance(time.Second)
	}()
	wg.Wait()
	if paid != 1 || gifts.callCount() != 1 {
		t.Fatalf("paid %d calls %d", paid, gifts.callCount())
	}
}

func TestResidentsStrollAndChat(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	peer, _, hello := enterHall(t, h)
	bots := botsIn(hello.People)
	start := map[string][2]float64{}
	for _, b := range bots {
		start[b.ID] = [2]float64{b.X, b.Y}
	}
	moved := map[string]bool{}
	chats := map[string]int{}
	for i := 0; i < 1500; i++ {
		clock.Advance(100 * time.Millisecond)
		upserts, _, events := ticks(t, h, peer)
		for _, p := range upserts {
			if !p.IsBot {
				continue
			}
			if p.X < 0.3 || p.X > 0.7 || p.Y < 0.35 || p.Y > 0.65 {
				t.Fatalf("left the plaza %+v", p)
			}
			if p.Action == "walk" && (p.X != start[p.ID][0] || p.Y != start[p.ID][1]) {
				moved[p.ID] = true
			}
		}
		for _, e := range botEvents(events, bots) {
			if e.Target != hello.SessionID {
				chats[e.Op]++
			}
		}
		seen := map[int]bool{}
		h.mu.Lock()
		for _, r := range h.residents {
			if seen[r.spot] {
				t.Fatalf("two residents on spot %d", r.spot)
			}
			seen[r.spot] = true
		}
		h.mu.Unlock()
	}
	if len(moved) != 4 {
		t.Fatalf("strolled %d", len(moved))
	}
	// Two minutes and a half: two openers, each answered.
	if chats[OpWave] != 2 || chats[OpHeart] != 2 {
		t.Fatalf("chats %v", chats)
	}
}

type buddyStore struct {
	mu      sync.Mutex
	persona string
}

func (s *buddyStore) set(persona string) {
	s.mu.Lock()
	s.persona = persona
	s.mu.Unlock()
}

func (s *buddyStore) lookup(context.Context, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persona, nil
}

func TestRoomBuddyPresence(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	gate := &memberGate{}
	h.SetRoomGate(gate)
	store := &buddyStore{persona: domain.AICompanionSuong}
	h.SetRoomBuddyLookup(store.lookup)

	peer, user := &memPeer{}, uuid.New()
	gate.allow(inviteCode, user)
	out := h.Handle(peer, user, roomJoinRaw("Ban", inviteCode))
	hello := decodeHello(t, out.Self[len(out.Self)-1])
	bots := botsIn(hello.People)
	if len(bots) != 1 || hello.Count != 1 || len(hello.People) != 2 {
		t.Fatalf("hello %+v", hello)
	}
	bot := bots[0]
	def, _ := domain.AICompanionByID(domain.AICompanionSuong)
	if bot.Persona != def.ID || bot.Kind != domain.RoomMemberAI || bot.Outfit != def.LookAt(clock.Now()).Outfit {
		t.Fatalf("buddy %+v", bot)
	}
	ticks(t, h, peer)

	wave := mustRaw(map[string]any{"v": 1, "channel": "room", "op": OpCheer, "target": bot.ID})
	if reply := h.Handle(peer, user, wave); len(reply.Self) != 0 {
		t.Fatalf("cheer %v", ops(t, reply))
	}
	clock.Advance(companionVoices[def.ID].replyAfter)
	_, _, events := ticks(t, h, peer)
	got := botEvents(events, bots)
	if len(got) != 1 || got[0].Op != OpCheer || got[0].Target != hello.SessionID || got[0].Message == "" {
		t.Fatalf("answer %+v", got)
	}

	// The evening outfit reaches the room too.
	clock.Advance(7 * time.Hour)
	upserts, _, _ := ticks(t, h, peer)
	if night := botByPersona(t, upserts, def.ID); night.Outfit != domain.MascotDefaultTrialOutfit {
		t.Fatalf("night %+v", night)
	}

	store.set("")
	h.RefreshRoomBuddy(inviteCode)
	_, left, _ := ticks(t, h, peer)
	if len(left) != 1 || left[0] != bot.ID {
		t.Fatalf("left %v", left)
	}

	store.set(domain.AICompanionCam)
	h.RefreshRoomBuddy(inviteCode)
	upserts, _, _ = ticks(t, h, peer)
	if back := botByPersona(t, upserts, domain.AICompanionCam); !back.IsBot {
		t.Fatalf("new buddy %+v", back)
	}
}

func TestInviteAcceptRefreshesRoomBuddy(t *testing.T) {
	h, clock := companionHub(t, wednesdayNoon)
	gate := &memberGate{}
	h.SetRoomGate(gate)
	store := &buddyStore{persona: domain.AICompanionMay}
	h.SetRoomBuddyLookup(store.lookup)

	owner, ownerUser := &memPeer{}, uuid.New()
	gate.allow(inviteCode, ownerUser)
	h.Handle(owner, ownerUser, roomJoinRaw("Chu", inviteCode))
	ticks(t, h, owner)

	// A second member invites from the lobby while the first stays in the room.
	host, hostUser := &memPeer{}, uuid.New()
	gate.allow(inviteCode, hostUser)
	hostHello := decodeHello(t, h.Handle(host, hostUser, joinRaw("Ban", nil)).Self[0])
	guest, guestUser := &memPeer{}, uuid.New()
	guestHello := decodeHello(t, h.Handle(guest, guestUser, joinRaw("Khach", nil)).Self[0])
	if hostHello.Lobby != guestHello.Lobby {
		t.Fatal("not in the same hall")
	}
	out := h.Handle(host, hostUser, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": OpInvite, "target": guestHello.SessionID}))
	var sent struct {
		ID string `json:"invite_id"`
	}
	if err := json.Unmarshal(out.Self[0], &sent); err != nil || sent.ID == "" {
		t.Fatalf("invite %s %v", out.Self[0], err)
	}
	// The join that the accept performs makes the buddy step aside.
	gate.onAccept = func() { store.set("") }
	clock.Advance(time.Second)
	h.Handle(guest, guestUser, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": OpInviteReply, "invite_id": sent.ID, "decision": "accept"}))
	_, left, _ := ticks(t, h, owner)
	if len(left) != 1 {
		t.Fatalf("buddy stayed %v", left)
	}
}
