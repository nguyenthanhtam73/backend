package lobby

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAutoJoinLowestOpenHall(t *testing.T) {
	h, _ := testHub(t)
	peers := make([]*memPeer, 29)
	users := make([]uuid.UUID, 29)
	for i := 0; i < 28; i++ {
		peers[i] = &memPeer{}
		users[i] = uuid.New()
		out := h.Handle(peers[i], users[i], joinRaw(nick(i), nil))
		if decodeHello(t, only(t, out)).Lobby != 1 {
			t.Fatalf("person %d not in hall 1", i)
		}
	}
	peers[28] = &memPeer{}
	users[28] = uuid.New()
	out := h.Handle(peers[28], users[28], joinRaw(nick(28), nil))
	hello := decodeHello(t, out.Self[1])
	if hello.Lobby != 2 {
		t.Fatalf("29th in lobby %d", hello.Lobby)
	}
}

func TestEmptyMiddleHallClosesWithoutRenumbering(t *testing.T) {
	h, _ := testHub(t)
	packLobby(t, h, 1, 28)
	seedOpenHall(t, h, 2, 28)
	seedOpenHall(t, h, 3, 2)
	leaveEveryoneInHall(t, h, 2)
	pruneHub(t, h)

	halls := h.OpenHalls(context.Background(), uuid.New())
	for _, c := range halls {
		if c.Lobby == 2 {
			t.Fatalf("empty hall 2 still listed %+v", halls)
		}
	}
	var saw1, saw3 bool
	for _, c := range halls {
		if c.Lobby == 1 && c.Count == 28 {
			saw1 = true
		}
		if c.Lobby == 3 && c.Count == 2 {
			saw3 = true
		}
	}
	if !saw1 || !saw3 {
		t.Fatalf("counts %+v", halls)
	}
	// When lower halls are full, a new Sảnh uses the lowest missing number (2).
	for i := 0; i < 26; i++ {
		p := &memPeer{}
		lob := 3
		h.Handle(p, uuid.New(), joinRaw(nick(300+i), &lob))
	}
	pNew := &memPeer{}
	uNew := uuid.New()
	out := h.Handle(pNew, uNew, joinRaw("NewHall", nil))
	hello2 := decodeHello(t, out.Self[len(out.Self)-1])
	if hello2.Lobby != 2 {
		t.Fatalf("new user auto lobby %d want 2", hello2.Lobby)
	}
}

func pruneHub(t *testing.T, hub *Hub) {
	t.Helper()
	hub.mu.Lock()
	hub.pruneLocked()
	hub.mu.Unlock()
}

func fillHall(t *testing.T, h *Hub, lobby, n int) {
	t.Helper()
	if lobby > 1 {
		ensureHallsBelowAreFull(t, h, lobby)
	}
	seedOpenHall(t, h, lobby, n)
}

func seedOpenHall(t *testing.T, h *Hub, lobby, n int) {
	t.Helper()
	lob := lobby
	for i := 0; i < n; i++ {
		p := &memPeer{}
		out := h.Handle(p, uuid.New(), joinRaw(nick(i)+itoa(lobby), &lob))
		if len(out.Self) > 0 && decodeOp(t, out.Self[len(out.Self)-1]) == OpError {
			t.Fatalf("seed hall %d person %d: %s", lobby, i, out.Self[len(out.Self)-1])
		}
	}
}

func leaveEveryoneInHall(t *testing.T, h *Hub, lobby int) {
	t.Helper()
	for {
		var peers []struct {
			peer Peer
			uid  uuid.UUID
		}
		h.mu.Lock()
		for _, c := range h.byPeer {
			if c.session != nil && c.session.roomCode == "" && c.session.lobby == lobby {
				peers = append(peers, struct {
					peer Peer
					uid  uuid.UUID
				}{c.peer, c.userID})
			}
		}
		h.mu.Unlock()
		if len(peers) == 0 {
			return
		}
		for _, x := range peers {
			h.Handle(x.peer, x.uid, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
		}
	}
}

func ensureHallsBelowAreFull(t *testing.T, h *Hub, lobby int) {
	t.Helper()
	for k := 1; k < lobby; k++ {
		for {
			h.mu.Lock()
			hall := h.halls[k]
			n := 0
			if hall != nil {
				n = len(hall.members)
			}
			cap := h.cap
			h.mu.Unlock()
			if n >= cap {
				break
			}
			p := &memPeer{}
			lk := k
			out := h.Handle(p, uuid.New(), joinRaw(nick(n)+itoa(k), &lk))
			if len(out.Self) > 0 && decodeOp(t, out.Self[len(out.Self)-1]) == OpError {
				t.Fatalf("prefill hall %d: %s", k, out.Self[len(out.Self)-1])
			}
		}
	}
}

func packLobby(t *testing.T, h *Hub, lobby, n int) {
	t.Helper()
	ensureHallsBelowAreFull(t, h, lobby)
	lob := lobby
	for i := 0; i < n; i++ {
		p := &memPeer{}
		out := h.Handle(p, uuid.New(), joinRaw(nick(i)+itoa(lobby), &lob))
		hello := decodeHello(t, out.Self[len(out.Self)-1])
		if hello.Lobby != lobby {
			t.Fatalf("pack person %d lobby %d want %d", i, hello.Lobby, lobby)
		}
	}
}

func TestSwitchFullHallStays(t *testing.T) {
	h, clock := testHub(t)
	packLobby(t, h, 1, 28)
	p := &memPeer{}
	u := uuid.New()
	out := h.Handle(p, u, joinRaw("B", nil))
	if len(out.Self) != 2 {
		t.Fatalf("join replies %d", len(out.Self))
	}
	hello := decodeHello(t, out.Self[1])
	if hello.Lobby != 2 {
		t.Fatalf("landed %d", hello.Lobby)
	}
	clock.Advance(4 * time.Second)
	sw := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 1}))
	full := decodeFull(t, only(t, sw))
	if full.Op != OpLobbyFull {
		t.Fatalf("got %+v", full)
	}
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 2 {
		t.Fatalf("moved to %d", lobby)
	}
}

func TestSwitchLeastFullStaysWhenAlreadyLeastCrowded(t *testing.T) {
	h, clock := testHubCap(t, 8)
	packLobby(t, h, 1, 8)
	packLobby(t, h, 2, 8)
	seedOpenHall(t, h, 3, 4)
	p := &memPeer{}
	u := uuid.New()
	lob3 := 3
	hello := decodeHello(t, only(t, h.Handle(p, u, joinRaw("Me", &lob3))))
	if hello.Lobby != 3 {
		t.Fatalf("join lobby %d want 3", hello.Lobby)
	}
	clock.Advance(4 * time.Second)
	sw := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "mode": "least_full"}))
	hello = decodeHello(t, only(t, sw))
	if hello.Lobby != 3 {
		t.Fatalf("least_full moved to %d want stay in 3", hello.Lobby)
	}
	// Staying must not start the switch cooldown.
	clock.Advance(time.Second)
	sw2 := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "mode": "least_full"}))
	hello = decodeHello(t, only(t, sw2))
	if hello.Lobby != 3 {
		t.Fatalf("least_full again moved to %d, cooldown likely applied", hello.Lobby)
	}
}

func TestSwitchLeastFull(t *testing.T) {
	h, clock := testHubCap(t, 8)
	packLobby(t, h, 1, 8)
	seedOpenHall(t, h, 2, 7)
	p := &memPeer{}
	u := uuid.New()
	lob2 := 2
	hello := decodeHello(t, only(t, h.Handle(p, u, joinRaw("Me", &lob2))))
	if hello.Lobby != 2 {
		t.Fatalf("join lobby %d want 2", hello.Lobby)
	}
	seedOpenHall(t, h, 3, 3)
	clock.Advance(4 * time.Second)
	sw := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "mode": "least_full"}))
	hello2 := decodeHello(t, only(t, sw))
	if hello2.Lobby != 3 {
		t.Fatalf("least_full to %d want 3", hello2.Lobby)
	}
}

func TestSwitchCooldown(t *testing.T) {
	h, clock := testHubCap(t, 8)
	packLobby(t, h, 1, 8)
	p := &memPeer{}
	u := uuid.New()
	joinOut := h.Handle(p, u, joinRaw("Me", nil))
	hello := decodeHello(t, joinOut.Self[len(joinOut.Self)-1])
	if hello.Lobby != 2 {
		t.Fatalf("join lobby %d want 2", hello.Lobby)
	}
	var leavePeer Peer
	var leaveUID uuid.UUID
	h.mu.Lock()
	for _, c := range h.byPeer {
		if c.session != nil && c.session.roomCode == "" && c.session.lobby == 1 {
			leavePeer = c.peer
			leaveUID = c.userID
			break
		}
	}
	h.mu.Unlock()
	if leavePeer == nil {
		t.Fatal("no peer in hall 1 to vacate a slot")
	}
	h.Handle(leavePeer, leaveUID, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "leave"}))
	clock.Advance(time.Second)
	out := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 1}))
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 1 {
		t.Fatalf("switch to hall 1, lobby %d out %v", lobby, ops(t, out))
	}
	cool := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 2}))
	errMsg := decodeSwitchCooldown(t, only(t, cool))
	if errMsg.Code != CodeSwitchCooldown || errMsg.RetryAfterMs <= 0 || errMsg.RetryAfterMs > 3000 {
		t.Fatalf("cooldown %+v", errMsg)
	}
	clock.Advance(1500 * time.Millisecond)
	cool = h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 2}))
	errMsg = decodeSwitchCooldown(t, only(t, cool))
	if errMsg.RetryAfterMs >= 3000 {
		t.Fatalf("retry_after_ms should shrink, got %d", errMsg.RetryAfterMs)
	}
	if errMsg.RetryAfterMs < 1400 || errMsg.RetryAfterMs > 1600 {
		t.Fatalf("retry_after_ms want ~1500 got %d", errMsg.RetryAfterMs)
	}
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 1 {
		t.Fatalf("moved during cooldown %d", lobby)
	}
	clock.Advance(2 * time.Second)
	h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 2}))
	if lobby, ok := h.sessionLobby(p); !ok || lobby != 2 {
		t.Fatalf("after cooldown %d", lobby)
	}
}

type cooldownErr struct {
	Code         string `json:"code"`
	RetryAfterMs int    `json:"retry_after_ms"`
}

func decodeSwitchCooldown(t *testing.T, raw []byte) cooldownErr {
	t.Helper()
	var m struct {
		Op   string `json:"op"`
		Code string `json:"code"`
		RetryAfterMs int `json:"retry_after_ms"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Op != OpError {
		t.Fatalf("op %s", m.Op)
	}
	return cooldownErr{Code: m.Code, RetryAfterMs: m.RetryAfterMs}
}

func TestHasFriendFlag(t *testing.T) {
	h, _ := testHub(t)
	viewer := uuid.New()
	mate := uuid.New()
	stranger := uuid.New()
	h.SetMateLookup(func(_ context.Context, userID uuid.UUID) map[uuid.UUID]struct{} {
		if userID == viewer {
			return map[uuid.UUID]struct{}{mate: {}}
		}
		return nil
	})
	pm := &memPeer{}
	h.Handle(pm, mate, joinRaw("Mate", ptr(1)))
	pv := &memPeer{}
	hello := decodeHello(t, only(t, h.Handle(pv, viewer, joinRaw("Viewer", nil))))
	for _, c := range hello.Counts {
		if c.Lobby == 1 && !c.HasFriend {
			t.Fatalf("expected has_friend on hall 1 %+v", hello.Counts)
		}
		if c.Lobby == 2 && c.HasFriend {
			t.Fatal("stranger hall flagged")
		}
	}
	_ = stranger
	body, _ := json.Marshal(hello)
	if stringContains(string(body), viewer.String()) || stringContains(string(body), mate.String()) {
		t.Fatal("leaked user ids on wire")
	}
}

func ptr(n int) *int { return &n }

func stringContains(s, sub string) bool {
	return len(sub) > 0 && (s == sub || len(s) >= len(sub) && findSub(s, sub))
}

func findSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestUnopenedHallRejectedWhileSpaceExists(t *testing.T) {
	h, clock := testHub(t)
	fillHall(t, h, 1, 2)
	p := &memPeer{}
	u := uuid.New()
	h.Handle(p, u, joinRaw("Me", nil))
	clock.Advance(4 * time.Second)
	sw := h.Handle(p, u, mustRaw(map[string]any{"v": 1, "channel": "lobby", "op": "switch", "lobby": 64}))
	errMsg := decodeErr(t, only(t, sw))
	if errMsg.Code != CodeInvalidLobby {
		t.Fatalf("code %s", errMsg.Code)
	}
}

func TestIdleFlushDoesNotQueryMates(t *testing.T) {
	h, clock := testHub(t)
	var lookups atomic.Int32
	u := uuid.New()
	h.SetMateLookup(func(_ context.Context, userID uuid.UUID) map[uuid.UUID]struct{} {
		if userID == u {
			lookups.Add(1)
		}
		return nil
	})
	p := &memPeer{}
	h.Handle(p, u, joinRaw("Idle", nil))
	afterJoin := lookups.Load()
	for i := 0; i < 8; i++ {
		h.Flush()
		clock.Advance(FlushEvery)
	}
	if got := lookups.Load(); got != afterJoin {
		t.Fatalf("idle flush mate lookups %d want %d", got, afterJoin)
	}
}

func TestOpenHallsAPI(t *testing.T) {
	h, _ := testHub(t)
	u := uuid.New()
	fillHall(t, h, 1, 2)
	halls := h.OpenHalls(context.Background(), u)
	if len(halls) != 1 || halls[0].Lobby != 1 || halls[0].Count != 2 {
		t.Fatalf("halls %+v", halls)
	}
}